package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/auth"
	"koncierge/internal/source"
)

// purgeOf reads the table of a purge as the preview shows it.
func purgeOf(t *testing.T, p planIn) purgeView {
	t.Helper()
	var v purgeView
	if err := json.Unmarshal(p.After, &v); err != nil {
		t.Fatalf("%v: %s", err, p.After)
	}
	return v
}

// startsOf reads where the log of each partition of a topic starts, from the cluster.
func (r *rig) startsOf(topic string) map[int32]int64 {
	r.t.Helper()
	s, err := r.c.src.Offsets(r.ctx, []string{topic}, []string{})
	if err != nil {
		r.t.Fatal(err)
	}
	return s.Start[topic]
}

// Every partition starts where the preview said, and the screens follow.
func (r *rig) wantStarts(topic string, v purgeView) {
	r.t.Helper()
	got := r.startsOf(topic)
	for _, row := range v.Partitions {
		if got[row.Partition] != row.To {
			r.t.Errorf("%s/%d starts at %d, the preview said %d", topic, row.Partition, got[row.Partition], row.To)
		}
	}
}

func (p planIn) warning(code string) string {
	for _, n := range p.Warnings {
		if n.Code == code {
			return n.Detail
		}
	}
	return ""
}

func TestPurgeKeepsTheLastMessages(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	body := actionBody{Kind: actTopicPurge, Topic: "orders", To: "keep:120"}
	p := r.plan(body)
	if !p.Destructive || p.Confirm != "orders" || p.Reversible || len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	// Six partitions of 500 messages: each keeps the last 120.
	v := purgeOf(t, p)
	if len(v.Partitions) != 6 || v.Messages != 3000 || v.Removed != 6*380 {
		t.Fatalf("view: %+v", v)
	}
	for _, row := range v.Partitions {
		if row.Start != 0 || row.End != 500 || row.To != 380 || row.Removed != 380 || row.Clamped != "" {
			t.Errorf("row: %+v", row)
		}
	}
	// analytics stopped at 167: it reads again from where auto.offset.reset says.
	if d := p.warning("purge_groups_behind"); !strings.Contains(d, "analytics") || strings.Contains(d, "billing") {
		t.Errorf("groups behind: %q", d)
	}
	for _, s := range r.startsOf("orders") {
		if s != 0 {
			t.Fatalf("the preview wrote: %v", r.startsOf("orders"))
		}
	}

	// The name of the topic typed again, or nothing is deleted.
	for _, typed := range []string{"", "order", "Orders"} {
		if status, out := r.execute(body, p.Fingerprint, typed); status != 400 || !strings.Contains(string(out), "confirm_mismatch") {
			t.Errorf("typed %q: %d %s", typed, status, out)
		}
	}
	for _, s := range r.startsOf("orders") {
		if s != 0 {
			t.Fatalf("deleted without the name: %v", r.startsOf("orders"))
		}
	}
	var sizeBefore int64
	var detail struct {
		Partitions []partitionOut `json:"partitions"`
	}
	r.get("/api/v1/clusters/demo/topics/orders", &detail)
	for _, part := range detail.Partitions {
		sizeBefore += orZero(part.Size)
	}
	if status, out := r.execute(body, p.Fingerprint, "orders"); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	r.wantStarts("orders", v)
	if a := r.lastAudit(); a.Action != "action.topic.purge" || a.Target != "demo/orders" || !strings.Contains(string(a.Details), `"removed"`) {
		t.Errorf("audit: %+v %s", a, a.Details)
	}

	// The screens follow: the start moves, the size falls with the messages left.
	r.get("/api/v1/clusters/demo/topics/orders", &detail)
	var sizeAfter int64
	for _, part := range detail.Partitions {
		sizeAfter += orZero(part.Size)
		if part.Start == nil || *part.Start != 380 || part.End == nil || *part.End != 500 {
			t.Errorf("partition %d: %v to %v", part.ID, part.Start, part.End)
		}
	}
	if sizeBefore == 0 || sizeAfter*500 != sizeBefore*120 {
		t.Errorf("size %d, was %d: 120 messages of 500 stay", sizeAfter, sizeBefore)
	}

	// The same purge again has nothing left to remove.
	if again := r.plan(body); !again.blockedBy("no_change") {
		t.Errorf("again: %+v", again)
	}
	if status, _ := r.execute(body, p.Fingerprint, "orders"); status != 409 {
		t.Errorf("executed again: %d", status)
	}
}

