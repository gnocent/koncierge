//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Criterion 6.4 of the v15 on a real Kafka: a consumer that assigns its partitions itself (assign(),
// as Flink and Spark do) commits into a group without joining it (generation -1, no member id): for
// Kafka the group is Empty, with no protocol type, whatever the consumer does. Koncierge judges such a
// group by its commits (diag.Judge): it says "manual", and "active" while the position moves, which
// the stream of __consumer_offsets tells commit by commit and the captures (one reading every 2 s
// here) coarsely. The bench is banc-consoles/offsets (recette/pass-groups.sh plays 3.9.2 and 4.4.0).
// Two clusters of it are collected by one Koncierge: main (with the stream) and caps
// (consumer_offsets: false). The oracles are Kafka itself (ListGroups: state and protocol type,
// OffsetFetch: the positions) and the clock of the test (when the consumers committed last).
//
// The facts that the run finds out are logged as "fact: ..." lines.

// asgActions opens the actions of a cluster: the resets are previewed, and run by Koncierge.
const asgActions = "    actions: {enabled: true}\n"

const (
	// asgFloor is the least time a manual group stays active after its last advance
	// (diag.activeFloor, a constant of the code: the run waits for it).
	asgFloor = 5 * time.Minute

	asgTopic = "asg-t" // read by the consumers that assign their partitions
	asgParts = 3
	cooTopic = "coo-t" // read by the consumer that joins its group
)

// asgConsumer reads every partition of a topic with assign() (no group in the client) and commits
// its positions every 5 s with an OffsetCommit that has no member (what kadm does), a little slower
// than the topic is written to.
type asgConsumer struct {
	cancel context.CancelFunc
	done   chan struct{}

	mu         sync.Mutex
	lastCommit time.Time
	read       atomic.Int64
}

func (b *offsBench) assigner(group, topic string, perSec int) *asgConsumer {
	b.t.Helper()
	parts := map[int32]kgo.Offset{}
	for p := int32(0); p < asgParts; p++ {
		parts[p] = kgo.NewOffset().AtStart()
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-"+group), kgo.FetchMaxWait(500*time.Millisecond),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: parts}))
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &asgConsumer{cancel: cancel, done: make(chan struct{})}
	b.t.Cleanup(func() { a.stop() })
	go func() {
		defer close(a.done)
		defer cl.Close()
		next := map[int32]int64{}
		last := time.Now()
		commit := func() {
			offs := kadm.Offsets{topic: map[int32]kadm.Offset{}}
			for p, at := range next {
				offs[topic][p] = kadm.Offset{Topic: topic, Partition: p, At: at}
			}
			if len(offs[topic]) == 0 {
				return
			}
			cctx, cc := context.WithTimeout(ctx, 10*time.Second)
			defer cc()
			rs, err := b.adm.CommitOffsets(cctx, group, offs)
			if err == nil && rs.Error() == nil {
				a.mu.Lock()
				a.lastCommit = time.Now()
				a.mu.Unlock()
			}
		}
		for ctx.Err() == nil {
			if time.Since(last) >= 5*time.Second {
				commit()
				last = time.Now()
			}
			pctx, pc := context.WithTimeout(ctx, time.Second)
			n := 0
			cl.PollRecords(pctx, 5).EachRecord(func(r *kgo.Record) {
				next[r.Partition] = r.Offset + 1
				n++
			})
			pc()
			a.read.Add(int64(n))
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(n) * time.Second / time.Duration(perSec)):
			}
		}
	}()
	return a
}

// stop ends the consumer and says when it committed last.
func (a *asgConsumer) stop() time.Time {
	a.cancel()
	<-a.done
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lastCommit
}

