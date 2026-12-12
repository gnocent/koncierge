package clusters

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"koncierge/internal/rules"
)

func TestPeerReferencesAreTheMedianOfTheOtherBrokersOfTheRack(t *testing.T) {
	// A rack of four (5 to 8) and a rack of two (9, 10) in a cluster of ten brokers.
	rack := map[int32]string{1: "a", 2: "a", 3: "a", 4: "a", 5: "b", 6: "b", 7: "b", 8: "b", 9: "c", 10: "c"}
	size := map[string]int{"a": 4, "b": 4, "c": 2}
	values := map[int32]float64{1: 50, 2: 52, 3: 51, 4: 53, 5: 60, 6: 61, 7: 142, 8: 62, 9: 10, 10: 400}
	refs := peerReferences(values, rack, size)
	// Broker 7: the others of its rack (5, 6, 8) are at 60, 61, 62: a median of 61, a change of +133 %.
	if refs[7] != 61 {
		t.Fatalf("the reference of 7: %v", refs[7])
	}
	r, err := rules.Compile(rules.Spec{Name: "p99-rack", Metric: "broker.produce_p99_ms", Op: ">", Value: ptr(80.0), Vs: "peers", Floor: ptr(20.0)})
	if err != nil {
		t.Fatal(err)
	}
	ref := refs[7]
	if c, ok := r.Change(142, &ref); !ok || math.Abs(c-132.79) > 0.01 || !r.CrossedRef(142, &ref) {
		t.Errorf("change %v %v", c, ok)
	}
	// A rack of two: the other brokers of the cluster, ten here minus the broker.
	if want := median([]float64{50, 52, 51, 53, 60, 61, 142, 62, 400}); refs[9] != want {
		t.Errorf("the reference of 9 (fallback): %v, want %v", refs[9], want)
	}
	// A broker without a rack goes with the whole cluster too.
	refs = peerReferences(map[int32]float64{1: 1, 2: 2, 3: 3}, map[int32]string{}, map[string]int{})
	if refs[1] != 2.5 || refs[2] != 2 || refs[3] != 1.5 {
		t.Errorf("no rack: %v", refs)
	}
	// One other broker measured: no reference. The floor is the median's: 0.01 under 20 says nothing.
	if refs := peerReferences(map[int32]float64{1: 1, 2: 2}, map[int32]string{}, nil); len(refs) != 0 {
		t.Errorf("a single other broker: %v", refs)
	}
	low := 10.0
	if _, ok := r.Change(142, &low); ok {
		t.Error("a median under the floor still gives a change")
	}
	// An even number of peers: the mean of the two in the middle.
	if m := median([]float64{1, 2, 3, 10}); m != 2.5 {
		t.Error(m)
	}
}

func TestPeersIsRefusedOutOfTheScopeOfTheBrokers(t *testing.T) {
	for _, m := range []string{"host.cpu_busy", "group.lag_messages", "topic.bytes"} {
		_, err := rules.Compile(rules.Spec{Name: "x", Metric: m, Op: ">", Value: ptr(10.0), Vs: "peers"})
		fe, ok := err.(*rules.FieldError)
		if !ok || fe.Field != "vs" || fe.Code != "peers_scope" {
			t.Errorf("%s: %v", m, err)
		}
	}
}

const peersAgentsYAML = agentsYAML + `alerts:
  rules:
    - {name: idle-vs-rack, metric: broker.request_handler_idle, op: "<", value: -50, vs: peers, floor: 0.2}
    - {name: idle-b1-vs-rack, metric: broker.request_handler_idle, op: "<", value: -50, vs: peers, floor: 0.2, brokers: [1]}
`

// Broker 4 has its threads saturated while the others of its rack are idle: it is a problem against its
// rack, and a rule that judges broker 1 only does not see it, whatever the brokers it compares with.
func TestPeersRuleAgainstTheRackFindsTheBrokerThatDiffers(t *testing.T) {
	r := rigRules(t, peersAgentsYAML)
	r.runAgents(3)
	iss, ok := r.ruleIssueOf("idle-vs-rack")
	if !ok || len(iss.Items) != 1 || iss.Items[0].Name != "4" {
		t.Fatalf("%+v %v", iss, ok)
	}
	if _, ok := r.ruleIssueOf("idle-b1-vs-rack"); ok {
		t.Error("broker 1 is not saturated")
	}
}

