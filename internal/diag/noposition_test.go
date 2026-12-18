package diag

import (
	"encoding/json"
	"slices"
	"testing"

	"koncierge/internal/source"
)

// noPositionInput: a group "workers" of two members that hold "orders" and "refunds", the pair that the collector has
// followed past its grace on "orders", whose log rose, and no position of the group on it.
func noPositionInput() Input {
	return Input{
		Topology: &source.Topology{
			Topics: []source.Topic{{Name: "orders", Partitions: make([]source.Partition, 2)}, {Name: "refunds", Partitions: make([]source.Partition, 1)}},
			Groups: []source.Group{{Name: "workers", Type: "classic", ProtocolType: "consumer", State: "Stable", Members: []source.Member{
				{ID: "a", Assigned: map[string][]int32{"orders": {0}, "refunds": {0}}}, {ID: "b", Assigned: map[string][]int32{"orders": {1}}}}}},
		},
		Lags:       []GroupLag{{Group: "workers", Topic: "refunds", Lag: 0}},
		NoPosition: []NoPosition{{Group: "workers", Topic: "orders", Since: 1000, Written: true}},
	}
}

func TestNoPositionIsRaisedForAGroupWithMembersOnAWrittenTopicWithoutPosition(t *testing.T) {
	iss := byKind(Issues(noPositionInput()), KindGroupNoPosition)
	if iss == nil {
		t.Fatal("no group_no_position")
	}
	if iss.Severity != Warn || iss.ID != KindGroupNoPosition || ItemsOf(KindGroupNoPosition) != ItemsGroups || iss.Since != 1000 || iss.Total != 1 {
		t.Errorf("issue: %+v, items of %q", iss, ItemsOf(KindGroupNoPosition))
	}
	if got := iss.Focus.Groups; len(got) != 1 || got[0] != "workers" {
		t.Errorf("focus: %+v", iss.Focus)
	}
	b, _ := json.Marshal(iss.Items[0])
	if want := `{"name":"workers","value":1,"since":1000,"topics":["orders"]}`; string(b) != want {
		t.Errorf("item: %s, want %s", b, want)
	}
}

// Nothing is raised when a position is read on the topic, when the group is a share group, is not described, has no
// member or is of a protocol that has no such position, or when nobody writes to the topic.
func TestNoPositionIsNotRaisedWhenTheGroupOrTheTopicSaysOtherwise(t *testing.T) {
	for name, edit := range map[string]func(*Input){
		"a position":            func(in *Input) { in.Lags = append(in.Lags, GroupLag{Group: "workers", Topic: "orders", Lag: 12}) },
		"a share group":         func(in *Input) { in.Topology.Groups[0].Type = "share" },
		"a group not described": func(in *Input) { in.Topology.Groups[0].Undescribed = true },
		"no member":             func(in *Input) { in.Topology.Groups[0].Members = nil },
		"a streams group":       func(in *Input) { in.Topology.Groups[0].Type = "streams" },
		"a silent topic":        func(in *Input) { in.NoPosition[0].Written = false },
		"a group that is gone":  func(in *Input) { in.Topology.Groups = nil },
		"nothing followed":      func(in *Input) { in.NoPosition = nil },
	} {
		t.Run(name, func(t *testing.T) {
			in := noPositionInput()
			edit(&in)
			if iss := byKind(Issues(in), KindGroupNoPosition); iss != nil {
				t.Errorf("raised: %+v", iss)
			}
		})
	}
	// A group of the consumer protocol is judged as a classic one.
	in := noPositionInput()
	in.Topology.Groups[0].Type = "consumer"
	if byKind(Issues(in), KindGroupNoPosition) == nil {
		t.Error("a group of the consumer protocol is not raised")
	}
}

// Several topics make one item, the oldest pair dates the problem, and the teams that own the group are named.
func TestNoPositionGroupsItsTopicsInOneItem(t *testing.T) {
	in := noPositionInput()
	in.NoPosition = append(in.NoPosition, NoPosition{Group: "workers", Topic: "refunds", Since: 500, Written: true})
	in.Lags = nil
	iss := byKind(Issues(in), KindGroupNoPosition)
	if iss == nil || len(iss.Items) != 1 {
		t.Fatalf("issue: %+v", iss)
	}
	if it := iss.Items[0]; it.Value != 2 || it.Since != 500 || it.Topics == nil || !slices.Equal(*it.Topics, []string{"orders", "refunds"}) || iss.Since != 500 {
		t.Errorf("item: %+v (since %d)", it, iss.Since)
	}
}

// T4.52: while the problem group_no_position is raised for a pair, the page of the group does not say it is
// healthy: its lag cannot be counted on that topic. It says unknown, with the proof no_position; with no problem
// raised, a group with no position at all is still told healthy (a worker, a registry).
func TestAGroupWhoseNoPositionIsRaisedIsNotToldHealthy(t *testing.T) {
	verdict := func(in Input) Verdict {
		v, ok := Verdicts(in, 100*hour)["workers"]
		if !ok {
			t.Fatal("no verdict for workers")
		}
		return v
	}
	// A position on another topic, none on the one that is raised.
	want(t, verdict(noPositionInput()), VerdictUnknown, "position_unread")
	// No position at all.
	in := noPositionInput()
	in.Lags = []GroupLag{}
	want(t, verdict(in), VerdictUnknown, "position_unread")
	// The problem is not raised: the grace is not over (nothing followed) or nobody writes to the topic: healthy as before.
	for name, edit := range map[string]func(*Input){
		"nothing followed": func(in *Input) { in.NoPosition = nil },
		"a silent topic":   func(in *Input) { in.NoPosition[0].Written = false },
	} {
		in := noPositionInput()
		in.Lags = []GroupLag{}
		edit(&in)
		if v := verdict(in); v.Name != VerdictHealthy || proofOf(v, "no_position") == nil {
			t.Errorf("%s: %q (%+v), want healthy with no_position", name, v.Name, v.Proofs)
		}
	}
	// A position is read on the topic: nothing to flag.
	in = noPositionInput()
	in.Lags = []GroupLag{{Group: "workers", Topic: "orders", Lag: 0}}
	if v := verdict(in); v.Name != VerdictHealthy {
		t.Errorf("a position on the topic: %q, want healthy", v.Name)
	}
}