// subscriber is a consumer that joins its group (subscribe, the classic protocol), a little slower
// than the topic is written to; closing it makes it leave.
func (b *offsBench) subscriber(group, topic string, perSec int) (stop func()) {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("recette-"+group), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.Balancers(kgo.RangeBalancer()), kgo.AutoCommitInterval(2*time.Second), kgo.HeartbeatInterval(time.Second))
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			pctx, pc := context.WithTimeout(ctx, time.Second)
			n := 0
			cl.PollRecords(pctx, 5).EachRecord(func(*kgo.Record) { n++ })
			pc()
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(n) * time.Second / time.Duration(perSec)):
			}
		}
	}()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			<-done
			cl.Close()
		})
	}
	b.t.Cleanup(stop)
	return stop
}

// writeContinuously produces n records a second on a topic (rounds of 100 ms) until the test ends.
func (b *offsBench) writeContinuously(topic string, perSec int) {
	ctx, cancel := context.WithCancel(context.Background())
	b.t.Cleanup(cancel)
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		i := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			for k := 0; k < max(perSec/10, 1); k++ {
				b.prod.Produce(ctx, &kgo.Record{Topic: topic, Partition: int32(i % asgParts), Value: []byte("x")}, nil)
				i++
			}
		}
	}()
}

// asgGroup is the summary of a group as the API says it.
type asgGroup struct {
	Name          string  `json:"name"`
	State         string  `json:"state"`
	Protocol      string  `json:"protocol"` // the assignor the members agreed on (range), not the protocol type
	Members       int     `json:"members"`
	Lag           *int64  `json:"lag"`
	Rate          float64 `json:"rate"`
	Coordination  string  `json:"coordination"`
	Active        string  `json:"active"`
	ActiveSource  string  `json:"active_source"`
	LastAdvance   int64   `json:"last_advance"`
	Indiscernible bool    `json:"indiscernible"`
	// ProtocolType is read from the group of the page (protocol_type), "consumer" for a group that members joined.
	ProtocolType string `json:"-"`
}

func (g asgGroup) String() string {
	j, _ := json.Marshal(g)
	return string(j)
}

func asgSummary(c *client, cluster, group string) asgGroup {
	c.t.Helper()
	var v struct {
		Summary asgGroup `json:"summary"`
		Group   struct {
			ProtocolType string `json:"protocol_type"`
		} `json:"group"`
	}
	c.get("/api/v1/clusters/"+cluster+"/groups/"+group, &v)
	v.Summary.ProtocolType = v.Group.ProtocolType
	return v.Summary
}

// asgPageRate is what the page of a group says it reads: the sum, over its partitions, of the
// difference between its last two captures (a consumer that commits every 5 s shows 0 in a capture
// that saw no commit, and a peak in the one that saw one, when the captures come every 2 s).
func asgPageRate(c *client, cluster, group string) float64 {
	c.t.Helper()
	var v struct {
		Positions []struct {
			Rate *float64 `json:"rate"`
		} `json:"positions"`
	}
	c.get("/api/v1/clusters/"+cluster+"/groups/"+group, &v)
	var sum float64
	for _, p := range v.Positions {
		if p.Rate != nil {
			sum += *p.Rate
		}
	}
	return sum
}

// asgList is the group as the list of groups says it.
func asgList(c *client, cluster, group string) (asgGroup, bool) {
	c.t.Helper()
	var l struct {
		Items []asgGroup `json:"items"`
	}
	c.get("/api/v1/clusters/"+cluster+"/groups", &l)
	for _, g := range l.Items {
		if g.Name == group {
			return g, true
		}
	}
	return asgGroup{}, false
}

// asgReader is the group as the readers of a topic say it.
func asgReader(c *client, cluster, topic, group string) (asgGroup, bool) {
	c.t.Helper()
	var l struct {
		Items []struct {
			Group string `json:"group"`
			asgGroup
		} `json:"items"`
	}
	c.get("/api/v1/clusters/"+cluster+"/topics/"+topic+"/groups", &l)
	for _, g := range l.Items {
		if g.Group == group {
			out := g.asgGroup
			out.Name = g.Group
			return out, true
		}
	}
	return asgGroup{}, false
}

