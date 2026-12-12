package collector

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// coordTopo builds a reading: __consumer_offsets with the given leaders (partition i has leader leaders[i]), brokers 1 to 3,
// and the groups listed with their coordinator 1.
func coordTopo(leaders []int32, groups ...string) *source.Topology {
	tp := source.Topic{Name: source.OffsetsTopic}
	for i, l := range leaders {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(i), Leader: l})
	}
	t := &source.Topology{Topics: []source.Topic{tp}, Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}}}
	for _, g := range groups {
		t.Groups = append(t.Groups, source.Group{Name: g, Coordinator: 1})
	}
	return t
}

// groupOn finds a group name that __consumer_offsets with n partitions places on partition p.
func groupOn(t *testing.T, n int, p int32, skip ...string) string {
	t.Helper()
loop:
	for i := 0; i < 10000; i++ {
		name := "grp-" + string(rune('a'+i%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i/676%26))
		for _, s := range skip {
			if s == name {
				continue loop
			}
		}
		if source.OffsetsPartition(name, n) == p {
			return name
		}
	}
	t.Fatal("no group name")
	return ""
}

func TestCoordLostTwoReadings(t *testing.T) {
	var w coordLostWatch
	w.observe(coordTopo([]int32{1}, "g"), 1)
	w.observe(coordTopo([]int32{-1}), 2)
	if len(w.due()) != 0 {
		t.Fatal("told after one reading")
	}
	w.observe(coordTopo([]int32{-1}), 3)
	got := w.due()
	if len(got) != 1 || got[0].Group != "g" || got[0].Broker != 1 || got[0].Cause != diag.CoordNoLeader || got[0].Since != 2 {
		t.Fatalf("%+v", got)
	}
	w.observe(coordTopo([]int32{1}, "g"), 4) // back
	if len(w.due()) != 0 {
		t.Fatal("still told after its return")
	}
}

func TestCoordLostLeaderBackWithoutGroupIsGone(t *testing.T) {
	var w coordLostWatch
	w.observe(coordTopo([]int32{1}, "g"), 1)
	w.observe(coordTopo([]int32{-1}), 2)
	w.observe(coordTopo([]int32{1}), 3) // leader back, group not listed: deleted
	w.observe(coordTopo([]int32{-1}), 4)
	w.observe(coordTopo([]int32{-1}), 5)
	if got := w.due(); len(got) != 0 {
		t.Fatalf("a deleted group is named: %+v", got)
	}
}

func TestCoordLostDeletedDuringTheIncidentOfAnotherPartition(t *testing.T) {
	a, b := groupOn(t, 2, 0), groupOn(t, 2, 1)
	var w coordLostWatch
	w.observe(coordTopo([]int32{1, 1}, a, b), 1)
	w.observe(coordTopo([]int32{1, -1}, a), 2) // b lost, a deleted?... a is listed
	w.observe(coordTopo([]int32{1, -1}), 3)    // a deleted while partition 1 is in trouble
	w.observe(coordTopo([]int32{-1, -1}), 4)   // then its own partition falls
	w.observe(coordTopo([]int32{-1, -1}), 5)
	got := w.due()
	if len(got) != 1 || got[0].Group != b {
		t.Fatalf("only %s was known: %+v", b, got)
	}
}

func TestCoordLostAsideAndNoTopicAndIncomplete(t *testing.T) {
	var w coordLostWatch
	w.observe(coordTopo([]int32{2}, "g"), 1)
	aside := coordTopo([]int32{2})
	aside.Stale = map[int32]source.Stale{2: {Since: 1}}
	w.observe(aside, 2)
	w.observe(aside, 3)
	if got := w.due(); len(got) != 1 || got[0].Cause != diag.CoordAside {
		t.Fatalf("%+v", got)
	}
	// a reading without the topic says nothing, and does not forget
	w.observe(&source.Topology{}, 4)
	if got := w.due(); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	// reached leader, incomplete listing: not judged deleted, not told
	var v coordLostWatch
	v.observe(coordTopo([]int32{1}, "g"), 1)
	inc := coordTopo([]int32{1})
	inc.GroupsIncomplete = true
	v.observe(inc, 2)
	v.observe(inc, 3)
	v.observe(coordTopo([]int32{-1}), 4)
	v.observe(coordTopo([]int32{-1}), 5)
	if got := v.due(); len(got) != 1 {
		t.Fatalf("known group lost after an incomplete listing: %+v", got)
	}
}

func TestCoordLostSeed(t *testing.T) {
	var w coordLostWatch
	w.seed(map[string]int32{"g": 3})
	w.observe(coordTopo([]int32{-1}), 1)
	w.observe(coordTopo([]int32{-1}), 2)
	if got := w.due(); len(got) != 1 || got[0].Broker != 3 {
		t.Fatalf("%+v", got)
	}
}
