package clusters

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

const cumulFrom = int64(1_700_000_100) // aligned on 5 min

// cumulNone marks a slot without a point in a series written slot by slot.
const cumulNone = series.Missing

func cumulPoints(values ...int64) []series.Point {
	var out []series.Point
	for i, v := range values {
		if v != cumulNone {
			out = append(out, series.Point{T: cumulFrom + int64(i)*300, V: v})
		}
	}
	return out
}

// cumulCheck runs cumulate over n slots, checks that the gap is the lag on every sample, and compares what is read,
// cumulNone for an absent sample. It returns the marks, and fails if a lag of a topic is asked for.
func cumulCheck(t *testing.T, commits map[string][]series.Point, total, parts []series.Point, read []int64) []cumulativeMark {
	t.Helper()
	return cumulCheckLags(t, commits, total, parts, nil, read)
}

// cumulCheckLags is cumulCheck for a case where positions fall: topicLags are the points of group_lag, by topic.
func cumulCheckLags(t *testing.T, commits map[string][]series.Point, total, parts []series.Point,
	topicLags map[string][]series.Point, read []int64,
) []cumulativeMark {
	t.Helper()
	asked := map[string]bool{}
	samples, marks := cumulate(commits, total, parts, cumulFrom, cumulFrom+int64(len(read)-1)*300,
		func(topic string) []series.Point {
			if _, ok := topicLags[topic]; !ok || asked[topic] {
				t.Errorf("the lag of %s is asked for", topic)
			}
			asked[topic] = true
			return topicLags[topic]
		})
	lags := valuesByTime(total)
	var got []int64
	for i, s := range samples {
		if s.T != cumulFrom+int64(i)*300 {
			t.Errorf("sample %d dated %d", i, s.T)
		}
		if !s.Present {
			got = append(got, cumulNone)
			continue
		}
		if s.Written-s.Read != lags[s.T] {
			t.Errorf("sample %d: written %d - read %d is not the lag %d", i, s.Written, s.Read, lags[s.T])
		}
		got = append(got, s.Read)
	}
	if !slices.Equal(got, read) {
		t.Errorf("read = %v, want %v", got, read)
	}
	return marks
}

// cumulMark is the mark between two slots.
func cumulMark(from, to int, kind, topic string) cumulativeMark {
	return cumulativeMark{T: cumulFrom + int64(from)*300, To: cumulFrom + int64(to)*300, Kind: kind, Topic: topic}
}

func cumulMarks(t *testing.T, got []cumulativeMark, want ...cumulativeMark) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("marks = %+v, want %+v", got, want)
	}
}

// cumulSame is n times v.
func cumulSame(v int64, n int) []int64 { return slices.Repeat([]int64{v}, n) }

func TestCumulTwoTopics(t *testing.T) {
	cumulCheck(t,
		map[string][]series.Point{"a": cumulPoints(100, 110, 130), "b": cumulPoints(5000, 5001, 5004)},
		cumulPoints(7, 9, 4), cumulPoints(4, 4, 4),
		[]int64{0, 11, 34})
}

func TestCumulTopicArrivesInTheWindow(t *testing.T) {
	cumulCheck(t,
		map[string][]series.Point{"a": cumulPoints(100, 110, 120, 130), "b": cumulPoints(cumulNone, cumulNone, 900, 905)},
		cumulPoints(1, 2, 3, 4), cumulPoints(2, 2, 4, 4),
		// The slot of the arrival changes the partitions: nothing is added there, not even by a.
		[]int64{0, 10, 10, 25})
}

func TestCumulPartitionsInAndOutMakeNoStep(t *testing.T) {
	cumulCheck(t,
		map[string][]series.Point{"a": cumulPoints(100, 110, 5110, 5120, 130, 140)},
		cumulPoints(0, 0, 0, 0, 0, 0), cumulPoints(2, 2, 3, 3, 2, 2),
		[]int64{0, 10, 10, 20, 20, 30})
}