// asgStopped says whether the problem "stopped with lag" names a group.
func asgStopped(c *client, cluster, group string) bool {
	c.t.Helper()
	var issues issuesOut
	c.get("/api/v1/clusters/"+cluster+"/issues", &issues)
	return itemSet(issues.of("stopped_with_lag"))[group]
}

// asgPlan previews an action on a cluster of the bench.
func asgPlan(c *client, cluster string, a action) actionPlan {
	c.t.Helper()
	status, b := c.do("POST", "/api/v1/clusters/"+cluster+"/actions/plan", a)
	if status != 200 {
		c.t.Fatalf("plan %v on %s: %d %s", a["kind"], cluster, status, b)
	}
	var p actionPlan
	if err := json.Unmarshal(b, &p); err != nil {
		c.t.Fatal(err)
	}
	return p
}

// asgApply previews an action, checks that nothing blocks it and runs it. It gives the plan.
func asgApply(c *client, cluster string, a action) actionPlan {
	c.t.Helper()
	p := asgPlan(c, cluster, a)
	if len(p.Blockers) != 0 {
		c.t.Fatalf("%v on %s is blocked: %+v", a["kind"], cluster, p.Blockers)
	}
	body := action{"fingerprint": p.Fingerprint}
	if p.ExecutionToken != "" { // a message.produce runs once: the token of its preview
		body["execution_token"] = p.ExecutionToken
	}
	if p.Confirm != "" {
		body["confirm"] = p.Confirm
	}
	for k, v := range a {
		body[k] = v
	}
	if status, raw := c.do("POST", "/api/v1/clusters/"+cluster+"/actions/execute", body); status != 200 {
		c.t.Fatalf("execute %v on %s: %d %s", a["kind"], cluster, status, raw)
	}
	return p
}

func (p actionPlan) warns(code string) bool {
	return slices.ContainsFunc(p.Warnings, func(n actionNote) bool { return n.Code == code })
}

// kafkaSays is what ListGroups says of a group: its state and its protocol type.
func (b *offsBench) kafkaSays(group string) (state, protocol string) {
	b.t.Helper()
	gs, err := b.adm.ListGroups(context.Background())
	if err != nil {
		b.t.Fatal(err)
	}
	return gs[group].State, gs[group].ProtocolType
}

// asgRun is what the steps share.
type asgRun struct {
	b *offsBench
	c *client

	s, cap  *asgConsumer // the consumers that assign: group asg-s (main), group asg-c (caps)
	stopCoo func()
	// what the stop left.
	stoppedS, stoppedC time.Time
	advanceAtStop      int64
}

// TestManualAssignmentOnARealKafka plays the steps one after the other on one bench; a step that
// fails skips those that depend on it.
func TestManualAssignmentOnARealKafka(t *testing.T) {
	b := offsUp(t)
	b.topic(asgTopic, asgParts)
	b.topic(cooTopic, asgParts)
	b.produce(asgTopic, 30, asgParts)
	b.produce(cooTopic, 30, asgParts)
	// The internal topic is made by the first commit, and the stream of main reads it from there.
	if err := b.commitAdmin("asg-boot", asgTopic, asgParts, 1); err != nil {
		t.Fatal(err)
	}
	s := offsKoncierge(t, offsCluster("main", offsPlain, offsFast, asgActions), offsCluster("caps", offsPlain, offsFastNoStream, asgActions))
	c := s.client()
	for _, id := range []string{"main", "caps"} {
		waitFor(t, "the first reading of "+id, 90*time.Second, func() bool {
			var sum struct{ Counts struct{ Brokers int } }
			return c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200
		})
	}
	offsLive(t, c, "main")
	if st := offsStream(c, "caps"); st.State == "live" {
		t.Fatalf("caps reads the stream of __consumer_offsets: %+v", st)
	}
	r := &asgRun{b: b, c: c}

	// The topics are written to for the whole run: 40 records a second on the one the consumers that
	// assign read, which they read a little slower (30 a second), and 10 on the other (read at 5).
	b.writeContinuously(asgTopic, 40)
	b.writeContinuously(cooTopic, 10)
	r.s = b.assigner("asg-s", asgTopic, 30)
	r.cap = b.assigner("asg-c", asgTopic, 30)
	r.stopCoo = b.subscriber("coo-g", cooTopic, 5)

	ok := t.Run("active", r.active)
	t.Run("coordinated", r.coordinated) // does not depend on the others
	if ok {
		ok = t.Run("stop", r.stop)
	}
	if ok {
		ok = t.Run("window", r.window)
	}
	if ok {
		t.Run("forward_reset", r.forwardReset)
	}
}

