//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/kafkaclient"
)

// The v11 trial of a broker that goes mute, played by recette/pass-collect.sh on the bench of collect_bench_test.go: a method of colRun,
// called from TestCollectOnARealKafka after the phase 1 and before the phase 2 (which stops the node 2).
//
// docker pause freezes the JVM of the node 2: its sockets stay open and take what is sent, and nothing answers, which is the broker
// that no timeout of the client catches but the delays of Koncierge. The controller (node 1) has broker.session.timeout.ms at 60 s
// (collect_bench_test.go), so the pause has two parts: for the first minute the broker is still registered (in the metadata, mute),
// then it is fenced (out of the metadata, lost).

const (
	// colMuteBudget is what a cycle of the collection may take while a broker is mute: the delay of one step (kafkaclient.StepTimeout),
	// which the first step that asks the mute broker spends and the others save, and a margin for the machine. The budgets of the cycles
	// themselves are 1 min (offsets) and 2 min (topology): without the sorting of the mute broker, each step of the cycle paid its own delay.
	colMuteBudget = kafkaclient.StepTimeout + 10*time.Second
	// colMuteWindow is how long the pause is watched before the session timeout (60 s) can fence the broker, at the least; colMuteLimit is
	// the latest end of that watch, when what it waits for is not there yet (the last heartbeat is up to 2 s older than the pause).
	colMuteWindow = 40 * time.Second
	colMuteLimit  = 52 * time.Second
	// colMuteFenceWait is how long after the start of the pause the broker is given to be fenced (60 s of session, and the time the
	// controller takes to see it).
	colMuteFenceWait = 150 * time.Second
)

// colMuteCollection is the part of the summary of a cluster that says how its collection goes.
type colMuteCollection struct {
	LastTopologyAt int64 `json:"last_topology_at"`
	LastTopologyOK bool  `json:"last_topology_ok"`
	TopologyMs     int64 `json:"topology_ms"`
	LastOffsetsAt  int64 `json:"last_offsets_at"`
	LastOffsetsOK  bool  `json:"last_offsets_ok"`
	OffsetsMs      int64 `json:"offsets_ms"`
	PacedMs        int64 `json:"paced_ms"`
}

type colMuteBroker struct {
	ID         int32 `json:"id"`
	StaleSince int64 `json:"stale_since"`
	ValuesAt   int64 `json:"values_at"`
}

type colMuteIssue struct {
	Kind     string `json:"kind"`
	Subject  string `json:"subject"`
	Severity string `json:"severity"`
	Since    int64  `json:"since"`
}

// colMuteView is what the API of a cluster says of its brokers: who is listed, who is stale, the problems of the brokers, the collection.
type colMuteView struct {
	brokers map[int32]colMuteBroker
	issues  []colMuteIssue
	sum     colMuteCollection
}

// issue gives the problem of a kind about a broker, when there is one.
func (v colMuteView) issue(kind string, broker int32) *colMuteIssue {
	for i := range v.issues {
		if v.issues[i].Kind == kind && v.issues[i].Subject == fmt.Sprint(broker) {
			return &v.issues[i]
		}
	}
	return nil
}

func (r *colRun) muteView(cluster string) colMuteView {
	t := r.t
	t.Helper()
	get := func(rest string, v any) {
		t.Helper()
		if status := r.c.get("/api/v1/clusters/"+cluster+rest, v); status != 200 {
			t.Fatalf("GET %s: %d", rest, status)
		}
	}
	var sum struct {
		Collection colMuteCollection `json:"collection"`
	}
	var br struct {
		Brokers []colMuteBroker `json:"brokers"`
	}
	var is struct {
		Items []colMuteIssue `json:"items"`
	}
	get("/summary", &sum)
	get("/brokers", &br)
	get("/issues", &is)
	v := colMuteView{brokers: map[int32]colMuteBroker{}, issues: is.Items, sum: sum.Collection}
	for _, b := range br.Brokers {
		v.brokers[b.ID] = b
	}
	return v
}

// muteTopicEnd gives the end offset of the partition 0 of a topic and the date of the offsets sample it comes from, as the API of
// the cluster says them; ok is false while the topic or its offsets are not there.
func (r *colRun) muteTopicEnd(cluster, topic string) (end, at int64, ok bool) {
	var out struct {
		OffsetsAt  int64 `json:"offsets_at"`
		Partitions []struct {
			ID  int32  `json:"id"`
			End *int64 `json:"end"`
		} `json:"partitions"`
	}
	if r.c.get("/api/v1/clusters/"+cluster+"/topics/"+topic, &out) != 200 || len(out.Partitions) == 0 || out.Partitions[0].End == nil {
		return 0, 0, false
	}
	return *out.Partitions[0].End, out.OffsetsAt, true
}

