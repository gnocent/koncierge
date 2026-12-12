package collector

import (
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

func parts(topic string, ids ...int32) []source.PartitionRef {
	var out []source.PartitionRef
	for _, id := range ids {
		out = append(out, source.PartitionRef{Topic: topic, Partition: id})
	}
	return out
}

// A group judged active on the stream that never committed a partition since the stream began
// (the task of a topic died before Koncierge started) has no date for it: it counts as not moved
// since the start of the stream, once the stream is live for longer than the window of the group.
// A partition that committed long ago is told with its date; one that committed lately is not.
func TestAPartitionNeverDatedByTheStreamIsStalled(t *testing.T) {
	fs := newFakeStream(offsetstream.Live)
	m := newManualRig(t, fs)
	for range 4 * 8 { // eight minutes: the stream is live for more than 5 minutes
		m.step(m.src.assign+10, 15*time.Second)
	}
	now := m.clk.Now()
	fs.groups["assign-app"] = offsetstream.GroupInfo{Name: "assign-app", LastAdvance: now.Add(-time.Minute), PrevAdvance: now.Add(-2 * time.Minute)}
	old := now.Add(-7 * time.Minute)
	fs.commits["assign-app"] = []offsetstream.PartitionCommit{
		{Topic: "clickstream", Partition: 1, At: now.Add(-time.Minute)},
		{Topic: "clickstream", Partition: 2, At: old},
	}
	a, ok := m.activity()
	if !ok || a.State != diag.ActivityActive {
		t.Fatalf("the group must be active: %+v", a)
	}
	got, total := m.coll.Stalled("assign-app", a, parts("clickstream", 0, 1, 2))
	zero, two := int32(0), int32(2)
	want := []diag.Stall{
		{Topic: "clickstream", Partition: &zero, Since: start.UnixMilli(), NoCommit: true}, // the oldest first
		{Topic: "clickstream", Partition: &two, Since: old.UnixMilli()},
	}
	if total != 2 || len(got) != 2 {
		t.Fatalf("stalled %d (%+v), want 2", total, got)
	}
	for i := range want {
		if got[i].Topic != want[i].Topic || *got[i].Partition != *want[i].Partition || got[i].Since != want[i].Since || got[i].NoCommit != want[i].NoCommit {
			t.Errorf("stall %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	// A partition that does not lag is not told, however old its commit.
	if got, _ := m.coll.Stalled("assign-app", a, parts("clickstream", 1)); len(got) != 0 {
		t.Errorf("a partition committed a minute ago: %+v", got)
	}
}

// Less than the window since the stream began: nothing is said of a partition without a date.
func TestAStreamYoungerThanTheWindowSaysNothingOfAPartitionWithoutDate(t *testing.T) {
	fs := newFakeStream(offsetstream.Live)
	m := newManualRig(t, fs)
	for range 4 * 2 {
		m.step(m.src.assign+10, 15*time.Second)
	}
	now := m.clk.Now()
	fs.groups["assign-app"] = offsetstream.GroupInfo{Name: "assign-app", LastAdvance: now.Add(-time.Minute), PrevAdvance: now.Add(-2 * time.Minute)}
	fs.commits["assign-app"] = nil
	a, _ := m.activity()
	if got, _ := m.coll.Stalled("assign-app", a, parts("clickstream", 0)); len(got) != 0 {
		t.Fatalf("the stream is two minutes old: %+v", got)
	}
}

// A group that is not active is not asked: the group as a whole is told.
func TestNothingIsStalledInAGroupThatIsNotActive(t *testing.T) {
	m := newManualRig(t, nil)
	m.step(100, 15*time.Second)
	a, _ := m.activity()
	if got, n := m.coll.Stalled("assign-app", a, parts("clickstream", 0)); len(got) != 0 || n != 0 {
		t.Fatalf("%+v", got)
	}
}

// On the captures the pair group x topic is what is followed: a topic whose position did not move for
// longer than the window of the group, while another one moves, is told with the date of its last advance.
func TestATopicThatNoLongerMovesIsStalledOnTheCaptures(t *testing.T) {
	m := newManualRig(t, nil)
	// A second topic, followed by the same group, whose position stays still.
	m.src.second = true
	for i := range 4 * 10 {
		m.step(int64(100+10*i), 15*time.Second)
	}
	a, ok := m.activity()
	if !ok || a.State != diag.ActivityActive || a.Source != diag.SourceCaptures {
		t.Fatalf("the group runs on its first topic: %+v", a)
	}
	got, total := m.coll.Stalled("assign-app", a, nil)
	if total != 1 || len(got) != 1 || got[0].Topic != "orders" || got[0].Partition != nil || !got[0].NoCommit {
		t.Fatalf("stalled %d: %+v", total, got)
	}
	if got[0].Since != start.UnixMilli() {
		t.Errorf("since %d, want the first capture %d", got[0].Since, start.UnixMilli())
	}
}
