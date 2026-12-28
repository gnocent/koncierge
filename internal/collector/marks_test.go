package collector

import (
	"context"
	"slices"
	"sort"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestMarksBracket(t *testing.T) {
	var m marks
	for _, e := range []struct{ end, at int64 }{{100, 0}, {100, 15}, {200, 30}, {200, 45}, {300, 60}} {
		m = m.observe(e.end, e.at*1000, e.at*1000+100)
	}
	if len(m) != 3 {
		t.Fatalf("a mark per end: %+v", m)
	}
	// Offset 150 appeared after the end last read 100, at 15 s, and before it
	// read 200, at 30 s and the time of the reading.
	lo, hi, open := m.behind(150, 75_000, 75_100)
	if open || lo != 44_900 || hi != 60_100 {
		t.Errorf("behind: %d %d %v", lo, hi, open)
	}
	if lo, hi, open := m.behind(300, 75_000, 75_100); lo != 0 || hi != 0 || open {
		t.Errorf("caught up: %d %d %v", lo, hi, open)
	}
	if lo, _, open := m.behind(50, 75_000, 75_100); !open || lo != 74_900 {
		t.Errorf("older than all: %d %v", lo, open)
	}
	if m = m.observe(10, 90_000, 90_100); len(m) != 1 || m[0].end != 10 {
		t.Errorf("a log that goes back starts over: %+v", m)
	}
}

// Thinning keeps the marks within their size, and a bracket within a share of
// its age, over a fortnight of readings.
func TestMarksThin(t *testing.T) {
	var m marks
	const step = 15_000
	const n = 15 * 24 * 240
	for i := range int64(n) {
		m = m.observe(i*10, i*step, i*step+50)
		if len(m) > maxMarks {
			t.Fatalf("%d marks", len(m))
		}
	}
	now := int64(n-1) * step
	for _, age := range []int64{5 * 60_000, 3_600_000, 24 * 3_600_000, 10 * 24 * 3_600_000} {
		offset := (now - age) / step * 10
		lo, hi, open := m.behind(offset, now, now+50)
		if open {
			t.Fatalf("age %d: open", age)
		}
		if lo > age+step || hi < age-step {
			t.Errorf("age %d outside [%d, %d]", age, lo, hi)
		}
		if width := hi - lo; width > age/2 {
			t.Errorf("age %d: a bracket of %d", age, width)
		}
	}
}

// truth records when each end was reached, second by second: the date of a
// message by the real log, not by what the collection saw.
type truth struct {
	at  []int64
	end []int64
}

func (tr *truth) record(ms, end int64) {
	tr.at, tr.end = append(tr.at, ms), append(tr.end, end)
}

// age is how long the message at offset has been in the log at ms.
func (tr *truth) age(offset, ms int64) int64 {
	i := sort.Search(len(tr.end), func(i int) bool { return tr.end[i] > offset })
	if i == len(tr.end) {
		return 0
	}
	return ms - tr.at[i]
}

// behindScenario is a situation the bounds of a delay are held to the truth in, named as in the
// scenarios of the bench (S1 to S4, S10).
type behindScenario struct {
	name string
	spec func(t *testing.T) sim.Spec
	// before lets the simulator run unread, so that what the groups read is older than any mark.
	before time.Duration
	run    time.Duration
	// each runs after the reading at the given age, once.
	steps []behindStep
	// final checks what the scenario ends on.
	final func(t *testing.T, r *truthRig)
	// measures is the least number of checks; the first minute is not checked.
	measures int
}

type behindStep struct {
	at time.Duration
	do func(t *testing.T, r *truthRig)
}

func stopGroup(name string) func(t *testing.T, r *truthRig) {
	return func(t *testing.T, r *truthRig) {
		t.Helper()
		if err := r.src.SetGroupBehaviour(name, sim.Stopped); err != nil {
			t.Fatal(err)
		}
	}
}

func (r *truthRig) final(group string) boundsOf {
	b, ok := r.bounds(group)
	if !ok {
		r.t.Fatalf("%s: no bounds at the end", group)
	}
	return b
}

// The true delay stays between the bounds at each measure, for every behaviour and every
// production, and the width of the bounds is written down for each scenario.
func TestBehindHoldsTheTruth(t *testing.T) {
	topic := func(tp sim.TopicSpec) sim.TopicSpec { tp.Name, tp.Age = "t", time.Second; return tp }
	small := func(t *testing.T, tp sim.TopicSpec, groups ...sim.GroupSpec) sim.Spec {
		spec, err := sim.Preset("small")
		if err != nil {
			t.Fatal(err)
		}
		spec.Topics, spec.Groups = []sim.TopicSpec{topic(tp)}, groups
		return spec
	}
	all := func(name string, g sim.GroupSpec) sim.GroupSpec { g.Name, g.Topics = name, []string{"t"}; return g }
	scenarios := []behindScenario{
		{
			// S2 (a consumer stopped while the production goes on), S4 (commits a minute apart) and
			// the slow ones, on a smooth production. The topic is a day old: what the stopped group
			// reads has no mark, and its delay has no known end.
			name: "S2+S4",
			spec: func(t *testing.T) sim.Spec {
				spec, err := sim.Preset("small")
				if err != nil {
					t.Fatal(err)
				}
				spec.Topics = []sim.TopicSpec{{Name: "t", Partitions: 3, RateMsgsPerSec: 30}}
				spec.Groups = []sim.GroupSpec{
					{Name: "up", Topics: []string{"t"}},
					{Name: "stopped", Topics: []string{"t"}, Behaviour: sim.Stopped, Lag: 300},
					{Name: "lagging", Topics: []string{"t"}, Behaviour: sim.Lagging, Lag: 600},
					{Name: "growing", Topics: []string{"t"}, Behaviour: sim.Growing, RateMsgsPerSec: 15, Lag: 100},
					{Name: "batch", Topics: []string{"t"}, CommitEvery: time.Minute},
				}
				return spec
			},
			run: 40 * time.Minute, measures: 5 * 150,
			final: func(t *testing.T, r *truthRig) {
				// A stopped group ages with the clock, whatever its lag in messages. It stopped
				// before the first reading: its delay has no known end.
				if b := r.final("stopped"); !b.open || b.lo < 39*60_000 {
					t.Errorf("stopped: %+v", b)
				}
			},
		},
		{
			// S1: a production in bursts of half a minute ten minutes apart, and consumers that do not
			// mind (S4 among them, committing every five minutes): a rate would charge the silence
			// to the bursts.
			name: "S1",
			spec: func(t *testing.T) sim.Spec {
				return small(t, sim.TopicSpec{Partitions: 3, RateMsgsPerSec: 30, Burst: &sim.Burst{Every: 10 * time.Minute, Lasts: 30 * time.Second}},
					all("up", sim.GroupSpec{}), all("lagging", sim.GroupSpec{Behaviour: sim.Lagging, Lag: 600}), all("batch", sim.GroupSpec{CommitEvery: time.Minute}),
					all("batch5", sim.GroupSpec{CommitEvery: 5 * time.Minute}), all("growing", sim.GroupSpec{Behaviour: sim.Growing, RateMsgsPerSec: 20, Lag: 100}))
			},
			run: 90 * time.Minute, measures: 5 * 300,
		},
		{
			// S3: the production stops after twenty minutes, one consumer stopped before it and
			// the others on. What is caught up has no delay and the stopped one goes on ageing.
			name: "S3",
			spec: func(t *testing.T) sim.Spec {
				return small(t, sim.TopicSpec{Partitions: 3, RateMsgsPerSec: 30, Burst: &sim.Burst{Every: time.Minute, Lasts: time.Minute, StopAfter: 20 * time.Minute}},
					all("up", sim.GroupSpec{}), all("gone", sim.GroupSpec{}), all("lagging", sim.GroupSpec{Behaviour: sim.Lagging, Lag: 600}))
			},
			run: 60 * time.Minute, measures: 3 * 200,
			steps: []behindStep{{10 * time.Minute, stopGroup("gone")}},
			final: func(t *testing.T, r *truthRig) {
				if b := r.final("up"); b.lo != 0 || b.hi != 0 || b.open {
					t.Errorf("a group caught up on a topic that stopped: %+v", b)
				}
				if b := r.final("gone"); b.open || b.lo < 45*60_000 || b.hi < 49*60_000 {
					t.Errorf("a group stopped before the production did: %+v", b)
				}
			},
		},
		{
			// S10: a group empty for a long time, six hours here, with the position it left.
			// Koncierge has marks from the start of its run only: the delay is beyond its lower
			// bound, with no upper one.
			name: "S10",
			spec: func(t *testing.T) sim.Spec {
				return small(t, sim.TopicSpec{Partitions: 3, RateMsgsPerSec: 30}, all("up", sim.GroupSpec{}), all("old", sim.GroupSpec{Behaviour: sim.Stopped, Lag: 300}))
			},
			before: 6 * time.Hour, run: 40 * time.Minute, measures: 2 * 150,
			final: func(t *testing.T, r *truthRig) {
				if b := r.final("old"); !b.open || b.lo < 39*60_000 {
					t.Errorf("old: %+v", b)
				}
			},
		},
		{
			// S10 on a topic that deletes after an hour: the position is gone from the log too.
			name: "S10+ret",
			spec: func(t *testing.T) sim.Spec {
				return small(t, sim.TopicSpec{Partitions: 3, RateMsgsPerSec: 30, Retention: time.Hour}, all("up", sim.GroupSpec{}), all("old", sim.GroupSpec{Behaviour: sim.Stopped, Lag: 300}))
			},
			before: 6 * time.Hour, run: 40 * time.Minute, measures: 2 * 150,
			final: func(t *testing.T, r *truthRig) {
				if b := r.final("old"); !b.open || b.lo < 39*60_000 {
					t.Errorf("old: %+v", b)
				}
				for _, g := range r.coll.Live().Lags {
					if g.Group == "old" && !g.Lost {
						t.Errorf("a position out of the log is not said lost: %+v", g)
					}
				}
			},
		},
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			r := newTruthRig(t, sc.spec(t), "t", time.Second)
			r.advance(sc.before, false, 0)
			steps := slices.Clone(sc.steps)
			for r.elapsed < sc.before+sc.run {
				next := sc.before + sc.run
				if len(steps) > 0 {
					next = sc.before + steps[0].at
				}
				// The first minute is read and not checked: the first marks are being laid.
				if r.elapsed < sc.before+time.Minute {
					r.advance(time.Minute, true, 0)
					continue
				}
				r.advance(max(next-r.elapsed, 15*time.Second), true, 15*time.Second)
				if len(steps) > 0 && r.elapsed >= sc.before+steps[0].at {
					steps[0].do(t, r)
					steps = steps[1:]
				}
			}
			checked := 0
			for _, w := range r.seen {
				checked += w.measures
			}
			if checked < sc.measures {
				t.Errorf("%d measures, at least %d expected", checked, sc.measures)
			}
			if sc.final != nil {
				sc.final(t, r)
			}
			r.report(sc.name)
		})
	}
}

