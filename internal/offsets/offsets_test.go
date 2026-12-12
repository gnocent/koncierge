package offsets

import (
	"strings"
	"testing"
)

func bench() *State {
	parts := []Partition{{"t", 0, 10, 100}, {"t", 1, 10, 100}, {"u", 0, 0, 50}}
	return NewState(parts, []Group{
		{Name: "g1", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 50, 1: 60}, "u": {0: 5}}},
		{Name: "g2", State: "Stable", Offsets: map[string]map[int32]int64{"t": {0: 70}}},
		{Name: "g3", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 20, 1: 30}, "other": {0: 1}}},
	})
}

func TestAlignExported(t *testing.T) {
	cs, err := bench().Align("latest", "g1")
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 3 || cs[0] != (Change{"g1", "t", 0, 50, 100}) || cs[2] != (Change{"g1", "u", 0, 5, 50}) {
		t.Errorf("changes: %+v", cs)
	}
	if cs[0].Backward() {
		t.Error("forward seen as backward")
	}
	back, err := bench().Align("earliest", "g1")
	if err != nil || !back[0].Backward() {
		t.Errorf("backward: %+v %v", back, err)
	}
	if _, err := bench().Align("g1", "g1"); err == nil {
		t.Error("a group aligned on itself")
	}
	if _, err := bench().Align("500", "g1"); err == nil || !strings.Contains(err.Error(), "outside the log") {
		t.Errorf("out of the log: %v", err)
	}
}

func TestAlignToADate(t *testing.T) {
	cs := bench().AlignTo("g3", map[string]map[int32]int64{"t": {0: 20, 1: 40}, "absent": {0: 1}})
	if len(cs) != 1 || cs[0] != (Change{"g3", "t", 1, 30, 40}) {
		t.Errorf("changes: %+v", cs)
	}
}

func TestDeleteAndRestore(t *testing.T) {
	s := bench()
	cs := s.Delete([]int32{0})
	found := false
	for _, c := range cs {
		if c.New != None || c.Partition != 0 {
			t.Errorf("change: %+v", c)
		}
		found = found || (c.Group == "g1" && c.Topic == "t" && c.Old == 50)
	}
	if !found {
		t.Fatalf("changes: %+v", cs)
	}
	done := []Change{{"g1", "t", 0, 50, 100}, {"g3", "t", 1, None, 40}}
	back, err := s.Restore(done)
	if err != nil {
		t.Fatal(err)
	}
	if len(back) != 1 || back[0] != (Change{"g3", "t", 1, 30, None}) {
		t.Errorf("restore: %+v", back)
	}
	if _, err := s.Restore([]Change{{"g1", "gone", 0, 1, 2}}); err == nil {
		t.Error("a partial restoration went through")
	}
}

func TestActive(t *testing.T) {
	s := bench()
	got := s.Active([]Change{{"g1", "t", 0, 1, 2}, {"g2", "t", 0, 1, 2}, {"g2", "t", 1, 1, 2}})
	if len(got) != 1 || got[0] != "g2 (Stable)" {
		t.Errorf("active: %v", got)
	}
}

// The reading of g3 passes to g1 on t: its positions, then with erase its
// deletion, in that order; a partition where g3 has none is left alone.
func TestTransfer(t *testing.T) {
	s := NewState([]Partition{{"t", 0, 0, 100}, {"t", 1, 0, 100}, {"t", 2, 0, 100}}, []Group{
		{Name: "g1", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 50, 2: 7}}},
		{Name: "g3", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 20, 1: 30}}},
	})
	cs, err := s.Transfer("g3", "g1", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{"g1", "t", 0, 50, 20}, {"g1", "t", 1, None, 30}}
	if len(cs) != len(want) || cs[0] != want[0] || cs[1] != want[1] {
		t.Errorf("copy: %+v", cs)
	}
	cs, err = s.Transfer("g3", "new", true)
	if err != nil {
		t.Fatal(err)
	}
	want = []Change{{"new", "t", 0, None, 20}, {"new", "t", 1, None, 30}, {"g3", "t", 0, 20, None}, {"g3", "t", 1, 30, None}}
	if len(cs) != len(want) {
		t.Fatalf("copy and erase: %+v", cs)
	}
	for i := range want {
		if cs[i] != want[i] {
			t.Errorf("change %d: %+v, want %+v", i, cs[i], want[i])
		}
	}
	if _, err := s.Transfer("g3", "g3", false); err == nil {
		t.Error("a group transferred to itself")
	}
	if _, err := s.Transfer("nobody", "g1", false); err == nil {
		t.Error("a group without positions transferred")
	}
}