// The replay of a rule against the rack reads the series of the whole rack and finds the broker that differed
// all along; a rule that judges broker 1 only finds nothing, since broker 1 is like its peers.
func TestReplayPeersFindsTheBrokerThatDifferedAllAlong(t *testing.T) {
	r := rigRules(t, peersAgentsYAML)
	for range 130 {
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.Flush(r.ctx)
	got := r.replayed()
	rep := got["idle-vs-rack"].Replay
	if rep.State != replayOK || rep.Count != 1 || len(rep.Episodes) != 1 || rep.Episodes[0].Top != "4" || rep.Episodes[0].Objects != 1 {
		t.Fatalf("%+v", rep)
	}
	if w := rep.Episodes[0].Worst; w == nil || *w > -50 {
		t.Errorf("the variation: %v", w)
	}
	if one := got["idle-b1-vs-rack"].Replay; one.State != replayOK || one.Count != 0 {
		t.Errorf("broker 1: %+v", one)
	}
}

func TestPeersOfALoadedRackAreTheSameAsEachOther(t *testing.T) {
	rack := map[int32]string{5: "b", 6: "b", 7: "b", 8: "b"}
	refs := peerReferences(map[int32]float64{5: 142, 6: 140, 7: 143, 8: 141}, rack, map[string]int{"b": 4})
	r, _ := rules.Compile(rules.Spec{Name: "x", Metric: "broker.produce_p99_ms", Op: ">", Value: ptr(80.0), Vs: "peers"})
	for id, v := range map[int32]float64{5: 142, 6: 140, 7: 143, 8: 141} {
		ref := refs[id]
		if r.CrossedRef(v, &ref) {
			t.Errorf("broker %d crosses against a rack that is loaded as much", id)
		}
	}
}

// The replay of a draft carries the curve of the object that stayed in the problem the most, from the same calculation as the
// episodes: broker 4 and its idle time, in the unit of the rule (the variation in % for a rule against the rack).
func TestReplayTopCurveIsThatOfTheMostTouchedObject(t *testing.T) {
	r := rigRules(t, peersAgentsYAML)
	for range 130 {
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.Flush(r.ctx)
	for name, body := range map[string]map[string]any{
		"relative": {"metric": "broker.request_handler_idle", "op": "<", "value": -50, "vs": "peers", "floor": 0.2},
		"absolute": {"metric": "broker.request_handler_idle", "op": "<", "value": 0.3},
	} {
		status, b := r.post("/api/v1/clusters/demo/rules/replay", body)
		for i := 0; i < 500 && status == 200 && strings.Contains(string(b), `"pending"`); i++ {
			time.Sleep(20 * time.Millisecond)
			status, b = r.post("/api/v1/clusters/demo/rules/replay", body)
		}
		var out replayOut
		if err := json.Unmarshal(b, &out); err != nil || status != 200 || out.Top == nil {
			t.Fatalf("%s: %d %s", name, status, b)
		}
		top := out.Top
		if top.Object != "4" || len(top.Points) < 20 || len(top.Points) > 4320 || len(top.Episodes) != 1 || !top.Episodes[0].Open {
			t.Errorf("%s: %+v", name, top)
		}
		if (name == "relative") != (top.Unit == "%") {
			t.Errorf("%s: unit %q", name, top.Unit)
		}
		last := top.Points[len(top.Points)-1][1]
		if name == "relative" && last > -50 || name == "absolute" && last > 0.3 {
			t.Errorf("%s: the last value of the curve is %v", name, last)
		}
	}
	// The lists of the rules do not carry it.
	for _, it := range r.rulesNow() {
		if it.Replay != nil && it.Replay.Top != nil {
			t.Errorf("%s: a curve in the list", it.Name)
		}
	}
}
