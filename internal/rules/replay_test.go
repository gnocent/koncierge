package rules

import (
	"math"
	"testing"
	"time"
)

const slotMs = int64(5 * 60 * 1000)

var absent = math.NaN()

// pts gives the points of an object, one for each slice from the slice `from` after t0; NaN is a
// slice without a measure.
func pts(from int, vals ...float64) []Point {
	var out []Point
	for i, v := range vals {
		if !math.IsNaN(v) {
			out = append(out, Point{At: t0 + int64(from+i)*slotMs, Value: v})
		}
	}
	return out
}

func at(slot int) int64 { return t0 + int64(slot)*slotMs }

// An object that stays under the threshold for the duration enters after it, and leaves after the
// same time above: the episode is the problem as the live view would have shown it.
func TestAReplayFindsTheEpisodeOfAnObject(t *testing.T) {
	r := rule(t, "<", 0.3, 10*time.Minute)
	// Under from slice 3 to 8; the third slice under is the one that enters (5), the third above (11) is the one that leaves.
	got := Replay(r, map[string][]Point{"1": pts(0, 0.9, 0.9, 0.9, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.9, 0.9, 0.9, 0.9)})
	if got.Count != 1 || len(got.Episodes) != 1 {
		t.Fatalf("%+v", got)
	}
	e := got.Episodes[0]
	if e.Start != at(5) || e.End != at(11) || e.Open || e.Duration != 6*slotMs || e.Objects != 1 || e.Top != "1" {
		t.Errorf("%+v", e)
	}
	if got.Total != 6*slotMs || got.From != at(0) || got.To != at(12) || got.Coarse {
		t.Errorf("%+v", got)
	}
}

// Two objects that cross at the same time make one episode: it begins when the first enters and ends
// when the last leaves. The top is the one that stayed in the longest.
func TestTwoObjectsThatOverlapAreOneEpisode(t *testing.T) {
	r := rule(t, "<", 0.3, 10*time.Minute)
	got := Replay(r, map[string][]Point{
		"a": pts(0, 0.1, 0.1, 0.1, 0.1, 0.1, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9),                // in from 2 to 7
		"b": pts(0, 0.9, 0.9, 0.9, 0.9, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.9, 0.9, 0.9, 0.9), // in from 6 to 14
	})
	if got.Count != 1 {
		t.Fatalf("%+v", got)
	}
	e := got.Episodes[0]
	if e.Start != at(2) || e.End != at(13) || e.Objects != 2 || e.Top != "b" {
		t.Errorf("%+v", e)
	}
}

// On a tie of time spent in, the object that crossed by the most is the top; and for a rule that
// watches for a rise it is the highest.
func TestTheTopOnATieIsTheWorstGap(t *testing.T) {
	r := rule(t, "<", 0.3, 0)
	got := Replay(r, map[string][]Point{"a": pts(0, 0.2, 0.2), "b": pts(0, 0.05, 0.05), "c": pts(0, 0.9, 0.9)})
	if got.Count != 1 || got.Episodes[0].Top != "b" || got.Episodes[0].Objects != 2 {
		t.Errorf("fall: %+v", got.Episodes)
	}
	up := rule(t, ">", 10, 0)
	got = Replay(up, map[string][]Point{"a": pts(0, 11, 11), "b": pts(0, 50, 50), "c": pts(0, 1, 1)})
	if got.Count != 1 || got.Episodes[0].Top != "b" {
		t.Errorf("rise: %+v", got.Episodes)
	}
}

func TestTwoSeparateCrossingsAreTwoEpisodes(t *testing.T) {
	r := rule(t, "<", 0.3, 10*time.Minute)
	got := Replay(r, map[string][]Point{
		"a": pts(0, 0.1, 0.1, 0.1, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9, 0.1, 0.1, 0.1, 0.1, 0.9, 0.9, 0.9),
	})
	if got.Count != 2 {
		t.Fatalf("%+v", got)
	}
	a, b := got.Episodes[0], got.Episodes[1]
	if a.Start != at(2) || a.End != at(5) || b.Start != at(12) || b.End != at(16) {
		t.Errorf("%+v %+v", a, b)
	}
	if got.Total != a.Duration+b.Duration {
		t.Errorf("total %d", got.Total)
	}
}