func TestCumulPartitionsChangeWhileATopicIsAway(t *testing.T) {
	cumulCheck(t,
		map[string][]series.Point{"a": cumulPoints(10, 20, 30, 40), "b": cumulPoints(100, cumulNone, cumulNone, 9000)},
		cumulPoints(0, 0, 0, 0), cumulPoints(2, 1, 2, 2),
		[]int64{0, 0, 0, 10})
}

func TestCumulHole(t *testing.T) {
	cumulCheck(t,
		map[string][]series.Point{"a": cumulPoints(100, 110, cumulNone, cumulNone, 170, 180)},
		cumulPoints(1, 1, cumulNone, cumulNone, 1, 1), cumulPoints(1, 1, cumulNone, cumulNone, 1, 1),
		[]int64{0, 10, cumulNone, cumulNone, 70, 80})
}

func TestCumulSlotWithoutLagOrPosition(t *testing.T) {
	cumulCheck(t,
		map[string][]series.Point{"a": cumulPoints(100, 110, cumulNone, 140)},
		cumulPoints(1, cumulNone, 3, 4), cumulPoints(1, 1, 1, 1),
		[]int64{0, cumulNone, cumulNone, 40})
}

func TestCumulBack(t *testing.T) {
	marks := cumulCheckLags(t,
		map[string][]series.Point{"a": cumulPoints(100, 110, 40, 50), "b": cumulPoints(1, 2, 3, 4)},
		cumulPoints(5, 5, 75, 75), cumulPoints(2, 2, 2, 2),
		// The end of a keeps going: the position went back before the start of the window.
		map[string][]series.Point{"a": cumulPoints(5, 5, 75, 75)},
		[]int64{0, 11, -58, -47})
	cumulMarks(t, marks, cumulMark(1, 2, "back", "a"))
}

func TestCumulBackWithoutLagOfTheTopic(t *testing.T) {
	marks := cumulCheckLags(t,
		map[string][]series.Point{"a": cumulPoints(100, cumulNone, 40)},
		cumulPoints(5, cumulNone, 5), cumulPoints(1, cumulNone, 1),
		map[string][]series.Point{"a": nil},
		[]int64{0, cumulNone, -60})
	cumulMarks(t, marks, cumulMark(0, 2, "back", "a"))
}

func TestCumulRecreated(t *testing.T) {
	marks := cumulCheckLags(t,
		map[string][]series.Point{"a": cumulPoints(1000, 1010, 3, 8)},
		cumulPoints(50, 50, 2, 1), cumulPoints(1, 1, 1, 1),
		map[string][]series.Point{"a": cumulPoints(50, 50, 2, 1)},
		[]int64{0, 10, 10, 15})
	cumulMarks(t, marks, cumulMark(1, 2, "recreated", "a"))
}

func TestCumulBackWhilePartitionsChange(t *testing.T) {
	marks := cumulCheck(t,
		map[string][]series.Point{"a": cumulPoints(100, 110, 40, 50)},
		cumulPoints(5, 5, 5, 5), cumulPoints(2, 2, 1, 1),
		[]int64{0, 10, 10, 20})
	cumulMarks(t, marks)
}

func TestCumulStopped(t *testing.T) {
	for name, c := range map[string]struct {
		commits, total []int64
		want           []cumulativeMark
	}{
		"10 min": {commits: []int64{0, 10, 10, 10, 40}, total: []int64{0, 0, 10, 20, 0}},
		"15 min": {[]int64{0, 10, 10, 10, 10, 50}, []int64{0, 0, 10, 20, 30, 0},
			[]cumulativeMark{cumulMark(1, 4, "stopped", "")}},
		"to the end": {[]int64{10, 10, 10, 10, 10}, []int64{0, 10, 20, 30, 30},
			[]cumulativeMark{cumulMark(0, 4, "stopped", "")}},
		// Nothing was written for an hour: the reader that has not yet read the burst is not stopped.
		"nothing to read": {commits: []int64{10, 10, 10, 10, 10, 10, 30}, total: []int64{0, 0, 0, 0, 0, 20, 0}},
		"cut by a hole": {commits: []int64{10, 10, 10, cumulNone, 10, 10, 10},
			total: []int64{0, 10, 20, 30, 40, 50, 60}},
	} {
		t.Run(name, func(t *testing.T) {
			parts := slices.Repeat([]int64{1}, len(c.commits))
			read := make([]int64, len(c.commits))
			for i, v := range c.commits {
				if v == cumulNone {
					read[i] = cumulNone
				} else {
					read[i] = v - c.commits[0]
				}
			}
			cumulMarks(t, cumulCheck(t, map[string][]series.Point{"a": cumulPoints(c.commits...)},
				cumulPoints(c.total...), cumulPoints(parts...), read), c.want...)
		})
	}
}