// active: consumers that commit and read slower than the topic is written to are manual and active,
// by the stream on main and by the captures on caps, none is "stopped with lag", they read at a
// speed, and a reset previewed on them warns that they read still (it is not run).
func (r *asgRun) active(t *testing.T) {
	b, c := r.b, r.c
	for _, w := range []struct{ cluster, group, source string }{{"main", "asg-s", "stream"}, {"caps", "asg-c", "captures"}} {
		waitDump(t, w.group+" to be manual and active on "+w.cluster, 120*time.Second, func() bool {
			g := asgSummary(c, w.cluster, w.group)
			return g.Coordination == "manual" && g.Active == "active"
		}, offsDump(c, w.cluster, w.group))
		g := asgSummary(c, w.cluster, w.group)
		t.Logf("fact: %s on %s: %s", w.group, w.cluster, g)
		if g.ActiveSource != w.source || g.Indiscernible || g.LastAdvance == 0 || g.Members != 0 || g.ProtocolType != "" {
			t.Errorf("%s on %s: %s, want source %s, not indiscernible, a last advance, no member, no protocol type", w.group, w.cluster, g, w.source)
		}
		// The speed of the list is measured over a window of captures, the one of the page between the
		// last two: it is non zero in the captures that saw a commit (one in three here).
		waitDump(t, w.group+" on "+w.cluster+" to read at a speed", 90*time.Second, func() bool {
			l, _ := asgList(c, w.cluster, w.group)
			return l.Rate > 0
		}, offsDump(c, w.cluster, w.group))
		l, _ := asgList(c, w.cluster, w.group)
		var page float64
		waitDump(t, "the page of "+w.group+" on "+w.cluster+" to show a speed", 60*time.Second, func() bool {
			page = asgPageRate(c, w.cluster, w.group)
			return page > 0
		}, offsDump(c, w.cluster, w.group))
		t.Logf("fact: %s on %s: the list says it reads %.1f msg/s, a capture of the page %.1f msg/s (the consumer reads 30, the topic is written at 40)", w.group, w.cluster, l.Rate, page)
	}

	// Kafka itself: the groups are Empty, with no protocol type.
	for _, group := range []string{"asg-s", "asg-c"} {
		if state, proto := b.kafkaSays(group); state != "Empty" || proto != "" {
			t.Errorf("Kafka says %s is %q with protocol type %q, want Empty and none", group, state, proto)
		}
	}

	// 20 s with the consumers committing: never stopped, never inactive.
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
		for _, w := range []struct{ cluster, group string }{{"main", "asg-s"}, {"caps", "asg-c"}, {"main", "asg-c"}, {"caps", "asg-s"}} {
			if asgStopped(c, w.cluster, w.group) {
				t.Errorf("%s on %s is told stopped with lag while it commits", w.group, w.cluster)
			}
			if g := asgSummary(c, w.cluster, w.group); g.Active != "active" {
				t.Errorf("%s on %s: %s, want active", w.group, w.cluster, g)
			}
		}
	}

	// The list and the readers of the topic say the same.
	for _, w := range []struct{ cluster, group string }{{"main", "asg-s"}, {"caps", "asg-c"}} {
		if g, found := asgList(c, w.cluster, w.group); !found || g.Coordination != "manual" || g.Active != "active" {
			t.Errorf("list of %s: %s (found %v), want manual and active", w.cluster, g, found)
		}
		if g, found := asgReader(c, w.cluster, asgTopic, w.group); !found || g.Coordination != "manual" || g.Active != "active" {
			t.Errorf("readers of %s on %s: %s (found %v), want manual and active", asgTopic, w.cluster, g, found)
		}
	}

	// The preview of a reset warns that the group reads still; nothing is run.
	before := b.committed("asg-s")[asgTopic]
	for _, w := range []struct{ cluster, group string }{{"main", "asg-s"}, {"caps", "asg-c"}} {
		p := asgPlan(c, w.cluster, action{"kind": "offsets.reset", "group": w.group, "to": "earliest", "topics": []string{asgTopic}, "force": true}) // force: a move back is a warning, not a blocker
		t.Logf("fact: preview of offsets.reset of %s on %s: warnings %+v blockers %+v", w.group, w.cluster, p.Warnings, p.Blockers)
		if !p.warns("group_reads_still") || len(p.Blockers) != 0 {
			t.Errorf("preview of a reset of %s on %s: warnings %+v blockers %+v, want group_reads_still and no blocker", w.group, w.cluster, p.Warnings, p.Blockers)
		}
	}
	for part, at := range b.committed("asg-s")[asgTopic] {
		if at < before[part] {
			t.Errorf("asg-s, partition %d: the preview moved the position from %d to %d", part, before[part], at)
		}
	}
}