// colUntil is waitFor that tells instead of failing.
func colUntil(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}

// mutedBroker pauses the broker 2 for as long as it takes to be fenced, then lets it go. What it asserts: while the broker is mute and
// registered, the cycles of the collection end within colMuteBudget and the broker that answers is never stale; the mute broker has
// stale_since and values_at and the problem broker_mute, which stops once the broker is out of the metadata, where broker_lost takes
// over (and they are never both there); after the pause both go. What it only tells (fact): the delays, and whether the broker is fenced.
func (r *colRun) mutedBroker() {
	t, b := r.t, r.b
	const cluster = "jol" // no map of hosts: the two brokers are on one machine, so the loss of one is broker_lost
	t.Logf("--- phase 1b: a broker goes mute (docker pause)")
	reported := map[string]bool{}
	complain := func(key, format string, args ...any) {
		t.Helper()
		if !reported[key] {
			reported[key] = true
			t.Errorf(format, args...)
		}
	}

	// A topic whose only replica is on the broker 1, and a few messages written to it all along: what the broker that answers gives
	// has to stay fresh, and the traffic of the bench cannot say it (its producer stops when the partitions of the mute broker fill its buffer).
	b.createAssigned("kc-mute", [][]int32{{1}})
	prod, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext)), kgo.ClientID("recette-collect-mute"), kgo.DefaultProduceTopic("kc-mute"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	type ack struct {
		at time.Time
		n  int64
	}
	var acks []ack
	var sent int64
	produce := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		recs := make([]*kgo.Record, 10)
		for i := range recs {
			recs[i] = &kgo.Record{Value: []byte("m")}
		}
		if err := prod.ProduceSync(ctx, recs...).FirstErr(); err != nil {
			complain("produce", "the messages written to kc-mute (replica on the broker 1 only) are not acknowledged: %v", err)
			return
		}
		sent += 10
		acks = append(acks, ack{time.Now(), sent})
	}
	ackedAt := func(at time.Time) (n int64) {
		for _, a := range acks {
			if !a.at.After(at) {
				n = a.n
			}
		}
		return n
	}

	waitFor(t, "the cluster jol to read kc-mute and its messages", 150*time.Second, func() bool {
		produce()
		end, _, ok := r.muteTopicEnd(cluster, "kc-mute")
		return ok && end >= 100
	})
	// One offsets cycle more, so that the collection is at its steady pace when the pause begins.
	base := r.muteView(cluster)
	waitFor(t, "one more offsets cycle of the cluster jol", 90*time.Second, func() bool {
		produce()
		v := r.muteView(cluster)
		return v.sum.LastOffsetsAt != base.sum.LastOffsetsAt
	})
	base = r.muteView(cluster)
	endBefore, _, _ := r.muteTopicEnd(cluster, "kc-mute")
	if len(base.brokers) != 2 || base.brokers[1].StaleSince != 0 || base.brokers[2].StaleSince != 0 || base.issue("broker_mute", 2) != nil || base.issue("broker_lost", 2) != nil {
		t.Fatalf("before the pause the brokers of the cluster jol are %+v, the problems %+v", base.brokers, base.issues)
	}
	if ids, err := b.aliveAsSeenBy1(); err != nil || !slices.Contains(ids, 2) {
		t.Fatalf("before the pause the broker 1 says the brokers alive are %v (%v)", ids, err)
	}

	// The cycles that end while the broker is mute, each with its duration, as the collection says them.
	type cycle struct {
		kind  string
		at    int64
		ms    int64
		after time.Duration
	}
	var cycles []cycle
	offsetsMs := map[int64]int64{}
	seenTopo, seenOffs := base.sum.LastTopologyAt, base.sum.LastOffsetsAt
	type sample struct{ at, end int64 }
	var samples []sample
	var t0 time.Time
	note := func(kind string, seen *int64, at, ms int64, ok bool) {
		t.Helper()
		if at == 0 || at == *seen {
			return
		}
		*seen = at
		cycles = append(cycles, cycle{kind, at, ms, time.Since(t0)})
		if kind == "offsets" {
			offsetsMs[at] = ms
		}
		if !ok {
			complain("cycle-"+kind, "a %s cycle of the collection failed (it is lost) while the broker 2 was paused", kind)
		}
		if took := time.Duration(ms) * time.Millisecond; took > colMuteBudget {
			complain(fmt.Sprintf("budget-%s-%d", kind, at), "a %s cycle took %v while the broker 2 was paused, for a budget of %v (one step of %v and a margin)", kind, took.Round(100*time.Millisecond), colMuteBudget, kafkaclient.StepTimeout)
		}
	}
	var staleSeen, muteSeen time.Time
	var stale colMuteBroker
	var muteIssue colMuteIssue
	observe := func() colMuteView {
		t.Helper()
		produce()
		v := r.muteView(cluster)
		note("topology", &seenTopo, v.sum.LastTopologyAt, v.sum.TopologyMs, v.sum.LastTopologyOK)
		note("offsets", &seenOffs, v.sum.LastOffsetsAt, v.sum.OffsetsMs, v.sum.LastOffsetsOK)
		if end, at, ok := r.muteTopicEnd(cluster, "kc-mute"); ok && (len(samples) == 0 || samples[len(samples)-1].at != at) {
			samples = append(samples, sample{at, end})
		}
		if v.brokers[1].StaleSince != 0 || v.issue("broker_mute", 1) != nil {
			complain("stale1", "the broker 1, which answers, is stale (%+v) or has the problem broker_mute", v.brokers[1])
		}
		if s := v.brokers[2]; s.StaleSince != 0 && staleSeen.IsZero() {
			staleSeen, stale = time.Now(), s
		}
		if is := v.issue("broker_mute", 2); is != nil && muteSeen.IsZero() {
			muteSeen, muteIssue = time.Now(), *is
		}
		if v.issue("broker_mute", 2) != nil && v.issue("broker_lost", 2) != nil {
			complain("both", "the broker 2 has the problems broker_mute and broker_lost together: broker_mute is for a broker that is still in the metadata")
		}
		return v
	}

	// ---- the pause.
	t.Cleanup(func() { exec.Command("docker", "unpause", colName(2)).Run() })
	if out, err := exec.Command("docker", "pause", colName(2)).CombinedOutput(); err != nil {
		t.Fatalf("pause the node 2: %v\n%s", err, out)
	}
	t0 = time.Now()
	for {
		observe()
		el := time.Since(t0)
		offs := 0
		for _, c := range cycles {
			if c.kind == "offsets" {
				offs++
			}
		}
		if done := !staleSeen.IsZero() && !muteSeen.IsZero() && offs >= 1; (done && el >= colMuteWindow) || el >= colMuteLimit {
			break
		}
		time.Sleep(time.Second)
	}
	windowEnd := time.Since(t0)
	windowCycles := slices.Clone(cycles)
	var windowLast sample
	for _, s := range samples {
		if s.at > t0.UnixMilli() {
			windowLast = s
		}
	}
	registered := false
	if ids, err := b.aliveAsSeenBy1(); err == nil {
		registered = slices.Contains(ids, 2)
	}

	var offsN, topoN int
	for _, c := range windowCycles {
		if c.kind == "offsets" {
			offsN++
		} else {
			topoN++
		}
	}
	if offsN == 0 {
		t.Errorf("no offsets cycle of the collection ended in the %v of the pause: a cycle that waited for the mute broker has no end", windowEnd.Round(time.Second))
	}
	if staleSeen.IsZero() {
		t.Errorf("after %v of pause the broker 2 has no stale_since in the API of the brokers", windowEnd.Round(time.Second))
	} else {
		since := time.UnixMilli(stale.StaleSince)
		if stale.ValuesAt == 0 || stale.ValuesAt > stale.StaleSince || since.Before(t0.Add(-20*time.Second)) || since.After(staleSeen) {
			t.Errorf("the broker 2 is stale since %v with values at %v, the pause began at %v and the API was read at %v", since.Format("15:04:05.000"), time.UnixMilli(stale.ValuesAt).Format("15:04:05.000"), t0.Format("15:04:05.000"), staleSeen.Format("15:04:05.000"))
		}
		t.Logf("fact: [%s] the broker 2 paused at %s: stale_since %s (%v after the pause, seen %v after) and values_at %s (%v before stale_since)", cluster, t0.Format("15:04:05"),
			since.Format("15:04:05"), since.Sub(t0).Round(100*time.Millisecond), staleSeen.Sub(t0).Round(100*time.Millisecond), time.UnixMilli(stale.ValuesAt).Format("15:04:05"), since.Sub(time.UnixMilli(stale.ValuesAt)).Round(100*time.Millisecond))
	}
	if muteSeen.IsZero() {
		if registered {
			t.Errorf("after %v of pause, with the broker 2 still registered at the controller, there is no problem broker_mute", windowEnd.Round(time.Second))
		}
	} else {
		if muteIssue.Severity != "warn" || (stale.StaleSince != 0 && muteIssue.Since != stale.StaleSince) {
			t.Errorf("the problem broker_mute of the broker 2 is %+v, stale_since is %d", muteIssue, stale.StaleSince)
		}
		t.Logf("fact: [%s] the problem broker_mute (%s) of the broker 2 is there %v after the pause, since %s", cluster, muteIssue.Severity, muteSeen.Sub(t0).Round(100*time.Millisecond), time.UnixMilli(muteIssue.Since).Format("15:04:05"))
	}
	if registered {
		if v := r.muteView(cluster); v.issue("broker_lost", 2) != nil {
			t.Errorf("the broker 2 is still registered at the controller and Koncierge says broker_lost")
		}
	}
	for _, c := range windowCycles {
		t.Logf("fact: [%s] a %s cycle ended %v after the pause, dated %s: it took %.1f s (budget %v)", cluster, c.kind, c.after.Round(100*time.Millisecond), time.UnixMilli(c.at).Format("15:04:05"), float64(c.ms)/1000, colMuteBudget)
	}
	v := r.muteView(cluster)
	t.Logf("fact: [%s] in the first %v of the pause: %d topology and %d offsets cycles ended; the collection has paced itself to wait %.0f s (paced_ms %d; the wait is at least 3 times what the last cycle took)", cluster, windowEnd.Round(time.Second), topoN, offsN, float64(v.sum.PacedMs)/1000, v.sum.PacedMs)
	t.Logf("fact: [%s] after %v of pause, the broker 1 lists the broker 2 as alive: %v (the controller fences it after 60 s without a heartbeat)", cluster, windowEnd.Round(time.Second), registered)

	// What the broker that answers gives is fresh: the sample of the last cycle shows the messages written to the partition it leads.
	if windowLast.at == 0 {
		t.Errorf("no offsets sample dated after the pause shows kc-mute")
	} else {
		ms := time.Duration(offsetsMs[windowLast.at]) * time.Millisecond
		need := ackedAt(time.UnixMilli(windowLast.at).Add(-ms - 2*time.Second))
		if windowLast.end < need || windowLast.end <= endBefore {
			t.Errorf("the end offset of kc-mute (broker 1) in the sample of %s is %d: %d were acknowledged %v before it, and it was %d before the pause",
				time.UnixMilli(windowLast.at).Format("15:04:05"), windowLast.end, need, (ms + 2*time.Second).Round(time.Second), endBefore)
		}
		t.Logf("fact: [%s] kc-mute, led by the broker 1, is at %d in the offsets sample of %s (it was %d before the pause, %d acknowledged when that sample began): the broker that answers stays fresh", cluster, windowLast.end, time.UnixMilli(windowLast.at).Format("15:04:05"), endBefore, need)
	}
	// The partitions of the traffic of the bench: those that the mute broker leads are set aside, those of the other are read.
	var load struct {
		OffsetsAt  int64 `json:"offsets_at"`
		Partitions []struct {
			ID     int32  `json:"id"`
			Leader int32  `json:"leader"`
			End    *int64 `json:"end"`
		} `json:"partitions"`
	}
	if r.c.get("/api/v1/clusters/"+cluster+"/topics/kc-load", &load) == 200 {
		var parts []string
		for _, p := range load.Partitions {
			read := p.End != nil
			parts = append(parts, fmt.Sprintf("%d (led by %d): end offset read %v", p.ID, p.Leader, read))
			if p.Leader == 1 && !read {
				t.Errorf("kc-load/%d is led by the broker 1, which answers, and its end offset is missing from the offsets sample of %s", p.ID, time.UnixMilli(load.OffsetsAt).Format("15:04:05"))
			}
		}
		t.Logf("fact: [%s] kc-load in the offsets sample of %s: %s", cluster, time.UnixMilli(load.OffsetsAt).Format("15:04:05"), strings.Join(parts, "; "))
	}

	// ---- beyond the session timeout: is the broker fenced?
	var fencedAt time.Time
	for time.Since(t0) < colMuteFenceWait && fencedAt.IsZero() {
		observe()
		if ids, err := b.aliveAsSeenBy1(); err == nil && !slices.Contains(ids, 2) {
			fencedAt = time.Now()
			break
		}
		time.Sleep(time.Second)
	}
	if fencedAt.IsZero() {
		v := observe()
		t.Logf("fact: [%s] the broker 2, paused for %v, is not fenced: the broker 1 still lists it as alive (broker.session.timeout.ms is 60000 on the controller)", cluster, time.Since(t0).Round(time.Second))
		if v.issue("broker_mute", 2) == nil || v.issue("broker_lost", 2) != nil {
			t.Errorf("the broker 2 is still in the metadata and paused: broker_mute %v, broker_lost %v", v.issue("broker_mute", 2) != nil, v.issue("broker_lost", 2) != nil)
		}
	} else {
		t.Logf("fact: [%s] the broker 2 is fenced %v after the pause: it is gone from the metadata that the broker 1 gives (broker.session.timeout.ms is 60000 on the controller)", cluster, fencedAt.Sub(t0).Round(100*time.Millisecond))
		var seenLost time.Time
		waitFor(t, "Koncierge to say broker_lost for the broker 2, and no longer broker_mute, once it is out of the metadata", 180*time.Second, func() bool {
			v := observe()
			if v.issue("broker_lost", 2) != nil && v.issue("broker_mute", 2) == nil {
				seenLost = time.Now()
				if _, listed := v.brokers[2]; listed {
					t.Errorf("the broker 2 is out of the metadata of Kafka and still listed by the API of the brokers")
				}
				return true
			}
			return false
		})
		t.Logf("fact: [%s] broker_lost takes over %v after the pause (%v after the fencing) and broker_mute is gone: broker_mute is raised only for a broker that is in the metadata", cluster, seenLost.Sub(t0).Round(100*time.Millisecond), seenLost.Sub(fencedAt).Round(100*time.Millisecond))
	}

	// ---- the broker comes back.
	if out, err := exec.Command("docker", "unpause", colName(2)).CombinedOutput(); err != nil {
		t.Fatalf("unpause the node 2: %v\n%s", err, out)
	}
	tBack := time.Now()
	t.Logf("fact: the broker 2 is unpaused %v after the pause began", tBack.Sub(t0).Round(time.Second))
	if !colUntil(150*time.Second, func() bool {
		ids, err := b.aliveAsSeenBy1()
		return err == nil && slices.Contains(ids, 2)
	}) {
		t.Errorf("the broker 2 is not in the metadata of the broker 1 150 s after the pause ended: it does not come back by itself, the node is restarted")
		if out, err := exec.Command("docker", "restart", "-t", "10", colName(2)).CombinedOutput(); err != nil {
			t.Fatalf("restart the node 2: %v\n%s", err, out)
		}
		waitFor(t, "the node 2 to join again after its restart", 180*time.Second, func() bool { return b.brokersSeen() == 2 })
	}
	inKafka := time.Since(tBack)
	waitFor(t, "stale_since and the problems of the broker 2 to go once it answers again", 240*time.Second, func() bool {
		v := observe()
		_, listed := v.brokers[2]
		return listed && v.brokers[2].StaleSince == 0 && v.issue("broker_mute", 2) == nil && v.issue("broker_lost", 2) == nil
	})
	t.Logf("fact: [%s] the broker 2 is back in the metadata of the broker 1 %v after the unpause; stale_since, broker_mute and broker_lost are gone %v after it (the topology and the offsets cycles both have to hear it)", cluster, inKafka.Round(100*time.Millisecond), time.Since(tBack).Round(100*time.Millisecond))

	// ---- the bench as the phase 2 expects it: the replicas in sync, the leaders where they were, the agents of the node 2 read again.
	waitFor(t, "every partition to be in sync again", 240*time.Second, func() bool {
		ok, _ := b.settled(false)
		return ok
	})
	{
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		res, err := b.adm.ElectLeaders(ctx, kadm.ElectPreferredReplica, nil)
		cancel()
		t.Logf("fact: the preferred leaders asked back after the pause: %d topics, error %v", len(res), err)
	}
	waitFor(t, "the preferred leaders to be elected", 120*time.Second, func() bool {
		ok, _ := b.settled(true)
		return ok
	})
	{
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		b.adm.DeleteTopics(ctx, "kc-mute")
		cancel()
	}
	for _, c := range []string{"prom", "jol"} {
		waitFor(t, "the agent of the broker 2 to be read again in "+c, 240*time.Second, func() bool {
			for _, it := range r.agents(c).Brokers.Items {
				if it.Name == "2" && it.OK && it.OKAt > tBack.UnixMilli() {
					return true
				}
			}
			return false
		})
	}
	t.Logf("fact: the bench is as the phase 2 takes it: every partition in sync with its preferred leader, the agents of the node 2 read again, %v after the pause began", time.Since(t0).Round(time.Second))
}

