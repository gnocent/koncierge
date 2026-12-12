//go:build bench

package recette

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Criterion 4 of the v16 (item 2) on a real Kafka: the problem group_rebalancing, and the field
// rebalances of a group, which Koncierge reads from the stream of __consumer_offsets (classic groups)
// or from the epoch of ConsumerGroupDescribe (groups of the consumer protocol, KIP-848). The bench is
// banc-consoles/offsets (recette/pass-rebalance.sh plays 3.9.2 and 4.4.0), one Koncierge that collects
// the cluster every 2 s. Three scenarios, one group each, run side by side on the bench:
//
//   - loop: a classic group of 3 members, one of which restarts every 20 s (8 times). The problem is
//     raised at the 5th rebalance (source stream), the count of Koncierge is the count of the oracle
//     (the generations that the assignment callbacks of the consumers of franz-go saw, dated), and it
//     stops rising once the loop stops. A calm group of 3 members beside it is never raised.
//   - long: a classic group with a rebalance timeout of 6 min, a member that holds its partitions
//     longer than that while another one joins: the rebalance lasts the 6 min (PreparingRebalance), and
//     the problem is raised by the duration (more than 5 min), with few rebalances.
//   - kip848 (4.0 and later): a group of the consumer protocol (kgo.ServerSideBalancer) with the same
//     loop: the problem is raised by the gap of the group epoch (source epoch, at least 10), which
//     the oracle (ConsumerGroupDescribe polled every 250 ms, without Koncierge) gives as well.
//
// The facts that the run finds out are logged as "fact: ..." lines.
//
// Limit: the rebalances are judged over one hour (diag.RebalanceWindow,
// a constant), so the problem is not resolved within the time of a pass, by the calm of the group.

const (
	rbCluster  = "main"
	rbEvery    = 20 * time.Second // a member restarts every ...
	rbRestarts = 8
	rbTimeout  = 6 * time.Minute // rebalance timeout of the long scenario; the problem is raised beyond 5 min
	rbFive     = 5 * time.Minute
)

// --- the oracle: the generations that the consumers saw --------------------------------------------

type rbAssign struct {
	at     time.Time
	member string
	gen    int32
}

// rbOracle is what the assignment callbacks of the clients of franz-go say, when: for a classic group
// a generation is a rebalance (the eager protocol hands every member its partitions again).
type rbOracle struct {
	mu      sync.Mutex
	assigns []rbAssign
}

func (o *rbOracle) note(member string, gen int32) {
	o.mu.Lock()
	o.assigns = append(o.assigns, rbAssign{time.Now(), member, gen})
	o.mu.Unlock()
}

// gens is the number of distinct generations seen so far, and the highest.
func (o *rbOracle) gens() (n int, highest int32) {
	o.mu.Lock()
	defer o.mu.Unlock()
	seen := map[int32]bool{}
	for _, a := range o.assigns {
		seen[a.gen] = true
		highest = max(highest, a.gen)
	}
	return len(seen), highest
}

// firstAfter is the first assignment after a date, whoever got it.
func (o *rbOracle) firstAfter(t time.Time) (rbAssign, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, a := range o.assigns {
		if a.at.After(t) {
			return a, true
		}
	}
	return rbAssign{}, false
}

// --- the consumers --------------------------------------------------------------------------------

// rbMember is a consumer of a group (classic by default, KIP-848 with kgo.ServerSideBalancer).
type rbMember struct {
	cl     *kgo.Client
	cancel context.CancelFunc
	done   chan struct{}
	delay  atomic.Int64 // ns that it holds its partitions when a rebalance asks for them back
	once   sync.Once
}

