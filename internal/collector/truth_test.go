package collector

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

// truthRig replays a scenario against the simulator at a manual clock, and holds the bounds of a
// delay to the truth: when each end was reached, written down at every step, second by second
// for a short scenario. The age of the message at a commit is read there, never from the marks.
type truthRig struct {
	t       *testing.T
	ctx     context.Context
	clk     *clock.Manual
	src     *sim.Cluster
	cfg     config.Cluster
	dir     string
	hist    *store.History
	coll    *Cluster
	topic   string
	step    time.Duration
	elapsed time.Duration
	truth   map[int32]*truth
	seen    map[string]*widths // by group
}

// widths is what was measured of the bounds of a group over a scenario.
type widths struct {
	measures, open int
	width          []int64 // ms, closed bounds only
	worstShare     float64 // widest bound over the true delay, closed bounds, delays of a minute or more
}

func newTruthRig(t *testing.T, spec sim.Spec, topic string, step time.Duration) *truthRig {
	t.Helper()
	clk := clock.NewManual(start)
	r := &truthRig{t: t, ctx: context.Background(), clk: clk, cfg: testConfig(), dir: t.TempDir(), src: sim.NewSpec(spec, clk),
		topic: topic, step: step, truth: map[int32]*truth{}, seen: map[string]*widths{}}
	r.open()
	t.Cleanup(func() { r.hist.Close() })
	return r
}

// open starts a collector on the same simulator and the same history: a restart when called again.
func (r *truthRig) open() {
	r.t.Helper()
	hist, err := store.OpenHistory(r.ctx, r.dir, r.cfg.ID, r.clk, r.cfg.Retention)
	if err != nil {
		r.t.Fatal(err)
	}
	r.hist = hist
	r.coll = New(r.cfg, r.src, hist, Options{Clock: r.clk})
}

// restart stops Koncierge cleanly, as a stop writes the marks, and starts it again.
func (r *truthRig) restart() {
	r.t.Helper()
	r.coll.marksAt = time.Time{}
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.open()
}

// record writes down the end of each partition now.
func (r *truthRig) record() {
	s, err := r.src.Offsets(r.ctx, []string{r.topic}, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	for p, e := range s.End[r.topic] {
		if r.truth[p] == nil {
			r.truth[p] = &truth{}
		}
		r.truth[p].record(s.At, e)
	}
}

// advance lets d pass, a step at a time. With collect, the collector reads the offsets every
// 15 s and a capture every 30 s, and verifies the bounds every checkEvery (0: never).
func (r *truthRig) advance(d time.Duration, collect bool, checkEvery time.Duration) {
	r.t.Helper()
	for end := r.elapsed + d; r.elapsed < end; r.elapsed += r.step {
		r.record()
		if collect && r.elapsed%(15*time.Second) == 0 {
			if r.elapsed%(30*time.Second) == 0 {
				r.coll.CollectTopology(r.ctx)
			}
			r.coll.CollectOffsets(r.ctx)
			if checkEvery > 0 && r.elapsed%checkEvery == 0 {
				r.verify()
			}
		}
		r.clk.Advance(r.step)
	}
}

// delay is the true delay of a group at the last reading, in ms: the age of the oldest message
// a partition has still to read, as the truth saw it.
func (r *truthRig) delay(group string) int64 {
	snap := r.coll.Latest().Offsets
	var worst int64
	for p, commit := range snap.Commits[group][r.topic] {
		worst = max(worst, r.truth[p].age(commit, snap.At))
	}
	return worst
}

// bounds gives the bounds of a group on the topic at the last reading.
func (r *truthRig) bounds(group string) (b boundsOf, ok bool) {
	for _, g := range r.coll.Live().Lags {
		if g.Group == group && g.Topic == r.topic && g.Behind != nil {
			return boundsOf{g.Behind.Lo, g.Behind.Hi, g.Behind.Open}, true
		}
	}
	return boundsOf{}, false
}

type boundsOf struct {
	lo, hi int64
	open   bool
}

// check fails when the true delay of the group is outside its bounds, and says what it measured.
func (r *truthRig) check(group string) {
	r.t.Helper()
	b, ok := r.bounds(group)
	if !ok {
		r.t.Fatalf("%s: no bounds", group)
	}
	truth, tol := r.delay(group), r.step.Milliseconds() // sampled at each step, the truth is known within it
	if truth < b.lo-tol || (!b.open && truth > b.hi+tol) {
		r.t.Fatalf("%s at %v: true delay %d ms outside [%d, %d] open=%v", group, r.elapsed, truth, b.lo, b.hi, b.open)
	}
	w := r.seen[group]
	if w == nil {
		w = &widths{}
		r.seen[group] = w
	}
	w.measures++
	if b.open {
		w.open++
		return
	}
	w.width = append(w.width, b.hi-b.lo)
	if truth >= time.Minute.Milliseconds() { // below, the share of a bound of a cycle says nothing
		w.worstShare = max(w.worstShare, float64(b.hi-b.lo)/float64(truth))
	}
}

// verify checks every group that reads the topic.
func (r *truthRig) verify() {
	r.t.Helper()
	for _, g := range r.coll.Live().Lags {
		if g.Topic == r.topic {
			r.check(g.Group)
		}
	}
}

// report writes the widths of the bounds a scenario measured, one line a group; the line is
// what the notes of the lot copy.
func (r *truthRig) report(scenario string) {
	r.t.Helper()
	for _, group := range slices.Sorted(mapKeys(r.seen)) {
		w := r.seen[group]
		slices.Sort(w.width)
		pick := func(q float64) float64 {
			if len(w.width) == 0 {
				return 0
			}
			return float64(w.width[min(int(q*float64(len(w.width))), len(w.width)-1)]) / 1000
		}
		r.t.Logf("WIDTH %-4s %-9s measures=%d open=%d width_s: median=%.0f p95=%.0f max=%.0f  max_share_of_delay=%.2f",
			scenario, group, w.measures, w.open, pick(.5), pick(.95), pick(1), w.worstShare)
	}
}

func mapKeys[V any](m map[string]V) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