// A preview that keeps nothing (keep:0) leaves every bound at "the end of the
// log", which is the same for a topic made again under the same name with the
// same partitions: the fingerprint tells the two apart by the identifier of the
// topic, so that the purge confirmed for the old one is not run on the new.
func TestPurgeFingerprintFollowsTheIdentifierOfTheTopic(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	topo := r.c.coll.Latest().Topology
	body := actionBody{Kind: actTopicPurge, Topic: "orders", To: "keep:0"}
	fingerprintOn := func(topo *source.Topology) string {
		t.Helper()
		p, err := planPurge(r.ctx, r.c, topo, body)
		if err != nil {
			t.Fatal(err)
		}
		return fingerprint(p)
	}
	same := fingerprintOn(topo)
	if again := fingerprintOn(topo); again != same {
		t.Fatalf("the fingerprint of a plan changes by itself: %s %s", same, again)
	}
	// The topic made again: the same name and partitions, another identifier.
	recreated := *topo
	recreated.Topics = slices.Clone(topo.Topics)
	tp := recreated.Topic("orders")
	if tp == nil || tp.ID == "" {
		t.Fatalf("the topic to recreate: %+v", tp)
	}
	tp.ID = "another-" + tp.ID
	if got := fingerprintOn(&recreated); got == same {
		t.Error("a purge planned for a topic is run on the one made again under its name")
	}
}

func TestPurgeBeforeADate(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	// The messages of orders are spread over the 500 s before the topic was
	// created, a day before the cluster was built, one a second: this date falls
	// in the middle of them.
	ms := t0.Add(-24*time.Hour - 250*time.Second).UnixMilli()
	body := actionBody{Kind: actTopicPurge, Topic: "orders", To: fmt.Sprintf("date:%d", ms)}
	p := r.plan(body)
	v := purgeOf(t, p)
	if len(p.Blockers) != 0 || len(v.Partitions) != 6 {
		t.Fatalf("plan: %+v", p)
	}
	for _, row := range v.Partitions {
		want, err := r.c.src.OffsetAfter(r.ctx, "orders", row.Partition, ms)
		if err != nil || row.To != want || row.To <= 0 || row.To >= 500 {
			t.Errorf("partition %d: %d, the cluster says %d (%v)", row.Partition, row.To, want, err)
		}
	}
	r.apply(body)
	r.wantStarts("orders", v)
}

func TestPurgeBeforeAnOffset(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	// An offset on the partitions chosen, the others untouched.
	chosen := actionBody{Kind: actTopicPurge, Topic: "orders", To: "100", Only: []int32{0, 1}}
	p := r.plan(chosen)
	v := purgeOf(t, p)
	if len(v.Partitions) != 2 || v.Removed != 200 || p.warns("purge_below_start") || p.warns("purge_beyond_end") {
		t.Fatalf("chosen: %+v %+v", p.Warnings, v)
	}
	r.apply(chosen)
	if got := r.startsOf("orders"); got[0] != 100 || got[1] != 100 || got[2] != 0 {
		t.Errorf("starts: %v", got)
	}

	// The same offset on the partitions chosen: past the end it is brought back
	// to the end, before the start to the start, and each is said.
	far := actionBody{Kind: actTopicPurge, Topic: "orders", To: "9999", Only: []int32{0, 3}}
	p = r.plan(far)
	v = purgeOf(t, p)
	if len(v.Partitions) != 2 || v.Partitions[0].To != 500 || v.Partitions[0].Clamped != "end" || v.Removed != 400+500 {
		t.Fatalf("past the end: %+v", v)
	}
	if d := p.warning("purge_beyond_end"); d != "0, 3" {
		t.Errorf("beyond: %q", d)
	}
	low := actionBody{Kind: actTopicPurge, Topic: "orders", To: "50", Only: []int32{0, 1}}
	p = r.plan(low)
	v = purgeOf(t, p)
	if d := p.warning("purge_below_start"); d != "0, 1" || v.Partitions[0].Clamped != "start" || v.Partitions[0].To != 100 || v.Partitions[0].Removed != 0 {
		t.Errorf("before the start: %+v %+v", p.Warnings, v)
	}
	if !p.blockedBy("no_change") {
		t.Errorf("nothing to remove: %+v", p.Blockers)
	}
}

