package clusters

import (
	"math"
	"slices"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// What a review of the corridor found (v16, track E, after E3): the projection of a topic whose start climbs by
// segments, the compacted topics, the tolerances, the dates already passed, a catch the group has recovered from, the
// order of the dates beyond the horizon. The tests below are the ones written before each correction.

// retOutP is the answer of the corridor, with the fields of the review.
type retOutP struct {
	Total int `json:"total"`
	Items []struct {
		Topic         string   `json:"topic"`
		Partition     int32    `json:"partition"`
		Commit        []int64  `json:"commit"`
		Start         []int64  `json:"start"`
		End           []int64  `json:"end"`
		PurgeRate     *float64 `json:"purge_rate"`
		ReadRate      *float64 `json:"read_rate"`
		WriteRate     *float64 `json:"write_rate"`
		Method        string   `json:"method"`
		Zone          string   `json:"zone"`
		OverrunAt     int64    `json:"overrun_at"`
		OverrunSeenAt int64    `json:"overrun_seen_at"`
		Eta           int64    `json:"eta"`
		EtaLate       int64    `json:"eta_late"`
		Lost          int64    `json:"lost"`
		NoOverrun     bool     `json:"no_overrun"`
		NoProjection  string   `json:"no_projection"`
	} `json:"items"`
	Topics []struct {
		Topic     string `json:"topic"`
		Compacted bool   `json:"compacted"`
	} `json:"topics"`
	Summary struct {
		Zones struct {
			Overrun int `json:"overrun"`
			Danger  int `json:"danger"`
			Risk    int `json:"risk"`
		} `json:"zones"`
		Lost        int64 `json:"lost"`
		Resumed     int   `json:"resumed"`
		ResumedLost int64 `json:"resumed_lost"`
		Next        *struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			At        int64  `json:"at"`
		} `json:"next"`
	} `json:"summary"`
}

func (r *rig) retentionP(path string) retOutP {
	r.t.Helper()
	var out retOutP
	if status := r.get(path, &out); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	return out
}

// ageRig is a live cluster that has read once, with a topic rt kept 3 days (retention.ms) whose segments are as large
// as can be (segment.bytes), so that only segment.ms (the default, 7 days) closes them, and a group rg stopped on it.
func ageRig(t *testing.T, parts int, mod func(*sim.TopicSpec)) (*rig, int64) {
	t.Helper()
	r := newRig(t)
	spec := sim.TopicSpec{Name: "rt", Partitions: parts, RF: 3, Messages: 1000, Retention: 72 * time.Hour, Config: map[string]string{"segment.bytes": "1099511627776"}}
	if mod != nil {
		mod(&spec)
	}
	if err := r.sim.CreateTopic(spec); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "rg", Topics: []string{"rt"}, Behaviour: sim.Stopped, Lag: 10}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	return r, r.c.coll.Latest().Topology.At / 1000
}

// seedLines writes the three series of a partition of rt for the group rg, up to `to` (seconds), as functions of the date.
func (r *rig) seedLines(p int32, from, to int64, start, end, commit func(t int64) int64) {
	r.t.Helper()
	r.seedRetentionSeries(collector.KindStart, source.PartitionKey("rt", p), from, to, start)
	r.seedRetentionSeries(collector.KindEnd, source.PartitionKey("rt", p), from, to, end)
	r.seedRetentionSeries(collector.KindCommit, source.CommitKey("rg", "rt", p), from, to, commit)
}

// marksSay makes the marks give the message at the position of rg an age between lo and hi seconds at the date `at`
// (seconds), on every partition; open: nothing remembered is older, hi is not known.
func (r *rig) marksSay(at, lo, hi int64, open bool) {
	r.c.commitDates = func(group, topic string) map[int32]collector.Bracket {
		out := map[int32]collector.Bracket{}
		for p := int32(0); p < 64; p++ {
			out[p] = collector.Bracket{Since: (at - hi) * 1000, Until: (at - lo) * 1000, At: (at - hi) * 1000, Open: open}
		}
		return out
	}
}

