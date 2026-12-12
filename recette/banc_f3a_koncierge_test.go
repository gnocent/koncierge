//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/placement"
	"koncierge/internal/store"
)

// The v33, lot F3a, step 38 (bench part): the demotion of the leaders of a broker and their return, played by the code of Koncierge
// (preview, then execution, through the API) on the three-node cluster of step 0a (kc-f3a-1 to kc-f3a-3), in 3.9.2 and in 4.4.0
// (KC_KAFKA_IMAGE). 66 partitions, a few records each, no load. Four cycles:
//  1. away [1], then node 1 stopped and started, then the return: no byte copied, no leader left on 1, the order of before for every
//     partition, including the ones of a topic that breaks the rack rule (nodes 1 and 2 in rack a, node 3 in rack b);
//  2. away [1,2] (partitions with no replica outside are left and counted), node 2 stopped: the return is blocked, "ready only" gives
//     back what is ready (old first 1) and keeps the rest; node 2 started, the rest is given back;
//  3. away [1] previewed, node 3 stopped before the execution: the partitions that were to lead on 3 are left, counted, not sent.
//
// The right to elect refused is not played: the bench has no authorizer (it would need SASL users and ACLs).
const f3aKC = "f3a"

func f3aKey(topic string, p int32) string { return topic + "/" + strconv.Itoa(int(p)) }

// f3aTopic creates a topic with the replicas given for each partition.
func f3aTopic(t *testing.T, cl *kgo.Client, name string, minISR string, assign [][]int32) {
	t.Helper()
	req := kmsg.NewPtrCreateTopicsRequest()
	tp := kmsg.NewCreateTopicsRequestTopic()
	tp.Topic, tp.NumPartitions, tp.ReplicationFactor = name, -1, -1
	for i, r := range assign {
		a := kmsg.NewCreateTopicsRequestTopicReplicaAssignment()
		a.Partition, a.Replicas = int32(i), r
		tp.ReplicaAssignment = append(tp.ReplicaAssignment, a)
	}
	c := kmsg.NewCreateTopicsRequestTopicConfig()
	c.Name, c.Value = "min.insync.replicas", &minISR
	tp.Configs = append(tp.Configs, c)
	req.Topics = append(req.Topics, tp)
	resp, err := req.RequestWith(context.Background(), cl)
	if err != nil || resp.Topics[0].ErrorCode != 0 {
		t.Fatalf("create %s: %v %+v", name, err, resp)
	}
}

func f3aSnap(t *testing.T, adm *kadm.Client) map[string]f3aPart {
	t.Helper()
	out := map[string]f3aPart{}
	for _, p := range f3aRead(t, adm, "f3a-a", "f3a-rf2") {
		out[f3aKey(p.topic, p.p)] = p
	}
	return out
}

func f3aSizesAll(t *testing.T, adm *kadm.Client) map[string]map[int32]int64 {
	t.Helper()
	out := map[string]map[int32]int64{}
	for _, tp := range []string{"f3a-a", "f3a-rf2"} {
		s, future := f3aSizes(t, adm, tp)
		if future != 0 {
			t.Errorf("%s: %d future replicas (a copy)", tp, future)
		}
		out[tp] = s
	}
	return out
}

type f3aKCPlan struct {
	plan actionPlan
	body action
	view struct {
		Partitions int              `json:"partitions"`
		Elected    int              `json:"elected"`
		Moves      []placement.Move `json:"moves"`
	}
}

func (p f3aKCPlan) warn(code string) string {
	for _, n := range p.plan.Warnings {
		if n.Code == code {
			return n.Detail
		}
	}
	return ""
}

func (p f3aKCPlan) blocker(code string) string {
	for _, n := range p.plan.Blockers {
		if n.Code == code {
			return n.Detail
		}
	}
	return ""
}

func f3aPlanKC(c *client, body action) f3aKCPlan {
	c.t.Helper()
	p := f3aKCPlan{plan: asgPlan(c, f3aKC, body), body: body}
	if len(p.plan.After) > 0 {
		json.Unmarshal(p.plan.After, &p.view)
	}
	return p
}