func TestCleanExported(t *testing.T) {
	s := NewState([]Partition{{"t", 0, 0, 100}}, []Group{
		{Name: "a", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 90}}},
		{Name: "b", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 50}}},
	})
	cs, warnings, err := s.Clean("")
	if err != nil || len(warnings) != 0 || len(cs) != 1 || cs[0] != (Change{"b", "t", 0, 50, None}) {
		t.Errorf("clean: %+v %v %v", cs, warnings, err)
	}
	cs, _, err = s.Clean("b")
	if err != nil || len(cs) != 1 || cs[0].Group != "a" {
		t.Errorf("keep b: %+v %v", cs, err)
	}
}

// A refusal keeps its English sentence and says its cause and the names it speaks of, for the interface
// to word in its language: the reason, then the names.
func TestRefusalsSayTheirReasonAndNames(t *testing.T) {
	var rf *Refusal
	wording := func(r *Refusal) string { return strings.Join(append([]string{r.Reason}, r.Names...), "\x1f") }
	asRefusal := func(err error) *Refusal {
		t.Helper()
		r, ok := err.(*Refusal)
		if !ok {
			t.Fatalf("not a refusal: %T %v", err, err)
		}
		return r
	}
	_, err := bench().Align("500", "g1")
	rf = asRefusal(err)
	if wording(rf) != "outside_log\x1f500\x1ft/0 [10, 100]\x1ft/1 [10, 100]\x1fu/0 [0, 50]" || !strings.Contains(rf.Error(), "outside the log") {
		t.Errorf("outside the log: %q, %v", wording(rf), rf)
	}
	_, err = bench().Align("g1", "g1")
	if rf = asRefusal(err); wording(rf) != "same_group\x1fg1" {
		t.Errorf("itself: %q", wording(rf))
	}
	_, err = bench().Transfer("nobody", "g1", false)
	if rf = asRefusal(err); wording(rf) != "no_offsets\x1fnobody" || rf.Error() != "group nobody has no committed offsets on the matched topics" {
		t.Errorf("no offsets: %q, %v", wording(rf), rf)
	}
	// Two groups with the same offsets: one conflict by topic, each with its names.
	same := NewState([]Partition{{"t", 0, 0, 100}}, []Group{
		{Name: "a", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 50}}},
		{Name: "b", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 50}}},
	})
	_, _, err = same.Clean("")
	rf = asRefusal(err)
	if rf.Reason != "clean_refused" || len(rf.Parts) != 1 || wording(rf.Parts[0]) != "clean_identical\x1ft\x1fa\x1fb" || !strings.Contains(rf.Error(), "groups a, b have identical offsets") {
		t.Errorf("clean: %+v %v", rf, rf)
	}
	// A partition that is gone refuses a restoration.
	_, err = bench().Restore([]Change{{"g1", "gone", 0, 5, 9}})
	if rf = asRefusal(err); wording(rf) != "partitions_gone\x1fgone/0" {
		t.Errorf("restore: %q", wording(rf))
	}
	// An active group that is behind is a warning with its names.
	act := NewState([]Partition{{"t", 0, 0, 100}}, []Group{
		{Name: "live", State: "Stable", Offsets: map[string]map[int32]int64{"t": {0: 10}}},
		{Name: "old", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 90}}},
	})
	_, warnings, err := act.Clean("")
	if err != nil || len(warnings) != 1 || wording(warnings[0]) != "active_behind\x1flive\x1ft\x1fp0: old=90" {
		t.Errorf("warnings: %+v %v", warnings, err)
	}
}

func TestShiftBacksAndBoundsAtTheStart(t *testing.T) {
	// g1: t/0 at 50, t/1 at 60 (log from 10), u/0 at 5 (log from 0).
	sh, err := bench().Shift("g1", -20)
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{"g1", "t", 0, 50, 30}, {"g1", "t", 1, 60, 40}, {"g1", "u", 0, 5, 0}}
	if len(sh.Changes) != 3 || sh.Changes[0] != want[0] || sh.Changes[1] != want[1] || sh.Changes[2] != want[2] {
		t.Errorf("changes: %+v", sh.Changes)
	}
	if len(sh.Bounded) != 1 || sh.Bounded[0] != "u/0" {
		t.Errorf("bounded: %v", sh.Bounded)
	}
	// A partition at its start does not move and is not said bounded; a partition with no position is left.
	sh, err = bench().Shift("g3", -100)
	if err != nil {
		t.Fatal(err)
	}
	if len(sh.Changes) != 2 || sh.Changes[0].New != 10 || sh.Changes[1].New != 10 || len(sh.Bounded) != 2 || len(sh.Left) != 1 || sh.Left[0] != "u/0" {
		t.Errorf("g3: %+v", sh)
	}
}