// The retention catches a stopped group: it is said before its first loss.
func TestRetentionRiskBeforeTheLoss(t *testing.T) {
	ctx := context.Background()
	begin := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC)
	clk := clock.NewManual(begin)
	spec, err := sim.Preset("small")
	if err != nil {
		t.Fatal(err)
	}
	spec.Topics = []sim.TopicSpec{{Name: "short", Partitions: 2, RateMsgsPerSec: 20, Retention: time.Hour}}
	spec.Groups = []sim.GroupSpec{{Name: "late", Topics: []string{"short"}, Behaviour: sim.Stopped, Lag: 100}, {Name: "fine", Topics: []string{"short"}}}
	src := sim.NewSpec(spec, clk)
	cfg := config.Cluster{ID: "c", Collect: config.Collect{TopologyInterval: 30 * time.Second, OffsetsInterval: 15 * time.Second}}
	hist, err := store.OpenHistory(ctx, t.TempDir(), cfg.ID, clk, config.Retention{Fine: time.Hour, Coarse: time.Hour, Aggregates: time.Hour, Topology: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Close()
	c := New(cfg, src, hist, Options{Clock: clk})

	var warned, lost time.Time
	for i := 0; i < 90*4 && lost.IsZero(); i++ {
		if i%4 == 0 {
			c.CollectTopology(ctx)
		}
		c.CollectOffsets(ctx)
		a := c.Live()
		iss := diag.Issues(diag.Input{Topology: c.Latest().Topology, Lags: a.Lags, Rates: a.Rates, Ends: a.Ends})
		for _, it := range iss {
			if it.Kind != diag.KindRetentionRisk {
				continue
			}
			if len(it.Items) != 1 || it.Items[0].Name != "late" {
				t.Fatalf("items: %+v", it.Items)
			}
			if warned.IsZero() {
				warned = clk.Now()
			}
		}
		s := c.Latest().Offsets
		if s.Commits["late"]["short"][0] < s.Start["short"][0] {
			lost = clk.Now()
		}
		clk.Advance(15 * time.Second)
	}
	if warned.IsZero() || lost.IsZero() {
		t.Fatalf("warned %s, lost %s", warned, lost)
	}
	if !warned.Before(lost) {
		t.Errorf("warned at %s, the first loss at %s", warned, lost)
	}
	if lost.Sub(warned) > 20*time.Minute {
		t.Errorf("warned too early: %s before the loss", lost.Sub(warned))
	}
}

// A broker keeps messages for log.retention.ms, else for log.retention.minutes,
// else for log.retention.hours, as Kafka resolves them: the hours of a default
// that the file does not set do not win over the minutes it sets. What a topic
// reports as its own retention is what applies to it, whatever it comes from.
func TestRetentionsFollowWhatKafkaResolves(t *testing.T) {
	const minute = int64(60_000)
	topo := func(cfg map[string]string, topics ...source.Topic) *source.Topology {
		return &source.Topology{Brokers: []source.Broker{{ID: 1, Config: cfg}}, Topics: topics}
	}
	plain := source.Topic{Name: "plain"}
	for _, c := range []struct {
		name string
		cfg  map[string]string
		want int64
	}{
		{"hours alone", map[string]string{"log.retention.hours": "2"}, 120 * minute},
		{"minutes over hours", map[string]string{"log.retention.minutes": "30", "log.retention.hours": "168"}, 30 * minute},
		{"ms over minutes", map[string]string{"log.retention.ms": "90000", "log.retention.minutes": "30", "log.retention.hours": "168"}, 90_000},
		{"a key that is empty is not set", map[string]string{"log.retention.ms": "", "log.retention.minutes": "30"}, 30 * minute},
	} {
		if got := retentions(topo(c.cfg, plain))["plain"]; got != c.want {
			t.Errorf("%s: %d ms, want %d", c.name, got, c.want)
		}
	}
	// Infinite at the broker: no topic without its own retention is at risk.
	if got, ok := retentions(topo(map[string]string{"log.retention.minutes": "-1"}, plain))["plain"]; ok {
		t.Errorf("minutes at -1: %d ms", got)
	}
	// The retention that the topic reports wins over the broker's; its own key is the same value.
	own := source.Topic{Name: "own", RetentionMs: 5 * minute}
	set := source.Topic{Name: "set", Config: map[string]string{"retention.ms": "7000"}, RetentionMs: 7000}
	got := retentions(topo(map[string]string{"log.retention.hours": "168"}, own, set))
	if got["own"] != 5*minute || got["set"] != 7000 {
		t.Errorf("topics: %v", got)
	}
}

// A share group has no commit: each partition is dated at the message its lag counts back from the
// end, and a partition that is not read is not dated.
func TestCommitDatesOfAShareGroup(t *testing.T) {
	m := newShareRig(t)
	m.step(0, 5)
	m.step(0, 5)
	read := m.coll.Latest().Offsets.At
	dates := m.coll.CommitDates("share-g", "orders")
	if len(dates) != 2 || dates[0].At != read || dates[1].At >= read {
		t.Fatalf("read at %d: %+v", read, dates)
	}
	m.src.lag = map[string]map[int32]source.SharePartition{"orders": {0: {Lag: 3}, 1: {Start: -1, Lag: -1, Unreadable: "not given"}}}
	m.coll.CollectOffsets(m.ctx)
	if dates := m.coll.CommitDates("share-g", "orders"); len(dates) != 1 {
		t.Errorf("a partition not read is dated: %+v", dates)
	}
}