// f3aExecKC runs a plan that nothing blocks and gives the job.
func f3aExecKC(c *client, p f3aKCPlan) (int64, string) {
	c.t.Helper()
	if len(p.plan.Blockers) != 0 {
		c.t.Fatalf("%v is blocked: %+v", p.body["kind"], p.plan.Blockers)
	}
	body := action{"fingerprint": p.plan.Fingerprint}
	if p.plan.Confirm != "" {
		body["confirm"] = p.plan.Confirm
	}
	for k, v := range p.body {
		body[k] = v
	}
	status, raw := c.do("POST", "/api/v1/clusters/"+f3aKC+"/actions/execute", body)
	if status != 200 {
		c.t.Fatalf("execute %v: %d %s", p.body["kind"], status, raw)
	}
	var res struct {
		Result struct {
			Job int64 `json:"job"`
		} `json:"result"`
	}
	json.Unmarshal(raw, &res)
	if res.Result.Job == 0 {
		c.t.Fatalf("no job: %s", raw)
	}
	return res.Result.Job, string(raw)
}

func f3aJobKC(c *client, id int64) (store.MoveJob, []store.MoveItem) {
	c.t.Helper()
	var out struct {
		Job   store.MoveJob `json:"job"`
		Items []struct {
			store.MoveItem
		} `json:"items"`
	}
	if c.get(fmt.Sprintf("/api/v1/clusters/%s/moves/%d?limit=200", f3aKC, id), &out) != 200 {
		c.t.Fatalf("job %d unknown", id)
	}
	var items []store.MoveItem
	for _, it := range out.Items {
		items = append(items, it.MoveItem)
	}
	return out.Job, items
}

func f3aWaitJob(c *client, id int64) store.MoveJob {
	c.t.Helper()
	var j store.MoveJob
	waitFor(c.t, "the end of the job", 3*time.Minute, func() bool { j, _ = f3aJobKC(c, id); return !j.Active() })
	return j
}

// f3aFresh waits for two captures of Koncierge, the second one surely taken after the call.
func f3aFresh(c *client) {
	c.t.Helper()
	var last int64
	changes := 0
	waitFor(c.t, "two new captures", 90*time.Second, func() bool {
		var s struct {
			At int64 `json:"at"`
		}
		if c.get("/api/v1/clusters/"+f3aKC+"/summary", &s) != 200 {
			return false
		}
		if last != 0 && s.At != last {
			changes++
		}
		last = s.At
		return changes >= 2
	})
}

func f3aStart(t *testing.T, id int) {
	t.Helper()
	if out, err := exec.Command("docker", "start", f3aName(id)).CombinedOutput(); err != nil {
		t.Fatalf("start %d: %v %s", id, err, out)
	}
}

// f3aLeaders counts the leaders of each broker.
func f3aLeaderCounts(snap map[string]f3aPart) map[int32]int {
	out := map[int32]int{}
	for _, p := range snap {
		out[p.leader]++
	}
	return out
}

// f3aWaitSnap waits until cond holds on the partitions as Kafka says them, and gives them.
func f3aWaitSnap(t *testing.T, adm *kadm.Client, what string, cond func(map[string]f3aPart) bool) map[string]f3aPart {
	t.Helper()
	var s map[string]f3aPart
	waitFor(t, what, 90*time.Second, func() bool { s = f3aSnap(t, adm); return cond(s) })
	return s
}

// f3aWaitDown waits until no partition has the node in its ISR (Metadata may list a stopped broker for a long while).
func f3aWaitDown(t *testing.T, adm *kadm.Client, id int32) {
	t.Helper()
	f3aWaitSnap(t, adm, fmt.Sprintf("node %d out of every ISR", id), func(m map[string]f3aPart) bool {
		for _, p := range m {
			if slices.Contains(p.isr, id) || p.leader < 0 {
				return false
			}
		}
		return true
	})
}

// f3aBack starts a node again and waits until every ISR is whole (Metadata lists brokers in a way that does not tell when one is back).
func f3aBack(t *testing.T, adm *kadm.Client, id int) {
	t.Helper()
	f3aStart(t, id)
	f3aWaitSnap(t, adm, fmt.Sprintf("node %d back in every ISR", id), func(m map[string]f3aPart) bool {
		for _, p := range m {
			if p.leader < 0 || len(p.isr) < len(p.replicas) {
				return false
			}
		}
		return len(m) == 66
	})
}

func f3aSameSet(a, b []int32) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