func TestCumulStoppedCutByPartitions(t *testing.T) {
	cumulMarks(t, cumulCheck(t,
		map[string][]series.Point{"a": cumulPoints(cumulSame(10, 7)...)},
		cumulPoints(0, 10, 20, 30, 40, 50, 60), cumulPoints(1, 1, 1, 2, 2, 2, 2),
		cumulSame(0, 7)), cumulMark(3, 6, "stopped", ""))
}

func TestCumulKeepsTheMostRecentMarks(t *testing.T) {
	// The position falls on every other slot: 25 marks.
	var commits, lags, read []int64
	for i := range 51 {
		commits = append(commits, 1000-int64((i+1)/2))
		lags = append(lags, 1000-commits[i])
		read = append(read, commits[i]-1000)
	}
	points := map[string][]series.Point{"a": cumulPoints(lags...)}
	marks := cumulCheckLags(t, map[string][]series.Point{"a": cumulPoints(commits...)},
		cumulPoints(lags...), cumulPoints(slices.Repeat([]int64{1}, 51)...), points, read)
	if len(marks) != 25 {
		t.Fatalf("%d marks", len(marks))
	}
	marks = recentMarks(marks)
	if len(marks) != 20 || marks[0] != cumulMark(10, 11, "back", "a") || marks[19] != cumulMark(48, 49, "back", "a") {
		t.Errorf("marks = %+v", marks)
	}
}