func TestPurgeSaysWhatBlocksIt(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	compacted := actionBody{Kind: actTopicPurge, Topic: "audit-log", To: "keep:1"}
	p := r.plan(compacted)
	if !p.blockedBy("purge_compacted") {
		t.Fatalf("compacted: %+v", p.Blockers)
	}
	for _, n := range p.Blockers {
		if n.Code == "purge_compacted" && n.Detail != "compact" {
			t.Errorf("the policy is not told: %+v", n)
		}
	}
	if status, out := r.execute(compacted, p.Fingerprint, "audit-log"); status != 409 || !strings.Contains(string(out), "purge_compacted") {
		t.Errorf("executed: %d %s", status, out)
	}
	if p := r.plan(actionBody{Kind: actTopicPurge, Topic: "__consumer_offsets", To: "keep:1"}); !p.blockedBy("purge_internal") {
		t.Errorf("internal: %+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actTopicPurge, Topic: "orders", To: "keep:1", Only: []int32{99}}); !p.blockedBy("unknown_partition") {
		t.Errorf("unknown partition: %+v", p.Blockers)
	}
	for name, body := range map[string]actionBody{
		"no bound": {Kind: actTopicPurge, Topic: "orders"},
		"a word":   {Kind: actTopicPurge, Topic: "orders", To: "latest"},
		"a keep":   {Kind: actTopicPurge, Topic: "orders", To: "keep:-3"},
		"a date":   {Kind: actTopicPurge, Topic: "orders", To: "date:soon"},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicPurge, Topic: "nope", To: "keep:1"}); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}

// refusingRecords has Kafka refuse the deletion of messages, as it does for a
// topic that is compacted only.
type refusingRecords struct{ source.Source }

func (refusingRecords) RecordsDelete(context.Context, string, map[int32]int64) error {
	return fmt.Errorf("orders/0: %w: Kafka does not delete the messages of a topic whose cleanup.policy has no \"delete\"", kerr.PolicyViolation)
}

// Kafka may refuse a purge the plan let through: its reason is the one told,
// and the failure goes to the journal.
func TestPurgeRefusedByKafkaSaysWhy(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	r.c.src = refusingRecords{r.c.src}
	body := actionBody{Kind: actTopicPurge, Topic: "orders", To: "keep:10"}
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "orders")
	if status != 502 || !strings.Contains(string(out), "POLICY_VIOLATION") || !strings.Contains(string(out), "cleanup.policy") {
		t.Fatalf("execute: %d %s", status, out)
	}
	if a := r.lastAudit(); a.Action != "action.failed.topic.purge" || !strings.Contains(string(a.Details), "POLICY_VIOLATION") {
		t.Errorf("audit: %+v", a)
	}
}