const day = 24 * 3600

func flat(v int64) func(int64) int64 { return func(int64) int64 { return v } }

// rising is a line that stands at v at the date `at` and climbs by rate a second.
func rising(v, rate, at int64) func(int64) int64 {
	return func(t int64) int64 { return v + rate*(t-at) }
}

// A topic with weekly segments (the default segment.ms): its start stays flat for days, then jumps. The line of the day
// says "no catch" for a group that the retention will catch; the age of the message at its position says when.
func TestAWeeklySegmentTopicIsProjectedOnTheAgeOfTheMessage(t *testing.T) {
	r, to := ageRig(t, 1, nil)
	tl := to / 60 * 60
	from := to - day
	// The start has not moved in 24 hours, the end climbs 5 messages a second, the group is stopped.
	r.seedLines(0, from, to, flat(1_000_000), rising(1_900_000, 5, to), flat(1_050_000))
	// The message at its position is 2.8 days old, give or take an hour: 3 days of retention leave it 3.8 hours at the
	// earliest, and a segment more (7 days) at the latest.
	r.marksSay(tl, 2*day+day*8/10-3600, 2*day+day*8/10+3600, false)
	out := r.retentionP(retRoute)
	it := out.Items[0]
	if it.Method != "age" || it.Zone != "risk" || it.NoOverrun || it.NoProjection != "" {
		t.Fatalf("method %q zone %q no_overrun %v no_projection %q: a group the retention catches is said safe", it.Method, it.Zone, it.NoOverrun, it.NoProjection)
	}
	early := tl + 3*day - (2*day + day*8/10 + 3600)
	if !near(it.Eta, early) || it.OverrunAt != it.Eta {
		t.Errorf("eta %d, overrun_at %d, expected the date of %d", it.Eta, it.OverrunAt, early*1000)
	}
	late := tl + 3*day + 7*day - (2*day + day*8/10 - 3600)
	if !near(it.EtaLate, late) {
		t.Errorf("eta_late %d, expected %d (a segment of 7 days after the retention)", it.EtaLate, late*1000)
	}
	if it.PurgeRate != nil || it.ReadRate == nil || it.WriteRate == nil || math.Abs(*it.WriteRate-18000) > 1 {
		t.Errorf("rates: purge %v read %v write %v (the start says nothing here, the read and write rates do)", it.PurgeRate, it.ReadRate, it.WriteRate)
	}
	if out.Summary.Zones.Risk != 1 || out.Summary.Next == nil || out.Summary.Next.At != it.Eta {
		t.Errorf("summary: %+v", out.Summary)
	}
}

// The day after a segment was purged, the start has made one jump in the 24 hours: its line is steep, and the group
// would be caught within hours on it. The message at the position is 1.85 days old: nothing is to be expected for a day.
func TestTheDayAfterAJumpOfTheStartNoFalseDateIsGiven(t *testing.T) {
	r, to := ageRig(t, 1, nil)
	tl := to / 60 * 60
	from := to - day
	jump := tl - 12*3600
	start := func(t int64) int64 {
		if t < jump {
			return 1_000_000
		}
		return 4_000_000
	}
	// 600,000 messages between the start and the position, 800,000 behind it up to the end (1.85 days at 5 a second).
	r.seedLines(0, from, to, start, rising(5_400_000, 5, to), flat(4_600_000))
	r.marksSay(tl, 160_000-3600, 160_000+3600, false)
	it := r.retentionP(retRoute).Items[0]
	if it.Zone != "" || it.OverrunAt != 0 || it.Method != "age" {
		t.Errorf("zone %q overrun_at %d method %q: a date within hours from the line of a start that jumped once", it.Zone, it.OverrunAt, it.Method)
	}
	if want := tl + 3*day - (160_000 + 3600); !near(it.Eta, want) || it.Eta < (to+4*3600)*1000 {
		t.Errorf("eta %d, expected %d", it.Eta, want*1000)
	}
}