func rbJoin(t *testing.T, group, topic, clientID string, o *rbOracle, opts ...kgo.Opt) *rbMember {
	t.Helper()
	m := &rbMember{done: make(chan struct{})}
	base := []kgo.Opt{
		kgo.SeedBrokers(offsPlain...), kgo.ClientID(clientID), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(), kgo.HeartbeatInterval(time.Second),
		kgo.OnPartitionsAssigned(func(_ context.Context, cl *kgo.Client, _ map[string][]int32) {
			id, gen := cl.GroupMetadata()
			o.note(id, gen)
		}),
		kgo.OnPartitionsRevoked(func(ctx context.Context, _ *kgo.Client, revoked map[string][]int32) {
			if d := time.Duration(m.delay.Load()); d > 0 && len(revoked) > 0 {
				select {
				case <-time.After(d):
				case <-ctx.Done():
				}
			}
		}),
	}
	cl, err := kgo.NewClient(append(base, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cl, m.cancel = cl, cancel
	go func() {
		defer close(m.done)
		for ctx.Err() == nil {
			if cl.PollFetches(ctx).IsClientClosed() {
				return
			}
		}
	}()
	t.Cleanup(m.close)
	return m
}

// close leaves the group.
func (m *rbMember) close() {
	m.once.Do(func() {
		m.delay.Store(0)
		m.cancel()
		<-m.done
		m.cl.Close()
	})
}

// --- Koncierge ------------------------------------------------------------------------------------

type rbSummary struct {
	Count          int    `json:"count"`
	LongestMs      int64  `json:"longest_ms"`
	Last           int64  `json:"last"`
	TopMember      string `json:"top_member"`
	TopMemberMoves int    `json:"top_member_moves"`
	Over           bool   `json:"over"`
	Source         string `json:"source"`
}

func (s *rbSummary) String() string {
	if s == nil {
		return "no rebalances"
	}
	return fmt.Sprintf("count %d, longest %d ms, last %s, top member %q (%d moves), over %v, source %s",
		s.Count, s.LongestMs, time.UnixMilli(s.Last).Format("15:04:05"), s.TopMember, s.TopMemberMoves, s.Over, s.Source)
}

// rbView is what Koncierge says of a group: its summary of rebalances (nil when it says none), and
// whether the group is in the problem group_rebalancing of the home.
type rbView struct {
	S      *rbSummary
	Raised bool
}

func rbPage(c *client, group string) rbView {
	c.t.Helper()
	var v struct {
		Summary struct {
			Rebalances *rbSummary `json:"rebalances"`
		} `json:"summary"`
	}
	c.get("/api/v1/clusters/"+rbCluster+"/groups/"+group, &v)
	var issues issuesOut
	c.get("/api/v1/clusters/"+rbCluster+"/issues", &issues)
	return rbView{S: v.Summary.Rebalances, Raised: itemSet(issues.of("group_rebalancing"))[group]}
}

// --- the run --------------------------------------------------------------------------------------

type rbRun struct {
	b *offsBench
	c *client
}

// cli and bench give a subtest its own t (the checks fail the subtest that makes them).
func (r *rbRun) cli(t *testing.T) *client {
	cc := *r.c
	cc.t = t
	return &cc
}

func (r *rbRun) bench(t *testing.T) *offsBench {
	bb := *r.b
	bb.t = t
	return &bb
}

// rbWatchStable waits for Kafka to say a group is Stable with n members, after a date.
func rbWatchStable(t *testing.T, c *client, w *offsWatch, group string, since time.Time, n int) {
	t.Helper()
	waitDump(t, fmt.Sprintf("Kafka to say %s Stable with %d members", group, n), 90*time.Second, func() bool {
		_, ok := w.stableWith(since, n)
		return ok
	}, offsDump(c, rbCluster, group))
}

func TestRebalancesOnARealKafka(t *testing.T) {
	b := offsUp(t)
	topics := []string{"rb-loop-t", "rb-long-t", "rb-848-t", "rb-calm-t"}
	for _, tp := range topics {
		b.topic(tp, 3)
	}
	// The internal topic is made by the first commit, and the stream of main reads it from there.
	b.produce(topics[0], 3, 3)
	if err := b.commitAdmin("rb-boot", topics[0], 3, 1); err != nil {
		t.Fatal(err)
	}
	s := offsKoncierge(t, offsCluster(rbCluster, offsPlain, offsFast, ""))
	c := s.client()
	waitFor(t, "the first reading", 90*time.Second, func() bool {
		var sum struct{ Counts struct{ Brokers int } }
		return c.get("/api/v1/clusters/"+rbCluster+"/summary", &sum) == 200
	})
	offsLive(t, c, rbCluster)
	r := &rbRun{b: b, c: c}

	// A calm group, from the start to the end: three members that never leave.
	calm := &rbOracle{}
	for i := 1; i <= 3; i++ {
		rbJoin(t, "rb-calm", topics[3], fmt.Sprintf("rb-calm-%d", i), calm, kgo.Balancers(kgo.RangeBalancer()))
	}

	t.Run("loop", r.loop)
	t.Run("long", r.long)
	t.Run("kip848", r.kip848)
}

// loop: a classic group of 3 members, one of which restarts every 20 s.
func (r *rbRun) loop(t *testing.T) {
	t.Parallel()
	c, b := r.cli(t), r.bench(t)
	const group, topic = "rb-loop", "rb-loop-t"
	o := &rbOracle{}
	opts := []kgo.Opt{kgo.Balancers(kgo.RangeBalancer())}
	w := b.watch(group)
	began := time.Now()
	rbJoin(t, group, topic, "rb-loop-a", o, opts...)
	rbJoin(t, group, topic, "rb-loop-b", o, opts...)
	cm := rbJoin(t, group, topic, "rb-loop-c0", o, opts...)
	rbWatchStable(t, c, w, group, began, 3)
	n0, _ := o.gens()
	t.Logf("fact: loop: the group is stable with 3 members after %d generations (the oracle)", n0)

	type first struct {
		at       time.Time
		view     rbView
		oracle   int
		restarts int
	}
	var over *first
	restarts := 0
	poll := func() rbView {
		v := rbPage(c, group)
		n, _ := o.gens()
		if v.S != nil {
			if v.S.Count > n+1 {
				t.Errorf("loop: Koncierge counts %d rebalances, the oracle saw %d generations", v.S.Count, n)
			}
			if v.S.Over && v.S.Count < 5 {
				t.Errorf("loop: over with %d rebalances: %s", v.S.Count, v.S)
			}
		}
		if v.Raised && over == nil {
			over = &first{time.Now(), v, n, restarts}
		}
		return v
	}

	next := time.Now().Add(rbEvery)
	var lastRestart time.Time
	for restarts < rbRestarts {
		poll()
		if time.Now().After(next) {
			cm.close()
			restarts++
			lastRestart = time.Now()
			cm = rbJoin(t, group, topic, fmt.Sprintf("rb-loop-c%d", restarts), o, opts...)
			next = next.Add(rbEvery)
		}
		time.Sleep(time.Second)
	}
	rbWatchStable(t, c, w, group, lastRestart, 3)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
		poll()
	}

	if over == nil {
		offsDump(c, rbCluster, group)()
		t.Fatalf("loop: group_rebalancing never raised after %d restarts, the oracle saw %d generations", restarts, func() int { n, _ := o.gens(); return n }())
	}
	t.Logf("fact: loop: group_rebalancing raised %s into the loop, after %d restarts, when the oracle had seen %d generations: %s",
		over.at.Sub(began).Round(time.Second), over.restarts, over.oracle, over.view.S)
	if over.view.S == nil || over.view.S.Source != "stream" || over.view.S.Count < 5 || over.oracle < 4 || over.oracle > 7 {
		t.Errorf("loop: raised with %s when the oracle saw %d generations, want source stream, at least 5 counted, the oracle at 4 to 7", over.view.S, over.oracle)
	}

	// The count of Koncierge is the count of the oracle, give or take one: one more for the generation 1
	// that no consumer was handed (trial E2), one less for the forming of the group, a rebalance out of
	// an empty group that counts only when the stream saw how long it stayed empty (rule of the review).
	n, highest := o.gens()
	v := rbPage(c, group)
	events := offsEvents(c, rbCluster, group, "group_rebalanced")
	t.Logf("fact: loop: the oracle saw %d generations (the highest is %d), Koncierge counts %d rebalances and %d group_rebalanced in the journal: %s", n, highest, v.S.Count, len(events), v.S)
	if v.S == nil || v.S.Source != "stream" || v.S.Count < n-1 || v.S.Count > n+1 {
		t.Errorf("loop: Koncierge counts %s, the oracle saw %d generations, want the same give or take one", v.S, n)
	}
	if !v.Raised || !v.S.Over {
		t.Errorf("loop: after the loop the problem is raised %v and over %v, want both", v.Raised, v.S != nil && v.S.Over)
	}

	// Calm: the count stops rising. It cannot fall, nor the problem be resolved, within the time of a
	// pass: the rebalances are judged over one hour (diag.RebalanceWindow).
	count := v.S.Count
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
		if v2 := rbPage(c, group); v2.S == nil || v2.S.Count != count {
			t.Errorf("loop: the group is calm and its count moved from %d to %s", count, v2.S)
			break
		}
	}
	after := rbPage(c, group)
	t.Logf("fact: loop: 30 s of calm, the count holds at %d, the problem is still raised (%v): the window is one hour, resolution not played", count, after.Raised)

	// The group that never rebalanced but to form is not raised.
	cv := rbPage(c, "rb-calm")
	t.Logf("fact: loop: the calm group: raised %v, %s", cv.Raised, cv.S)
	if cv.Raised || (cv.S != nil && cv.S.Over) || (cv.S != nil && cv.S.Count >= 5) {
		t.Errorf("loop: the calm group is told rebalancing: raised %v, %s", cv.Raised, cv.S)
	}
}