// cumulRead writes a block of the form cumulative on a group and reads its data by the route.
func (r *rig) cumulRead(id, group, window string) cumulativeData {
	r.t.Helper()
	raw := r.rawDataNull(id, map[string]any{"form": "cumulative", "clusters": []string{"demo"}, "object": "group",
		"selection": map[string]any{"mode": "names", "names": []string{group}}, "window": window})
	var a struct {
		Cumulative *cumulativeData `json:"cumulative"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil || a.Cumulative == nil {
		r.t.Fatalf("%v: %s", err, raw)
	}
	return *a.Cumulative
}

// cumulSeed writes a series of 5 min over the slots first to last of the n slots that end at t0: f gives the value of a
// slot, counted from the first of the n.
func (r *rig) cumulSeed(kind, key string, n, first, last int, f func(i int) int64) {
	r.t.Helper()
	start := t0.Truncate(5 * time.Minute).Add(-time.Duration(n-1) * 5 * time.Minute)
	at := func(i int) time.Time { return start.Add(time.Duration(i) * 5 * time.Minute) }
	r.seedRaw(kind, key, at(first), at(last), func(t time.Time) (int64, bool) {
		return f(int(t.Sub(start) / (5 * time.Minute))), true
	})
}

// cumulValues are the values of a curve, cumulNone for a null.
func cumulValues(curve []*int64) []int64 {
	out := make([]int64, len(curve))
	for i, v := range curve {
		out[i] = cumulNone
		if v != nil {
			out[i] = *v
		}
	}
	return out
}

func TestCumulRouteCountsATopicLeftInTheWindow(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx) // the assignments of billing, without any position in memory
	const n, mid = 288, 143
	r.cumulSeed(collector.KindGroupCommit, "billing|orders", n, 0, n-1, func(i int) int64 { return int64(1000 + 10*i) })
	r.cumulSeed(collector.KindGroupCommit, "billing|payments", n, 0, n-1, func(i int) int64 { return int64(500 + 5*i) })
	r.cumulSeed(collector.KindGroupCommit, "billing|left", n, 0, mid, func(i int) int64 { return int64(2 * i) })
	// the pair of a group whose ID is "billing|other"
	r.cumulSeed(collector.KindGroupCommit, "billing|other|left", n, 0, n-1, func(i int) int64 { return int64(1000 * i) })
	r.cumulSeed(collector.KindGroupTotal, "billing", n, 0, n-1, func(int) int64 { return 100 })
	r.cumulSeed(collector.KindGroupParts, "billing", n, 0, n-1, func(int) int64 { return 3 })

	a := r.cumulRead("c1", "billing", "24h")
	if a.State != "ok" || a.Step != 300 || a.From != t0.Truncate(5*time.Minute).Unix()-int64(n-1)*300 {
		t.Fatalf("state %q, step %d, from %d", a.State, a.Step, a.From)
	}
	if want := []string{"left", "orders", "payments"}; !slices.Equal(a.Topics, want) {
		t.Errorf("topics = %v, want %v", a.Topics, want)
	}
	read, written := make([]int64, n), make([]int64, n)
	for i := range read {
		read[i] = int64(15*i + 2*min(i, mid))
		written[i] = read[i] + 100
	}
	if got := cumulValues(a.Read); !slices.Equal(got, read) {
		t.Errorf("read = %v", got)
	}
	if got := cumulValues(a.Written); !slices.Equal(got, written) {
		t.Errorf("written = %v", got)
	}
	if len(a.Marks) != 0 {
		t.Errorf("marks = %v", a.Marks)
	}
}

func TestCumulRouteOfAShareGroup(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: topologie\n")
	r.c.coll.CollectTopology(r.ctx)
	a := r.cumulRead("c1", "mail-queue", "24h")
	if a.State != "share" || len(a.Topics) != 0 || len(a.Written) != 0 || a.Worst != nil {
		t.Errorf("answer: %+v", a)
	}
}

func TestCumulRouteWithoutMeasure(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	a := r.cumulRead("c1", "billing", "6h")
	if a.State != "empty" || len(a.Topics) == 0 || len(a.Written) != 0 || len(a.Read) != 0 || a.Worst != nil || a.Rates != nil {
		t.Errorf("answer: %+v", a)
	}
}

// cumulLag seeds a group billing with one topic over the n slots that end at t0: its position moves by 100 a slot, and
// lag is its total lag, by slot.
func (r *rig) cumulLag(n int, lag func(i int) int64) {
	r.t.Helper()
	r.cumulSeed(collector.KindGroupCommit, "billing|orders", n, 0, n-1, func(i int) int64 { return int64(100 * i) })
	r.cumulSeed(collector.KindGroupTotal, "billing", n, 0, n-1, lag)
}

// cumulWorst checks that the worst of the answer is the lag of the column that its date falls in, and gives the column.
func cumulWorst(t *testing.T, a cumulativeData) int {
	t.Helper()
	if a.Worst == nil {
		t.Fatalf("no worst: %+v", a)
	}
	i := int((a.Worst.T - a.From) / a.Step)
	if i < 0 || i >= len(a.Written) || a.Written[i] == nil || *a.Written[i]-*a.Read[i] != a.Worst.Lag {
		t.Fatalf("the column %d does not hold the worst %+v", i, *a.Worst)
	}
	return i
}

func cumulRig(t *testing.T) *rig {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	return r
}

// The date of the slot i of the n slots that end at t0.
func cumulSlot(n, i int) int64 { return t0.Truncate(5*time.Minute).Unix() - int64(n-1-i)*300 }

func TestCumulWorstInTheSlotInProgress(t *testing.T) {
	r := cumulRig(t)
	const n = 288
	// Nothing for 280 slots, then 1000 more a slot: the largest lag is that of the slot in progress.
	r.cumulLag(n, func(i int) int64 { return int64(1000 * max(i-279, 0)) })
	r.cumulSeed(collector.KindGroupBehind, "billing", n, 0, n-1, func(i int) int64 { return int64(i) })
	a := r.cumulRead("c1", "billing", "24h")
	if i := cumulWorst(t, a); i != n-1 || a.Worst.T != cumulSlot(n, n-1) || a.Worst.Lag != 8000 {
		t.Errorf("worst %+v in the column %d", *a.Worst, i)
	}
	if a.Worst.Behind == nil || *a.Worst.Behind != n-1 {
		t.Errorf("behind = %v, want %d", a.Worst.Behind, n-1)
	}
	// The slot in progress bounds nothing: the rates end at the one before. The position moves by 100 a slot, and the
	// lag by 1000 from the slot 279.
	if a.Rates == nil || a.Rates.From != cumulSlot(n, 279) || a.Rates.To != cumulSlot(n, n-2) {
		t.Fatalf("rates = %+v", a.Rates)
	}
	if a.Rates.Read != 100.0/300 || a.Rates.Written != 1100.0/300 {
		t.Errorf("rates = %+v", *a.Rates)
	}
}

func TestCumulWorstAtTheFirstPoint(t *testing.T) {
	r := cumulRig(t)
	const n = 288
	r.cumulLag(n, func(i int) int64 { return int64(1000 - i) })
	a := r.cumulRead("c1", "billing", "24h")
	if i := cumulWorst(t, a); i != 0 || a.Worst.Lag != 1000 {
		t.Errorf("worst %+v in the column %d", *a.Worst, i)
	}
	if a.Rates != nil {
		t.Errorf("rates = %+v", *a.Rates)
	}
	if a.Worst.Behind != nil {
		t.Errorf("behind = %d without measure", *a.Worst.Behind)
	}
	// Nothing was read at the first sample: the writes reached that before the window.
	if a.Worst.Own != nil {
		t.Errorf("own = %d", *a.Worst.Own)
	}
}

func TestCumulNoLagHasNoRates(t *testing.T) {
	r := cumulRig(t)
	const n = 288
	r.cumulLag(n, func(int) int64 { return 0 })
	a := r.cumulRead("c1", "billing", "24h")
	if i := cumulWorst(t, a); i != 0 || a.Worst.Lag != 0 || a.Rates != nil {
		t.Errorf("column %d, worst %+v, rates %+v", i, *a.Worst, a.Rates)
	}
	if a.Worst.Own == nil || *a.Worst.Own != 0 {
		t.Errorf("own = %v, want 0", a.Worst.Own)
	}
}

func TestCumulNoRatesWhenThePositionWentBack(t *testing.T) {
	r := cumulRig(t)
	const n = 288
	// The position goes back by 5000 at the slot 100, in the stretch that widens up to the slot 150.
	position := func(i int) int64 {
		if i >= 100 {
			return int64(100*i - 5000)
		}
		return int64(100 * i)
	}
	lag := func(i int) int64 {
		switch {
		case i >= 100 && i <= 150:
			return int64(5000 + 10*(i-99))
		}
		return 0
	}
	r.cumulSeed(collector.KindGroupCommit, "billing|orders", n, 0, n-1, position)
	r.cumulSeed(collector.KindGroupTotal, "billing", n, 0, n-1, lag)
	r.cumulSeed(collector.KindGroupLag, "billing|orders", n, 0, n-1, lag)
	a := r.cumulRead("c1", "billing", "24h")
	if i := cumulWorst(t, a); i != 150 {
		t.Errorf("worst in the column %d", i)
	}
	if len(a.Marks) != 1 || a.Marks[0].Kind != "back" {
		t.Fatalf("marks = %v", a.Marks)
	}
	if a.Rates != nil {
		t.Errorf("rates = %+v", *a.Rates)
	}
}

func TestCumulColumnsOfFifteenDays(t *testing.T) {
	r := cumulRig(t)
	const n = 15 * 288
	// A peak of one slot, 6 slots into the column 100, and a lag that rises in the last hour.
	r.cumulLag(n, func(i int) int64 {
		switch {
		case i == 100*12+6:
			return 9000
		case i == n-1:
			return 7
		case i >= n-12:
			return 500
		}
		return 0
	})
	a := r.cumulRead("c1", "billing", "15d")
	if a.State != "ok" || a.Step != 3600 || len(a.Written) != 15*24 || a.From != cumulSlot(n, 0) {
		t.Fatalf("state %q, step %d, %d columns, from %d", a.State, a.Step, len(a.Written), a.From)
	}
	if i := cumulWorst(t, a); i != 100 || a.Worst.T != cumulSlot(n, 100*12+6) || a.Worst.Lag != 9000 {
		t.Errorf("worst %+v in the column %d", *a.Worst, i)
	}
	// The column of the peak keeps it whole, with what was read at its own slot; the last one keeps the most recent.
	if *a.Read[100] != 100*(100*12+6) {
		t.Errorf("read of the peak = %d", *a.Read[100])
	}
	last := len(a.Written) - 1
	if lag := *a.Written[last] - *a.Read[last]; lag != 7 {
		t.Errorf("lag of the last column = %d", lag)
	}
	if a.Rates == nil || a.Rates.To != a.Worst.T || a.Rates.From != cumulSlot(n, 99*12) {
		t.Errorf("rates = %+v", a.Rates)
	}
}

func TestCumulStepByWindow(t *testing.T) {
	for window, want := range map[time.Duration]int64{
		6 * time.Hour: 300, 24 * time.Hour: 300, 72 * time.Hour: 900, 7 * 24 * time.Hour: 1800, 15 * 24 * time.Hour: 3600,
	} {
		if got := cumulativeStep(window); got != want {
			t.Errorf("step of %v = %d, want %d", window, got, want)
		}
	}
}

func TestCumulRouteOfTwoRunsOnTheSameDay(t *testing.T) {
	r := cumulRig(t)
	const n, mid = 288, 143
	seed := func(first int) {
		r.cumulSeed(collector.KindGroupCommit, "billing|orders", n, first, n-1, func(i int) int64 { return int64(1000 + 10*i) })
		r.cumulSeed(collector.KindGroupTotal, "billing", n, first, n-1, func(int) int64 { return 100 })
	}
	seed(0)
	// A restarted server writes its own segment over slots that the first run already stored.
	first := r.c.hist
	second, err := store.OpenHistory(r.ctx, filepath.Dir(filepath.Dir(first.Dir())), "demo",
		clock.NewManual(t0.Add(time.Hour)), config.Retention{})
	if err != nil {
		t.Fatal(err)
	}
	r.c.hist = second
	seed(mid)
	r.c.hist = first
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	a := r.cumulRead("c1", "billing", "24h")
	read, written := make([]int64, n), make([]int64, n)
	for i := range read {
		read[i] = int64(10 * i)
		written[i] = read[i] + 100
	}
	if got := cumulValues(a.Read); !slices.Equal(got, read) {
		t.Errorf("read = %v", got)
	}
	if got := cumulValues(a.Written); !slices.Equal(got, written) {
		t.Errorf("written = %v", got)
	}
	if len(a.Marks) != 0 {
		t.Errorf("marks = %v", a.Marks)
	}
}

func TestCumulNoRatesWhenThePartitionsChanged(t *testing.T) {
	r := cumulRig(t)
	const n = 288
	r.cumulLag(n, func(i int) int64 {
		if i >= 100 && i <= 150 {
			return int64(10 * (i - 99))
		}
		return 0
	})
	// The change is on the slot of the worst: the move that ends there is not counted.
	r.cumulSeed(collector.KindGroupParts, "billing", n, 0, n-1, func(i int) int64 {
		if i >= 150 {
			return 4
		}
		return 3
	})
	a := r.cumulRead("c1", "billing", "24h")
	if i := cumulWorst(t, a); i != 150 {
		t.Errorf("worst in the column %d", i)
	}
	if a.Rates != nil {
		t.Errorf("rates = %+v", *a.Rates)
	}
}

func TestCumulNoRatesWhenAnOldMarkIsNotShown(t *testing.T) {
	r := cumulRig(t)
	const n = 288
	// A move back in the stretch that widens up to the slot 150, then 25 more after it.
	odd := func(i int) bool { return i >= 200 && i < 250 && i%2 == 1 }
	position := func(i int) int64 {
		v := int64(100 * i)
		if i >= 100 {
			v -= 5000
		}
		if odd(i) {
			v -= 1000
		}
		return v
	}
	lag := func(i int) int64 {
		switch {
		case i >= 100 && i <= 150:
			return int64(5000 + 10*(i-99))
		case odd(i):
			return 1100
		}
		return 0
	}
	r.cumulSeed(collector.KindGroupCommit, "billing|orders", n, 0, n-1, position)
	r.cumulSeed(collector.KindGroupTotal, "billing", n, 0, n-1, lag)
	r.cumulSeed(collector.KindGroupLag, "billing|orders", n, 0, n-1, lag)
	a := r.cumulRead("c1", "billing", "24h")
	if i := cumulWorst(t, a); i != 150 {
		t.Errorf("worst in the column %d", i)
	}
	if len(a.Marks) != 20 || a.Marks[0].T <= a.Worst.T {
		t.Fatalf("marks = %v", a.Marks)
	}
	if a.Rates != nil {
		t.Errorf("rates = %+v", *a.Rates)
	}
}

func TestCumulOwn(t *testing.T) {
	at := func(tm, written, read int64) cumulativeSample {
		return cumulativeSample{T: tm, Written: written, Read: read, Present: true}
	}
	own := func(v int64) *int64 { return &v }
	for name, c := range map[string]struct {
		samples []cumulativeSample // the last one is the worst
		want    *int64
	}{
		"between two samples": {[]cumulativeSample{at(0, 100, 0), at(300, 200, 50), at(600, 400, 150)}, own(450)},
		"across a hole": {[]cumulativeSample{at(0, 100, 0), {T: 300}, {T: 600}, at(900, 200, 50), at(1200, 400, 150)},
			own(750)},
		"before the window": {[]cumulativeSample{at(0, 100, 0), at(300, 200, 50)}, nil},
		"no lag":            {[]cumulativeSample{at(0, 100, 0), at(300, 200, 200)}, own(0)},
	} {
		t.Run(name, func(t *testing.T) {
			got := cumulativeOwn(c.samples, c.samples[len(c.samples)-1])
			if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
				shown := func(p *int64) any {
					if p == nil {
						return nil
					}
					return *p
				}
				t.Errorf("own = %v, want %v", shown(got), shown(c.want))
			}
		})
	}
}

func TestCumulOwnIsReadOnTheSamplesNotTheColumns(t *testing.T) {
	r := cumulRig(t)
	const n, stop, w = 15 * 288, 900, 1000
	// The position stops between the slots 900 and 901, up to the slot 1000. The column of an hour that holds the
	// slot 900 keeps its slot 911, whose lag is larger.
	position := func(i int) int64 {
		if i > stop && i <= w {
			return 100*stop + 50
		}
		return int64(100 * i)
	}
	r.cumulSeed(collector.KindGroupCommit, "billing|orders", n, 0, n-1, position)
	r.cumulSeed(collector.KindGroupTotal, "billing", n, 0, n-1, func(i int) int64 { return int64(100*i) - position(i) })
	a := r.cumulRead("c1", "billing", "15d")
	if a.Worst == nil || a.Worst.T != cumulSlot(n, w) {
		t.Fatalf("worst = %+v", a.Worst)
	}
	// The writes reached 90,050 half-way between the slots 900 and 901.
	if want := int64((w-stop)*300 - 150); a.Worst.Own == nil || *a.Worst.Own != want {
		t.Errorf("own = %v, want %d", a.Worst.Own, want)
	}
}