// A start that climbs often (segments of a few minutes) is projected by the lines of the day, as before, whatever the
// retention and the marks say.
func TestAStartThatClimbsOftenKeepsTheProjectionOnTheSlopes(t *testing.T) {
	r, to := ageRig(t, 1, nil)
	tl := to / 60 * 60
	r.seedRetention("rt", "rg", 0, to-day, to, retDanger)
	r.marksSay(tl, 100, 200, false) // a message that is 3 minutes old: the age would say another thing
	it := r.retentionP(retRoute).Items[0]
	if it.Method != "steps" || it.Zone != "danger" || !near(it.OverrunAt, to+1800) || it.EtaLate != 0 {
		t.Errorf("method %q zone %q overrun_at %d eta_late %d", it.Method, it.Zone, it.OverrunAt, it.EtaLate)
	}
	if it.PurgeRate == nil || it.ReadRate == nil || it.WriteRate != nil {
		t.Errorf("rates: %v %v %v", it.PurgeRate, it.ReadRate, it.WriteRate)
	}
}

// A topic purged by size only (or whose retention is not known), whose start does not climb often: the segments are
// too far apart to say anything, which is not "no catch".
func TestSegmentsTooFarApartHaveNoProjection(t *testing.T) {
	for name, cfg := range map[string]map[string]string{
		"size only":         {"retention.ms": "-1", "retention.bytes": "1073741824"},
		"retention unknown": {"cleanup.policy": "delete"},
	} {
		t.Run(name, func(t *testing.T) {
			r, to := ageRig(t, 1, func(ts *sim.TopicSpec) {
				ts.Retention = 0
				ts.Config = cfg
			})
			r.seedLines(0, to-day, to, flat(1_000_000), rising(1_900_000, 5, to), flat(1_050_000))
			r.marksSay(to/60*60, 100, 200, false)
			it := r.retentionP(retRoute).Items[0]
			if it.NoProjection != "segments" || it.NoOverrun || it.Zone != "" || it.PurgeRate != nil || it.Method != "" {
				t.Errorf("no_projection %q no_overrun %v zone %q method %q", it.NoProjection, it.NoOverrun, it.Zone, it.Method)
			}
		})
	}
	// The retention is known, the age of the message is not (the marks do not hold the end): the same.
	r, to := ageRig(t, 1, nil)
	r.seedLines(0, to-day, to, flat(1_000_000), rising(1_900_000, 5, to), flat(1_050_000))
	r.c.commitDates = func(string, string) map[int32]collector.Bracket { return nil }
	if it := r.retentionP(retRoute).Items[0]; it.NoProjection != "segments" || it.NoOverrun {
		t.Errorf("no_projection %q no_overrun %v", it.NoProjection, it.NoOverrun)
	}
}

// A topic that keeps everything (no limit of age or of size) has nothing to purge: no catch.
func TestATopicThatKeepsEverythingIsNeverCaught(t *testing.T) {
	r, to := ageRig(t, 1, func(ts *sim.TopicSpec) {
		ts.Retention = 0
		ts.Config = map[string]string{"retention.ms": "-1"}
	})
	r.seedLines(0, to-day, to, flat(1_000_000), rising(1_900_000, 5, to), flat(1_050_000))
	it := r.retentionP(retRoute).Items[0]
	if !it.NoOverrun || it.NoProjection != "" || it.Zone != "" {
		t.Errorf("no_overrun %v no_projection %q zone %q", it.NoOverrun, it.NoProjection, it.Zone)
	}
}