// long: a rebalance of 6 min, the rebalance timeout, because a member holds its partitions.
func (r *rbRun) long(t *testing.T) {
	t.Parallel()
	c, b := r.cli(t), r.bench(t)
	const group, topic = "rb-long", "rb-long-t"
	o := &rbOracle{}
	opts := []kgo.Opt{kgo.Balancers(kgo.RangeBalancer()), kgo.RebalanceTimeout(rbTimeout)}
	w := b.watch(group)
	began := time.Now()
	rbJoin(t, group, topic, "rb-long-a", o, opts...)
	holder := rbJoin(t, group, topic, "rb-long-b", o, opts...)
	rbWatchStable(t, c, w, group, began, 2)
	holder.delay.Store(int64(rbTimeout + time.Minute)) // gives its partitions back only after the timeout

	trigger := time.Now()
	rbJoin(t, group, topic, "rb-long-c", o, opts...)
	waitDump(t, "Kafka to say rb-long is rebalancing", 30*time.Second, func() bool {
		from, _, _ := w.rebalancing(trigger.Add(-time.Second))
		return !from.IsZero()
	}, offsDump(c, rbCluster, group))

	var raisedAt time.Time
	var raised rbView
	var ended time.Time
	early := false
	deadline := trigger.Add(rbTimeout + 2*time.Minute)
	for time.Now().Before(deadline) {
		v := rbPage(c, group)
		now := time.Now()
		if v.Raised && raisedAt.IsZero() {
			raisedAt, raised = now, v
			t.Logf("fact: long: group_rebalancing raised %s after the rebalance began: %s", now.Sub(trigger).Round(time.Second), v.S)
		}
		if v.Raised && now.Before(trigger.Add(rbFive-2*time.Second)) && !early {
			early = true
			t.Errorf("long: raised %s after the rebalance began, before the 5 min: %s", now.Sub(trigger).Round(time.Second), v.S)
		}
		if ended.IsZero() {
			if _, to, ok := w.rebalancing(trigger); ok {
				ended = to
				t.Logf("fact: long: Kafka says the rebalance ended %s after it began", to.Sub(trigger).Round(time.Second))
			}
		} else if now.After(ended.Add(10 * time.Second)) {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if ended.IsZero() {
		offsDump(c, rbCluster, group)()
		t.Fatalf("long: the rebalance did not end within %s", deadline.Sub(trigger))
	}
	from, to, _ := w.rebalancing(trigger)
	real := to.Sub(from)
	if a, ok := o.firstAfter(trigger); ok {
		t.Logf("fact: long: the oracle: the first member handed its partitions again %s after the join (generation %d)", a.at.Sub(trigger).Round(time.Second), a.gen)
	}
	if raisedAt.IsZero() {
		t.Fatalf("long: group_rebalancing never raised, the rebalance lasted %s", real.Round(time.Second))
	}
	if raised.S == nil || raised.S.Source != "stream" || raised.S.LongestMs <= rbFive.Milliseconds() || raised.S.Count >= 5 {
		t.Errorf("long: raised with %s, want source stream, longest over 5 min, fewer than 5 rebalances (the duration is the cause)", raised.S)
	}
	if !raisedAt.Before(trigger.Add(rbFive + 45*time.Second)) {
		t.Errorf("long: raised %s after the rebalance began, want within 45 s of the 5 min", raisedAt.Sub(trigger).Round(time.Second))
	}

	// Once it ended: the duration the stream gives is the one Kafka lived (a lower bound, to the
	// captures), and the problem holds (the rebalance is in the hour).
	v := rbPage(c, group)
	t.Logf("fact: long: after it ended, Kafka lived %s (PreparingRebalance, polled every 250 ms); Koncierge: %s", real.Round(time.Second), v.S)
	if v.S == nil || v.S.LongestMs < real.Milliseconds()-15000 || v.S.LongestMs > real.Milliseconds()+3000 {
		t.Errorf("long: longest_ms %s, Kafka lived %s: want within 15 s under and 3 s over", v.S, real)
	}
	if !v.Raised || !v.S.Over {
		t.Errorf("long: once ended the problem is raised %v, over %v, want both (the hour)", v.Raised, v.S != nil && v.S.Over)
	}
	for _, e := range offsEvents(c, rbCluster, group, "group_rebalanced") {
		if e.num("duration_ms") > 60000 {
			t.Logf("fact: long: journal: %s", e)
		}
	}
}

// rbEpochs polls the epoch of a group of the consumer protocol, without Koncierge.
type rbEpochs struct {
	mu      sync.Mutex
	samples []rbEpoch
}

type rbEpoch struct {
	at      time.Time
	epoch   int32
	state   string
	members int
}

func (e *rbEpochs) start(ctx context.Context, b *offsBench, group string) {
	go func() {
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			req := kmsg.NewPtrConsumerGroupDescribeRequest()
			req.Groups = []string{group}
			resp, err := req.RequestWith(cctx, b.prod)
			cancel()
			if err == nil && len(resp.Groups) == 1 && resp.Groups[0].ErrorCode == 0 {
				e.mu.Lock()
				g := resp.Groups[0]
				e.samples = append(e.samples, rbEpoch{time.Now(), g.Epoch, g.State, len(g.Members)})
				e.mu.Unlock()
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
}

// stableWith: Kafka says the group is Stable with n members, after a date (DescribeGroups does not
// tell the members of a group of the consumer protocol: this is ConsumerGroupDescribe).
func (e *rbEpochs) stableWith(since time.Time, n int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.samples {
		if s.at.After(since) && s.state == "Stable" && s.members == n {
			return true
		}
	}
	return false
}

// span is the first epoch seen, and the last one.
func (e *rbEpochs) span() (first, last int32, ok bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.samples) == 0 {
		return 0, 0, false
	}
	return e.samples[0].epoch, e.samples[len(e.samples)-1].epoch, true
}

// kip848: a group of the consumer protocol whose member restarts every 20 s.
func (r *rbRun) kip848(t *testing.T) {
	t.Parallel()
	c, b := r.cli(t), r.bench(t)
	const group, topic = "rb-848", "rb-848-t"
	probe := kmsg.NewPtrConsumerGroupDescribeRequest()
	probe.Groups = []string{group}
	if resp, err := probe.RequestWith(context.Background(), b.prod); err != nil || len(resp.Groups) != 1 || resp.Groups[0].ErrorCode != 69 { // 69: GROUP_ID_NOT_FOUND, the answer of a broker that knows the request
		t.Skipf("fact: kip848: %s does not answer ConsumerGroupDescribe (%v): the consumer protocol is from Kafka 4.0, scenario not played", b.image, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ep := &rbEpochs{}
	ep.start(ctx, b, group)
	o := &rbOracle{}
	opts := []kgo.Opt{kgo.ServerSideBalancer()}
	began := time.Now()
	rbJoin(t, group, topic, "rb-848-a", o, opts...)
	rbJoin(t, group, topic, "rb-848-b", o, opts...)
	cm := rbJoin(t, group, topic, "rb-848-c0", o, opts...)
	waitDump(t, "Kafka to say rb-848 Stable with 3 members", 90*time.Second, func() bool { return ep.stableWith(began, 3) }, offsDump(c, rbCluster, group))
	time.Sleep(4 * time.Second)
	e0, es, _ := ep.span() // the first epoch seen, and the last (the one of the stable group)
	t.Logf("fact: kip848: the group is stable with 3 members, epoch %d (the first one seen was %d)", es, e0)

	var over *rbView
	var overEpoch, overFirst int32
	var overAt time.Time
	restarts := 0
	poll := func() {
		v := rbPage(c, group)
		if v.S != nil && v.S.Source != "epoch" {
			t.Errorf("kip848: source %q, want epoch: %s", v.S.Source, v.S)
		}
		first, last, _ := ep.span()
		if v.S != nil && v.S.Count > int(last-first) {
			t.Errorf("kip848: Koncierge counts a gap of %d, the epoch of Kafka went from %d to %d", v.S.Count, first, last)
		}
		if v.Raised && over == nil {
			over, overEpoch, overFirst, overAt = &v, last, first, time.Now()
		}
	}
	next := time.Now().Add(rbEvery)
	var lastRestart time.Time
	for restarts < rbRestarts {
		poll()
		if time.Now().After(next) {
			cm.close()
			restarts++
			lastRestart = time.Now()
			cm = rbJoin(t, group, topic, fmt.Sprintf("rb-848-c%d", restarts), o, opts...)
			next = next.Add(rbEvery)
		}
		time.Sleep(time.Second)
	}
	waitDump(t, "Kafka to say rb-848 Stable with 3 members again", 90*time.Second, func() bool { return ep.stableWith(lastRestart, 3) }, offsDump(c, rbCluster, group))
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
		poll()
	}

	_, final, _ := ep.span()
	v := rbPage(c, group)
	t.Logf("fact: kip848: the epoch of Kafka went from %d (first seen) to %d for %d restarts (%d from the stable group at %d); Koncierge: %s", e0, final, restarts, final-es, es, v.S)
	if over == nil {
		offsDump(c, rbCluster, group)()
		t.Fatalf("kip848: group_rebalancing never raised, the epoch went from %d to %d: %s", e0, final, v.S)
	}
	t.Logf("fact: kip848: raised %s into the run, the epoch at %d (gap %d from the first one seen): %s", overAt.Sub(began).Round(time.Second), overEpoch, overEpoch-overFirst, over.S)
	if over.S == nil || over.S.Source != "epoch" || over.S.Count < 10 || int(overEpoch-overFirst) < 10 {
		t.Errorf("kip848: raised with %s while the gap of Kafka was %d, want source epoch, a gap of 10 at least", over.S, overEpoch-overFirst)
	}
	// The first epoch Koncierge saw is between the first one of the oracle and the one of the stable
	// group: its gap is between those two measures.
	if v.S == nil || v.S.Count < int(final-es) || v.S.Count > int(final-e0) {
		t.Errorf("kip848: Koncierge counts a gap of %s, Kafka's epoch went from %d to %d (stable at %d): want between %d and %d", v.S, e0, final, es, final-es, final-e0)
	}
	if !v.Raised || !v.S.Over {
		t.Errorf("kip848: after the loop the problem is raised %v and over %v, want both", v.Raised, v.S != nil && v.S.Over)
	}
	// A restart is two changes of assignment (a leave, an arrival): the unit of the count is said so.
	t.Logf("fact: kip848: %d restarts, a gap of %d: %.1f per restart; the stream tells %d group_rebalanced",
		restarts, v.S.Count, float64(v.S.Count)/float64(restarts), len(offsEvents(c, rbCluster, group, "group_rebalanced")))
	if v.S.TopMember != "" {
		t.Errorf("kip848: top member %q, none expected for the epoch source", v.S.TopMember)
	}
}