// --- Kafka, asked without the broker that is paused ------------------------------------------------------------

// colMetadata asks one broker, through the client cl, for the brokers and for the partitions of topics (all the topics when topics is nil,
// none when it is empty), without any cache.
func colMetadata(ctx context.Context, cl kmsg.Requestor, topics []string) (*kmsg.MetadataResponse, error) {
	req := kmsg.NewPtrMetadataRequest()
	if topics != nil {
		req.Topics = []kmsg.MetadataRequestTopic{}
	}
	for _, name := range topics {
		rt := kmsg.NewMetadataRequestTopic()
		rt.Topic = kmsg.StringPtr(name)
		req.Topics = append(req.Topics, rt)
	}
	return req.RequestWith(ctx, cl)
}

// aliveAsSeenBy1 lists the brokers that the broker 1 says are alive (fenced ones are left out), asked by a client whose only seed is
// the node 1, so that the node that is paused is never the one that is asked.
func (b *colBench) aliveAsSeenBy1() ([]int32, error) {
	fresh, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext)), kgo.ClientID("recette-collect-alive"))
	if err != nil {
		return nil, err
	}
	defer fresh.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := colMetadata(ctx, fresh, []string{})
	if err != nil {
		return nil, err
	}
	var ids []int32
	for _, br := range resp.Brokers {
		ids = append(ids, br.NodeID)
	}
	return ids, nil
}