// Without the date of the oldest message (Koncierge is younger than the marks it needs: the age is open above), there
// is no earliest date, only the latest; a zone is said only when that one is within the hour.
func TestAnOpenAgeGivesOnlyTheLatestDate(t *testing.T) {
	r, to := ageRig(t, 2, func(ts *sim.TopicSpec) {
		ts.Config = map[string]string{"segment.ms": "86400000", "segment.bytes": "1099511627776"}
	})
	tl := to / 60 * 60
	for p := int32(0); p < 2; p++ {
		r.seedLines(p, to-day, to, flat(1_000_000), rising(1_900_000, 5, to), flat(1_050_000))
	}
	// 2.9 days old at least: with a segment of a day, 3 days + 1 day - 2.9 days = 1.1 days at the latest.
	r.marksSay(tl, 2*day+day*9/10, 0, true)
	out := r.retentionP(retRoute)
	for _, it := range out.Items {
		if it.Method != "age" || it.Eta != 0 || it.Zone != "" || !near(it.EtaLate, tl+3*day+day-(2*day+day*9/10)) {
			t.Errorf("partition %d: method %q eta %d eta_late %d zone %q", it.Partition, it.Method, it.Eta, it.EtaLate, it.Zone)
		}
	}
	// 3.9 days old at least: the latest date is 3 days + 1 day - 3.9 days = 2.4 hours: no zone yet. At 3.99 days: 14 minutes.
	r.marksSay(tl, 3*day+day*99/100, 0, true)
	it := r.retentionP(retRoute).Items[0]
	if it.Eta != 0 || it.Zone != "danger" || it.OverrunAt != it.EtaLate {
		t.Errorf("eta %d zone %q overrun_at %d eta_late %d", it.Eta, it.Zone, it.OverrunAt, it.EtaLate)
	}
}

// A segment is no longer than the time it takes to fill segment.bytes: at 5 messages a second of 1 KiB, a segment of
// 5 MiB closes in 1,000 seconds, a lot sooner than segment.ms.
func TestASegmentClosesWhenItsBytesAreWritten(t *testing.T) {
	r, to := ageRig(t, 1, func(ts *sim.TopicSpec) {
		ts.Config = map[string]string{"segment.bytes": "5242880", "segment.ms": "604800000"}
	})
	tl := to / 60 * 60
	r.seedLines(0, to-day, to, flat(1_000_000), rising(1_900_000, 5, to), flat(1_050_000))
	r.marksSay(tl, 2*day, 2*day+60, false)
	got := r.retentionP(retRoute).Items[0]
	// 5 MiB at the size of a message that the topology says: the date is early + (hi - lo) + the time to fill a segment.
	size := r.meanSize("rt")
	if size <= 0 {
		t.Fatalf("no mean size for rt")
	}
	fill := int64(5242880 / (5 * float64(size)))
	if want := tl + 3*day + fill - 2*day; got.Method != "age" || !near(got.EtaLate, want) {
		t.Errorf("method %q eta_late %d, expected about %d (a segment fills in %d s at %d bytes a message)", got.Method, got.EtaLate, want*1000, fill, size)
	}
}

// meanSize is the mean size of a message of a topic, as the topology and the offsets say it.
func (r *rig) meanSize(topic string) int64 {
	snap := r.c.coll.Latest()
	return meanSizes(snap.Topology, snap.Offsets)[topic]
}

// A topic with the policy compact,delete is purged by age too: it is not a compacted topic for the corridor.
func TestACompactAndDeleteTopicIsProjectedLikeAnyOther(t *testing.T) {
	r, to := ageRig(t, 1, func(ts *sim.TopicSpec) { ts.Config = map[string]string{"cleanup.policy": "compact,delete"} })
	r.seedRetention("rt", "rg", 0, to-day, to, retDanger)
	out := r.retentionP(retRoute)
	it := out.Items[0]
	if it.NoProjection != "" || it.Zone != "danger" || out.Topics[0].Compacted {
		t.Errorf("no_projection %q zone %q compacted %v", it.NoProjection, it.Zone, out.Topics[0].Compacted)
	}
}

