package clusters

import (
	"context"
	"testing"

	"koncierge/internal/series"
	"koncierge/internal/streams"
)

func writesApp(state string) streams.Application {
	return streams.Application{Name: "orders", State: state,
		Repartitions: []streams.Repartition{{Topic: "orders-agg-repartition"}},
		Stores:       []streams.Store{{Name: "agg", Changelog: "orders-agg-changelog"}}}
}

// a change at day 3 (the topology of day 0 was replaced by the one that appeared at day 3), now at day 20
func writesIn(app streams.Application) streamsLivesIn {
	h := streamsHistory{Read: true,
		Events:   map[string][]streams.TopicEvent{"orders": {{Topic: "orders-agg-changelog", Created: true, Hi: 3 * tDay, ID: "N"}}},
		Appeared: map[string]int64{"orders-agg-repartition": tDay, "orders-agg-changelog": tDay}}
	return streamsLivesIn{Apps: []streams.Application{app}, Hist: h, Now: 20 * tDay,
		Facts:  streamsFacts{Members: map[string][]streams.Member{"orders": {{ID: "m", Assigned: map[string][]int32{"other": {0}}}}}, Unread: map[string]bool{}, Undescribed: map[string]bool{}},
		Writes: map[string]lastWrite{"orders-agg-changelog": {At: 3*tDay - tMin}},
		Frozen: map[string]bool{"orders-agg-repartition": true}}
}

func TestStreamsLivesAbandonedNeedsAWholeGroupAndAChangeSeen(t *testing.T) {
	in := writesIn(writesApp("Stable"))
	got := streamsLivesFrom(in)
	if got["orders-agg-repartition"].Status != streams.StatusAbandoned || got["orders-agg-changelog"].Status != streams.StatusAbandoned {
		t.Fatalf("both topics of the old topology are abandoned: %+v", got)
	}
	if ab := streamsAbandonedOf(got); len(ab) != 2 {
		t.Fatalf("abandoned: %v", ab)
	}

	// the group is rebalancing: its repartitions are not judged; the changelog still is (it does not need the group)
	if s := streamsLivesFrom(writesIn(writesApp("PreparingRebalance")))["orders-agg-repartition"].Status; s == streams.StatusAbandoned {
		t.Fatal("a group that is not Stable never makes a repartition abandoned")
	}
	// refused: unknown, not abandoned
	in = writesIn(writesApp("Stable"))
	in.Facts.Undescribed["orders"] = true
	if s := streamsLivesFrom(in)["orders-agg-repartition"].Status; s == streams.StatusAbandoned {
		t.Fatal("a group refused is never judged")
	}
	// the history was not read: no change is known, nothing is abandoned
	in = writesIn(writesApp("Stable"))
	in.Hist = streamsHistory{}
	if ab := streamsAbandonedOf(streamsLivesFrom(in)); len(ab) != 0 {
		t.Fatalf("no history, no abandon: %v", ab)
	}
}

func TestStreamsLivesAnOpenWriteIsNeverTheDateOfAChangelogAbandoned(t *testing.T) {
	in := writesIn(writesApp("Stable"))
	in.Writes = map[string]lastWrite{"orders-agg-changelog": {At: 3*tDay - tMin, Open: true}}
	l := streamsLivesFrom(in)["orders-agg-changelog"]
	if l.Status == streams.StatusAbandoned || l.Life.LastWrite != 0 || l.OpenSince != 3*tDay-tMin {
		t.Fatalf("a write older than the data is unknown for the abandon, kept for the orphans: %+v", l)
	}
	in.Writes = nil
	if l := streamsLivesFrom(in)["orders-agg-changelog"]; l.Status != streams.StatusUnknown {
		t.Fatalf("no write dated is unknown: %+v", l)
	}
}

func TestStreamsLivesCountsWhatIsAssignedToTheGroup(t *testing.T) {
	in := writesIn(writesApp("Stable"))
	in.Facts.Members["orders"] = []streams.Member{{ID: "a", Assigned: map[string][]int32{"orders-agg-repartition": {0, 1}}}, {ID: "b", Assigned: map[string][]int32{"orders-agg-repartition": {2}}}}
	l := streamsLivesFrom(in)["orders-agg-repartition"]
	if l.Life.Assigned != 3 || l.Status == streams.StatusAbandoned {
		t.Fatalf("a repartition that is read is live: %+v", l)
	}
}

func marked(vals ...int64) *writeMark {
	m := &writeMark{}
	for i, v := range vals {
		m.add(int64(i+1)*300, v)
	}
	return m
}

