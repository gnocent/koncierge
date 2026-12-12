// Command record plays a small scenario of consumer groups against one Kafka
// broker, then writes what __consumer_offsets holds, record by record, as JSON
// lines (partition, offset, time, key and value in base64, a null value being a
// tombstone), and what the scenario did, as JSON, to compare with.
//
// It is the second half of banc-consoles/collect/record-offsets.sh, which starts
// the broker. It lives in testdata so that no build of the module sees it.
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	topic        = "kc-offsets-t"
	groupClassic = "kc-offsets-g1"   // member a, member b joins then leaves, member a goes on
	groupStatic  = "kc-offsets-gs"   // static member, replaced by another with the same instance id
	groupDeleted = "kc-offsets-gdel" // consumes, leaves, is deleted: tombstones
	groupNext    = "kc-offsets-g848" // the consumer protocol (KIP-848), Kafka 4 only
	instanceID   = "kc-offsets-pod-a"
)

// Expected is what the scenario did, for the test to compare with what it
// decodes.
type Expected struct {
	Topic string `json:"topic"`
	// Groups by name: commits made (one record in the topic each), the protocol
	// and the member ids and instance id seen.
	Groups map[string]*GroupDone `json:"groups"`
}

type GroupDone struct {
	Protocol   string   `json:"protocol"` // classic, static, deleted, consumer (KIP-848)
	Commits    int64    `json:"commits"`
	InstanceID string   `json:"instance_id,omitempty"`
	ClientIDs  []string `json:"client_ids"`
}

type Line struct {
	Partition int32   `json:"p"`
	Offset    int64   `json:"o"`
	TimeMs    int64   `json:"ts"`
	Key       string  `json:"k"`
	Value     *string `json:"v"`
}

