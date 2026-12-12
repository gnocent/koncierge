package diag

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// corrInput: brokers 1 to 3 (3 on machine m3), root = broker 3 lost. "orders" has a copy on 3, "other" has none;
// __consumer_offsets has 2 partitions, the second with a copy on 3. The groups are found by their partition.
func corrInput(t *testing.T, withOffsets bool) (Input, Issue, [2]string) {
	t.Helper()
	topics := []source.Topic{
		{Name: "orders", Partitions: []source.Partition{{Replicas: []int32{1, 3}, ISR: []int32{1}, Leader: 1}}},
		{Name: "other", Partitions: []source.Partition{{Replicas: []int32{1, 2}, ISR: []int32{1, 2}, Leader: 1}}},
	}
	if withOffsets {
		topics = append(topics, source.Topic{Name: source.OffsetsTopic, Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2}, Leader: 1}, {ID: 1, Replicas: []int32{1, 3}, Leader: 1}}})
	}
	slices.SortFunc(topics, func(a, b source.Topic) int { return strings.Compare(a.Name, b.Name) }) // the reading holds them sorted
	var by [2]string
	for i := 0; by[0] == "" || by[1] == ""; i++ {
		g := fmt.Sprintf("café-é-%d", i)
		if p := source.OffsetsPartition(g, 2); by[p] == "" {
			by[p] = g
		}
	}
	in := Input{Topology: &source.Topology{Brokers: []source.Broker{{ID: 1, Host: "m1"}, {ID: 2, Host: "m2"}}, Topics: topics}, Known: map[int32]source.Broker{3: {ID: 3, Host: "m3"}}}
	return in, Issue{Kind: KindBrokerLost, Focus: Focus{Brokers: []int32{3}}}, by
}

func TestTouchOfGroupsByTheCopiesAndTheOffsetsPartition(t *testing.T) {
	in, root, by := corrInput(t, true)
	in.Lags = []GroupLag{{Group: "on-orders", Topic: "orders"}, {Group: "on-other", Topic: "other"}, {Group: by[0], Topic: "other"}}
	iss := Issue{Kind: KindGrowingLag, Total: 4, Objects: []string{"on-orders", "on-other", by[0], by[1]}}
	// on-orders: copy on 3 ; by[1]: its coordinator partition has a copy on 3 (the leader has moved: found by the copies).
	got := in.TouchOf(root, iss, nil)
	if !got.Complete || got.Of != 4 || got.Touch != 2 || got.All() {
		t.Errorf("%+v", got)
	}
	if got := in.TouchOf(root, Issue{Kind: KindGrowingLag, Total: 1, Objects: []string{by[1]}}, nil); !got.All() {
		t.Errorf("non-ASCII group by its partition of offsets: %+v", got)
	}
}

func TestTouchOfWithoutTheOffsetsTopicTheCriterionIsLeftOut(t *testing.T) {
	in, root, by := corrInput(t, false)
	if got := in.TouchOf(root, Issue{Kind: KindGroupEmptied, Total: 1, Objects: []string{by[1]}}, nil); got.Touch != 0 || !got.Complete {
		t.Errorf("%+v", got)
	}
}

func TestTouchOfIncompleteNamesProveNothing(t *testing.T) {
	in, root, _ := corrInput(t, true)
	in.Lags = []GroupLag{{Group: "g", Topic: "orders"}}
	for _, iss := range []Issue{{Kind: KindGrowingLag, Total: 60, Objects: []string{"g"}}, {Kind: KindGrowingLag, Total: 1}} {
		if got := in.TouchOf(root, iss, nil); got.Complete || got.All() {
			t.Errorf("%+v", got)
		}
	}
}

