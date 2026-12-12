//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The v17, A8: the share groups on a real broker (recette/pass-share.sh plays 3.9.2 then 4.4.0 on the bench
// banc-consoles/groups4, one broker in KRaft). The oracles are the broker's own answers: DescribeShareGroupOffsets
// (read every 400 ms by the test, with the time of each reading) and, on a group that no longer moves,
// kafka-share-groups.sh --describe.
//
// On Kafka 4.4 (the share groups are on), five share groups, each on a topic of three partitions of its own:
//
//	g-uptodate  a share consumer that keeps up with the production;
//	g-slow      a consumer that reads 3 messages a second where 10 a second are produced;
//	g-stopped   a consumer that is stopped (it leaves) while the production goes on;
//	g-hole      a consumer that releases one message in the middle of the log and leaves: the broker
//	            holds one message not acknowledged below an acknowledged range, so that end - start is not
//	            the lag (essay A1);
//	g-nomember  a consumer that read twenty messages and left before Koncierge was started: Koncierge never
//	            saw a member of it.
//
// and a classic group (cl-grp, Empty, with commits) that is behind its topic.
//
//	a. the lag of the groups, and of each partition, is the Lag that the broker counts: in motion (up to date,
//	   slow) it lies between the readings of the oracle taken around the request, to the age of one collection
//	   cycle; frozen (the production and the consumers stopped, the oracle no longer moves) it is equal, group
//	   and partition, to DescribeShareGroupOffsets and to the lines of kafka-share-groups.sh --describe, and
//	   so are the start offset and the end of each partition; at least one partition has end - start different
//	   from the lag, and Koncierge gives the lag;
//	b. verdict stopped and problem stopped_with_lag for the groups with no member and a lag, none of them
//	   no_reader on its topic; healthy for the group that is up to date with its member; the types and their
//	   counts of the list (counts.type.share, the filter type=);
//	c. the actions on offsets are refused from the preview on (409 share_group), the state of the share
//	   group as the tool of Kafka says it is the same before and after, a classic group of the same bench keeps
//	   the preview of its reset; the restoration of a journal entry is tried with a group id that was a classic
//	   group and became a share group.
//
// On Kafka 3.9.2 (d): no share group, counts.type.share at 0, the classic groups as the oracle says them, no
// reading in error in the collection nor in the log of Koncierge, no request of the share groups in the log of the
// broker. The case e (an account without the right Describe on the group) has no ACL on this bench: the unit
// tests of the collection cover it. The facts found out are logged as "fact:" lines.

const (
	shCluster = "g4"
	shClassic = "cl-grp"
	shTopicCl = "cl-t"
)

// shNames are the five share groups; the group g-<x> reads the topic sh-<x>.
var shNames = []string{"uptodate", "slow", "stopped", "hole", "nomember"}

func shGroup(x string) string { return "g-" + x }
func shTopic(x string) string { return "sh-" + x }

// ---- the oracle ----

type shPart struct {
	topic string
	part  int32
}

func (p shPart) String() string { return fmt.Sprintf("%s/%d", p.topic, p.part) }

// shReading is one answer of DescribeShareGroupOffsets for a group.
type shReading struct {
	at    time.Time
	lag   map[shPart]int64
	start map[shPart]int64
}

func (r shReading) total() int64 {
	var n int64
	for _, l := range r.lag {
		n += l
	}
	return n
}

type shOracle struct {
	adm *kadm.Client

	mu      sync.Mutex
	samples map[string][]shReading
	reads   int
	errs    int
	took    time.Duration
}

// read asks the broker for the share offsets of the groups (the request of Koncierge: no topic named).
func (o *shOracle) read(groups ...string) (map[string]shReading, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d, err := o.adm.DescribeShareGroupOffsets(ctx, groups...)
	at := time.Now()
	if err != nil {
		return nil, err
	}
	out := map[string]shReading{}
	for g, dg := range d {
		if dg.Err != nil {
			return nil, fmt.Errorf("%s: %w", g, dg.Err)
		}
		r := shReading{at: at, lag: map[shPart]int64{}, start: map[shPart]int64{}}
		for topic, ps := range dg.Offsets {
			for p, so := range ps {
				if so.Err != nil || so.Lag < 0 {
					return nil, fmt.Errorf("%s %s/%d: lag %d, %v", g, topic, p, so.Lag, so.Err)
				}
				r.lag[shPart{topic, p}] = so.Lag
				r.start[shPart{topic, p}] = so.StartOffset
			}
		}
		out[g] = r
	}
	return out, nil
}

// sample reads each group on its own, one request after the other (a pause of 200 ms), until the context ends, and
// keeps the readings with the time of their answer. A reading in error is counted and dropped.
func (o *shOracle) sample(ctx context.Context, groups []string, done chan<- struct{}) {
	var wg sync.WaitGroup
	for _, g := range groups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				began := time.Now()
				rs, err := o.read(g)
				o.mu.Lock()
				if err != nil {
					o.errs++
				} else {
					o.samples[g] = append(o.samples[g], rs[g])
					o.took += time.Since(began)
					o.reads++
				}
				o.mu.Unlock()
				select {
				case <-ctx.Done():
				case <-time.After(200 * time.Millisecond):
				}
			}
		}()
	}
	wg.Wait()
	close(done)
}

// stats says how many readings the sampler made, how many failed and how long one took on average.
func (o *shOracle) stats() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	avg := time.Duration(0)
	if o.reads > 0 {
		avg = o.took / time.Duration(o.reads)
	}
	return fmt.Sprintf("%d readings, %d in error, %s each on average", o.reads, o.errs, avg.Round(time.Millisecond))
}

// between gives the least and the greatest lag (of one partition, or of the whole group when part is nil) that the
// oracle read for the group between two instants, and how many readings that is. The reading just before the
// first instant and the one just after the second are counted too: the lag at an instant lies between the
// readings that surround it, which are not always inside the window when the oracle reads slowly.
func (o *shOracle) between(group string, part *shPart, from, to time.Time) (lo, hi int64, n int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	value := func(r shReading) (int64, bool) {
		if part == nil {
			return r.total(), true
		}
		l, ok := r.lag[*part]
		return l, ok
	}
	ss := o.samples[group]
	for i, r := range ss {
		in := !r.at.Before(from) && !r.at.After(to)
		before := r.at.Before(from) && (i+1 == len(ss) || !ss[i+1].at.Before(from))
		after := r.at.After(to) && (i == 0 || !ss[i-1].at.After(to))
		if !in && !before && !after {
			continue
		}
		v, ok := value(r)
		if !ok {
			continue
		}
		if n == 0 || v < lo {
			lo = v
		}
		if n == 0 || v > hi {
			hi = v
		}
		n++
	}
	return
}

// ---- the feed and the consumers ----

// shFeed produces a message every 100 ms on each topic that is switched on.
type shFeed struct {
	cl     *kgo.Client
	on     map[string]*atomic.Bool
	cancel context.CancelFunc
	done   chan struct{}
	sent   atomic.Int64
}