func TestStreamsFrozenFromNeedsTwoPointsWithoutARise(t *testing.T) {
	want := map[string]string{"g|still": "still", "g|moving": "moving", "g|once": "once", "g|none": "none"}
	got := streamsFrozenFrom(want, map[string]*writeMark{
		"g|still": marked(5, 5, 5), "g|moving": marked(5, 5, 6), "g|once": marked(5), "g|none": nil, "g|stranger": marked(1, 1)})
	if len(got) != 1 || !got["still"] {
		t.Fatalf("only the topic with two points and no rise is frozen: %v", got)
	}
}

func TestStreamsFrozenOfNothingReadIsNotFrozen(t *testing.T) {
	apps := []streams.Application{writesApp("Stable")}
	if got := (&Cluster{}).streamsFrozenOf(context.Background(), apps, 20*tDay); got != nil {
		t.Fatalf("without a collection: %v", got)
	}
	r := newRig(t)
	r.run(4)
	if got := r.c.streamsFrozenOf(r.ctx, apps, r.clk.Now().UnixMilli()); len(got) != 0 {
		t.Fatalf("a group that has no series is not frozen: %v", got)
	}
}

func TestStreamsStillFromJudgesTheDay(t *testing.T) {
	const from, to = int64(1000000), int64(1000000 + 86400)
	still := func(first, last int64, lo, hi float64) *startSpan {
		return &startSpan{first: first, last: last, lo: lo, hi: hi}
	}
	covered := func() map[string]*startSpan {
		return map[string]*startSpan{"t/0": still(from, to, 7, 7), "t/1": still(from+3600, to-3600, 9, 9)}
	}
	gib := float64(1 << 30)
	cases := []struct {
		name     string
		spans    map[string]*startSpan
		sizes    []float64
		replicas int
		still    int64
		growth   int64
	}{
		{"grows by more than 1 GiB over three copies", covered(), []float64{10 * gib, 12 * gib, 16 * gib}, 3, streams.StuckAfterMs, 2 * int64(1<<30)},
		{"grows by less than the threshold: still reported, the check decides", covered(), []float64{10 * gib, 10.5 * gib}, 1, streams.StuckAfterMs, int64(gib / 2)},
		{"does not grow", covered(), []float64{5 * gib, 5 * gib}, 1, streams.StuckAfterMs, 0},
		{"no size read", covered(), nil, 1, streams.StuckAfterMs, 0},
		{"day not covered at the beginning", map[string]*startSpan{"t/0": still(from+3601, to, 7, 7)}, []float64{1, 2 * gib}, 1, 0, 0},
		{"day not covered at the end", map[string]*startSpan{"t/0": still(from, to-3601, 7, 7)}, []float64{1, 2 * gib}, 1, 0, 0},
		{"no series: silence", nil, []float64{1, 2 * gib}, 1, 0, 0},
		{"unknown replication factor: silence", covered(), []float64{1, 2 * gib}, 0, 0, 0},
		{"the start moves on one partition", map[string]*startSpan{"t/0": still(from, to, 7, 7), "t/1": still(from, to, 9, 10)}, []float64{1, 2 * gib}, 1, 0, 0},
	}
	for _, c := range cases {
		s, g := streamsStillFrom(c.spans, from, to, c.sizes, c.replicas)
		if s != c.still || g != c.growth {
			t.Errorf("%s: got (%d, %d), want (%d, %d)", c.name, s, g, c.still, c.growth)
		}
	}
}

// A stored block reaches back before the window: a rise of the day before is not a rise of the last day.
func TestMarkFromIgnoresThePointsBeforeTheWindow(t *testing.T) {
	b := series.Block{Start: 1000, Step: 100, Vals: []int64{1, 5, 9, 9, 9}}
	m := &writeMark{}
	markFrom(m, b, 1200)
	if m.n != 3 || m.first != 1200 || m.change != 0 || !m.covered() {
		t.Fatalf("only the points from 1200 are taken, with no rise: %+v", *m)
	}
	whole := &writeMark{}
	markFrom(whole, b, 0)
	if whole.n != 5 || whole.change == 0 {
		t.Fatalf("the whole block rises: %+v", *whole)
	}
}

func TestStreamsDropUncoveredKeepsTheMarksThatReachBothEndsOfTheDay(t *testing.T) {
	const from, to = int64(1000000), int64(1000000 + 86400)
	mk := func(first, last int64) *writeMark { return &writeMark{first: first, last: last, n: 2} }
	marks := map[string]*writeMark{
		"whole": mk(from+3600, to-3600), "two points in the middle": mk(from+40000, from+40300),
		"late start": mk(from+3601, to), "early stop": mk(from, to-3601)}
	streamsDropUncovered(marks, from, to)
	if len(marks) != 1 || marks["whole"] == nil {
		t.Fatalf("only the mark that reaches both ends stays: %v", marks)
	}
}