// coordinated: a consumer that joins its group (subscribe) is not manual; once it is stopped the group
// keeps its protocol type and is told stopped with lag, as in the v14.
func (r *asgRun) coordinated(t *testing.T) {
	b, c := r.b, r.c
	for _, cluster := range []string{"main", "caps"} {
		waitDump(t, "coo-g to have a member on "+cluster, 60*time.Second, func() bool { return asgSummary(c, cluster, "coo-g").Members == 1 }, offsDump(c, cluster, "coo-g"))
		if g := asgSummary(c, cluster, "coo-g"); g.Coordination != "" || g.Active != "" || g.ProtocolType != "consumer" {
			t.Errorf("coo-g on %s while it runs: %s (protocol type %q), want no coordination, no activity, protocol type consumer", cluster, g, g.ProtocolType)
		}
		if asgStopped(c, cluster, "coo-g") {
			t.Errorf("coo-g on %s is told stopped while it has a member", cluster)
		}
	}
	r.stopCoo()
	waitFor(t, "Kafka to say coo-g Empty", 30*time.Second, func() bool { state, _ := b.kafkaSays("coo-g"); return state == "Empty" })
	if _, proto := b.kafkaSays("coo-g"); proto != "consumer" {
		t.Errorf("Kafka says coo-g has protocol type %q, want consumer", proto)
	}
	for _, cluster := range []string{"main", "caps"} {
		waitDump(t, "coo-g to be told stopped with lag on "+cluster, 60*time.Second, func() bool { return asgStopped(c, cluster, "coo-g") }, offsDump(c, cluster, "coo-g"))
		g := asgSummary(c, cluster, "coo-g")
		t.Logf("fact: coo-g, stopped, on %s: %s (protocol type %q)", cluster, g, g.ProtocolType)
		if g.Coordination != "" || g.Active != "" || g.Indiscernible || g.ProtocolType != "consumer" || g.Members != 0 {
			t.Errorf("coo-g, stopped, on %s: %s (protocol type %q), want no coordination, no activity, protocol type consumer, no member", cluster, g, g.ProtocolType)
		}
		if l, found := asgList(c, cluster, "coo-g"); !found || l.Coordination != "" || l.Active != "" {
			t.Errorf("list of %s: coo-g %s (found %v), want it coordinated", cluster, l, found)
		}
	}
}

