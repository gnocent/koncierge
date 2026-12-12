//go:build bench

package recette

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// The v30, lot F1, step 0: three facts of Kafka that the plan of the lot leans on, played on the bench of the offsets
// (banc-consoles/offsets: four brokers in KRaft, ACLs, the SASL account "limited" that has no right of its own), in 3.9.2
// and in 4.4.0 (KC_KAFKA_IMAGE; recette/pass-f1.sh plays both):
//
//  1. while a partition is copied slowly (a throttle of 1 MiB/s on a topic of 48 MiB), does DescribeLogDirs list the replica
//     that is being added on its new broker, and does its size grow from one reading to the next?
//  2. what does DescribeLogDirs answer to an account that has no Describe on the cluster: a refusal of the whole request, a
//     refusal in each directory, or an empty answer? And with the right (the control)?
//  3. does Kafka let a topic of its own (__consumer_offsets) be reassigned?
//
// An experiment: the test logs the facts as "fact:" lines, and fails only when the first one is not what the plan of the lot
// needs (no growth seen: the state "bytes_unknown" would become the rule).
func TestF1FactsOfReassignments(t *testing.T) {
	b := offsUp(t)
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Minute)
	defer cancel()
	t.Logf("fact: image %s", b.image)

	// 1. A slow copy.
	b.tool("kafka-topics.sh", "--create", "--topic", "f1-slow", "--replica-assignment", "1", "--config", "min.insync.replicas=1")
	const records, size = 768, 64 << 10 // 48 MiB
	buf := make([]byte, size)
	for i := range records {
		if _, err := rand.Read(buf); err != nil {
			t.Fatal(err)
		}
		b.prod.Produce(ctx, &kgo.Record{Topic: "f1-slow", Partition: 0, Value: slices.Clone(buf)}, func(_ *kgo.Record, err error) {
			if err != nil {
				t.Errorf("produce %d: %v", i, err)
			}
		})
	}
	if err := b.prod.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	b.tool("kafka-configs.sh", "--alter", "--entity-type", "brokers", "--entity-default", "--add-config",
		"leader.replication.throttled.rate=1048576,follower.replication.throttled.rate=1048576")
	b.tool("kafka-configs.sh", "--alter", "--entity-type", "topics", "--entity-name", "f1-slow", "--add-config",
		"leader.replication.throttled.replicas=*,follower.replication.throttled.replicas=*")
	sizeOn := func(broker int32, topic string, part int32) (int64, bool, bool, error) {
		dirs, err := b.adm.DescribeBrokerLogDirs(ctx, broker, nil)
		if err != nil {
			return 0, false, false, err
		}
		for _, d := range dirs {
			if p, ok := d.Topics[topic][part]; ok {
				return p.Size, p.IsFuture, true, nil
			}
		}
		return 0, false, false, nil
	}
	req := kadm.AlterPartitionAssignmentsReq{}
	req.Assign("f1-slow", 0, []int32{2})
	res, err := b.adm.AlterPartitionAssignments(ctx, req)
	if err != nil || res.Error() != nil {
		t.Fatalf("reassign f1-slow: %v %v", err, res.Error())
	}
	var seen []int64
	listed := 0
	for i := range 14 {
		time.Sleep(4 * time.Second)
		line := fmt.Sprintf("poll %2d:", i)
		for _, id := range []int32{1, 2} {
			sz, fut, ok, err := sizeOn(id, "f1-slow", 0)
			switch {
			case err != nil:
				line += fmt.Sprintf(" broker %d: error %v;", id, err)
			case !ok:
				line += fmt.Sprintf(" broker %d: not listed;", id)
			default:
				line += fmt.Sprintf(" broker %d: %d bytes (future=%v);", id, sz, fut)
				if id == 2 {
					listed++
					seen = append(seen, sz)
				}
			}
		}
		r, err := b.adm.ListPartitionReassignments(ctx, kadm.TopicsSet{"f1-slow": {0: {}}})
		if err == nil {
			r.Each(func(x kadm.ListPartitionReassignmentsResponse) {
				line += fmt.Sprintf(" reassignment: replicas=%v adding=%v removing=%v", x.Replicas, x.AddingReplicas, x.RemovingReplicas)
			})
		}
		t.Log("fact: " + line)
	}
	grows := false
	for i := 1; i < len(seen); i++ {
		if seen[i] > seen[i-1] && seen[i-1] > 0 && seen[i] < 48<<20 {
			grows = true
		}
	}
	t.Logf("fact: the replica being added is listed on its new broker in %d of 14 readings; its size grows between two readings: %v (%v)", listed, grows, seen)
	if !grows {
		t.Errorf("no partial size seen on the arriving replica: the state bytes_unknown would be the rule (stop before step 2 of the lot)")
	}

	// 2. DescribeLogDirs without the right.
	lim, err := kgo.NewClient(kgo.SeedBrokers(offsSASL...), kgo.ClientID("recette-f1"), kgo.SASL(plain.Auth{User: "limited", Pass: "limited-banc"}.AsMechanism()))
	if err != nil {
		t.Fatal(err)
	}
	defer lim.Close()
	limAdm := kadm.NewClient(lim)
	logDirsOf := func(cl *kadm.Client) string {
		var out []string
		for _, id := range []int32{1, 2} {
			dirs, err := cl.DescribeBrokerLogDirs(ctx, id, nil)
			if err != nil {
				out = append(out, fmt.Sprintf("broker %d: the request fails: %v", id, err))
				continue
			}
			if len(dirs) == 0 {
				out = append(out, fmt.Sprintf("broker %d: an empty answer (no directory)", id))
			}
			for _, d := range dirs {
				out = append(out, fmt.Sprintf("broker %d: dir %s err=%v topics=%d total=%d", id, d.Dir, d.Err, len(d.Topics), d.TotalBytes))
			}
		}
		return strings.Join(out, " | ")
	}
	t.Logf("fact: limited, no right at all: %s", logDirsOf(limAdm))
	b.limitedACLs()
	time.Sleep(3 * time.Second)
	t.Logf("fact: limited, Describe on the cluster and the topics given: %s", logDirsOf(limAdm))

	// 3. A topic of Kafka. It exists once a group has committed.
	gc, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-f1-group"), kgo.ConsumerGroup("f1-group"), kgo.ConsumeTopics("f1-slow"),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.DisableAutoCommit())
	if err != nil {
		t.Fatal(err)
	}
	pctx, pcancel := context.WithTimeout(ctx, 40*time.Second)
	gc.PollFetches(pctx)
	pcancel()
	if err := gc.CommitUncommittedOffsets(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	gc.Close()
	tds, err := b.adm.ListTopicsWithInternal(ctx, "__consumer_offsets")
	if err != nil {
		t.Fatal(err)
	}
	cur := tds["__consumer_offsets"].Partitions[0].Replicas
	if len(cur) == 0 {
		t.Fatalf("__consumer_offsets is not here: %v", tds)
	}
	var next []int32
	for _, id := range []int32{1, 2, 3, 4} {
		if !slices.Contains(cur, id) {
			next = append([]int32{id}, cur[1:]...)
			break
		}
	}
	t.Logf("fact: __consumer_offsets-0 is on %v, the test asks for %v, and the topic is internal: %v", cur, next, tds["__consumer_offsets"].IsInternal)
	req = kadm.AlterPartitionAssignmentsReq{}
	req.Assign("__consumer_offsets", 0, next)
	res, err = b.adm.AlterPartitionAssignments(ctx, req)
	switch {
	case err != nil:
		t.Logf("fact: reassigning __consumer_offsets: the request fails: %v", err)
	case res.Error() != nil:
		t.Logf("fact: reassigning __consumer_offsets is REFUSED: %v", res.Sorted())
	default:
		t.Logf("fact: reassigning __consumer_offsets is ACCEPTED by Kafka")
		var now []int32
		for range 20 {
			time.Sleep(3 * time.Second)
			after, _ := b.adm.ListTopicsWithInternal(ctx, "__consumer_offsets")
			now = after["__consumer_offsets"].Partitions[0].Replicas
			r, _ := b.adm.ListPartitionReassignments(ctx, kadm.TopicsSet{"__consumer_offsets": {0: {}}})
			t.Logf("fact: poll __consumer_offsets-0: replicas %v, reassignment %+v", now, r["__consumer_offsets"][0])
			if slices.Equal(now, next) && len(r["__consumer_offsets"]) == 0 {
				break
			}
		}
		t.Logf("fact: __consumer_offsets-0 is now on %v (asked for %v)", now, next)
	}
}