func newShFeed(cl *kgo.Client, topics []string) *shFeed {
	f := &shFeed{cl: cl, on: map[string]*atomic.Bool{}, done: make(chan struct{})}
	for _, t := range topics {
		f.on[t] = &atomic.Bool{}
		f.on[t].Store(true)
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	go func() {
		defer close(f.done)
		for i := 0; ctx.Err() == nil; i++ {
			for t, on := range f.on {
				if on.Load() {
					cl.Produce(ctx, &kgo.Record{Topic: t, Value: []byte(fmt.Sprintf("m%d", i))}, nil)
					f.sent.Add(1)
				}
			}
			select {
			case <-ctx.Done():
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	return f
}

// stop ends the production and waits for what was sent to be written.
func (f *shFeed) stop() {
	f.cancel()
	<-f.done
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	f.cl.Flush(ctx)
}

type shReaderOpts struct {
	perPoll   int           // records of a poll (0: 500)
	pause     time.Duration // between two polls
	stopAfter int           // leave after this many records (0: never)
	release0  int64         // release the record of this offset on partition 0 once, then leave (-1: none)
}

// shReader is a share consumer of franz-go (KIP-932), in the test.
type shReader struct {
	cl       *kgo.Client
	cancel   context.CancelFunc
	done     chan struct{}
	read     atomic.Int64
	released atomic.Bool
	lastErr  atomic.Value
	once     sync.Once
}

func shStartReader(t *testing.T, group, topic string, o shReaderOpts) *shReader {
	t.Helper()
	opts := []kgo.Opt{kgo.SeedBrokers(g4Broker), kgo.ClientID("recette-share-" + group), kgo.ShareGroup(group), kgo.ConsumeTopics(topic)}
	if o.perPoll > 0 {
		opts = append(opts, kgo.ShareMaxRecords(int32(o.perPoll)), kgo.ShareMaxRecordsStrict())
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &shReader{cl: cl, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		for ctx.Err() == nil {
			fs := cl.PollRecords(ctx, o.perPoll)
			if ctx.Err() != nil {
				break
			}
			fs.EachError(func(topic string, p int32, err error) { r.lastErr.Store(fmt.Sprintf("%s/%d: %v", topic, p, err)) })
			releasedNow := false
			fs.EachRecord(func(rec *kgo.Record) {
				r.read.Add(1)
				if o.release0 >= 0 && rec.Partition == 0 && rec.Offset == o.release0 && !r.released.Load() {
					r.released.Store(true)
					releasedNow = true
					rec.Ack(kgo.AckRelease)
					return
				}
				rec.Ack(kgo.AckAccept)
			})
			if releasedNow || (o.stopAfter > 0 && int(r.read.Load()) >= o.stopAfter) {
				break
			}
			if o.pause > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(o.pause):
				}
			}
		}
		flush, stopFlush := context.WithTimeout(context.Background(), 15*time.Second)
		cl.FlushAcks(flush)
		stopFlush()
		cl.Close()
	}()
	return r
}

// stop ends the consumer (it leaves its group) and waits for it.
func (r *shReader) stop() {
	r.once.Do(r.cancel)
	<-r.done
}

// ---- Koncierge's answers ----

type shPage struct {
	At      int64 `json:"at"`
	Summary struct {
		Type          string   `json:"type"`
		State         string   `json:"state"`
		Members       int      `json:"members"`
		Topics        []string `json:"topics"`
		Lag           *int64   `json:"lag"`
		LagMax        *int64   `json:"lag_max"`
		LagUnreadable string   `json:"lag_unreadable"`
		Verdict       *struct {
			Name   string `json:"name"`
			Proofs []struct {
				Code string `json:"code"`
			} `json:"proofs"`
		} `json:"verdict"`
	} `json:"summary"`
	Positions []struct {
		Topic       string `json:"topic"`
		Partition   int32  `json:"partition"`
		End         *int64 `json:"end"`
		Lag         *int64 `json:"lag"`
		StartOffset *int64 `json:"start_offset"`
		Members     *int   `json:"members"`
	} `json:"positions"`
}

type shRow struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	ProtocolType  string `json:"protocol_type"`
	State         string `json:"state"`
	Members       int    `json:"members"`
	Lag           *int64 `json:"lag"`
	LagMax        *int64 `json:"lag_max"`
	LagUnreadable string `json:"lag_unreadable"`
}

type shList struct {
	At     int64   `json:"at"`
	Items  []shRow `json:"items"`
	Counts struct {
		Type map[string]int `json:"type"`
	} `json:"counts"`
}

func (r shList) row(name string) *shRow {
	for i := range r.Items {
		if r.Items[i].Name == name {
			return &r.Items[i]
		}
	}
	return nil
}

func (r shList) names() []string {
	var out []string
	for _, it := range r.Items {
		out = append(out, it.Name)
	}
	sort.Strings(out)
	return out
}

type shKoncierge struct {
	t *testing.T
	c *client
}

func (k shKoncierge) page(group string) (shPage, bool) {
	var p shPage
	return p, k.c.get("/api/v1/clusters/"+shCluster+"/groups/"+url.PathEscape(group), &p) == 200
}

func (k shKoncierge) list(query string) shList {
	k.t.Helper()
	l, st := k.tryList(query)
	if st != 200 {
		k.t.Fatalf("groups%s: %d", query, st)
	}
	return l
}

// tryList is list without the failure: the list is a 503 until the first reading of the cluster is done.
func (k shKoncierge) tryList(query string) (shList, int) {
	var l shList
	st := k.c.get("/api/v1/clusters/"+shCluster+"/groups?limit=200"+query, &l)
	return l, st
}

// shHeld is the length of a cycle of offsets above which the broker is said to have held its requests: a cycle
// takes some twenty milliseconds on a quiet machine. On a loaded one, a broker of 4.4.0 stops answering for about
// two seconds every dozen: the lag that it then gives is the one of the end of the stop (the production of two
// seconds not yet acknowledged, some twenty messages for a group that keeps up), which no reading of the oracle
// brackets, whatever the window.
const shHeld = time.Second

// shInFlight is what a group that keeps up may hold more than its oracle saw: the messages that the feed produces
// (one every 100 ms on its topic) in the time between two readings of the oracle and its answer, about 600 ms, each
// of which is a lag of 1 until its consumer has acknowledged it.
const shInFlight = 6

// offsetsCycle is the date of the last reading of the offsets (the one of its end offsets) and how long that whole reading
// took, as the collection says them.
func (k shKoncierge) offsetsCycle() (at time.Time, took time.Duration, paced time.Duration) {
	var sum struct {
		Collection struct {
			LastOffsetsAt int64 `json:"last_offsets_at"`
			OffsetsMs     int64 `json:"offsets_ms"`
			PacedMs       int64 `json:"paced_ms"`
		} `json:"collection"`
	}
	k.c.get("/api/v1/clusters/"+shCluster+"/summary", &sum)
	return time.UnixMilli(sum.Collection.LastOffsetsAt), time.Duration(sum.Collection.OffsetsMs) * time.Millisecond, time.Duration(sum.Collection.PacedMs) * time.Millisecond
}

func (k shKoncierge) issues() issuesOut {
	k.t.Helper()
	var i issuesOut
	if st := k.c.get("/api/v1/clusters/"+shCluster+"/issues", &i); st != 200 {
		k.t.Fatalf("issues: %d", st)
	}
	return i
}

// partLags is the lag by partition that the page of a group gives.
func (p shPage) partLags() map[shPart]int64 {
	out := map[shPart]int64{}
	for _, po := range p.Positions {
		if po.Lag != nil {
			out[shPart{po.Topic, po.Partition}] = *po.Lag
		}
	}
	return out
}

// ---- the tool of Kafka ----

type shToolLine struct{ start, lag int64 }

// shParseDescribe reads the table of kafka-share-groups.sh --describe by the names of its columns.
func shParseDescribe(out string) (map[shPart]shToolLine, error) {
	res := map[shPart]shToolLine{}
	var col map[string]int
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if slices.Contains(f, "PARTITION") && slices.Contains(f, "LAG") {
			col = map[string]int{}
			for i, name := range f {
				col[name] = i
			}
			continue
		}
		if col == nil || len(f) != len(col) {
			continue
		}
		topic, part := f[col["TOPIC"]], f[col["PARTITION"]]
		p, err1 := strconv.Atoi(part)
		lag, err2 := strconv.ParseInt(f[col["LAG"]], 10, 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("line %q", line)
		}
		start := int64(-1)
		if i, ok := col["START-OFFSET"]; ok {
			start, _ = strconv.ParseInt(f[i], 10, 64)
		}
		res[shPart{topic, int32(p)}] = shToolLine{start: start, lag: lag}
	}
	if col == nil {
		return nil, fmt.Errorf("no table with PARTITION and LAG:\n%s", out)
	}
	return res, nil
}

// shToolOut runs a tool of Kafka in the container; the output is kept whatever the exit status.
func shToolOut(tool string, args ...string) string {
	out, err := exec.Command("docker", append([]string{"exec", "-e", "KAFKA_HEAP_OPTS=-Xms64m -Xmx128m", g4Name, "/opt/kafka/bin/" + tool, "--bootstrap-server", g4Name + ":9092"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Sprintf("%s\n[exit: %v]", out, err)
	}
	return string(out)
}

// ---- the bench ----

type shBench struct {
	t   *testing.T
	cl  *kgo.Client
	adm *kadm.Client
}

func shUp(t *testing.T) *shBench {
	t.Helper()
	g4Down()
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "25", g4Name).CombinedOutput()
			t.Logf("docker logs %s:\n%s", g4Name, out)
		}
		g4Down()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "docker", "compose", "-f", g4Compose, "up", "-d", "--wait", "--pull", "never").CombinedOutput(); err != nil {
		t.Fatalf("docker compose up: %v\n%s", err, out)
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(g4Broker), kgo.ClientID("recette-share"), kgo.RecordPartitioner(kgo.RoundRobinPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return &shBench{t: t, cl: cl, adm: kadm.NewClient(cl)}
}

func (b *shBench) topics(names ...string) {
	b.t.Helper()
	for _, n := range names {
		r, err := b.adm.CreateTopic(context.Background(), 3, 1, nil, n)
		if err == nil {
			err = r.Err
		}
		if err != nil {
			b.t.Fatalf("create topic %s: %v", n, err)
		}
	}
}

// produce writes n messages to a topic and waits for them.
func (b *shBench) produce(topic string, n int) {
	b.t.Helper()
	rs := make([]*kgo.Record, n)
	for i := range rs {
		rs[i] = &kgo.Record{Topic: topic, Value: []byte(fmt.Sprintf("pre%d", i))}
	}
	if err := b.cl.ProduceSync(context.Background(), rs...).FirstErr(); err != nil {
		b.t.Fatalf("produce %s: %v", topic, err)
	}
}

// shareFromEarliest sets share.auto.offset.reset=earliest on the groups, before they exist: a share group
// reads from the end of the topic otherwise, and the messages produced before it joins are not its lag.
func (b *shBench) shareFromEarliest(groups ...string) {
	b.t.Helper()
	req := kmsg.NewPtrIncrementalAlterConfigsRequest()
	for _, g := range groups {
		rr := kmsg.NewIncrementalAlterConfigsRequestResource()
		rr.ResourceType = 32 // GROUP (KIP-932)
		rr.ResourceName = g
		rc := kmsg.NewIncrementalAlterConfigsRequestResourceConfig()
		rc.Name = "share.auto.offset.reset"
		v := "earliest"
		rc.Value = &v
		rr.Configs = append(rr.Configs, rc)
		req.Resources = append(req.Resources, rr)
	}
	resp, err := req.RequestWith(context.Background(), b.cl)
	if err != nil {
		b.t.Fatalf("share.auto.offset.reset: %v", err)
	}
	for _, r := range resp.Resources {
		if r.ErrorCode != 0 {
			msg := ""
			if r.ErrorMessage != nil {
				msg = *r.ErrorMessage
			}
			b.t.Fatalf("share.auto.offset.reset on %s: error %d %s", r.ResourceName, r.ErrorCode, msg)
		}
	}
}

// groupStates is ListGroups: the state and the type of each group, by Kafka.
func (b *shBench) groupStates() map[string][2]string {
	resp, err := b.cl.Request(context.Background(), kmsg.NewPtrListGroupsRequest())
	if err != nil {
		return nil
	}
	out := map[string][2]string{}
	for _, g := range resp.(*kmsg.ListGroupsResponse).Groups {
		out[g.Group] = [2]string{g.GroupState, g.GroupType}
	}
	return out
}

// classicGroup makes a classic group: a consumer that reads a few records of each partition of the topic, commits, then leaves.
func (b *shBench) classicGroup(group, topic string) {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(g4Broker), kgo.ClientID("recette-classic-"+group), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.DisableAutoCommit())
	if err != nil {
		b.t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	got := 0
	seen := map[int32]bool{}
	for (got < 10 || len(seen) < 3) && ctx.Err() == nil {
		fs := cl.PollRecords(ctx, 10)
		got += fs.NumRecords()
		fs.EachRecord(func(r *kgo.Record) { seen[r.Partition] = true })
	}
	if got == 0 {
		b.t.Fatalf("the classic group %s read nothing of %s", group, topic)
	}
	if err := cl.CommitUncommittedOffsets(ctx); err != nil {
		b.t.Fatalf("commit of %s: %v", group, err)
	}
}

func shDumpStates(states map[string][2]string) string {
	var parts []string
	for g, s := range states {
		parts = append(parts, fmt.Sprintf("%s=%s/%s", g, s[0], s[1]))
	}
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

func shMax(m map[shPart]int64) int64 {
	var n int64
	for _, v := range m {
		n = max(n, v)
	}
	return n
}

// TestShareGroupsAgainstTheBroker plays the cases a to e of the step A8 of the v17: see the file's comment.
func TestShareGroupsAgainstTheBroker(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	ver := metaVersion(image)
	var major, minor int
	fmt.Sscanf(ver, "%d.%d", &major, &minor)
	shareOn := major > 4 || (major == 4 && minor >= 2)
	b := shUp(t)
	t.Logf("fact: image %s, one broker (%s), share groups %v", image, g4Broker, shareOn)

	if !shareOn {
		shOlder(t, b, ver)
		return
	}
	shOn4(t, b)
}

// shOn4 is the bench of the Kafka that has the share groups.
func shOn4(t *testing.T, b *shBench) {
	var topics, groups []string
	for _, x := range shNames {
		topics = append(topics, shTopic(x))
		groups = append(groups, shGroup(x))
	}
	b.topics(append(topics, shTopicCl)...)
	b.shareFromEarliest(groups...)
	for _, tp := range append(topics, shTopicCl) {
		b.produce(tp, 100)
	}
	// The classic group: it read ten messages of cl-t and left; the topic then gains more.
	b.classicGroup(shClassic, shTopicCl)
	b.produce(shTopicCl, 40)

	// The production goes on, on the five topics.
	feed := newShFeed(b.cl, topics)
	t.Cleanup(feed.stop)

	readers := map[string]*shReader{
		"uptodate": shStartReader(t, shGroup("uptodate"), shTopic("uptodate"), shReaderOpts{release0: -1}),
		"slow":     shStartReader(t, shGroup("slow"), shTopic("slow"), shReaderOpts{perPoll: 3, pause: time.Second, release0: -1}),
		"stopped":  shStartReader(t, shGroup("stopped"), shTopic("stopped"), shReaderOpts{release0: -1}),
		"hole":     shStartReader(t, shGroup("hole"), shTopic("hole"), shReaderOpts{release0: 10}),
		"nomember": shStartReader(t, shGroup("nomember"), shTopic("nomember"), shReaderOpts{stopAfter: 20, release0: -1}),
	}
	for _, r := range readers {
		t.Cleanup(r.stop)
	}
	// The two that leave by themselves have left before Koncierge is started.
	for _, x := range []string{"hole", "nomember"} {
		select {
		case <-readers[x].done:
		case <-time.After(90 * time.Second):
			t.Fatalf("the consumer of %s did not leave by itself (read %d, last error %v)", shGroup(x), readers[x].read.Load(), readers[x].lastErr.Load())
		}
	}
	t.Logf("fact: g-hole released the message of offset 10 of partition 0: %v (it read %d); g-nomember read %d and left", readers["hole"].released.Load(), readers["hole"].read.Load(), readers["nomember"].read.Load())
	if !readers["hole"].released.Load() {
		t.Errorf("g-hole never saw the offset 10 of its partition 0: the case of the message not acknowledged below an acknowledged range is not played")
	}
	waitFor(t, "Kafka to say the five share groups and the classic one, those that left Empty", 2*time.Minute, func() bool {
		st := b.groupStates()
		for _, x := range shNames {
			if st[shGroup(x)][1] != "share" {
				return false
			}
		}
		return st[shGroup("hole")][0] == "Empty" && st[shGroup("nomember")][0] == "Empty" && st[shClassic][1] == "classic" && st[shClassic][0] == "Empty"
	})
	t.Logf("fact: Kafka says %s", shDumpStates(b.groupStates()))

	// The oracle reads from here on.
	or := &shOracle{adm: b.adm, samples: map[string][]shReading{}}
	sctx, stopSampling := context.WithCancel(context.Background())
	sdone := make(chan struct{})
	go or.sample(sctx, groups, sdone)
	t.Cleanup(func() { stopSampling(); <-sdone })

	// Koncierge, on the cluster, with its actions on (the previews are asked).
	cluster := fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    actions: {enabled: true}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
`, shCluster, shCluster, g4Broker)
	s := start(t, "auth:\n  mode: none\n", cluster)
	k := shKoncierge{t: t, c: s.client()}

	waitFor(t, "Koncierge to read the lag of the five share groups, and the members of the three that are connected", 90*time.Second, func() bool {
		for _, x := range shNames {
			p, ok := k.page(shGroup(x))
			if !ok || p.Summary.Type != "share" || p.Summary.Lag == nil {
				return false
			}
			if (x == "uptodate" || x == "slow" || x == "stopped") && p.Summary.Members == 0 {
				return false
			}
		}
		return true
	})

	// a. In motion: up to date and slow.
	t.Run("a_lag_in_motion", func(t *testing.T) {
		k := shKoncierge{t: t, c: k.c}
		checks, skipped := map[string]int{}, map[string]int{}
		var slowFirst, slowLast int64 = -1, -1
		var upMax int64
		// Twelve comparisons of each group, up to sixty rounds: a round in which the cycle was held by the broker (see
		// shHeld) says nothing and is not counted.
		for i := 0; i < 60 && (checks["uptodate"] < 12 || checks["slow"] < 12); i++ {
			for _, x := range []string{"uptodate", "slow"} {
				g := shGroup(x)
				at0, took0, _ := k.offsetsCycle()
				pg, ok := k.page(g)
				l := k.list("&q=" + url.QueryEscape(g))
				at1, took1, paced1 := k.offsetsCycle()
				if !ok || pg.Summary.Lag == nil {
					t.Errorf("%s: page %v, lag unread: %+v", g, ok, pg.Summary)
					continue
				}
				// The date of the reading that the answer stands on (its end offsets), give or take a cycle's reading.
				// The lag was read in the cycle of offsets that the collection had last done when the answers were given: after its end
				// offsets, before the end of the cycle (which took took1 or took0).
				from, to := at0.Add(-500*time.Millisecond), at1.Add(max(took0, took1)+500*time.Millisecond)
				if max(took0, took1) > shHeld {
					skipped[x]++
					t.Logf("trace: %s cycle at %s took %d ms: the broker held its requests, not compared", g, at1.Format("15:04:05.000"), max(took0, took1).Milliseconds())
					continue
				}
				// The oracle must have read after the end of the window, or the lag could not be bracketed on that side:
				// the page is often asked within a few hundred milliseconds of the cycle.
				time.Sleep(time.Until(to.Add(400 * time.Millisecond)))
				lo, hi, n := or.between(g, nil, from, to)
				if x == "uptodate" {
					// A group that keeps up has a lag that goes up and down in the batches its consumer holds (0 to a
					// couple of dozen for a few seconds): the lag of Koncierge must lie between 0 and the greatest that the
					// broker said in the window of its cycle, give or take the messages in flight between two readings.
					lo = 0
					hi += shInFlight
				}
				t.Logf("trace: %s cycle at %s (%d ms old, took %d ms, paced %d ms) lag %d; broker %d to %d (%d readings)", g, at1.Format("15:04:05.000"), time.Since(at1).Milliseconds(), took1.Milliseconds(), paced1.Milliseconds(), *pg.Summary.Lag, lo, hi, n)
				if n == 0 {
					t.Errorf("%s: no reading of the oracle between %v and %v", g, from, to)
					continue
				}
				kl := *pg.Summary.Lag
				if kl < lo || kl > hi {
					t.Errorf("%s: the page says a lag of %d, the broker said %d to %d around its date (%d readings)", g, kl, lo, hi, n)
				}
				if row := l.row(g); row == nil || row.Lag == nil || *row.Lag < lo || *row.Lag > hi {
					t.Errorf("%s: the row of the list says %+v, the broker said %d to %d", g, row, lo, hi)
				}
				for part, kpl := range pg.partLags() {
					p := part
					plo, phi, pn := or.between(g, &p, from, to)
					if x == "uptodate" {
						// One message in flight on a partition lasts less than the time between two readings of the oracle:
						// no more than what the broker said for the group in the window.
						plo, phi = 0, max(phi, hi)
					} else {
						// A partition of the slow group moves by a message in about 400 ms, less than the uncertainty of
						// the date of a reading of the oracle (its answer is dated when it reaches the test, on a machine
						// that is loaded): one message each way.
						plo, phi = max(plo-1, 0), phi+1
					}
					if pn == 0 || kpl < plo || kpl > phi {
						t.Errorf("%s %s: the page says a lag of %d, the broker said %d to %d (%d readings)", g, part, kpl, plo, phi, pn)
					}
				}
				if sum := func() (n int64) {
					for _, v := range pg.partLags() {
						n += v
					}
					return
				}(); sum != kl {
					t.Errorf("%s: the lag of the group is %d, its partitions add up to %d", g, kl, sum)
				}
				if pg.Summary.Verdict != nil {
					v := pg.Summary.Verdict.Name
					// The group whose lag grows is slow once enough readings say so (reframing of 16 November
					// 2026: it was undetermined before); the one that keeps up never is.
					if v != "healthy" && v != "unknown" && !(x == "slow" && v == "slow") {
						t.Errorf("%s: verdict %s while its consumer is connected and reads", g, v)
					}
				}
				checks[x]++
				if x == "slow" {
					if slowFirst < 0 {
						slowFirst = kl
					}
					slowLast = kl
				} else {
					upMax = max(upMax, kl)
				}
			}
			time.Sleep(3 * time.Second)
		}
		if checks["uptodate"] < 8 || checks["slow"] < 8 {
			t.Errorf("only %d comparisons of the up to date group and %d of the slow one in 60 rounds (%d and %d windows left out, the cycle being held by the broker)", checks["uptodate"], checks["slow"], skipped["uptodate"], skipped["slow"])
		}
		if slowLast < slowFirst+50 {
			t.Errorf("the slow group's lag did not grow as the production outpaces its reading: %d then %d", slowFirst, slowLast)
		}
		t.Logf("fact: in motion, %d checks of the up to date group (greatest lag seen %d, between 0 and the greatest that the broker said) and %d of the slow one (lag %d then %d): the lag of Koncierge lay in the readings of the broker each time (the oracle: %s; %d and %d windows left out, the cycle being held by the broker)", checks["uptodate"], upMax, checks["slow"], slowFirst, slowLast, or.stats(), skipped["uptodate"], skipped["slow"])
	})

	// The share groups that are still connected are healthy before the freeze: b, healthy.
	t.Run("b_healthy_with_members", func(t *testing.T) {
		k := shKoncierge{t: t, c: k.c}
		pg, ok := k.page(shGroup("uptodate"))
		if !ok || pg.Summary.Verdict == nil || pg.Summary.Verdict.Name != "healthy" || pg.Summary.Members == 0 {
			t.Errorf("g-uptodate with its member: %+v", pg.Summary)
		}
		for _, it := range k.issues().Items {
			if it.Kind == "stopped_with_lag" && itemSet(&it)[shGroup("uptodate")] {
				t.Errorf("stopped_with_lag raised for g-uptodate: %+v", it)
			}
		}
	})

	// The stopped group: its consumer leaves while the production goes on, and Koncierge sees the members go.
	readers["stopped"].stop()
	waitFor(t, "Koncierge to see g-stopped without member", 60*time.Second, func() bool {
		p, ok := k.page(shGroup("stopped"))
		return ok && p.Summary.Members == 0
	})
	t.Logf("fact: g-stopped: its consumer left (it read %d messages) while the production went on", readers["stopped"].read.Load())

	// The freeze: no more production, the slow consumer leaves, the oracle stops moving.
	feed.stop()
	readers["slow"].stop()
	var frozen map[string]shReading
	waitFor(t, "the lags of the broker to stop moving (and g-uptodate to reach 0)", 2*time.Minute, func() bool {
		a, err1 := or.read(groups...)
		time.Sleep(3 * time.Second)
		c, err2 := or.read(groups...)
		if err1 != nil || err2 != nil {
			return false
		}
		for _, g := range groups {
			if a[g].total() != c[g].total() {
				return false
			}
		}
		frozen = c
		return c[shGroup("uptodate")].total() == 0
	})
	var facts []string
	for _, x := range shNames {
		facts = append(facts, fmt.Sprintf("%s lag %d", shGroup(x), frozen[shGroup(x)].total()))
	}
	t.Logf("fact: the broker, frozen: %s", strings.Join(facts, ", "))
	waitFor(t, "Koncierge to say the frozen lags", 60*time.Second, func() bool {
		for _, g := range groups {
			p, ok := k.page(g)
			if !ok || p.Summary.Lag == nil || *p.Summary.Lag != frozen[g].total() {
				return false
			}
		}
		return true
	})

	ends, err := b.adm.ListEndOffsets(context.Background(), topics...)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("a_lag_frozen", func(t *testing.T) {
		k := shKoncierge{t: t, c: k.c}
		endsMoved := 0
		differs := 0
		for _, x := range shNames {
			g := shGroup(x)
			want := frozen[g]
			pg, ok := k.page(g)
			if !ok || pg.Summary.Lag == nil || pg.Summary.LagMax == nil {
				t.Errorf("%s: %+v", g, pg.Summary)
				continue
			}
			if *pg.Summary.Lag != want.total() || *pg.Summary.LagMax != shMax(want.lag) {
				t.Errorf("%s: Koncierge says lag %d (max %d), the broker says %d (max %d)", g, *pg.Summary.Lag, *pg.Summary.LagMax, want.total(), shMax(want.lag))
			}
			if row := k.list("&q=" + url.QueryEscape(g)).row(g); row == nil || row.Lag == nil || *row.Lag != want.total() || row.LagMax == nil || *row.LagMax != shMax(want.lag) {
				t.Errorf("%s: the row of the list is %+v, the broker says lag %d", g, row, want.total())
			}
			got := pg.partLags()
			if len(got) != len(want.lag) {
				t.Errorf("%s: Koncierge has %d partitions, the broker %d", g, len(got), len(want.lag))
			}
			var detail []string
			for _, po := range pg.Positions {
				part := shPart{po.Topic, po.Partition}
				if po.Lag == nil || *po.Lag != want.lag[part] {
					t.Errorf("%s %s: lag %v, the broker says %d", g, part, po.Lag, want.lag[part])
				}
				if po.StartOffset == nil || *po.StartOffset != want.start[part] {
					t.Errorf("%s %s: start offset %v, the broker says %d", g, part, po.StartOffset, want.start[part])
				}
				end, ok := ends.Lookup(po.Topic, po.Partition)
				if !ok || po.End == nil || *po.End != end.Offset {
					t.Errorf("%s %s: end %v, the broker says %v", g, part, po.End, end.Offset)
				}
				if po.Lag != nil && po.End != nil && po.StartOffset != nil {
					if *po.End-*po.StartOffset != *po.Lag {
						differs++
					}
					if x == "uptodate" && *po.Lag == 0 && *po.End > *po.StartOffset {
						endsMoved++
					}
				}
				if po.Lag != nil && po.End != nil && po.StartOffset != nil {
					detail = append(detail, fmt.Sprintf("%d:start %d end %d lag %d", po.Partition, *po.StartOffset, *po.End, *po.Lag))
				}
			}
			// The tool of Kafka, on the same group.
			out := shToolOut("kafka-share-groups.sh", "--describe", "--group", g)
			tool, err := shParseDescribe(out)
			if err != nil {
				t.Errorf("%s: kafka-share-groups.sh --describe: %v\n%s", g, err, out)
				continue
			}
			var toolSum int64
			for part, line := range tool {
				toolSum += line.lag
				if want.lag[part] != line.lag {
					t.Errorf("%s %s: the tool says lag %d, DescribeShareGroupOffsets %d", g, part, line.lag, want.lag[part])
				}
				if got[part] != line.lag {
					t.Errorf("%s %s: Koncierge says lag %d, the tool says %d", g, part, got[part], line.lag)
				}
			}
			if len(tool) != len(want.lag) {
				t.Errorf("%s: the tool lists %d partitions, the broker %d:\n%s", g, len(tool), len(want.lag), out)
			}
			t.Logf("fact: %s frozen: Koncierge %d = the broker %d = the tool %d (%s)", g, *pg.Summary.Lag, want.total(), toolSum, strings.Join(detail, ", "))
		}
		if differs == 0 {
			t.Errorf("no partition where end - start differs from the lag: the case of the essay A1 is not played")
		}
		if endsMoved == 0 {
			t.Errorf("g-uptodate: no partition with a lag of 0 and a start offset below the end: the case of the essay A1 (an up to date group) is not played")
		}
		t.Logf("fact: %d partitions where end - start is not the lag (Koncierge says the lag of the broker), %d partitions of g-uptodate where the lag is 0 and the start offset stays behind the end", differs, endsMoved)
	})

	// b. The verdicts and the problems of the groups without member.
	t.Run("b_verdict_and_problems", func(t *testing.T) {
		k := shKoncierge{t: t, c: k.c}
		stopped := []string{"slow", "stopped", "hole", "nomember"}
		for _, x := range stopped {
			g := shGroup(x)
			if frozen[g].total() == 0 {
				t.Errorf("%s: no lag at the broker, the case proves nothing", g)
			}
			pg, _ := k.page(g)
			if pg.Summary.Verdict == nil || pg.Summary.Verdict.Name != "stopped" || pg.Summary.Members != 0 {
				t.Errorf("%s: verdict %+v, members %d; want stopped", g, pg.Summary.Verdict, pg.Summary.Members)
			}
			if !slices.Contains(pg.Summary.Topics, shTopic(x)) {
				t.Errorf("%s: topics %v: a share group with no member keeps its topics (it reads %s)", g, pg.Summary.Topics, shTopic(x))
			}
		}
		if pg, _ := k.page(shGroup("uptodate")); pg.Summary.Verdict == nil || pg.Summary.Verdict.Name != "healthy" || pg.Summary.Members == 0 {
			t.Errorf("g-uptodate: %+v, want healthy with its member", pg.Summary)
		}
		var iss issuesOut
		waitFor(t, "stopped_with_lag for the four groups without member", 90*time.Second, func() bool {
			iss = k.issues()
			set := itemSet(iss.of("stopped_with_lag"))
			for _, x := range stopped {
				if !set[shGroup(x)] {
					return false
				}
			}
			return true
		})
		if set := itemSet(iss.of("stopped_with_lag")); set[shGroup("uptodate")] {
			t.Errorf("stopped_with_lag names g-uptodate: %+v", iss.of("stopped_with_lag"))
		}
		for _, it := range iss.Items {
			if it.Kind != "no_reader" {
				continue
			}
			for _, x := range shNames {
				if itemSet(&it)[shTopic(x)] {
					t.Errorf("no_reader on %s, which %s reads (with no member or not): %+v", shTopic(x), shGroup(x), it)
				}
			}
		}
		t.Logf("fact: stopped_with_lag names %v (cl-grp, the classic group that left behind its topic, is rightly there); no_reader names %v (none of the topics of the share groups)", itemSet(iss.of("stopped_with_lag")), itemSet(iss.of("no_reader")))

		// The types and their counts.
		all := k.list("")
		if all.Counts.Type["share"] != 5 || all.Counts.Type["classic"] != 1 || all.Counts.Type["consumer"] != 0 || all.Counts.Type["streams"] != 0 {
			t.Errorf("counts.type: %v, want share 5, classic 1", all.Counts.Type)
		}
		wantShare := []string{shGroup("hole"), shGroup("nomember"), shGroup("slow"), shGroup("stopped"), shGroup("uptodate")}
		if got := k.list("&type=share").names(); !slices.Equal(got, wantShare) {
			t.Errorf("type=share: %v, want %v", got, wantShare)
		}
		if got := k.list("&type=classic").names(); !slices.Equal(got, []string{shClassic}) {
			t.Errorf("type=classic: %v, want [%s]", got, shClassic)
		}
		for _, it := range all.Items {
			wantType := "share"
			if it.Name == shClassic {
				wantType = "classic"
			}
			if it.Type != wantType {
				t.Errorf("%s: type %q, want %q", it.Name, it.Type, wantType)
			}
		}
		if row := all.row(shGroup("stopped")); row == nil {
			t.Errorf("%s is not in the list", shGroup("stopped"))
		} else if row.ProtocolType != "share" {
			t.Errorf("protocol_type of a share group in the list: %q, want %q", row.ProtocolType, "share")
		}
		t.Logf("fact: counts.type %v; type=share lists %v", all.Counts.Type, k.list("&type=share").names())
	})

	// c. The guard of the actions on offsets.
	t.Run("c_guard", func(t *testing.T) {
		k := shKoncierge{t: t, c: k.c}
		state := func(g string) string {
			var sb strings.Builder
			for _, a := range [][]string{{"--describe", "--group", g}, {"--describe", "--group", g, "--members"}, {"--describe", "--group", g, "--state"}} {
				fmt.Fprintf(&sb, "$ %s\n%s\n", strings.Join(a, " "), shToolOut("kafka-share-groups.sh", a...))
			}
			return sb.String()
		}
		oracleOf := func(g string) shReading {
			rs, err := or.read(g)
			if err != nil {
				t.Fatalf("oracle: %v", err)
			}
			return rs[g]
		}
		guarded := []string{"stopped", "hole", "nomember"}
		before := map[string]string{}
		beforeOracle := map[string]shReading{}
		for _, x := range guarded {
			before[x], beforeOracle[x] = state(shGroup(x)), oracleOf(shGroup(x))
		}
		refuse := func(name string, a action) {
			status, raw := k.c.do("POST", "/api/v1/clusters/"+shCluster+"/actions/plan", a)
			var e struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(raw, &e)
			if status != 409 || e.Code != "share_group" {
				t.Errorf("%s: the preview answers %d %s, want 409 share_group", name, status, raw)
			}
		}
		for _, x := range append(guarded, "uptodate") { // g-uptodate has no member now either; its consumer still runs, so it is a Stable group
			g, topic := shGroup(x), shTopic(x)
			tps := []string{topic}
			refuse(g+" reset", action{"kind": "offsets.reset", "group": g, "to": "earliest", "topics": tps})
			refuse(g+" align", action{"kind": "offsets.align", "group": g, "source": shClassic, "topics": tps})
			refuse(g+" delete", action{"kind": "offsets.delete", "group": g, "topics": tps})
			refuse(g+" clean", action{"kind": "offsets.clean", "group": g, "topics": tps})
			refuse(g+" transfer to it", action{"kind": "offsets.transfer", "group": g, "source": shClassic, "topic": topic})
			refuse(g+" transfer from it", action{"kind": "offsets.transfer", "group": shClassic, "source": g, "topic": topic})
			refuse(g+" align from it", action{"kind": "offsets.align", "group": shClassic, "source": g, "topics": tps})
			refuse(g+" align several", action{"kind": "offsets.align", "groups": []string{shClassic, g}, "source": shClassic, "topics": tps})
			refuse(g+" delete several", action{"kind": "offsets.delete", "groups": []string{shClassic, g}, "topics": tps})
		}
		for _, x := range guarded {
			after, afterOracle := state(shGroup(x)), oracleOf(shGroup(x))
			if after != before[x] {
				t.Errorf("%s: the state by the tool of Kafka changed with the previews:\nbefore:\n%s\nafter:\n%s", shGroup(x), before[x], after)
			}
			if fmt.Sprint(afterOracle.lag, afterOracle.start) != fmt.Sprint(beforeOracle[x].lag, beforeOracle[x].start) {
				t.Errorf("%s: DescribeShareGroupOffsets changed with the previews: %v then %v", shGroup(x), beforeOracle[x], afterOracle)
			}
		}
		// A classic group of the same bench keeps the preview of its reset.
		status, raw := k.c.do("POST", "/api/v1/clusters/"+shCluster+"/actions/plan", action{"kind": "offsets.reset", "group": shClassic, "to": "latest", "topics": []string{shTopicCl}})
		var p actionPlan
		_ = json.Unmarshal(raw, &p)
		if status != 200 || len(p.Blockers) != 0 || len(p.Changes) == 0 {
			t.Errorf("the reset of the classic group %s: %d %s", shClassic, status, raw)
		}
		t.Logf("fact: the five kinds of the previews (nine forms) are refused 409 share_group for g-stopped, g-hole, g-nomember and g-uptodate; their state by kafka-share-groups.sh (offsets, members, state) is identical before and after; the reset of %s has a preview of %d changes", shClassic, len(p.Changes))
	})

	// c. The restoration: the entry of the journal that names a group id that was a classic group.
	t.Run("c_restore", func(t *testing.T) {
		k := shKoncierge{t: t, c: k.c}
		const swap = "swap-g"
		b.classicGroup(swap, shTopicCl)
		waitFor(t, "Koncierge to see "+swap+" as a classic group", 40*time.Second, func() bool {
			l, _ := k.tryList("&q=" + swap)
			return l.row(swap) != nil && l.row(swap).Type == "classic"
		})
		asgApply(k.c, shCluster, action{"kind": "offsets.reset", "group": swap, "to": "latest", "topics": []string{shTopicCl}})
		var journal []struct {
			ID     int64  `json:"id"`
			Action string `json:"action"`
			Target string `json:"target"`
		}
		k.c.get("/api/v1/audit?cluster="+shCluster, &journal)
		var entry int64
		for _, e := range journal {
			if e.Action == "action.offsets.reset" && e.Target == shCluster+"/"+swap {
				entry = e.ID
				break
			}
		}
		if entry == 0 {
			t.Fatalf("the reset of %s is not on the record: %+v", swap, journal)
		}
		// The id leaves the classic world and comes back as a share group.
		if out := g4Tool(t, "kafka-consumer-groups.sh", "--delete", "--group", swap); !strings.Contains(out, "successful") {
			t.Fatalf("delete of %s: %s", swap, out)
		}
		b.shareFromEarliest(swap)
		r := shStartReader(t, swap, shTopicCl, shReaderOpts{stopAfter: 5, release0: -1})
		select {
		case <-r.done:
		case <-time.After(60 * time.Second):
			r.stop()
			t.Fatalf("the share consumer of %s did not read (last error %v)", swap, r.lastErr.Load())
		}
		waitFor(t, "Koncierge to see "+swap+" as a share group", 60*time.Second, func() bool {
			l, _ := k.tryList("&q=" + swap)
			return l.row(swap) != nil && l.row(swap).Type == "share"
		})
		status, raw := k.c.do("POST", "/api/v1/clusters/"+shCluster+"/actions/plan", action{"kind": "offsets.restore", "audit_id": entry})
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &e)
		if status != 409 || e.Code != "share_group" {
			t.Errorf("the restoration of an entry that names a share group: %d %s, want 409 share_group", status, raw)
		}
		t.Logf("fact: the entry %d of the journal (a reset of %s, then a classic group) restored after %s became a share group: %d %s", entry, swap, swap, status, strings.TrimSpace(string(raw)))
	})

	shNoReadingError(t, s, k, "4")
}

// shNoReadingError looks at the collection of Koncierge for readings in error.
func shNoReadingError(t *testing.T, s *server, k shKoncierge, tag string) {
	t.Helper()
	var sum struct {
		Errors []string `json:"errors"`
	}
	k.c.get("/api/v1/clusters/"+shCluster+"/summary", &sum)
	if len(sum.Errors) != 0 {
		t.Errorf("the collection says readings in error: %v", sum.Errors)
	}
	bad := regexp.MustCompile(`(?i)level=(WARN|ERROR)`)
	var lines []string
	for _, line := range strings.Split(s.log.String(), "\n") {
		if bad.MatchString(line) {
			lines = append(lines, line)
		}
	}
	for _, l := range lines {
		if strings.Contains(strings.ToLower(l), "share") || strings.Contains(l, "UNSUPPORTED") {
			t.Errorf("Koncierge's log: %s", l)
		}
	}
	t.Logf("fact: the collection has no reading in error (summary errors: %d); %d lines WARN or ERROR in the log of Koncierge, none that names a share group or an unsupported version", len(sum.Errors), len(lines))
	for _, l := range lines {
		t.Logf("fact: log line: %.300s", l)
	}
}

// shOlder is the bench of a Kafka without the share groups (3.9.2): d.
func shOlder(t *testing.T, b *shBench, ver string) {
	topics := []string{"old-a", "old-b", shTopicCl}
	b.topics(topics...)
	for _, tp := range topics {
		b.produce(tp, 100)
	}
	b.classicGroup(shClassic, shTopicCl) // Empty, with commits
	feed := newShFeed(b.cl, []string{"old-a", "old-b"})
	t.Cleanup(feed.stop)
	// Two classic groups that read, one of them with two members.
	for i, spec := range [][2]string{{"live-a", "old-a"}, {"live-b", "old-b"}, {"live-b", "old-b"}} {
		cl, err := kgo.NewClient(kgo.SeedBrokers(g4Broker), kgo.ClientID(fmt.Sprintf("recette-live-%d", i)), kgo.ConsumerGroup(spec[0]), kgo.ConsumeTopics(spec[1]),
			kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.AutoCommitInterval(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ctx.Err() == nil {
				cl.PollFetches(ctx)
			}
		}()
		t.Cleanup(func() { cancel(); <-done; cl.Close() })
	}
	groups := []string{shClassic, "live-a", "live-b"}
	waitFor(t, "Kafka to list the three classic groups, with members", 2*time.Minute, func() bool {
		d, err := b.adm.DescribeGroups(context.Background(), "live-a", "live-b")
		if err != nil {
			return false
		}
		return len(d["live-a"].Members) == 1 && len(d["live-b"].Members) == 2 && d["live-a"].State == "Stable" && d["live-b"].State == "Stable"
	})

	cluster := fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    actions: {enabled: true}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
`, shCluster, shCluster, g4Broker)
	s := start(t, "auth:\n  mode: none\n", cluster)
	k := shKoncierge{t: t, c: s.client()}
	waitFor(t, "Koncierge to list the three groups", 90*time.Second, func() bool {
		l, st := k.tryList("")
		if st != 200 {
			return false
		}
		for _, g := range groups {
			if l.row(g) == nil {
				return false
			}
		}
		return true
	})

	// The production stops and the commits settle: the lag is then the same for Kafka and for Koncierge.
	feed.stop()
	waitFor(t, "the groups to commit to the end", 90*time.Second, func() bool {
		lags, err := b.adm.Lag(context.Background(), groups...)
		if err != nil {
			return false
		}
		for _, g := range []string{"live-a", "live-b"} {
			if lags[g].Lag.Total() != 0 {
				return false
			}
		}
		return true
	})
	lags, err := b.adm.Lag(context.Background(), groups...)
	if err != nil {
		t.Fatal(err)
	}
	var differs string
	waitFor(t, "Koncierge to say the lag of Kafka for the three groups", 60*time.Second, func() bool {
		l, st := k.tryList("")
		if st != 200 {
			return false
		}
		differs = ""
		for _, g := range groups {
			row := l.row(g)
			if row == nil || row.Lag == nil || *row.Lag != lags[g].Lag.Total() {
				differs += fmt.Sprintf(" %s: Koncierge %+v, Kafka %d;", g, row, lags[g].Lag.Total())
			}
		}
		if differs != "" {
			t.Logf("still different:%s", differs)
		}
		return differs == ""
	})
	t.Run("d_older_kafka", func(t *testing.T) {
		k := shKoncierge{t: t, c: k.c}
		l := k.list("")
		if l.Counts.Type["share"] != 0 {
			t.Errorf("counts.type.share is %d on Kafka %s", l.Counts.Type["share"], ver)
		}
		if got, want := l.names(), []string{shClassic, "live-a", "live-b"}; !slices.Equal(got, want) {
			t.Errorf("the list has %v, Kafka has %v", got, want)
		}
		states := b.groupStates()
		for _, it := range l.Items {
			if it.Type != "classic" && it.Type != "" {
				t.Errorf("%s: type %q on Kafka %s", it.Name, it.Type, ver)
			}
			if it.LagUnreadable != "" {
				t.Errorf("%s: lag unreadable (%s)", it.Name, it.LagUnreadable)
			}
			if it.State != states[it.Name][0] {
				t.Errorf("%s: state %s, Kafka says %s", it.Name, it.State, states[it.Name][0])
			}
			if d := lags[it.Name]; it.Members != len(d.Members) {
				t.Errorf("%s: %d members, Kafka says %d", it.Name, it.Members, len(d.Members))
			}
			if want := lags[it.Name].Lag.Total(); it.Lag == nil || *it.Lag != want {
				t.Errorf("%s: lag %v, Kafka says %d", it.Name, it.Lag, want)
			}
		}
		if got := k.list("&type=share").names(); len(got) != 0 {
			t.Errorf("type=share lists %v on Kafka %s", got, ver)
		}
		if got := k.list("&type=classic").names(); len(got) != 3 {
			t.Errorf("type=classic lists %v", got)
		}
		for _, it := range k.issues().Items {
			if it.Kind == "stopped_with_lag" && (itemSet(&it)["live-a"] || itemSet(&it)["live-b"]) {
				t.Errorf("a group that reads is stopped with lag: %+v", it)
			}
		}
		// The group that was classic and Empty keeps the preview of its reset.
		status, raw := k.c.do("POST", "/api/v1/clusters/"+shCluster+"/actions/plan", action{"kind": "offsets.reset", "group": shClassic, "to": "latest", "topics": []string{shTopicCl}})
		var p actionPlan
		_ = json.Unmarshal(raw, &p)
		if status != 200 || len(p.Blockers) != 0 || len(p.Changes) == 0 {
			t.Errorf("the reset of the classic group %s: %d %s", shClassic, status, raw)
		}
		shNoReadingError(t, s, k, ver)
		// The log of the broker: no request of the share groups that it would have refused.
		out, _ := exec.Command("docker", "logs", g4Name).CombinedOutput()
		n := 0
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(strings.ToLower(line), "sharegroup") || strings.Contains(strings.ToLower(line), "unsupported") {
				n++
				t.Errorf("the log of the broker: %.300s", line)
			}
		}
		t.Logf("fact: Kafka %s: counts.type %v, groups %v with the lags %d, %d and %d as Kafka says them; %d lines of the broker log name a share group or an unsupported version", ver, l.Counts.Type, l.names(), lags[shClassic].Lag.Total(), lags["live-a"].Lag.Total(), lags["live-b"].Lag.Total(), n)
	})
}