func TestShiftForwardNeverPassesTheEnd(t *testing.T) {
	sh, err := bench().Shift("g1", 40)
	if err != nil || len(sh.Changes) != 3 || sh.Changes[0].New != 90 {
		t.Fatalf("within the log: %+v %v", sh, err)
	}
	_, err = bench().Shift("g1", 45)
	// t/0 gets 95 and u/0 reaches its end (50): only t/1 (105 > 100) is beyond.
	rf, ok := err.(*Refusal)
	if !ok || rf.Reason != "shift_beyond_end" || len(rf.Names) != 2 || rf.Names[0] != "+45" || rf.Names[1] != "t/1 105 > 100" {
		t.Fatalf("refusal: %v", err)
	}
	if sh, err := bench().Shift("g1", 0); err != nil || len(sh.Changes) != 0 {
		t.Errorf("a move of 0: %+v %v", sh, err)
	}
}

func TestOutsideLog(t *testing.T) {
	out := bench().OutsideLog(map[string]map[int32]int64{"t": {0: 10, 1: 101}, "u": {0: 0}, "absent": {0: 5}})
	if len(out) != 1 || out[0] != "t/1 101 [10, 100]" {
		t.Errorf("outside: %v", out)
	}
}

func TestOverrideAndCheckWithin(t *testing.T) {
	s := bench()
	base := []Change{{"g1", "t", 0, 50, 100}, {"g1", "t", 1, 60, 100}}
	// t/0 modified by hand (90), t/1 put back where it stands (60: no change), u/0 added (7).
	out := s.Override("g1", base, map[string]map[int32]int64{"t": {0: 90, 1: 60}, "u": {0: 7}, "absent": {0: 1}})
	if len(out) != 2 || out[0] != (Change{"g1", "t", 0, 50, 90}) || out[1] != (Change{"g1", "u", 0, 5, 7}) {
		t.Errorf("override: %+v", out)
	}
	if err := s.CheckWithin(map[string]map[int32]int64{"t": {0: 10, 1: 100}}); err != nil {
		t.Errorf("the bounds are within the log: %v", err)
	}
	err := s.CheckWithin(map[string]map[int32]int64{"t": {0: 9}})
	if rf, ok := err.(*Refusal); !ok || rf.Reason != "positions_outside_log" || len(rf.Names) != 1 {
		t.Errorf("below the start: %v", err)
	}
}

// A position that stands under the start of the log (the retention went past it): a step back brings it to the start and says
// so, a step forward is refused by naming the line (no "1 message skipped" over messages that do not exist), and so is a jump
// to positions given by hand.
func TestShiftFromAPositionThatLeftTheLog(t *testing.T) {
	s := NewState([]Partition{{"t", 0, 100, 500}, {"t", 1, 100, 500}}, []Group{
		{Name: "g", State: "Empty", Offsets: map[string]map[int32]int64{"t": {0: 40, 1: 300}}},
	})
	sh, err := s.Shift("g", -5)
	if err != nil {
		t.Fatal(err)
	}
	if len(sh.Changes) != 2 || sh.Changes[0].New != 100 || sh.Changes[1].New != 295 || len(sh.Bounded) != 1 || sh.Bounded[0] != "t/0" {
		t.Errorf("back: %+v", sh)
	}
	_, err = s.Shift("g", 1)
	rf, ok := err.(*Refusal)
	if !ok || rf.Reason != "position_below_start" || len(rf.Names) != 1 || rf.Names[0] != "t/0 40 < 100" {
		t.Fatalf("forward: %v", err)
	}
	err = s.CheckAboveStart("g", map[string]map[int32]int64{"t": {0: 150}})
	if rf, ok := err.(*Refusal); !ok || rf.Reason != "position_below_start" {
		t.Errorf("positions: %v", err)
	}
	if err := s.CheckAboveStart("g", map[string]map[int32]int64{"t": {1: 320}}); err != nil {
		t.Errorf("a position inside the log: %v", err)
	}
}