func main() {
	bootstrap := flag.String("bootstrap", "127.0.0.1:29601", "broker")
	out := flag.String("out", "", "JSON lines file for the records of the topic")
	expected := flag.String("expected", "", "JSON file for what the scenario did")
	kip848 := flag.Bool("kip848", false, "also run a group of the consumer protocol (Kafka 4)")
	flag.Parse()
	if *out == "" || *expected == "" {
		log.Fatal("-out and -expected are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	admin, err := kgo.NewClient(kgo.SeedBrokers(*bootstrap), kgo.ClientID("kc-offsets-admin"), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	check(err)
	defer admin.Close()
	adm := kadm.NewClient(admin)

	_, err = adm.CreateTopic(ctx, 2, 1, nil, topic)
	check(err)
	produce(ctx, admin, 0, 20)

	exp := &Expected{Topic: topic, Groups: map[string]*GroupDone{}}
	classic(ctx, *bootstrap, admin, exp)
	static(ctx, *bootstrap, admin, exp)
	deleted(ctx, *bootstrap, adm, exp)
	if *kip848 {
		nextGen(ctx, *bootstrap, exp)
	}

	time.Sleep(2 * time.Second)
	dump(ctx, adm, *bootstrap, *out)
	b, _ := json.MarshalIndent(exp, "", "  ")
	check(os.WriteFile(*expected, append(b, '\n'), 0o644))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// produce writes messages from..from+n-1, alternating the two partitions; the
// client uses the manual partitioner, so that the partition set is the one used.
func produce(ctx context.Context, cl *kgo.Client, from, n int) {
	var recs []*kgo.Record
	for i := from; i < from+n; i++ {
		recs = append(recs, &kgo.Record{Topic: topic, Partition: int32(i % 2), Value: []byte(fmt.Sprintf("message-%d", i))})
	}
	check(cl.ProduceSync(ctx, recs...).FirstErr())
}

// member is a consumer of a group that commits every record it reads, one
// commit per record, and counts them.
type member struct {
	cl      *kgo.Client
	commits atomic.Int64
	wg      sync.WaitGroup
	cancel  context.CancelFunc
}

func start(ctx context.Context, bootstrap, group, clientID string, extra ...kgo.GroupOpt) *member {
	opts := []kgo.Opt{
		kgo.SeedBrokers(bootstrap), kgo.ClientID(clientID),
		kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(), kgo.SessionTimeout(10 * time.Second), kgo.RebalanceTimeout(15 * time.Second),
		kgo.FetchMaxWait(250 * time.Millisecond),
	}
	for _, e := range extra {
		opts = append(opts, e)
	}
	cl, err := kgo.NewClient(opts...)
	check(err)
	m := &member{cl: cl}
	var loop context.Context
	loop, m.cancel = context.WithCancel(ctx)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		for loop.Err() == nil {
			fetches := cl.PollFetches(loop)
			fetches.EachRecord(func(r *kgo.Record) {
				if err := cl.CommitRecords(loop, r); err == nil {
					m.commits.Add(1)
				} else if loop.Err() == nil {
					log.Printf("%s: commit: %v", clientID, err)
				}
			})
		}
	}()
	return m
}

// stop ends the loop, then leaves the group.
func (m *member) stop() {
	m.cancel()
	m.wg.Wait()
	m.cl.Close()
}

func waitCommits(ctx context.Context, what string, n int64, ms ...*member) {
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		var total int64
		for _, m := range ms {
			total += m.commits.Load()
		}
		if total >= n {
			return
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			log.Fatalf("%s: %d commits of %d", what, total, n)
		}
	}
}

// classic: a alone (20 commits), b joins, b leaves, 6 more messages for a.
func classic(ctx context.Context, bootstrap string, admin *kgo.Client, exp *Expected) {
	a := start(ctx, bootstrap, groupClassic, "kc-offsets-member-a")
	waitCommits(ctx, "classic a", 20, a)
	b := start(ctx, bootstrap, groupClassic, "kc-offsets-member-b")
	time.Sleep(8 * time.Second) // b joins: a new generation, then the assignment settles
	b.stop()                    // b leaves: another
	time.Sleep(4 * time.Second)
	produce(ctx, admin, 20, 6)
	waitCommits(ctx, "classic a, more", 26, a, b)
	time.Sleep(time.Second)
	total := a.commits.Load() + b.commits.Load()
	a.stop() // a leaves: the group is empty
	exp.Groups[groupClassic] = &GroupDone{Protocol: "classic", Commits: total, ClientIDs: []string{"kc-offsets-member-a", "kc-offsets-member-b"}}
}

// static: a member with an instance id reads three new messages, is replaced by
// another with the same instance id, which joins without a new generation.
func static(ctx context.Context, bootstrap string, admin *kgo.Client, exp *Expected) {
	opt := func() kgo.GroupOpt { return kgo.InstanceID(instanceID) }
	first := start(ctx, bootstrap, groupStatic, "kc-offsets-static-1", opt(), kgo.Balancers(kgo.RangeBalancer()))
	waitCommits(ctx, "static first", 26, first)
	// the static member goes away without leaving: Close of a client with an
	// instance id does not leave the group
	first.stop()
	second := start(ctx, bootstrap, groupStatic, "kc-offsets-static-2", opt(), kgo.Balancers(kgo.RangeBalancer()))
	time.Sleep(6 * time.Second)
	produce(ctx, admin, 26, 2)
	waitCommits(ctx, "static second", 2, second)
	time.Sleep(time.Second)
	total := first.commits.Load() + second.commits.Load()
	second.stop()
	exp.Groups[groupStatic] = &GroupDone{Protocol: "static", Commits: total, InstanceID: instanceID,
		ClientIDs: []string{"kc-offsets-static-1", "kc-offsets-static-2"}}
}

// deleted: reads and commits, leaves, and is deleted: tombstones of its offsets
// and of its metadata.
func deleted(ctx context.Context, bootstrap string, adm *kadm.Client, exp *Expected) {
	m := start(ctx, bootstrap, groupDeleted, "kc-offsets-member-del")
	waitCommits(ctx, "deleted", 28, m)
	time.Sleep(time.Second)
	total := m.commits.Load()
	m.stop()
	time.Sleep(2 * time.Second)
	res, err := adm.DeleteGroups(ctx, groupDeleted)
	check(err)
	for _, r := range res {
		check(r.Err)
	}
	exp.Groups[groupDeleted] = &GroupDone{Protocol: "deleted", Commits: total, ClientIDs: []string{"kc-offsets-member-del"}}
}

// nextGen: the consumer protocol of KIP-848, whose records have other keys.
func nextGen(ctx context.Context, bootstrap string, exp *Expected) {
	opts := []kgo.GroupOpt{kgo.ServerSideBalancer(), kgo.Balancers(kgo.RangeBalancer())}
	a := start(ctx, bootstrap, groupNext, "kc-offsets-next-a", opts...)
	waitCommits(ctx, "kip-848 a", 28, a)
	b := start(ctx, bootstrap, groupNext, "kc-offsets-next-b", opts...)
	time.Sleep(6 * time.Second)
	b.stop()
	time.Sleep(4 * time.Second)
	total := a.commits.Load() + b.commits.Load()
	a.stop()
	exp.Groups[groupNext] = &GroupDone{Protocol: "consumer", Commits: total, ClientIDs: []string{"kc-offsets-next-a", "kc-offsets-next-b"}}
}

// dump reads __consumer_offsets from its start to the end it has now.
func dump(ctx context.Context, adm *kadm.Client, bootstrap, path string) {
	ends, err := adm.ListEndOffsets(ctx, "__consumer_offsets")
	check(err)
	parts := map[int32]kgo.Offset{}
	want := map[int32]int64{}
	ends.Each(func(o kadm.ListedOffset) {
		check(o.Err)
		parts[o.Partition] = kgo.NewOffset().AtStart()
		if o.Offset > 0 {
			want[o.Partition] = o.Offset
		}
	})
	cl, err := kgo.NewClient(kgo.SeedBrokers(bootstrap), kgo.ClientID("kc-offsets-dump"),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{"__consumer_offsets": parts}),
		kgo.FetchIsolationLevel(kgo.ReadUncommitted()))
	check(err)
	defer cl.Close()

	f, err := os.Create(path)
	check(err)
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()
	enc := json.NewEncoder(w)
	done := map[int32]bool{}
	var n int
	pending := len(want)
	dctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	for pending > 0 {
		fetches := cl.PollFetches(dctx)
		if dctx.Err() != nil {
			log.Fatalf("dump: %d partitions not at their end", pending)
		}
		check(fetches.Err0())
		fetches.EachRecord(func(r *kgo.Record) {
			l := Line{Partition: r.Partition, Offset: r.Offset, TimeMs: r.Timestamp.UnixMilli(), Key: base64.StdEncoding.EncodeToString(r.Key)}
			if r.Value != nil {
				v := base64.StdEncoding.EncodeToString(r.Value)
				l.Value = &v
			}
			check(enc.Encode(l))
			n++
			if r.Offset+1 >= want[r.Partition] && !done[r.Partition] {
				done[r.Partition] = true
				pending--
			}
		})
	}
	log.Printf("%d records of __consumer_offsets written to %s", n, path)
}