func TestCopyOfATopicOnTheSimulator(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	// The settings set on the topic go; the throttles of a move do not.
	for key, v := range map[string]string{"retention.ms": "3600000", "max.message.bytes": "2048", "leader.replication.throttled.replicas": "0:1"} {
		if err := r.c.src.TopicAlter(r.ctx, "orders", map[string]*string{key: &v}); err != nil {
			t.Fatal(err)
		}
	}
	body := actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-copy"}
	p := r.plan(body)
	if p.Destructive || len(p.Blockers) != 0 || p.Target != "orders-copy" {
		t.Fatalf("plan: %+v", p)
	}
	var after copyView
	if err := json.Unmarshal(p.After, &after); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for k, v := range after.Config {
		got[k] = *v
	}
	if after.Source != "orders" || after.Partitions != 6 || after.Replication != 3 || !maps.Equal(got, map[string]string{"retention.ms": "3600000", "max.message.bytes": "2048"}) {
		t.Fatalf("after: %+v %v", after, got)
	}
	if topo := r.topology(); topo.Topic("orders-copy") != nil {
		t.Fatal("the preview created the topic")
	}
	r.apply(body)
	topo := r.topology()
	made := topo.Topic("orders-copy")
	if made == nil || len(made.Partitions) != 6 || len(made.Partitions[0].Replicas) != 3 || made.Config["retention.ms"] != "3600000" || made.Config["max.message.bytes"] != "2048" {
		t.Fatalf("copy: %+v", made)
	}
	if _, throttled := made.Config["leader.replication.throttled.replicas"]; throttled {
		t.Errorf("the throttle was copied: %v", made.Config)
	}
	// Without the messages.
	s, err := r.c.src.Offsets(r.ctx, []string{"orders-copy", "orders"}, []string{})
	if err != nil {
		t.Fatal(err)
	}
	for id, end := range s.End["orders-copy"] {
		if end != 0 || s.End["orders"][id] == 0 {
			t.Errorf("partition %d: %d messages, the source %d", id, end, s.End["orders"][id])
		}
	}
	if a := r.lastAudit(); a.Action != "action.topic.copy" || a.Target != "demo/orders-copy" {
		t.Errorf("audit: %+v", a)
	}

	// A factor of one's own, the checks of a creation, a name taken.
	two := actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-two", Replication: 2}
	if p := r.plan(two); len(p.Blockers) != 0 || !p.warns("low_replication") {
		t.Errorf("factor 2: %+v", p)
	}
	if p := r.plan(actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-copy"}); !p.blockedBy("topic_exists") {
		t.Errorf("taken: %+v", p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-big", Replication: 6}); !p.blockedBy("replication_above_brokers") && !p.warns("guard_replication") {
		t.Errorf("past the guardrail: %+v", p)
	}
	for name, body := range map[string]actionBody{
		"no source":           {Kind: actTopicCopy, Topic: "x"},
		"no name":             {Kind: actTopicCopy, Source: "orders"},
		"a bad name":          {Kind: actTopicCopy, Source: "orders", Topic: "a b"},
		"negative partitions": {Kind: actTopicCopy, Source: "orders", Topic: "x", Partitions: -2},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicCopy, Source: "nope", Topic: "x"}); status != 404 {
		t.Errorf("unknown source: %d", status)
	}
}