// A slice that has no point is no crossing and does not end an episode by itself: what happens is
// what the tracker does with a value that was not measured, the object staying in while it has later points and going
// out after the duration once past its last (it is gone).
func TestAHoleIsTreatedAsTheTrackerTreatsAMissingValue(t *testing.T) {
	r := rule(t, "<", 0.3, 10*time.Minute)
	// A hole of two slices (7, 8) is shorter than the duration: the object is still in.
	got := Replay(r, map[string][]Point{"a": pts(0, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, absent, absent, 0.1, 0.1, 0.9, 0.9, 0.9, 0.9)})
	if got.Count != 1 || got.Episodes[0].Start != at(2) || got.Episodes[0].End != at(13) {
		t.Errorf("short hole: %+v", got.Episodes)
	}
	// A hole of three slices (7 to 9) is as long as the duration, and is still no return under the threshold: it stays in
	// (not measured) and leaves when the values above hold for the duration.
	got = Replay(r, map[string][]Point{"a": pts(0, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, absent, absent, absent, 0.1, 0.1, 0.1, 0.1, 0.9, 0.9, 0.9)})
	if got.Count != 1 || got.Episodes[0].Start != at(2) || got.Episodes[0].End != at(16) {
		t.Errorf("long hole: %+v", got.Episodes)
	}
	// Slices where no object has a point, between two that have, are stepped too: the object has later points, so it
	// is still in, not measured, until the one above.
	got = Replay(r, map[string][]Point{"a": append(pts(0, 0.1, 0.1, 0.1), pts(10, 0.9)...)})
	if got.Count != 1 || got.Episodes[0].Start != at(2) || !got.Episodes[0].Open || got.Episodes[0].Duration != at(10)-at(2) {
		t.Errorf("empty slices: %+v", got.Episodes)
	}
	// Past its last point an object is gone: it is out after the duration (slice 5), the slices still being stepped for
	// another one.
	got = Replay(r, map[string][]Point{"a": pts(0, 0.1, 0.1, 0.1), "b": pts(0, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9, 0.9)})
	if got.Count != 1 || got.Episodes[0].Start != at(2) || got.Episodes[0].End != at(5) {
		t.Errorf("gone: %+v", got.Episodes)
	}
	if got.From != at(0) || got.To != at(10) {
		t.Errorf("window %d %d", got.From, got.To)
	}
}

// A duration of 3 minutes is played at 5: the rule needs a second slice under the threshold, and the
// replay says that it is coarse.
func TestADurationShorterThanASliceIsPlayedAtFiveMinutes(t *testing.T) {
	r := rule(t, "<", 0.3, 3*time.Minute)
	got := Replay(r, map[string][]Point{"a": pts(0, 0.9, 0.1, 0.1, 0.9, 0.9)})
	if !got.Coarse || got.Count != 1 || got.Episodes[0].Start != at(2) {
		t.Errorf("%+v", got)
	}
	// One slice under is not enough: 3 minutes of a slice of 5 are not known.
	if got := Replay(r, map[string][]Point{"a": pts(0, 0.9, 0.1, 0.9, 0.9)}); got.Count != 0 || !got.Coarse {
		t.Errorf("one slice: %+v", got)
	}
	if got := Replay(rule(t, "<", 0.3, 5*time.Minute), map[string][]Point{"a": pts(0, 0.9)}); got.Coarse {
		t.Error("5 minutes is a slice")
	}
}

// A relative rule crosses only with a reference: a point without one, or under the floor, is no
// crossing, whatever its value.
func TestARelativeReplayNeedsAReference(t *testing.T) {
	r := relRule(t, func(s *Spec) { s.For = 0 }) // -50 % from the day before, floor 10
	p := func(v float64, ref *float64) Point {
		pt := Point{At: t0, Value: v}
		if ref != nil {
			pt.Ref, pt.HasRef = *ref, true
		}
		return pt
	}
	var line []Point
	for i, c := range []struct {
		v   float64
		ref *float64
	}{{100, f(100)}, {10, f(100)}, {0, nil}, {0, f(5)}, {10, f(100)}, {100, f(100)}} {
		pt := p(c.v, c.ref)
		pt.At = at(i)
		line = append(line, pt)
	}
	got := Replay(r, map[string][]Point{"prod.a": line})
	// Slices 1 (-90 %) crosses; 2 has no reference, 3 a reference under the floor; 4 crosses again.
	if got.Count != 2 || got.Episodes[0].Start != at(1) || got.Episodes[0].End != at(2) || got.Episodes[1].Start != at(4) {
		t.Errorf("%+v", got)
	}
	// No reference at all: nothing, but the window is the points'.
	none := Replay(r, map[string][]Point{"prod.a": pts(0, 0, 0, 0)})
	if none.Count != 0 || none.From != at(0) || none.To != at(2) {
		t.Errorf("%+v", none)
	}
}