// settled says whether every partition of the cluster has a leader and all its replicas in sync, and, when preferred is set, whether
// the leader is the first of its replicas. The text says the first that is not.
func (b *colBench) settled(preferred bool) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := colMetadata(ctx, b.cl, nil)
	if err != nil {
		return false, err.Error()
	}
	for _, tp := range resp.Topics {
		for _, p := range tp.Partitions {
			name := ""
			if tp.Topic != nil {
				name = *tp.Topic
			}
			switch {
			case p.Leader < 0 || len(p.ISR) != len(p.Replicas):
				return false, fmt.Sprintf("%s/%d leader %d, in sync %v of %v", name, p.Partition, p.Leader, p.ISR, p.Replicas)
			case preferred && p.Leader != p.Replicas[0]:
				return false, fmt.Sprintf("%s/%d led by %d, preferred %d", name, p.Partition, p.Leader, p.Replicas[0])
			}
		}
	}
	return true, ""
}

// createAssigned creates a topic whose partition p is on the brokers replicas[p], the first of them being its preferred leader.
func (b *colBench) createAssigned(topic string, replicas [][]int32) {
	t := b.t
	t.Helper()
	req := kmsg.NewPtrCreateTopicsRequest()
	req.TimeoutMillis = 30000
	rt := kmsg.NewCreateTopicsRequestTopic()
	rt.Topic, rt.NumPartitions, rt.ReplicationFactor = topic, -1, -1
	for p, rs := range replicas {
		ra := kmsg.NewCreateTopicsRequestTopicReplicaAssignment()
		ra.Partition, ra.Replicas = int32(p), rs
		rt.ReplicaAssignment = append(rt.ReplicaAssignment, ra)
	}
	req.Topics = append(req.Topics, rt)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	resp, err := req.RequestWith(ctx, b.cl)
	if err != nil {
		t.Fatalf("create %s: %v", topic, err)
	}
	for _, rt := range resp.Topics {
		if err := kerr.ErrorForCode(rt.ErrorCode); err != nil {
			t.Fatalf("create %s: %v", topic, err)
		}
	}
}