func TestTouchOfTopicsAgentsMachinesConnectorsAndRules(t *testing.T) {
	in, root, _ := corrInput(t, true)
	cases := []struct {
		name string
		iss  Issue
		want int
	}{
		{"topics", Issue{Kind: KindProducerSilent, Total: 2, Objects: []string{"orders", "other"}}, 1},
		{"agents", Issue{Kind: KindAgentSilent, Total: 2, Objects: []string{"2", "3"}}, 1},
		{"machines", Issue{Kind: KindHostAgentSilent, Total: 2, Objects: []string{"m2", "m3"}}, 1},
		{"connector", Issue{Kind: KindConnectorFailed, Total: 2, Objects: []string{"a", "b"}}, 1},
		{"rule on brokers", Issue{Kind: KindRuleCrossed, Rule: &RuleInfo{Metric: "broker.cpu"}, Total: 2, Objects: []string{"1", "3"}}, 1},
		{"rule on hosts", Issue{Kind: KindRuleCrossed, Rule: &RuleInfo{Metric: "host.disk"}, Total: 2, Objects: []string{"m3:/data", "m1:/data"}}, 1},
		{"rule on topics", Issue{Kind: KindRuleCrossed, Rule: &RuleInfo{Metric: "topic.bytes"}, Total: 1, Objects: []string{"orders"}}, 1},
		{"kind never linked", Issue{Kind: KindDiskFull, Total: 1, Objects: []string{"3"}}, 0},
	}
	for _, c := range cases {
		if got := in.TouchOf(root, c.iss, map[string][]string{"a": {"orders"}, "b": {"other"}}); got.Touch != c.want || !got.Complete {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if got := in.TouchOf(root, Issue{Kind: KindConnectorFailed, Total: 1, Objects: []string{"unknown"}}, nil); got.Touch != 0 {
		t.Errorf("a connector with no known topic: %+v", got)
	}
}

func TestCorrelateTakesTheRootTheMostObjectsTouchThenTheOldest(t *testing.T) {
	in, root3, _ := corrInput(t, true)
	root3.ID, root3.Since = "broker_lost:3", 200
	old := Issue{ID: "machine_lost:m1", Kind: KindMachineLost, Since: 100, Focus: Focus{Brokers: []int32{1}}}
	issues := []Issue{
		root3, old,
		{ID: "producer_silent", Kind: KindProducerSilent, Total: 1, Objects: []string{"orders"}}, // 3 and 1 touch: tie, the oldest
		{ID: "agents", Kind: KindAgentSilent, Total: 2, Objects: []string{"2", "3"}},             // only 3 touches
		{ID: "other", Kind: KindProducerSilent, Total: 1, Objects: []string{"nothing"}},          // no topic: no link
		{ID: "disk", Kind: KindDiskFull, Total: 1, Objects: []string{"3"}},                       // never linked
	}
	in.Correlate(issues, nil)
	got := map[string]string{}
	for _, iss := range issues {
		if iss.Link != nil {
			got[iss.ID] = iss.Link.Root
		}
	}
	if len(got) != 2 || got["producer_silent"] != "machine_lost:m1" || got["agents"] != "broker_lost:3" || issues[3].Link.Touch != 1 || issues[3].Link.Of != 2 {
		t.Errorf("%v", got)
	}
	none := []Issue{{ID: "p", Kind: KindProducerSilent, Total: 1, Objects: []string{"orders"}}}
	in.Correlate(none, nil)
	if none[0].Link != nil {
		t.Error("no root, no link")
	}
}

// WithLinked lists on a root the problems linked to it, copies only when there is a link, and leaves the problems as they were.
func TestWithLinkedListsWhatIsLinked(t *testing.T) {
	root := Issue{ID: "rack_lost:a", Kind: KindRackLost}
	lag := Issue{ID: "growing_lag", Kind: KindGrowingLag, Link: &LinkTo{Root: "rack_lost:a", Touching: Touching{Touch: 2, Of: 3}}}
	items := []Issue{root, lag}
	got := WithLinked(items)
	if len(got[0].Linked) != 1 || got[0].Linked[0] != (LinkedIssue{ID: "growing_lag", Touch: 2, Of: 3}) || items[0].Linked != nil {
		t.Errorf("linked: %+v, original %+v", got[0].Linked, items[0].Linked)
	}
	if none := []Issue{root}; len(WithLinked(none)[0].Linked) != 0 {
		t.Error("no link, a list")
	}
}

// group_coordinator_lost: each group is judged on its own coordinator, not on the brokers the whole problem names; an unknown
// coordinator does not touch.
func TestTouchOfCoordinatorLostJudgesEachGroupOnItsOwnCoordinator(t *testing.T) {
	in, root, _ := corrInput(t, true)
	in.CoordLost = []CoordLost{{Group: "a", Broker: 3}, {Group: "b", Broker: 1}, {Group: "c", Broker: -1}}
	iss := Issue{Kind: KindGroupCoordinatorLost, Total: 3, Objects: []string{"a", "b", "c"}, Focus: Focus{Brokers: []int32{1, 3}}}
	got := in.TouchOf(root, iss, nil)
	if got.Touch != 1 || got.Of != 3 || got.All() {
		t.Errorf("only a is coordinated by the root: %+v", got)
	}
}

// Names missing: the link is still there, from the names known, but nothing proves that all touch, so nothing is held.
func TestTouchOfIncompleteNamesStillSayTheLink(t *testing.T) {
	in, root, _ := corrInput(t, true)
	in.Lags = []GroupLag{{Group: "g", Topic: "orders"}}
	got := in.TouchOf(root, Issue{Kind: KindGrowingLag, Total: 60, Objects: []string{"g"}}, nil)
	if got.Complete || got.All() || got.Of != 60 || got.Touch > 1 {
		t.Errorf("%+v", got)
	}
}

// coordinatorMeetsLinear is the walk of CoordLost that the table of passIndex replaced: the first line of the group answers.
func coordinatorMeetsLinear(lost []CoordLost, group string, rb map[int32]bool) bool {
	for _, l := range lost {
		if l.Group == group {
			return l.Broker >= 0 && rb[l.Broker]
		}
	}
	return false
}

func TestCoordinatorTableEqualsTheLinearWalk(t *testing.T) {
	lost := []CoordLost{{Group: "a", Broker: 3}, {Group: "b", Broker: 1}, {Group: "c", Broker: -1}, {Group: "a", Broker: 1}, {Group: "d", Broker: 0}}
	px := Input{CoordLost: lost}.passIndex()
	for _, rb := range []map[int32]bool{{}, {1: true}, {3: true}, {0: true, 1: true}} {
		for _, g := range []string{"a", "b", "c", "d", "absent"} {
			b, known := px.coordinator(g)
			if got, want := known && b >= 0 && rb[b], coordinatorMeetsLinear(lost, g, rb); got != want {
				t.Errorf("group %s roots %v: table %v, walk %v", g, rb, got, want)
			}
		}
	}
}