// stop: the consumers are stopped; a reset of the positions of asg-s, run by Koncierge while it is
// stopped (back to the start: a replay), says nothing of the consumer: it forgets the advances of the
// group, so asg-s is unknown (no advance to judge on) and stays told stopped with lag.
// The expectation follows the rule of the frame (reframing of 14/11): a write of positions by
// Koncierge clears the history of advances of its group.
func (r *asgRun) stop(t *testing.T) {
	b, c := r.b, r.c
	r.stoppedS, r.stoppedC = r.s.stop(), r.cap.stop()
	if r.stoppedS.IsZero() || r.stoppedC.IsZero() {
		t.Fatalf("the consumers never committed: asg-s %v asg-c %v", r.stoppedS, r.stoppedC)
	}
	t.Logf("fact: asg-s read %d records and committed last at %s, asg-c %d at %s", r.s.read.Load(), r.stoppedS.Format("15:04:05.000"), r.cap.read.Load(), r.stoppedC.Format("15:04:05.000"))
	time.Sleep(6 * time.Second) // the captures and the stream have seen the last commit
	before := asgSummary(c, "main", "asg-s")
	t.Logf("fact: asg-s, stopped, before the reset: %s", before)
	if before.LastAdvance > r.stoppedS.UnixMilli()+2000 || before.LastAdvance < r.stoppedS.UnixMilli()-6000 {
		t.Errorf("asg-s: last advance %s, the last commit was at %s", time.UnixMilli(before.LastAdvance).Format("15:04:05.000"), r.stoppedS.Format("15:04:05.000"))
	}
	if before.Lag == nil || *before.Lag <= 0 {
		t.Fatalf("asg-s has no lag once stopped: %s", before)
	}

	p := asgApply(c, "main", action{"kind": "offsets.reset", "group": "asg-s", "to": "earliest", "topics": []string{asgTopic}, "force": true})
	t.Logf("fact: reset of asg-s to the earliest, run by Koncierge while it is stopped: warnings %+v, %d changes", p.Warnings, len(p.Changes))
	for part, at := range b.committed("asg-s")[asgTopic] {
		if at != 0 {
			t.Errorf("asg-s, partition %d: Kafka holds %d after the reset to the earliest", part, at)
		}
	}
	time.Sleep(12 * time.Second) // six captures
	after := asgSummary(c, "main", "asg-s")
	t.Logf("fact: asg-s, after the reset: %s", after)
	if after.LastAdvance != 0 {
		t.Errorf("asg-s: the reset did not forget the advances, last advance %d (was %d)", after.LastAdvance, before.LastAdvance)
	}
	if after.Active != "unknown" || !asgStopped(c, "main", "asg-s") {
		t.Errorf("asg-s, after a reset by Koncierge: %s (stopped with lag: %v), want unknown and the problem raised", after, asgStopped(c, "main", "asg-s"))
	}
	if after.Lag == nil || *after.Lag <= *before.Lag {
		t.Errorf("asg-s: lag %v after the reset, %d before: the reset did not give a lag", after.Lag, *before.Lag)
	}
}