// The partitions of a compacted topic do not take the places of the twelve that are given.
func TestCompactedPartitionsDoNotTakePlacesAmongTheTwelve(t *testing.T) {
	r, to := retRig(t, 12, false)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "rc", Partitions: 3, RF: 3, Messages: 1000, Compact: true}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "rg2", Topics: []string{"rt", "rc"}, Behaviour: sim.Stopped, Lag: 10}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	for p := int32(0); p < 12; p++ {
		r.seedRetentionSeries(collector.KindStart, source.PartitionKey("rt", p), to-day, to, rising(1_000_000, 5, to))
		r.seedRetentionSeries(collector.KindEnd, source.PartitionKey("rt", p), to-day, to, rising(1_500_000, 5, to))
		r.seedRetentionSeries(collector.KindCommit, source.CommitKey("rg2", "rt", p), to-day, to, rising(1_000_000+20_000+1000*int64(p), 5, to))
	}
	for p := int32(0); p < 3; p++ { // the compacted ones are the nearest to their start
		r.seedRetentionSeries(collector.KindStart, source.PartitionKey("rc", p), to-day, to, rising(1_000_000, 5, to))
		r.seedRetentionSeries(collector.KindEnd, source.PartitionKey("rc", p), to-day, to, rising(1_500_000, 5, to))
		r.seedRetentionSeries(collector.KindCommit, source.CommitKey("rg2", "rc", p), to-day, to, rising(1_000_100, 5, to))
	}
	out := r.retentionP("/api/v1/clusters/demo/groups/rg2/retention")
	if out.Total != 15 || len(out.Items) != 12 {
		t.Fatalf("total %d, %d items", out.Total, len(out.Items))
	}
	for _, it := range out.Items {
		if it.Topic != "rt" {
			t.Errorf("%s/%d among the twelve", it.Topic, it.Partition)
		}
	}
}

// The tolerance of the lines: a group that reads at 99% of the pace of the purge is as good as parallel, not
// caught in fifteen hours by a gap of 1%.
func TestLinesThatDifferByAFewPercentAreParallel(t *testing.T) {
	r, to := ageRig(t, 1, nil)
	// 100 messages a second purged, 99 read, 54,000 messages ahead of the start: 15 hours.
	r.seedRetention("rt", "rg", 0, to-day, to, retLine{s0: 1_000_000, c0: 1_054_000, e0: 1_600_000, ps: 100, pc: 99, pe: 100})
	it := r.retentionP(retRoute).Items[0]
	if !it.NoOverrun || it.Eta != 0 || it.Zone != "" || it.Method != "steps" {
		t.Errorf("no_overrun %v eta %d zone %q method %q", it.NoOverrun, it.Eta, it.Zone, it.Method)
	}
	// By age: the message grows older by 0.01 second a second.
	r.seedLines(0, to-day, to, flat(1_000_000), rising(1_900_000, 100, to), rising(1_054_000, 99, to))
	r.marksSay(to/60*60, 2*day, 2*day+60, false)
	it = r.retentionP(retRoute).Items[0]
	if !it.NoOverrun || it.Eta != 0 || it.Zone != "" || it.Method != "age" {
		t.Errorf("by age: no_overrun %v eta %d zone %q method %q", it.NoOverrun, it.Eta, it.Zone, it.Method)
	}
}

// A date that is already past, from the last reading both lines have, is not a danger nor a deadline: the page waits for
// the next reading, which says the catch or the recovery.
func TestADatePastIsNeitherAZoneNorADeadline(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to+3000-day, to, retDanger)
	// The view is 50 minutes after the last reading the two lines have: they met 20 minutes ago, said that reading.
	res, err := r.c.retentionOf(r.ctx, r.c.coll.Latest().Topology, "rg", to+3000, false)
	if err != nil {
		t.Fatal(err)
	}
	it := res.Items[0]
	if it.Zone != "" || it.OverrunAt != 0 || it.Eta == 0 || it.Eta > (to+3000)*1000 || it.NoOverrun || it.NoProjection != "" {
		t.Errorf("zone %q overrun_at %d eta %d (view at %d) no_projection %q", it.Zone, it.OverrunAt, it.Eta, (to+3000)*1000, it.NoProjection)
	}
	if res.Summary.Next != nil || res.Summary.Zones.Danger != 0 {
		t.Errorf("summary: %+v", res.Summary)
	}
}