// fakeTopic fills the three partitions of the topic t of a fake broker: 10, 6
// and 3 messages, one a second from base.
func fakeTopic(t *testing.T, fc *kfake.Cluster, base time.Time) {
	t.Helper()
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	for p, n := range []int{10, 6, 3} {
		for i := range n {
			rec := &kgo.Record{Topic: "t", Partition: int32(p), Value: []byte("m"), Timestamp: base.Add(time.Duration(i) * time.Second)}
			if err := prod.ProduceSync(context.Background(), rec).FirstErr(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The purge and the copy on a fake broker, through the real client: the start
// of each partition is the one of the preview, whichever way the bound is given.
func TestPurgeAndCopyOnAFakeBroker(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	fakeTopic(t, fc, base)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    name: Demo\n    bootstrap: [%s]\n    actions: {enabled: true}\n", fc.ListenAddrs()[0]))
	r.run(1)

	// Keep the last 4 of 10, 6 and 3: 6 and 2 go, a partition of 3 keeps its own.
	keep := actionBody{Kind: actTopicPurge, Topic: "t", To: "keep:4"}
	p := r.plan(keep)
	v := purgeOf(t, p)
	if len(p.Blockers) != 0 || v.Messages != 19 || v.Removed != 8 {
		t.Fatalf("keep: %+v %+v", p.Blockers, v)
	}
	r.apply(keep)
	r.wantStarts("t", v)
	if got := r.startsOf("t"); got[0] != 6 || got[1] != 2 || got[2] != 0 {
		t.Errorf("starts: %v", got)
	}

	// Before a date: the first message at or after it. The 8th second of the
	// first partition is its offset 8; the others have nothing so late and go to
	// their end.
	ms := base.Add(8 * time.Second).UnixMilli()
	date := actionBody{Kind: actTopicPurge, Topic: "t", To: fmt.Sprintf("date:%d", ms)}
	p = r.plan(date)
	v = purgeOf(t, p)
	if len(p.Blockers) != 0 || v.Partitions[0].To != 8 || v.Partitions[1].To != 6 || v.Partitions[2].To != 3 {
		t.Fatalf("date: %+v %+v", p.Blockers, v)
	}
	r.apply(date)
	r.wantStarts("t", v)
	if got := r.startsOf("t"); got[0] != 8 || got[1] != 6 || got[2] != 3 {
		t.Errorf("starts: %v", got)
	}

	// Nothing is left to delete in a partition that is empty: it is not asked.
	if p := r.plan(date); !p.blockedBy("no_change") {
		t.Errorf("again: %+v", p.Blockers)
	}

	// A topic compacted only is refused with the reason, with the policy read from the cluster.
	compact := "compact"
	if err := r.c.src.TopicAlter(r.ctx, "t", map[string]*string{"cleanup.policy": &compact}); err != nil {
		t.Fatal(err)
	}
	if p := r.plan(keep); !p.blockedBy("purge_compacted") {
		t.Errorf("compacted: %+v", p.Blockers)
	}
	if err := r.c.src.TopicAlter(r.ctx, "t", map[string]*string{"cleanup.policy": nil}); err != nil {
		t.Fatal(err)
	}

	// The copy: the same settings, the same partitions, no message.
	set := map[string]string{"retention.ms": "3600000", "max.message.bytes": "2048"}
	for k, v := range set {
		if err := r.c.src.TopicAlter(r.ctx, "t", map[string]*string{k: &v}); err != nil {
			t.Fatal(err)
		}
	}
	r.apply(actionBody{Kind: actTopicCopy, Source: "t", Topic: "t-copy"})
	topo := r.topology()
	made := topo.Topic("t-copy")
	if made == nil || len(made.Partitions) != 3 {
		t.Fatalf("copy: %+v", made)
	}
	entries, err := r.c.src.TopicConfig(r.ctx, "t-copy")
	if err != nil {
		t.Fatal(err)
	}
	dynamic := map[string]string{}
	for _, e := range entries {
		if e.Source == source.ConfigDynamicTopic {
			dynamic[e.Key] = e.Value
		}
	}
	if !maps.Equal(dynamic, set) {
		t.Errorf("settings of the copy: %v, want %v", dynamic, set)
	}
	s, err := r.c.src.Offsets(r.ctx, []string{"t-copy"}, []string{})
	if err != nil {
		t.Fatal(err)
	}
	for id, end := range s.End["t-copy"] {
		if end != 0 {
			t.Errorf("partition %d of the copy holds %d messages", id, end)
		}
	}
}

// A reader may not plan them, a cluster without a role is not shown.
func TestPurgeAndCopyNeedTheOperator(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, actions: {enabled: true}}
  - {id: b, sim: small, actions: {enabled: true}}
  - {id: c, sim: small, actions: {enabled: true}}
`)
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone})
	alice := rr.must("alice", localPassword)
	bodies := []actionBody{
		{Kind: actTopicPurge, Topic: "orders", To: "keep:10"},
		{Kind: actTopicCopy, Source: "orders", Topic: "orders-copy"},
	}
	for id, want := range map[string]map[string]int{
		"a": {"plan": 200, "execute": 409},
		"b": {"plan": 403, "execute": 403},
		"c": {"plan": 404, "execute": 404},
	} {
		for _, body := range bodies {
			for path, status := range want {
				if got, out := alice.do("POST", "/api/v1/clusters/"+id+"/actions/"+path, body); got != status {
					t.Errorf("%s %s on %s: %d %s", body.Kind, path, id, got, out)
				}
			}
		}
	}
}

// A copy asked at another number of partitions is allowed and says it in a warning; at the number of its source, or none, it says
// nothing; the guardrail of the partitions still holds.
func TestCopyAtAnotherNumberOfPartitions(t *testing.T) {
	r := newRig(t)
	r.run(2)
	topo := r.topology()
	from := topo.Topic("orders")
	if from == nil {
		t.Skip("no orders")
	}
	n := int32(len(from.Partitions))
	for _, c := range []struct {
		asked int32
		want  int
	}{{0, 0}, {n, 0}, {n * 2, 1}, {1, 1}} {
		p, err := planCopy(r.ctx, r.c, topo, actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-n", Partitions: c.asked})
		if err != nil {
			t.Fatalf("asked %d: %v", c.asked, err)
		}
		got := 0
		for _, w := range p.plan.Warnings {
			if w.Code == "copy_partitions_differ" {
				got++
			}
		}
		after := p.plan.After.(copyView)
		wantN := c.asked
		if wantN == 0 {
			wantN = n
		}
		if got != c.want || after.Partitions != wantN {
			t.Errorf("asked %d: %d warnings, %d partitions (want %d, %d)", c.asked, got, after.Partitions, c.want, wantN)
		}
	}
	if _, err := planCopy(r.ctx, r.c, topo, actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-n", Partitions: -1}); err == nil {
		t.Errorf("a negative number is accepted")
	}
}