// window: five minutes after its last commit, asg-c is inactive and told stopped with lag; so is
// asg-s on caps (a cluster of its own, where Koncierge reset nothing), where it is indiscernible (a
// stopped consumer, a stuck one and one that commits rarely look alike in the captures), but not on
// main, where the stream tells every commit. asg-s on main was reset by Koncierge in stop: it has no
// advance since, so it stays unknown, and told stopped with lag.
// The expectation follows the rule of the frame (reframing of 14/11): a write of positions by
// Koncierge clears the history of advances of its group.
func (r *asgRun) window(t *testing.T) {
	c := r.c
	deadline := max(r.stoppedS.UnixMilli(), r.stoppedC.UnixMilli())
	// asg-s on main, reset by Koncierge, is judged on no advance: it must stay unknown beyond the window.
	time.Sleep(max(time.Until(time.UnixMilli(deadline).Add(asgFloor+30*time.Second)), 0))
	if g := asgSummary(c, "main", "asg-s"); g.Active != "unknown" {
		t.Errorf("asg-s on main, %s after its last commit: %s, want unknown (reset by Koncierge, no advance since)", time.Since(r.stoppedS).Round(time.Second), g)
	}
	waitDump(t, "asg-c to be inactive on caps", max(time.Until(time.UnixMilli(deadline).Add(asgFloor+90*time.Second)), 30*time.Second),
		func() bool { return asgSummary(c, "caps", "asg-c").Active == "inactive" }, offsDump(c, "caps", "asg-c"))
	cInactive := time.Since(r.stoppedC)
	t.Logf("fact: asg-c was inactive on caps %s after its last commit", cInactive.Round(time.Second))
	if cInactive < asgFloor-3*time.Second {
		t.Errorf("asg-c: inactive %s after its last commit, before the floor of %s", cInactive, asgFloor)
	}
	waitFor(t, "the problems to be raised", 30*time.Second, func() bool {
		// The two consumers committed at their own moments of the 5 s: their windows end a few seconds apart.
		return asgStopped(c, "main", "asg-s") && asgStopped(c, "caps", "asg-c") && asgStopped(c, "main", "asg-c") && asgStopped(c, "caps", "asg-s")
	})

	for _, w := range []struct {
		cluster, group, source string
		indiscernible          bool
		active                 string
	}{{"main", "asg-s", "stream", false, "unknown"}, {"main", "asg-c", "stream", false, "inactive"}, {"caps", "asg-c", "captures", true, "inactive"}, {"caps", "asg-s", "captures", true, "inactive"}} {
		g := asgSummary(c, w.cluster, w.group)
		t.Logf("fact: %s, stopped, on %s: %s", w.group, w.cluster, g)
		if g.Coordination != "manual" || g.Active != w.active || g.ActiveSource != w.source || g.Indiscernible != w.indiscernible {
			t.Errorf("%s on %s: %s, want manual, %s, source %s, indiscernible %v", w.group, w.cluster, g, w.active, w.source, w.indiscernible)
		}
		if !asgStopped(c, w.cluster, w.group) {
			t.Errorf("%s on %s: not told stopped with lag", w.group, w.cluster)
		}
		if rd, found := asgReader(c, w.cluster, asgTopic, w.group); !found || rd.Active != w.active || rd.Indiscernible != w.indiscernible {
			t.Errorf("readers of %s on %s: %s (found %v), want %s, indiscernible %v", asgTopic, w.cluster, rd, found, w.active, w.indiscernible)
		}
	}
}

// forwardReset: an operator who skips the backlog of a stopped group (a reset to the latest) moves
// its positions forward once. That is not a consumer that reads: the group stays inactive.
func (r *asgRun) forwardReset(t *testing.T) {
	b, c := r.b, r.c
	before := asgSummary(c, "main", "asg-s")
	p := asgApply(c, "main", action{"kind": "offsets.reset", "group": "asg-s", "to": "latest", "topics": []string{asgTopic}})
	if p.warns("group_reads_still") {
		t.Errorf("preview of a reset of asg-s, inactive: group_reads_still")
	}
	for part, at := range b.committed("asg-s")[asgTopic] {
		if at == 0 {
			t.Errorf("asg-s, partition %d: Kafka holds 0 after the reset to the latest", part)
		}
	}
	time.Sleep(16 * time.Second) // eight captures: the producer has given it a lag again
	after := asgSummary(c, "main", "asg-s")
	t.Logf("fact: asg-s after a reset to the latest, run by Koncierge (the last advance was %d, the group was %s): %s", before.LastAdvance, before.Active, after)
	if after.Active == "active" {
		t.Errorf("asg-s is active after a reset to the latest (last advance %s, %s after the last commit of the consumer): a reset forward counts as an advance, and with the advance of the consumer before it there are two instants (diag.Advances.Add, collector lagTrack.adv and offsetstream advLast/advPrev)",
			time.UnixMilli(after.LastAdvance).Format("15:04:05"), time.Since(r.stoppedS).Round(time.Second))
	}
	if after.Lag != nil && *after.Lag > 0 && !asgStopped(c, "main", "asg-s") {
		t.Errorf("asg-s has a lag of %d and no stopped_with_lag after a reset to the latest", *after.Lag)
	}
}