// What the problem retention_risk keeps for five minutes does not keep a danger whose hour has come.
func TestTheMemoOfTheProblemDoesNotKeepADangerThatIsDue(t *testing.T) {
	r := verdictRig(t)
	to := r.c.coll.Latest().Topology.At / 1000
	from := to - day
	// The catch is in 100 seconds.
	r.seedRetention("sessions.expirees", "archivage-sessions", 0, from, to, retLine{s0: 1_000_000, c0: 1_000_500, e0: 1_500_000, ps: 5, pc: 0, pe: 5})
	r.seedRetention("sessions.expirees", "archivage-sessions", 1, from, to, retFaster)
	topo := r.c.coll.Latest().Topology
	_, next, ok := r.c.retentionOutlook(r.ctx, &view{Live: true, At: to * 1000, Topology: topo}, "archivage-sessions")
	if !ok || next == nil || !near(next.At, to+100) {
		t.Fatalf("first outlook: next %+v ok %v", next, ok)
	}
	// Three minutes on, within the five of the memo, the 100 seconds are past: no reading says that the group was caught.
	_, next, ok = r.c.retentionOutlook(r.ctx, &view{Live: true, At: (to + 180) * 1000, Topology: topo}, "archivage-sessions")
	if !ok || next != nil {
		t.Errorf("three minutes on: next %+v ok %v, a deadline of the past", next, ok)
	}
}

// A group that the retention caught this morning and that started again at the beginning of the log (earliest) is not
// overrun at the last step, but what it lost is a fact: told, with its date.
func TestACatchTheGroupHasRecoveredFromIsKept(t *testing.T) {
	r, to := retRig(t, 1, false)
	tl := to / 60 * 60
	from := to - day
	jump := tl - 6*3600
	// The start goes up 5 a second; the group stood at 860,000, was caught 28,000 seconds ago and started again 6 hours ago
	// 40,000 messages after the start.
	start := rising(1_000_000, 5, to)
	commit := func(t int64) int64 {
		if t < jump {
			return 860_000
		}
		return start(t) + 40_000
	}
	r.seedLines(0, from, to, start, rising(1_600_000, 5, to), commit)
	out := r.retentionP(retRoute)
	it := out.Items[0]
	if it.Zone == "overrun" || it.OverrunSeenAt < (jump-600)*1000 || it.OverrunSeenAt > (jump+600)*1000 || it.Lost < 30_000 || it.Lost > 32_500 {
		t.Errorf("zone %q overrun_seen_at %d (expected about %d) lost %d (about 31,700)", it.Zone, it.OverrunSeenAt, jump*1000, it.Lost)
	}
	if s := out.Summary; s.Zones.Overrun != 0 || s.Resumed != 1 || s.ResumedLost != it.Lost || s.Lost != 0 {
		t.Errorf("summary: %+v", s)
	}
}

// A partition whose date is beyond the horizon comes before those without a date, by date.
func TestPartitionsWithADateBeyondTheHorizonComeBeforeThoseWithout(t *testing.T) {
	r, to := retRig(t, 4, false)
	from := to - day
	r.seedRetention("rt", "rg", 0, from, to, retAt(1000))                                                               // no date, a thin margin
	r.seedRetention("rt", "rg", 1, from, to, retLine{s0: 1_000_000, c0: 1_360_000, e0: 1_900_000, ps: 5, pc: 0, pe: 5}) // 20 hours
	r.seedRetention("rt", "rg", 2, from, to, retRisk)                                                                   // 3 hours
	r.seedRetention("rt", "rg", 3, from, to, retLine{s0: 1_000_000, c0: 1_180_000, e0: 1_900_000, ps: 5, pc: 0, pe: 5}) // 10 hours
	var got []int32
	for _, it := range r.retentionP(retRoute).Items {
		got = append(got, it.Partition)
	}
	if want := []int32{2, 3, 1, 0}; !slices.Equal(got, want) {
		t.Errorf("order %v, expected %v", got, want)
	}
}

