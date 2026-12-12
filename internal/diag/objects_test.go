package diag

import (
	"encoding/json"
	"fmt"
	"testing"

	"koncierge/internal/source"
)

// sixtyWithoutPosition: 60 groups without position on "orders", and a broker 9 that was seen and is gone when lost is set.
func sixtyWithoutPosition(lost bool) Input {
	in := Input{Topology: &source.Topology{Brokers: []source.Broker{{ID: 1}}, Topics: []source.Topic{{Name: "orders", Partitions: []source.Partition{{Replicas: []int32{1}, ISR: []int32{1}, Leader: 1}}}}}}
	in.Known = map[int32]source.Broker{1: {ID: 1}}
	if lost {
		in.Known[9] = source.Broker{ID: 9}
		in.Topology.Topics[0].Partitions[0].Replicas = []int32{1, 9}
	}
	for i := range 60 {
		name := fmt.Sprintf("g%02d", i)
		in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: name, Type: "classic", ProtocolType: "consumer", State: "Stable",
			Members: []source.Member{{ID: "m", Assigned: map[string][]int32{"orders": {0}}}}})
		in.NoPosition = append(in.NoPosition, NoPosition{Group: name, Topic: "orders", Since: 1000, Written: true})
	}
	return in
}

// With a root problem the issue keeps all its 60 names while Items stops at maxItems; without one it keeps none; the
// answer is the same either way.
func TestObjectsAreKeptOnlyWithARoot(t *testing.T) {
	with := Issues(sixtyWithoutPosition(true))
	if byKind(with, KindBrokerLost) == nil {
		t.Fatalf("no root in the test: %d issues", len(with))
	}
	iss := byKind(with, KindGroupNoPosition)
	if iss == nil || len(iss.Objects) != 60 || len(iss.Items) != maxItems || iss.Total != 60 || iss.Objects[0] != "g00" || iss.Objects[59] != "g59" {
		t.Fatalf("%d objects, %d items, total %d", len(iss.Objects), len(iss.Items), iss.Total)
	}
	without := byKind(Issues(sixtyWithoutPosition(false)), KindGroupNoPosition)
	if without == nil || len(without.Objects) != 0 || without.Total != 60 {
		t.Fatalf("without: %v", without != nil)
	}
	a, _ := json.Marshal(iss)
	b, _ := json.Marshal(without)
	if string(a) != string(b) {
		t.Errorf("the JSON changes with the objects kept:\n%s\n%s", a, b)
	}
}

// The groups kinds of the first step keep their names: the ones of the retards, the retention, the emptied and the rebalances.
func TestObjectsOfTheGroupKinds(t *testing.T) {
	in := Input{KeepObjects: true}
	items := []Item{{Name: "b"}, {Name: "a"}}
	if got := in.objectsOf(items); len(got) != 2 || got[0] != "a" || got[1] != "b" || items[0].Name != "b" {
		t.Errorf("%v %v", got, items)
	}
	if got := (Input{}).objectsOf(items); got != nil {
		t.Errorf("%v", got)
	}
}

// The stuck groups, the silent topics and the silent agents keep all their names with a root, none without.
func TestObjectsOfStuckSilentAndAgents(t *testing.T) {
	found := map[string]stuck{}
	var topics []SilentTopic
	var agents []SilentAgent
	for i := range 60 {
		found[fmt.Sprintf("g%02d", i)] = stuck{stalled: 1, of: 1, since: 5}
		topics = append(topics, SilentTopic{Topic: fmt.Sprintf("t%02d", 59-i), LastWrite: 1000, Silence: 10})
		agents = append(agents, SilentAgent{Name: fmt.Sprintf("h%02d", 59-i), Since: 1})
	}
	for _, keep := range []bool{true, false} {
		in := Input{KeepObjects: keep, Silent: topics, SilentAt: 5000}
		want := 0
		if keep {
			want = 60
		}
		st, _ := stuckIssue(in, found)
		pr, _ := producerSilentIssue(in)
		ag, _ := silentIssue(KindHostAgentSilent, agents, keep)
		for _, iss := range []Issue{st, pr, ag} {
			if len(iss.Objects) != want || iss.Total != 60 || len(iss.Items) != maxItems {
				t.Errorf("%s keep=%v: %d objects, total %d, %d items", iss.Kind, keep, len(iss.Objects), iss.Total, len(iss.Items))
			}
			if keep && (iss.Objects[0][1:] != "00" || iss.Objects[59][1:] != "59") {
				t.Errorf("%s: not sorted: %v", iss.Kind, iss.Objects[:2])
			}
		}
	}
}