func TestF3aDemotionThroughKoncierge(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	f3aRacks = map[int]string{1: "a", 2: "a", 3: "b"}
	t.Cleanup(func() { f3aRacks = nil })
	f3aSetup(t)
	for id := 1; id <= 3; id++ {
		f3aRun(t, id, image, false)
	}
	cl, adm := f3aClients(t)
	f3aWaitBrokers(t, adm, 3)
	ctx := context.Background()
	if bm, err := adm.BrokerMetadata(ctx); err == nil {
		for _, b := range bm.Brokers {
			r := ""
			if b.Rack != nil {
				r = *b.Rack
			}
			t.Logf("fact: node %d rack %q", b.NodeID, r)
			if want := f3aRacks[int(b.NodeID)]; r != want {
				t.Fatalf("node %d has rack %q, want %q", b.NodeID, r, want)
			}
		}
	}
	perms := [][]int32{{1, 2, 3}, {1, 3, 2}, {2, 1, 3}, {2, 3, 1}, {3, 1, 2}, {3, 2, 1}}
	var a [][]int32
	for i := 0; i < 60; i++ {
		a = append(a, perms[i%6])
	}
	f3aTopic(t, cl, "f3a-a", "2", a)
	// Replicas on nodes 1 and 2 (the same rack) break the rule of racks from the start.
	f3aTopic(t, cl, "f3a-rf2", "1", [][]int32{{1, 2}, {2, 1}, {1, 2}, {2, 1}, {1, 3}, {3, 2}})
	f3aWaitSnap(t, adm, "the 66 partitions are listed", func(m map[string]f3aPart) bool { return len(m) == 66 })
	if !f3aWhole(t, adm, 90*time.Second, "f3a-a", "f3a-rf2") {
		t.Fatal("the topics are not whole before the records")
	}
	pc, err := kgo.NewClient(kgo.SeedBrokers("localhost:29601", "localhost:29602", "localhost:29603"), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	var recs []*kgo.Record
	for _, tp := range []string{"f3a-a", "f3a-rf2"} {
		n := 60
		if tp == "f3a-rf2" {
			n = 6
		}
		for p := 0; p < n; p++ {
			for i := 0; i < 5; i++ {
				recs = append(recs, &kgo.Record{Topic: tp, Partition: int32(p), Value: make([]byte, 800)})
			}
		}
	}
	// A new client may still hold a metadata older than the leaders: the ones refused are sent again.
	for try := 0; len(recs) > 0; try++ {
		var again []*kgo.Record
		for _, r := range pc.ProduceSync(ctx, recs...) {
			if r.Err != nil {
				again = append(again, &kgo.Record{Topic: r.Record.Topic, Partition: r.Record.Partition, Value: r.Record.Value})
			}
		}
		if len(again) > 0 && try >= 5 {
			t.Fatalf("%d records not produced", len(again))
		}
		recs = again
		time.Sleep(2 * time.Second)
	}
	if !f3aWhole(t, adm, 90*time.Second, "f3a-a", "f3a-rf2") {
		t.Fatal("the topics are not whole")
	}
	before := f3aSnap(t, adm)
	sizes0 := f3aSizesAll(t, adm)
	t.Logf("fact: %d partitions, leaders %v, bytes %v", len(before), f3aLeaderCounts(before), sizes0)

	s := offsKoncierge(t, offsCluster(f3aKC, []string{"localhost:29601", "localhost:29602", "localhost:29603"}, offsFast, asgActions))
	c := s.client()
	waitFor(t, "the first reading", 90*time.Second, func() bool {
		var sum struct{ Counts struct{ Brokers int } }
		return c.get("/api/v1/clusters/"+f3aKC+"/summary", &sum) == 200 && sum.Counts.Brokers == 3
	})
	f3aFresh(c)

	// expect says, from the order of before, which partitions a demotion reorders and which it can only leave.
	expect := func(away ...int32) (reordered, left map[string]bool) {
		reordered, left = map[string]bool{}, map[string]bool{}
		for k, p := range before {
			if !slices.Contains(away, p.replicas[0]) {
				continue
			}
			if slices.ContainsFunc(p.replicas, func(r int32) bool { return !slices.Contains(away, r) }) {
				reordered[k] = true
			} else {
				left[k] = true
			}
		}
		return
	}
	// checkOrder checks the order of a set of partitions against what is wanted.
	checkOrder := func(what string, snap map[string]f3aPart, keys map[string]bool, same bool) {
		t.Helper()
		bad := 0
		for k := range keys {
			if slices.Equal(snap[k].replicas, before[k].replicas) != same {
				bad++
				if bad <= 3 {
					t.Errorf("%s: %s has %v, before %v (same wanted: %v)", what, k, snap[k].replicas, before[k].replicas, same)
				}
			}
		}
		t.Logf("fact: %s: %d partitions checked, %d wrong", what, len(keys), bad)
	}
	allKeys := map[string]bool{}
	for k := range before {
		allKeys[k] = true
	}
	noCopy := func(what string) {
		t.Helper()
		if got := f3aSizesAll(t, adm); !reflect.DeepEqual(got, sizes0) {
			t.Errorf("%s: bytes per broker changed: %v, before %v", what, got, sizes0)
		} else {
			t.Logf("fact: %s: bytes per broker identical, no future replica", what)
		}
	}
	sets := func(snap map[string]f3aPart) {
		for k, p := range snap {
			if !f3aSameSet(p.replicas, before[k].replicas) {
				t.Errorf("%s: set of replicas %v, before %v", k, p.replicas, before[k].replicas)
			}
		}
	}
	// back gives a demotion back (blockers waited for), and checks the order and the leaders of before.
	back := func(what string, job int64, readyOnly bool) {
		t.Helper()
		body := action{"kind": "placement.undo", "job": job}
		if readyOnly {
			body["ready_only"] = true
		}
		var p f3aKCPlan
		waitFor(t, what+": the return is not blocked", 90*time.Second, func() bool {
			p = f3aPlanKC(c, body)
			return len(p.plan.Blockers) == 0
		})
		t.Logf("fact: %s: preview of the return: %d partitions, warnings %+v", what, p.view.Partitions, p.plan.Warnings)
		id, _ := f3aExecKC(c, p)
		if j := f3aWaitJob(c, id); j.State != store.MoveDone {
			t.Fatalf("%s: return job %+v", what, j)
		}
	}

	// ---- cycle 1: away [1], stop and start of node 1, the return ----
	reordered, left := expect(1)
	p1 := f3aPlanKC(c, action{"kind": "placement.leaders", "away": []int32{1}})
	t.Logf("fact: c1 preview: %d reorderings, %d elections, left %q, warnings %+v, blockers %+v", p1.view.Partitions, p1.view.Elected, p1.warn("demote_left"), p1.plan.Warnings, p1.plan.Blockers)
	if p1.view.Partitions != len(reordered) {
		t.Errorf("c1: the preview reorders %d partitions, the cluster has %d with node 1 first and another replica", p1.view.Partitions, len(reordered))
	}
	job1, _ := f3aExecKC(c, p1)
	if j := f3aWaitJob(c, job1); j.State != store.MoveDone {
		t.Fatalf("c1: job %+v", j)
	}
	snap := f3aWaitSnap(t, adm, "no leader left on node 1", func(m map[string]f3aPart) bool { return f3aLeaderCounts(m)[1] == len(left) })
	t.Logf("fact: c1 after the demotion: leaders %v (%d left on node 1 by the plan)", f3aLeaderCounts(snap), len(left))
	sets(snap)
	noCopy("c1 demoted")
	for k := range reordered {
		if snap[k].replicas[0] == 1 || snap[k].leader != snap[k].replicas[0] {
			t.Errorf("c1: %s has %v led by %d", k, snap[k].replicas, snap[k].leader)
		}
	}
	// Node 1 stopped, then started.
	f3aStop(1)
	f3aWaitDown(t, adm, 1)
	f3aBack(t, adm, 1)
	if !f3aWhole(t, adm, 3*time.Minute, "f3a-a", "f3a-rf2") {
		t.Fatal("c1: the ISR is not whole after node 1 is back")
	}
	snap = f3aSnap(t, adm)
	t.Logf("fact: c1 node 1 back: leaders %v (the brokers' own rebalance has not returned them)", f3aLeaderCounts(snap))
	f3aFresh(c)
	back("c1", job1, false)
	snap = f3aWaitSnap(t, adm, "c1 leaders back", func(m map[string]f3aPart) bool { return reflect.DeepEqual(f3aLeaderCounts(m), f3aLeaderCounts(before)) })
	checkOrder("c1 the order of before, every partition", snap, allKeys, true)
	rf2 := map[string]bool{}
	for k := range before {
		if before[k].topic == "f3a-rf2" {
			rf2[k] = true
		}
	}
	checkOrder("c1 the topic that breaks the rack rule", snap, rf2, true)
	for k, p := range snap {
		if p.leader != p.replicas[0] {
			t.Errorf("c1: %s led by %d, first %d", k, p.leader, p.replicas[0])
		}
	}
	noCopy("c1 given back")

	// ---- cycle 2: away [1,2], node 2 stopped, "ready only" ----
	reordered, left = expect(1, 2)
	p2 := f3aPlanKC(c, action{"kind": "placement.leaders", "away": []int32{1, 2}})
	t.Logf("fact: c2 preview: %d reorderings, expected %d, left %q (expected %d), blockers %+v", p2.view.Partitions, len(reordered), p2.warn("demote_left"), len(left), p2.plan.Blockers)
	if p2.view.Partitions != len(reordered) || p2.warn("demote_left") != strconv.Itoa(len(left)) {
		t.Errorf("c2: preview %d reorderings and %q left, expected %d and %d", p2.view.Partitions, p2.warn("demote_left"), len(reordered), len(left))
	}
	job2, _ := f3aExecKC(c, p2)
	if j := f3aWaitJob(c, job2); j.State != store.MoveDone {
		t.Fatalf("c2: job %+v", j)
	}
	snap = f3aWaitSnap(t, adm, "leaders only on node 3 and the left ones", func(m map[string]f3aPart) bool {
		lc := f3aLeaderCounts(m)
		return lc[1]+lc[2] == len(left)
	})
	sets(snap)
	noCopy("c2 demoted")
	for k := range left {
		if !slices.Equal(snap[k].replicas, before[k].replicas) {
			t.Errorf("c2: %s was left and its order changed to %v", k, snap[k].replicas)
		}
	}
	t.Logf("fact: c2 after the demotion: leaders %v, %d partitions left", f3aLeaderCounts(snap), len(left))
	// Kafka ends a reassignment only when every replica of the target is in the ISR: with node 2 stopped, only the partitions
	// without a replica on it can be given back (the others are counted "broker lost" by Koncierge, measured).
	var oldFirst1, oldFirst2, okNow int
	free := map[string]bool{}
	for k := range reordered {
		if before[k].replicas[0] == 1 {
			oldFirst1++
			if !slices.Contains(before[k].replicas, 2) {
				okNow++
				free[k] = true
			}
		} else {
			oldFirst2++
		}
	}
	f3aStop(2)
	f3aWaitDown(t, adm, 2)
	f3aWaitSnap(t, adm, "node 2 out of every ISR", func(m map[string]f3aPart) bool {
		for _, p := range m {
			if slices.Contains(p.isr, 2) {
				return false
			}
		}
		return true
	})
	f3aFresh(c)
	blocked := f3aPlanKC(c, action{"kind": "placement.undo", "job": job2})
	ready := f3aPlanKC(c, action{"kind": "placement.undo", "job": job2, "ready_only": true})
	t.Logf("fact: c2 node 2 stopped: return without ready_only: blockers %+v; with: %d partitions, warnings %+v, blockers %+v (old first 1: %d, old first 2: %d)",
		blocked.plan.Blockers, ready.view.Partitions, ready.plan.Warnings, ready.plan.Blockers, oldFirst1, oldFirst2)
	if blocked.blocker("demoted_not_back") != strconv.Itoa(oldFirst2) {
		t.Errorf("c2: the return should be blocked by demoted_not_back %d, got %+v", oldFirst2, blocked.plan.Blockers)
	}
	if ready.warn("undo_not_ready") != strconv.Itoa(oldFirst2) || ready.view.Partitions != okNow || ready.warn("undo_broker_lost") != strconv.Itoa(oldFirst1-okNow) || len(ready.plan.Blockers) != 0 {
		t.Errorf("c2: ready_only should give back %d and count %d, got %d, %+v, %+v", oldFirst1, oldFirst2, ready.view.Partitions, ready.plan.Warnings, ready.plan.Blockers)
	}
	idr, _ := f3aExecKC(c, ready)
	if j := f3aWaitJob(c, idr); j.State != store.MoveDone {
		t.Fatalf("c2: partial return %+v", j)
	}
	snap = f3aWaitSnap(t, adm, "the ready partitions led again by node 1", func(m map[string]f3aPart) bool {
		for k := range reordered {
			if free[k] && m[k].leader != 1 {
				return false
			}
		}
		return true
	})
	for k := range reordered {
		if free[k] {
			if !slices.Equal(snap[k].replicas, before[k].replicas) {
				t.Errorf("c2: ready %s has %v, before %v", k, snap[k].replicas, before[k].replicas)
			}
		} else if slices.Equal(snap[k].replicas, before[k].replicas) {
			t.Errorf("c2: %s (not ready, or with a replica on the stopped node) was given back", k)
		}
	}
	var away struct {
		Demotions []struct {
			Job  int64 `json:"job"`
			Open int   `json:"open"`
			Held int   `json:"held"`
		} `json:"demotions"`
	}
	c.get("/api/v1/clusters/"+f3aKC+"/leadership-away", &away)
	t.Logf("fact: c2 after the partial return: demotions still open %+v", away.Demotions)
	if len(away.Demotions) == 0 || away.Demotions[0].Job != job2 {
		t.Errorf("c2: the demotion should stay open for the %d not ready: %+v", oldFirst2, away.Demotions)
	}
	f3aBack(t, adm, 2)
	if !f3aWhole(t, adm, 3*time.Minute, "f3a-a", "f3a-rf2") {
		t.Fatal("c2: the ISR is not whole after node 2 is back")
	}
	f3aFresh(c)
	back("c2 rest", job2, true)
	// Only the partitions of the job are elected: the ones left (and led by another broker while node 2 was down) are Kafka's own.
	snap = f3aWaitSnap(t, adm, "c2 leaders of the job back", func(m map[string]f3aPart) bool {
		for k := range reordered {
			if m[k].leader != before[k].leader {
				return false
			}
		}
		return true
	})
	checkOrder("c2 the order of before, every partition", snap, allKeys, true)
	noCopy("c2 given back")

	// ---- cycle 3: the first replica leaves the ISR between the preview and the execution ----
	p3 := f3aPlanKC(c, action{"kind": "placement.leaders", "away": []int32{1}})
	planned := map[string][]int32{}
	toThree := map[string]bool{}
	for _, m := range p3.view.Moves {
		planned[f3aKey(m.Topic, m.Partition)] = m.To
		if m.To[0] == 3 {
			toThree[f3aKey(m.Topic, m.Partition)] = true
		}
	}
	t.Logf("fact: c3 preview: %d reorderings, %d of them to lead on node 3", p3.view.Partitions, len(toThree))
	if len(toThree) == 0 {
		t.Fatal("c3: the preview gives node 3 no first place")
	}
	f3aStop(3)
	f3aWaitDown(t, adm, 3)
	f3aWaitSnap(t, adm, "node 3 out of every ISR", func(m map[string]f3aPart) bool {
		for _, p := range m {
			if slices.Contains(p.isr, 3) {
				return false
			}
		}
		return true
	})
	f3aFresh(c)
	// The preview is stale (the ISR changed and the capture shows it): the execution is refused, nothing is sent.
	body := action{"fingerprint": p3.plan.Fingerprint}
	if p3.plan.Confirm != "" {
		body["confirm"] = p3.plan.Confirm
	}
	for k, v := range p3.body {
		body[k] = v
	}
	status, raw := c.do("POST", "/api/v1/clusters/"+f3aKC+"/actions/execute", body)
	t.Logf("fact: c3 execution of the old preview with node 3 out of the ISR: %d %s", status, raw)
	if status != 409 {
		t.Errorf("c3: the stale preview should be refused (409 plan_stale), got %d", status)
	}
	snap = f3aSnap(t, adm)
	checkOrder("c3 nothing sent by the refused execution", snap, allKeys, true)
	// A new preview gives node 3 no first place: what it would lead is left or goes elsewhere.
	again := f3aPlanKC(c, action{"kind": "placement.leaders", "away": []int32{1}})
	to3 := 0
	for _, m := range again.view.Moves {
		if m.To[0] == 3 {
			to3++
		}
	}
	t.Logf("fact: c3 a new preview: %d reorderings, %d to lead on node 3, left %q, blockers %+v", again.view.Partitions, to3, again.warn("demote_left"), again.plan.Blockers)
	if to3 != 0 {
		t.Errorf("c3: the new preview gives node 3 (out of the ISR) %d first places", to3)
	}
	f3aBack(t, adm, 3)
	noCopy("c3")
}