// What a reading of the buffers (the hour in progress, not yet stored) gives is what the sample says, whatever else the
// buffers hold: the corridor reads the keys of the topics of the group, not all of them.
func TestTheCorridorReadsTheBuffersOfTheTopicsOfTheGroup(t *testing.T) {
	r, _ := retRig(t, 3, false)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "other", Partitions: 4, RF: 3, Messages: 1000}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	snap := r.c.coll.Latest()
	out := r.retentionP(retRoute)
	if out.Total != 3 || len(out.Items) != 3 {
		t.Fatalf("total %d, %d items", out.Total, len(out.Items))
	}
	for _, it := range out.Items {
		p := it.Partition
		if it.Topic != "rt" || it.Start[287] != snap.Offsets.Start["rt"][p] || it.End[287] != snap.Offsets.End["rt"][p] || it.Commit[287] != snap.Offsets.Commits["rg"]["rt"][p] {
			t.Errorf("partition %d: start %d end %d commit %d, the sample says %d %d %d", p, it.Start[287], it.End[287], it.Commit[287],
				snap.Offsets.Start["rt"][p], snap.Offsets.End["rt"][p], snap.Offsets.Commits["rg"]["rt"][p])
		}
	}
}

// A topic is compacted, for the retention, when compaction is its only policy: nothing is purged by age. The mean size
// of a message (and the purge column of the list) keep the wider test: compact,delete counts the messages that
// compaction removed all the same.
func TestACompactedTopicIsOneWhoseOnlyPolicyIsCompaction(t *testing.T) {
	for policy, want := range map[string]bool{"compact": true, " compact ": true, "compact,delete": false, "delete,compact": false, "compact, delete": false, "delete": false, "": false} {
		tp := &source.Topic{Name: "t", Config: map[string]string{"cleanup.policy": policy}}
		if got := isCompacted(tp); got != want {
			t.Errorf("cleanup.policy %q: compacted %v, want %v", policy, got, want)
		}
	}
	topo := &source.Topology{
		Topics:       []source.Topic{{Name: "both", Config: map[string]string{"cleanup.policy": "compact,delete"}, Partitions: []source.Partition{{ID: 0}}}},
		ReplicaSizes: []source.ReplicaSize{{Topic: "both", Partition: 0, Broker: 1, Size: 100_000}},
	}
	off := &source.OffsetsSample{End: map[string]map[int32]int64{"both": {0: 3_000}}, Start: map[string]map[int32]int64{"both": {0: 2_000}}}
	if got := meanSizes(topo, off); len(got) != 0 {
		t.Errorf("mean sizes %v: compact,delete is wrong in a mean size too", got)
	}
}

// The calculation of a group does not hold the others: the memo is locked by group, not for all of them while a
// corridor is read.
func TestTheMemoOfTheProblemDoesNotHoldOneGroupForAnother(t *testing.T) {
	r := verdictRig(t)
	topo := r.c.coll.Latest().Topology
	m := &r.c.retention
	busy := &retentionEntry{}
	m.mu.Lock()
	m.by = map[string]*retentionEntry{"busy": busy}
	m.mu.Unlock()
	busy.mu.Lock() // the corridor of "busy" is being read
	defer busy.mu.Unlock()
	done := make(chan bool)
	go func() {
		_, _, ok := r.c.retentionOutlook(r.ctx, &view{Live: true, At: r.c.coll.Latest().Topology.At, Topology: topo}, "archivage-sessions")
		done <- ok
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Error("no outlook")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the outlook of a group waits for the corridor of another")
	}
}