func TestAnEpisodeThatIsNotOverAtTheEndIsOpen(t *testing.T) {
	r := rule(t, "<", 0.3, 10*time.Minute)
	got := Replay(r, map[string][]Point{"a": pts(0, 0.9, 0.1, 0.1, 0.1, 0.1, 0.1)})
	if got.Count != 1 {
		t.Fatalf("%+v", got)
	}
	e := got.Episodes[0]
	if !e.Open || e.End != 0 || e.Start != at(3) || e.Duration != 2*slotMs || got.Total != e.Duration {
		t.Errorf("%+v", e)
	}
}

func TestAReplayWithoutDataIsEmpty(t *testing.T) {
	r := rule(t, "<", 0.3, 0)
	for name, in := range map[string]map[string][]Point{"nil": nil, "no objects": {}, "no points": {"a": nil}} {
		got := Replay(r, in)
		if got.Count != 0 || len(got.Episodes) != 0 || got.Total != 0 || got.From != 0 || got.To != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The points of a series need not come in order, and two in a slice are one, the later one winning.
func TestAReplayReadsUnsortedPointsAndOneForASlice(t *testing.T) {
	r := rule(t, "<", 0.3, 0)
	line := []Point{{At: at(2) + 1000, Value: 0.9}, {At: at(1), Value: 0.1}, {At: at(2), Value: 0.1}, {At: at(3), Value: 0.9}}
	got := Replay(r, map[string][]Point{"a": line})
	// Slice 2 has two points, the last in the order of the dates winning: 0.9, above.
	if got.Count != 1 || got.Episodes[0].Start != at(1) || got.Episodes[0].End != at(2) {
		t.Errorf("%+v", got)
	}
}

// The tracker says how many objects the rule has in and since when: from the first of them to enter,
// not from the latest; not known for objects seeded after a restart.
func TestTheTrackerSaysSinceWhenARuleHoldsAnObject(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 0), &Tracker{}
	if n, since := tr.Standing(r); n != 0 || since != 0 {
		t.Fatalf("nothing: %d %d", n, since)
	}
	tr.Step(r, at(0), read("a", 0.9))
	tr.Step(r, at(1), read("a", 0.1))
	tr.Step(r, at(2), read("a", 0.1, "b", 0.1))
	if n, since := tr.Standing(r); n != 2 || since != at(1) {
		t.Errorf("two: %d %d", n, since)
	}
	tr.Step(r, at(3), read("a", 0.9, "b", 0.1))
	if n, since := tr.Standing(r); n != 1 || since != at(1) {
		t.Errorf("one: %d %d", n, since)
	}
	tr.Step(r, at(4), read("a", 0.9, "b", 0.9))
	if n, since := tr.Standing(r); n != 0 || since != 0 {
		t.Errorf("over: %d %d", n, since)
	}
	var seeded Tracker
	seeded.Seed(r, []string{"a"})
	seeded.Step(r, at(0), read("a", 0.1))
	if n, since := seeded.Standing(r); n != 1 || since != 0 {
		t.Errorf("seeded: %d %d", n, since)
	}
}

// An object that the tracker finds already crossing at its first reading of a rule may have crossed
// long before: its date is kept (it is the one it saw), and Standing says it may be earlier. An
// object that crosses later, under watch, is dated exactly; a reading that gave nothing before the
// first is not a first reading; and an object seeded after a restart has no date at all.
func TestTheTrackerSaysWhenItsDateMayBeLate(t *testing.T) {
	r := rule(t, "<", 0.3, 0)
	var found Tracker
	found.Step(r, at(0), read("a", 0.1))
	found.Step(r, at(1), read("a", 0.1))
	if n, since := found.Standing(r); n != 1 || since != at(0) || !found.StandingBefore(r) {
		t.Errorf("found crossing: %d %d %v", n, since, found.StandingBefore(r))
	}
	found.Step(r, at(2), read("a", 0.9))
	found.Step(r, at(3), read("a", 0.1))
	if n, since := found.Standing(r); n != 1 || since != at(3) || found.StandingBefore(r) {
		t.Errorf("crossed again under watch: %d %d %v", n, since, found.StandingBefore(r))
	}
	var later Tracker
	later.Step(r, at(0), nil) // an unreadable cluster says nothing: it is not a first reading
	later.Step(r, at(1), read("a", 0.9))
	later.Step(r, at(2), read("a", 0.1))
	if n, since := later.Standing(r); n != 1 || since != at(2) || later.StandingBefore(r) {
		t.Errorf("crossed under watch: %d %d %v", n, since, later.StandingBefore(r))
	}
	var seeded Tracker
	seeded.Seed(r, []string{"a"})
	seeded.Step(r, at(0), read("a", 0.1))
	if seeded.StandingBefore(r) {
		t.Error("seeded: no date, so nothing to say it is late")
	}
	long := rule(t, "<", 0.3, time.Duration(2*slotMs)*time.Millisecond)
	var held Tracker
	held.Step(long, at(0), read("a", 0.1))
	held.Step(long, at(2), read("a", 0.1))
	if n, since := held.Standing(long); n != 1 || since != at(2) || !held.StandingBefore(long) {
		t.Errorf("for: %d %d %v", n, since, held.StandingBefore(long))
	}
}

// An episode says how far its top went beyond the threshold: the lowest value of a fall, the highest of a rise.
func TestAnEpisodeSaysItsWorstGap(t *testing.T) {
	fall := Replay(rule(t, "<", 0.3, 0), map[string][]Point{"a": pts(0, 0.9, 0.2, 0.05, 0.1, 0.9)})
	if len(fall.Episodes) != 1 || fall.Episodes[0].Worst != 0.05 {
		t.Errorf("fall: %+v", fall.Episodes)
	}
	rise := Replay(rule(t, ">", 10, 0), map[string][]Point{"a": pts(0, 1, 12, 40, 15, 1)})
	if len(rise.Episodes) != 1 || rise.Episodes[0].Worst != 40 {
		t.Errorf("rise: %+v", rise.Episodes)
	}
}

// A replay holds the rule on its added conditions too: a slice where one has no measure crosses nothing.
func TestAReplayHoldsTheAddedConditionsToo(t *testing.T) {
	r, err := Compile(Spec{Name: "both", Metric: HostCPUBusy, Op: ">", Value: ptr(0.9), And: []Condition{{Metric: HostMemoryUsed, Op: ">", Value: ptr(0.8)}}})
	if err != nil {
		t.Fatal(err)
	}
	p := pts(0, 0.95, 0.95, 0.95, 0.95, 0.95, 0.95)
	for i, v := range []*float64{ptr(0.9), ptr(0.9), ptr(0.5), nil, ptr(0.9), ptr(0.9)} {
		p[i].Added = []*float64{v}
	}
	got := Replay(r, map[string][]Point{"h": p})
	if got.Count != 2 || got.Episodes[0].Start != at(0) || got.Episodes[0].End != at(2) || got.Episodes[1].Start != at(4) {
		t.Errorf("%+v", got.Episodes)
	}
}

func ptr(v float64) *float64 { return &v }

// A minute over the threshold every hour sounds at each of them replayed by the minute, as live; the mean of 5 minutes that
// holds it does not.
func TestAMinuteOverTheThresholdEveryHourIsOneCrossingEach(t *testing.T) {
	r := rule(t, ">", 0.8, 0)
	var minutes, fives []Point
	for i := range 70 * 60 {
		v := 0.5
		if i%60 == 30 {
			v = 0.9
		}
		minutes = append(minutes, Point{At: int64(i+1) * 60000, Value: v})
	}
	for i := 0; i < len(minutes); i += 5 {
		sum := 0.0
		for _, p := range minutes[i : i+5] {
			sum += p.Value
		}
		fives = append(fives, Point{At: minutes[i+4].At, Value: sum / 5})
	}
	var live Tracker
	crossings := 0
	was := false
	for _, p := range minutes {
		in := len(live.Step(r, p.At, []Reading{{Object: "1", Value: p.Value}})) > 0
		if in && !was {
			crossings++
		}
		was = in
	}
	if got := ReplayAt(r, map[string][]Point{"1": minutes}, time.Minute); got.Count != crossings || crossings != 70 {
		t.Errorf("by the minute: %d, live %d", got.Count, crossings)
	}
	if got := Replay(r, map[string][]Point{"1": fives}); got.Count != 0 {
		t.Errorf("at 5 minutes: %d", got.Count)
	}
}

// A point that stands for the minutes of a slice is stepped but not drawn.
func TestAHeldPointStandsForItsSlicesAndIsDrawnOnce(t *testing.T) {
	r := rule(t, ">", 0.8, 0)
	// Five minutes held from the first, one measured, two without a measure (the object stays in, not measured), one more.
	pts := []Point{{At: 60000, Value: 0.9, Hold: 5}, {At: 360000, Value: 0.9}, {At: 540000, Value: 0.9}}
	got := ReplayAt(r, map[string][]Point{"1": pts}, time.Minute)
	if got.Top == nil || len(got.Top.Points) != 3 || len(got.Top.Spans) != 1 || got.Top.Spans[0] != (Span{Start: 60000, End: 540000, Open: true}) {
		t.Errorf("%+v", got.Top)
	}
}
