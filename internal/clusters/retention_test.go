package clusters

import (
	"context"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// retOut is the answer of the corridor of retention of a group.
type retOut struct {
	At      int64  `json:"at"`
	Live    bool   `json:"live"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	Step    int64  `json:"step"`
	Horizon int64  `json:"horizon"`
	Group   string `json:"group"`
	Total   int    `json:"total"`
	Items   []struct {
		Topic        string   `json:"topic"`
		Partition    int32    `json:"partition"`
		Start        []int64  `json:"start"`
		End          []int64  `json:"end"`
		Commit       []int64  `json:"commit"`
		PurgeRate    *float64 `json:"purge_rate"`
		ReadRate     *float64 `json:"read_rate"`
		Zone         string   `json:"zone"`
		OverrunAt    int64    `json:"overrun_at"`
		OverrunOpen  bool     `json:"overrun_open"`
		Eta          int64    `json:"eta"`
		Lost         int64    `json:"lost"`
		NoOverrun    bool     `json:"no_overrun"`
		NoProjection string   `json:"no_projection"`
		HistoryMs    *int64   `json:"history_ms"`
	} `json:"items"`
	Topics []struct {
		Topic       string `json:"topic"`
		Partitions  int    `json:"partitions"`
		RetentionMs int64  `json:"retention_ms"`
		Compacted   bool   `json:"compacted"`
	} `json:"topics"`
	Summary struct {
		Zones struct {
			Overrun int `json:"overrun"`
			Danger  int `json:"danger"`
			Risk    int `json:"risk"`
		} `json:"zones"`
		Lost   int64 `json:"lost"`
		Rising *int  `json:"rising"`
		Next   *struct {
			Topic     string `json:"topic"`
			Partition int32  `json:"partition"`
			At        int64  `json:"at"`
		} `json:"next"`
	} `json:"summary"`
}

// retLine is a partition seen at the date `to`: where its start, its end and the position of the group
// stand then (offsets) and how fast each moves (messages a second), all in a straight line.
type retLine struct{ s0, c0, e0, ps, pc, pe int64 }

// The five lines the tests use. The log holds a day of what is produced, 5 messages a second.
var (
	// The start catches the position of a group that stopped in 30 minutes: 9,000 messages at 5 a second.
	retDanger = retLine{s0: 1_000_000, c0: 1_009_000, e0: 1_500_000, ps: 5, pc: 0, pe: 5}
	// ... in 3 hours: 54,000 messages.
	retRisk = retLine{s0: 1_000_000, c0: 1_054_000, e0: 1_600_000, ps: 5, pc: 0, pe: 5}
	// ... caught 2,000 seconds ago: 10,000 messages are lost.
	retOverrun = retLine{s0: 1_000_000, c0: 990_000, e0: 1_600_000, ps: 5, pc: 0, pe: 5}
	// The group reads 10 messages a second where 5 are purged.
	retFaster = retLine{s0: 600_000, c0: 1_054_000, e0: 1_600_000, ps: 5, pc: 10, pe: 10}
)

// retAt is the line of a partition that reads as fast as the purge, d messages ahead of the start.
func retAt(d int64) retLine {
	return retLine{s0: 1_000_000, c0: 1_000_000 + d, e0: 1_500_000, ps: 5, pc: 5, pe: 5}
}

// seedRetention writes the coarse series of a partition of rt, from `from` to `to` (seconds), one a
// minute: the start, the end and the position of the group rg.
func (r *rig) seedRetention(topic, group string, p int32, from, to int64, l retLine) {
	r.t.Helper()
	put := func(kind, key string, x0, rate int64) {
		var blocks []store.SeriesBlock
		for hour := series.HourStart(from); hour <= to; hour += 3600 {
			vals := make([]int64, 60)
			for i := range vals {
				vals[i] = series.Missing
				if t := hour + int64(i)*60; t >= from && t <= to {
					vals[i] = x0 + rate*(t-to)
				}
			}
			blocks = append(blocks, store.SeriesBlock{Key: key, Start: hour, Step: collector.StepCoarse, Data: series.Encode(hour, collector.StepCoarse, vals)})
		}
		if err := r.c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
			r.t.Fatal(err)
		}
	}
	put(collector.KindStart, source.PartitionKey(topic, p), l.s0, l.ps)
	put(collector.KindEnd, source.PartitionKey(topic, p), l.e0, l.pe)
	put(collector.KindCommit, source.CommitKey(group, topic, p), l.c0, l.pc)
}

// retRig is a live cluster that has read once, with a topic rt of `parts` partitions and a group rg that
// has stopped on it; the tests write the series themselves (up to the date of the reading).
func retRig(t *testing.T, parts int, compact bool) (*rig, int64) {
	t.Helper()
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "rt", Partitions: parts, RF: 3, Messages: 1000, Compact: compact, RetentionBytes: 1}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "rg", Topics: []string{"rt"}, Behaviour: sim.Stopped, Lag: 10}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	return r, r.c.coll.Latest().Topology.At / 1000
}

const retRoute = "/api/v1/clusters/demo/groups/rg/retention"

func (r *rig) retention(path string) retOut {
	r.t.Helper()
	var out retOut
	if status := r.get(path, &out); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	return out
}

// near says that a date in ms is within a minute and a half of `want` seconds.
func near(got, want int64) bool { return math.Abs(float64(got-want*1000)) <= 90_000 }

func TestTheRetentionCatchesAStoppedGroupInHalfAnHour(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	out := r.retention(retRoute)
	if !out.Live || out.To != to*1000 || out.From != (to-24*3600)*1000 || out.Step != 300 || out.Horizon != 6*3600 || out.Group != "rg" || out.Total != 1 || len(out.Items) != 1 {
		t.Fatalf("%+v", out)
	}
	it := out.Items[0]
	if len(it.Start) != 288 || len(it.End) != 288 || len(it.Commit) != 288 {
		t.Fatalf("series of %d, %d, %d steps, expected 288", len(it.Start), len(it.End), len(it.Commit))
	}
	if it.Start[287] != retDanger.s0 || it.Commit[287] != retDanger.c0 || it.End[287] != retDanger.e0 {
		t.Errorf("last step: %d %d %d", it.Start[287], it.Commit[287], it.End[287])
	}
	if it.Zone != "danger" || !near(it.OverrunAt, to+1800) || it.NoOverrun || it.NoProjection != "" || it.Lost != 0 {
		t.Errorf("%+v", it)
	}
	// 5 messages a second purged, none read: per hour.
	if it.PurgeRate == nil || it.ReadRate == nil || math.Abs(*it.PurgeRate-18000) > 1 || math.Abs(*it.ReadRate) > 1 {
		t.Errorf("rates: %v %v", it.PurgeRate, it.ReadRate)
	}
	if out.Summary.Zones.Danger != 1 || out.Summary.Zones.Overrun != 0 || out.Summary.Zones.Risk != 0 || out.Summary.Next == nil || out.Summary.Next.Partition != 0 || out.Summary.Next.Topic != "rt" || !near(out.Summary.Next.At, to+1800) {
		t.Errorf("summary: %+v", out.Summary)
	}
	if len(out.Topics) != 1 || out.Topics[0].Topic != "rt" || out.Topics[0].Partitions != 1 || out.Topics[0].Compacted {
		t.Errorf("topics: %+v", out.Topics)
	}
}

func TestTheRetentionCatchesAStoppedGroupInThreeHours(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retRisk)
	out := r.retention(retRoute)
	it := out.Items[0]
	if it.Zone != "risk" || !near(it.OverrunAt, to+3*3600) || out.Summary.Zones.Risk != 1 {
		t.Errorf("%+v, summary %+v", it, out.Summary)
	}
}

// Past the horizon the retention is not said to catch the group (no zone), but the date where the trends meet is
// given: the page says "in more than 6 hours" and the sentence under it, when.
func TestADeadlineBeyondTheHorizonHasADateAndNoZone(t *testing.T) {
	r, to := retRig(t, 1, false)
	// 360,000 messages ahead of the start, which gains 18,000 an hour on the position: 20 hours.
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retLine{s0: 1_000_000, c0: 1_360_000, e0: 1_900_000, ps: 5, pc: 0, pe: 5})
	out := r.retention(retRoute)
	it := out.Items[0]
	if it.Zone != "" || it.OverrunAt != 0 || it.NoOverrun || it.NoProjection != "" || !near(it.Eta, to+20*3600) {
		t.Errorf("zone %q overrun_at %d eta %d no_overrun %v no_projection %q", it.Zone, it.OverrunAt, it.Eta, it.NoOverrun, it.NoProjection)
	}
	if z := out.Summary.Zones; z.Overrun+z.Danger+z.Risk != 0 || out.Summary.Next != nil {
		t.Errorf("summary: %+v", out.Summary)
	}
	// Within the horizon the date is the one of the zone.
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retRisk)
	if it = r.retention(retRoute).Items[0]; it.Zone != "risk" || it.Eta == 0 || it.Eta != it.OverrunAt {
		t.Errorf("zone %q overrun_at %d eta %d no_overrun %v no_projection %q", it.Zone, it.OverrunAt, it.Eta, it.NoOverrun, it.NoProjection)
	}
	// A group that reads as fast as the purge, or faster, meets nothing.
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retFaster)
	if it = r.retention(retRoute).Items[0]; it.Eta != 0 {
		t.Errorf("zone %q overrun_at %d eta %d no_overrun %v no_projection %q", it.Zone, it.OverrunAt, it.Eta, it.NoOverrun, it.NoProjection)
	}
}

func TestAGroupAlreadyCaughtByTheRetentionIsOverrunWithTheMessagesLost(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retOverrun)
	out := r.retention(retRoute)
	it := out.Items[0]
	if it.Zone != "overrun" || it.Lost != 10_000 || !near(it.OverrunAt, to-2000) || it.OverrunOpen {
		t.Errorf("%+v", it)
	}
	if out.Summary.Zones.Overrun != 1 || out.Summary.Lost != 10_000 || out.Summary.Next != nil {
		t.Errorf("summary: %+v", out.Summary)
	}
	// Caught before the day began: the date is the start of what is known, said to be at least that old.
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retLine{s0: 1_000_000, c0: 500_000, e0: 1_600_000, ps: 5, pc: 0, pe: 5})
	it = r.retention(retRoute).Items[0]
	if it.Zone != "overrun" || it.Lost != 500_000 || !it.OverrunOpen || it.OverrunAt > (to-24*3600+600)*1000 {
		t.Errorf("caught before the day: %+v", it)
	}
}

func TestAGroupThatReadsFasterThanTheRetentionPurgesHasNoZone(t *testing.T) {
	r, to := retRig(t, 2, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retFaster)
	// Partition 1 reads exactly as fast as the purge: no more to fear.
	r.seedRetention("rt", "rg", 1, to-24*3600, to, retAt(20_000))
	out := r.retention(retRoute)
	if len(out.Items) != 2 {
		t.Fatalf("%+v", out)
	}
	for _, it := range out.Items {
		if it.Zone != "" || it.OverrunAt != 0 || !it.NoOverrun || it.NoProjection != "" || it.Lost != 0 {
			t.Errorf("partition %d: %+v", it.Partition, it)
		}
	}
	for _, it := range out.Items {
		if want := map[int32]float64{0: 36000, 1: 18000}[it.Partition]; it.ReadRate == nil || math.Abs(*it.ReadRate-want) > 1 {
			t.Errorf("partition %d, read rate: %v, expected %v", it.Partition, it.ReadRate, want)
		}
	}
	if z := out.Summary.Zones; z.Overrun+z.Danger+z.Risk != 0 || out.Summary.Next != nil {
		t.Errorf("summary: %+v", out.Summary)
	}
}

// A group that is up to date has nothing to lose whatever the trend says: its position follows the end.
func TestAGroupUpToDateHasNoZoneEvenWhenTheTrendsCross(t *testing.T) {
	r, to := retRig(t, 1, false)
	// Everything is read, nothing is written any more, the purge of the day goes on in the trend:
	// the start would pass the position in 30 minutes if it could pass the end.
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retLine{s0: 1_000_000, c0: 1_009_000, e0: 1_009_000, ps: 5, pc: 0, pe: 0})
	it := r.retention(retRoute).Items[0]
	if it.Zone != "" || !it.NoOverrun {
		t.Errorf("%+v", it)
	}
}

// seedRetentionSeries writes the coarse series of a key, from `from` to `to` (seconds), one point a minute, valued by f.
func (r *rig) seedRetentionSeries(kind, key string, from, to int64, f func(t int64) int64) {
	r.t.Helper()
	var blocks []store.SeriesBlock
	for hour := series.HourStart(from); hour <= to; hour += 3600 {
		vals := make([]int64, 60)
		for i := range vals {
			vals[i] = series.Missing
			if t := hour + int64(i)*60; t >= from && t <= to {
				vals[i] = f(t)
			}
		}
		blocks = append(blocks, store.SeriesBlock{Key: key, Start: hour, Step: collector.StepCoarse, Data: series.Encode(hour, collector.StepCoarse, vals)})
	}
	if err := r.c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
		r.t.Fatal(err)
	}
}

// A group that read all day and stopped an hour ago keeps, in the line of the 24 hours, the pace it had: the
// projection would say that it outruns the purge. The last hour says it is not reading, and wins.
func TestAGroupStoppedForAnHourIsProjectedOnItsLastHour(t *testing.T) {
	r, to := retRig(t, 1, false)
	from := to - 24*3600
	r.seedRetention("rt", "rg", 0, from, to, retDanger) // the start and the end; the position is written below
	// 10 messages a second until an hour ago, then nothing; 72,000 messages ahead of the start now, which
	// gains 18,000 an hour: 4 hours.
	stop := to - 3600
	r.seedRetentionSeries(collector.KindCommit, source.CommitKey("rg", "rt", 0), from, to, func(t int64) int64 {
		return 1_072_000 - 10*(stop-min(t, stop))
	})
	it := r.retention(retRoute).Items[0]
	if it.NoOverrun || it.Zone != "risk" || !near(it.OverrunAt, to+4*3600) || it.ReadRate == nil || math.Abs(*it.ReadRate) > 1 {
		t.Errorf("zone %q overrun_at %d no_overrun %v read rate %v", it.Zone, it.OverrunAt, it.NoOverrun, it.ReadRate)
	}
	// The slope of the day is kept when the last hour reads faster (the group has picked up).
	r.seedRetentionSeries(collector.KindCommit, source.CommitKey("rg", "rt", 0), from, to, func(t int64) int64 { return 1_072_000 + 10*(t-to) })
	if it = r.retention(retRoute).Items[0]; !it.NoOverrun || it.ReadRate == nil || math.Abs(*it.ReadRate-36000) > 1 {
		t.Errorf("zone %q overrun_at %d no_overrun %v read rate %v", it.Zone, it.OverrunAt, it.NoOverrun, it.ReadRate)
	}
}

func TestACompactedTopicHasNoProjection(t *testing.T) {
	r, to := retRig(t, 1, true)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	out := r.retention(retRoute)
	it := out.Items[0]
	if it.Zone != "" || it.NoProjection != "compacted" || it.OverrunAt != 0 || it.PurgeRate != nil || it.NoOverrun {
		t.Errorf("%+v", it)
	}
	if len(out.Topics) != 1 || !out.Topics[0].Compacted {
		t.Errorf("topics: %+v", out.Topics)
	}
	if z := out.Summary.Zones; z.Danger != 0 || out.Summary.Next != nil {
		t.Errorf("summary: %+v", out.Summary)
	}
}

func TestLessThanTwoHoursOfDataHasNoProjection(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-90*60, to, retDanger)
	it := r.retention(retRoute).Items[0]
	if it.Zone != "" || it.NoProjection != "short_history" || it.HistoryMs == nil || *it.HistoryMs < 85*60_000 || *it.HistoryMs > 90*60_000 {
		t.Errorf("%+v history %v", it, it.HistoryMs)
	}
	// What is known is there, the rest was not read.
	if len(it.Start) != 288 || it.Start[0] != -1 || it.Start[287] != retDanger.s0 {
		t.Errorf("start: %d steps, first %d, last %d", len(it.Start), it.Start[0], it.Start[287])
	}
	// Caught already, with so little: it is a fact, not a projection.
	r.seedRetention("rt", "rg", 0, to-90*60, to, retOverrun)
	if it = r.retention(retRoute).Items[0]; it.Zone != "overrun" || it.NoProjection != "short_history" || it.Lost != 10_000 {
		t.Errorf("overrun on a short history: %+v", it)
	}
}

func TestAtADateThereIsNoProjection(t *testing.T) {
	r, _ := retRig(t, 2, false)
	r.clk.Advance(time.Hour)
	r.c.coll.CollectOffsets(r.ctx)
	at := t0.Add(30 * time.Minute).UnixMilli()
	to := at / 1000
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	r.seedRetention("rt", "rg", 1, to-24*3600, to, retOverrun)
	out := r.retention(fmt.Sprintf("%s?at=%d", retRoute, at))
	if out.Live || out.At != at || out.To != at || out.From != at-24*3600*1000 || len(out.Items) != 2 {
		t.Fatalf("%+v", out)
	}
	for _, it := range out.Items {
		if it.NoProjection != "past" || it.PurgeRate != nil || it.NoOverrun || it.OverrunOpen {
			t.Errorf("partition %d: %+v", it.Partition, it)
		}
		// The series end at the date, not at now.
		if len(it.Start) != 288 || it.Start[287] == -1 {
			t.Errorf("partition %d: %d steps", it.Partition, len(it.Start))
		}
	}
	// A projected zone has no place in the past; the catch of that day does.
	byPart := map[int32]string{}
	for _, it := range out.Items {
		byPart[it.Partition] = it.Zone
	}
	if byPart[0] != "" || byPart[1] != "overrun" || out.Summary.Next != nil {
		t.Errorf("zones %v, summary %+v", byPart, out.Summary)
	}
}

// The partitions come the most threatened first: those caught (the most messages lost first), then by the
// nearest date, then by the share of the log that stands between the position and the start. Twelve are
// given, with the total; all=1 gives them all, and the summary counts them all either way.
func TestThePartitionsAreSortedAndLimited(t *testing.T) {
	r, to := retRig(t, 20, false)
	from := to - 24*3600
	r.seedRetention("rt", "rg", 0, from, to, retRisk)
	r.seedRetention("rt", "rg", 1, from, to, retDanger)
	r.seedRetention("rt", "rg", 2, from, to, retOverrun)
	r.seedRetention("rt", "rg", 3, from, to, retLine{s0: 1_000_000, c0: 950_000, e0: 1_600_000, ps: 5, pc: 0, pe: 5})
	for p := int32(4); p < 20; p++ {
		// The further ahead of the start, the less threatened: partition 19 last.
		r.seedRetention("rt", "rg", p, from, to, retAt(1000*int64(p-3)))
	}
	names := func(o retOut) []int32 {
		var out []int32
		for _, it := range o.Items {
			out = append(out, it.Partition)
		}
		return out
	}
	limited := r.retention(retRoute)
	want := []int32{3, 2, 1, 0, 4, 5, 6, 7, 8, 9, 10, 11}
	if limited.Total != 20 || !slices.Equal(names(limited), want) {
		t.Errorf("total %d, partitions %v, expected %v", limited.Total, names(limited), want)
	}
	all := r.retention(retRoute + "?all=1")
	if all.Total != 20 || len(all.Items) != 20 || all.Items[19].Partition != 19 || !slices.Equal(names(all)[:12], want) {
		t.Errorf("all: total %d, partitions %v", all.Total, names(all))
	}
	for _, o := range []retOut{limited, all} {
		if z := o.Summary.Zones; z.Overrun != 2 || z.Danger != 1 || z.Risk != 1 || o.Summary.Lost != 60_000 {
			t.Errorf("summary: %+v", o.Summary)
		}
		if n := o.Summary.Next; n == nil || n.Partition != 1 || !near(n.At, to+1800) {
			t.Errorf("next: %+v", n)
		}
	}
	if status := r.get("/api/v1/clusters/demo/groups/nope/retention", nil); status != 404 {
		t.Errorf("unknown group: %d", status)
	}
}

// The preset verdicts has a group that the retention has caught (archivage-sessions): the route says so on
// the series that the simulator wrote in ten minutes, too few for a projection.
func TestTheRetentionOfTheGroupOfThePresetVerdicts(t *testing.T) {
	r := verdictRig(t)
	out := r.retention("/api/v1/clusters/demo/groups/archivage-sessions/retention")
	if len(out.Items) != 2 || out.Summary.Zones.Overrun != 2 || out.Summary.Lost <= 0 {
		t.Fatalf("%+v", out)
	}
	for _, it := range out.Items {
		if it.Topic != "sessions.expirees" || it.Zone != "overrun" || it.Lost <= 0 || it.NoProjection != "short_history" || it.OverrunAt == 0 {
			t.Errorf("%+v", it)
		}
	}
	if out.Topics[0].RetentionMs != 5*60_000 {
		t.Errorf("topics: %+v", out.Topics)
	}
}

// The problem retention_risk says, on the group, how many partitions are caught and the nearest date at which
// another will be; computed once in five minutes, not at every cycle of the alerts.
func TestTheProblemRetentionRiskGivesTheNearestDeadline(t *testing.T) {
	r := verdictRig(t)
	to := r.c.coll.Latest().Topology.At / 1000
	from := to - 24*3600
	r.seedRetention("sessions.expirees", "archivage-sessions", 0, from, to, retDanger)
	r.seedRetention("sessions.expirees", "archivage-sessions", 1, from, to, retOverrun)
	item := func() diag.Item {
		t.Helper()
		if _, _, _, err := r.c.issuesNow(r.ctx); err != nil { // the cycle of the alerts calculates; the page reads
			t.Fatal(err)
		}
		var issues struct {
			Items []diag.Issue `json:"items"`
		}
		if status := r.get("/api/v1/clusters/demo/issues", &issues); status != 200 {
			t.Fatalf("issues: %d", status)
		}
		for _, iss := range issues.Items {
			if iss.Kind == diag.KindRetentionRisk {
				for _, it := range iss.Items {
					if it.Name == "archivage-sessions" {
						return it
					}
				}
			}
		}
		t.Fatalf("no retention_risk for archivage-sessions: %+v", issues.Items)
		return diag.Item{}
	}
	got := item()
	if got.Overrun != 1 || got.Next == nil || got.Next.Topic != "sessions.expirees" || got.Next.Partition != 0 || !near(got.Next.At, to+1800) {
		t.Fatalf("%+v next %+v", got, got.Next)
	}
	// Written again, the series are not read again within the memo.
	r.seedRetention("sessions.expirees", "archivage-sessions", 0, from, to, retFaster)
	r.seedRetention("sessions.expirees", "archivage-sessions", 1, from, to, retFaster)
	if again := item(); again.Overrun != 1 || again.Next == nil {
		t.Errorf("the series were read again: %+v next %+v", again, again.Next)
	}
}

// The cost of the corridor of a group of 1,200 partitions: 24 hours of the three series of each, read of
// the topic of the group only, whatever else the store holds (here 20,000 more partitions of the series of
// the starts). A measure, not a check: it logs the figures (run it with -v, under nice) and fails only
// far above them, since the workstation is slow and shared.
func TestRetentionCostOfAGroupOf1200Partitions(t *testing.T) {
	if testing.Short() {
		t.Skip("1,200 partitions of 24 hours of series, and 20,000 more of the starts")
	}
	const parts, noise = 1200, 20_000
	r, to := retRig(t, parts, false)
	from := to - 24*3600
	seed := func(kind string, keys func(i int) string, n int, line func(i int) (x0, rate int64)) {
		var blocks []store.SeriesBlock
		for i := range n {
			x0, rate := line(i)
			for hour := series.HourStart(from); hour <= to; hour += 3600 {
				vals := make([]int64, 60)
				for j := range vals {
					vals[j] = series.Missing
					if t := hour + int64(j)*60; t >= from && t <= to {
						vals[j] = x0 + rate*(t-to)
					}
				}
				blocks = append(blocks, store.SeriesBlock{Key: keys(i), Start: hour, Step: collector.StepCoarse, Data: series.Encode(hour, collector.StepCoarse, vals)})
			}
		}
		if err := r.c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
			t.Fatal(err)
		}
	}
	begin := time.Now()
	seed(collector.KindStart, func(i int) string { return source.PartitionKey("rt", int32(i)) }, parts, func(i int) (int64, int64) { return 1_000_000, 5 })
	seed(collector.KindEnd, func(i int) string { return source.PartitionKey("rt", int32(i)) }, parts, func(i int) (int64, int64) { return 1_500_000, 5 })
	seed(collector.KindCommit, func(i int) string { return source.CommitKey("rg", "rt", int32(i)) }, parts, func(i int) (int64, int64) {
		return 1_000_000 + int64(i)*100, int64(i % 7)
	})
	seed(collector.KindStart, func(i int) string { return source.PartitionKey("noise", int32(i)) }, noise, func(i int) (int64, int64) { return 1_000_000, 5 })
	t.Logf("seeded in %s", time.Since(begin).Round(time.Millisecond))
	for i, path := range []string{retRoute, retRoute + "?all=1"} {
		begin = time.Now()
		out := r.retention(path)
		t.Logf("%s: %d of %d partitions in %s, zones %+v", path, len(out.Items), out.Total, time.Since(begin).Round(time.Millisecond), out.Summary.Zones)
		if out.Total != parts || time.Since(begin) > 30*time.Second {
			t.Errorf("call %d: total %d, %s", i, out.Total, time.Since(begin))
		}
	}
	// What the problem retention_risk pays: the same calculation, once in five minutes.
	begin = time.Now()
	if _, _, ok := r.c.retentionOutlook(r.ctx, &view{Live: true, At: to * 1000, Topology: r.c.coll.Latest().Topology}, "rg"); !ok {
		t.Error("no outlook")
	}
	t.Logf("outlook of the problem: %s", time.Since(begin).Round(time.Millisecond))
}

// On the page of a group the proof of the verdict says the date that the corridor projects, not the count
// by age: the same partition and the same date as the summary of the route of the corridor, for a group
// that stopped (the preset retention played 24 hours) and for one that reads slower than it is written.
// The list keeps the count by age.
func TestThePageOfAGroupSaysTheDeadlineOfTheCorridor(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retention\n")
	r.run(24 * 240)
	// The series are written to the store when the collector stops: Run on a context that has ended flushes them.
	ctx, stop := context.WithCancel(r.ctx)
	stop()
	r.c.coll.Run(ctx)
	for group, topic := range map[string]string{"export-sessions": "sessions.enrichies", "rapprochement-sessions": "sessions.rapprochees"} {
		out := r.retention("/api/v1/clusters/demo/groups/" + group + "/retention")
		next := out.Summary.Next
		if next == nil || next.Topic != topic {
			t.Fatalf("%s: the corridor says %+v (%+v)", group, next, out)
		}
		var page struct {
			Summary groupOut `json:"summary"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/"+group, &page); status != 200 {
			t.Fatalf("%s: %d", group, status)
		}
		var proof *diag.Proof
		for i, p := range page.Summary.Verdict.Proofs {
			switch p.Code {
			case "retention_close", "retention_near":
				t.Errorf("%s: the page keeps the count by age: %+v", group, p)
			case "retention_deadline":
				proof = &page.Summary.Verdict.Proofs[i]
			}
		}
		if proof == nil {
			t.Fatalf("%s: no retention_deadline in %+v", group, page.Summary.Verdict.Proofs)
		}
		if proof.Values["topic"] != next.Topic || int32(proof.Values["partition"].(float64)) != next.Partition || int64(proof.Values["at"].(float64)) != next.At {
			t.Errorf("%s: the proof says %+v, the corridor %+v", group, proof.Values, next)
		}
		if left := int64(proof.Values["remaining_ms"].(float64)); left <= 0 || left > 4*3600_000 {
			t.Errorf("%s: %d ms left", group, left)
		}
	}
	// The list: the count by age.
	var list verdictList
	if status := r.get("/api/v1/clusters/demo/groups?limit=1000", &list); status != 200 {
		t.Fatalf("list: %d", status)
	}
	for _, g := range list.Items {
		if g.Name != "export-sessions" && g.Name != "rapprochement-sessions" {
			continue
		}
		if g.Verdict == nil || !slices.ContainsFunc(g.Verdict.Proofs, func(p diag.Proof) bool { return p.Code == "retention_close" }) {
			t.Errorf("%s in the list: %+v", g.Name, g.Verdict)
		}
	}
}

// topic keeps one topic of the group: its partitions, its line of topics, and a summary that counts only them.
func TestTheRetentionOfOneTopicOfTheGroup(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	out := r.retention(retRoute + "?topic=rt")
	if out.Total != 1 || len(out.Items) != 1 || len(out.Topics) != 1 || out.Summary.Zones.Danger != 1 {
		t.Fatalf("the topic of the group: %+v", out)
	}
	none := r.retention(retRoute + "?topic=other")
	if none.Total != 0 || len(none.Items) != 0 || len(none.Topics) != 0 || none.Summary.Zones.Danger != 0 || none.Summary.Next != nil {
		t.Errorf("another topic holds nothing of this group: %+v", none)
	}
}

// A group of many partitions: 12 are given, all=1 gives them up to the bound, the summary names the ones already caught whatever is given.
func TestTheRetentionGivesAtMostItsBoundAndNamesTheCaughtPartitions(t *testing.T) {
	const parts = retentionAllMax + 20
	r, to := retRig(t, parts, false)
	for p := int32(0); p < parts; p++ {
		r.seedRetention("rt", "rg", p, to-24*3600, to, retDanger)
	}
	out := r.retention(retRoute)
	if out.Total != parts || len(out.Items) != retentionRows {
		t.Fatalf("12 of %d: total %d, %d items", parts, out.Total, len(out.Items))
	}
	all := r.retention(retRoute + "?all=1")
	if all.Total != parts || len(all.Items) != retentionAllMax {
		t.Errorf("all=1 stops at %d: total %d, %d items", retentionAllMax, all.Total, len(all.Items))
	}
	// Without the series every partition is given, with the same figures, and the memo keeps its own.
	bare := r.retention(retRoute + "?all=1&series=0")
	if len(bare.Items) != parts || bare.Items[0].Start != nil || bare.Items[0].Zone != all.Items[0].Zone || bare.Items[0].Eta != all.Items[0].Eta {
		t.Errorf("series=0: %d items, first %+v, with the series %+v", len(bare.Items), bare.Items[0], all.Items[0])
	}
	if again := r.retention(retRoute); len(again.Items[0].Start) == 0 {
		t.Error("the series are gone from the memo")
	}
	// Caught partitions are named in the summary, 12 at most, even though only 12 items come.
	if names := summarizeRetention([]retentionPartition{{Topic: "a", Partition: 3, Zone: "overrun", Lost: 5}, {Topic: "a", Partition: 1, Zone: "overrun", Lost: 9}}).Overrun; len(names) != 2 || names[0].Partition != 3 {
		t.Errorf("named as sorted: %+v", names)
	}
	var many []retentionPartition
	for p := range int32(30) {
		many = append(many, retentionPartition{Topic: "a", Partition: p, Zone: "overrun"})
	}
	if s := summarizeRetention(many); s.Zones.Overrun != 30 || len(s.Overrun) != retentionNamed {
		t.Errorf("30 caught, %d named", len(s.Overrun))
	}
}

// One partition is given whatever its rank, the 240 first or not, and the total and the summary count it alone.
func TestTheRetentionOfOnePartitionOfTheGroup(t *testing.T) {
	const parts = retentionAllMax + 20
	r, to := retRig(t, parts, false)
	for p := int32(0); p < parts; p++ {
		r.seedRetention("rt", "rg", p, to-24*3600, to, retDanger)
	}
	given := map[int32]bool{}
	for _, p := range r.retention(retRoute + "?all=1").Items {
		given[p.Partition] = true
	}
	beyond := int32(-1)
	for p := int32(0); p < parts; p++ {
		if !given[p] {
			beyond = p
		}
	}
	// 1 is also the start of the names of the partitions 10 to 19 and 100 to 199: they are not it.
	for _, want := range []int32{1, beyond} {
		out := r.retention(fmt.Sprintf("%s?topic=rt&partition=%d", retRoute, want))
		if out.Total != 1 || len(out.Items) != 1 || out.Items[0].Partition != want || out.Summary.Zones.Danger != 1 {
			t.Fatalf("partition %d: total %d, %d items, zones %+v", want, out.Total, len(out.Items), out.Summary.Zones)
		}
		if len(out.Topics) != 1 || out.Topics[0].Partitions != 1 {
			t.Errorf("partition %d: topics %+v", want, out.Topics)
		}
		if it := out.Items[0]; it.PurgeRate == nil || it.Start[len(it.Start)-1] < 0 || it.End[len(it.End)-1] < 0 || it.Commit[len(it.Commit)-1] < 0 {
			t.Errorf("partition %d: its three series are read: %+v", want, it)
		}
	}
	for query, status := range map[string]int{
		"?partition=1":                    400,
		"?topic=rt&partition=x":           400,
		"?topic=rt&partition=":            400,
		"?topic=rt&partition=9999":        404,
		"?topic=rt&partition=-1":          404,
		"?topic=other&partition=0":        404,
		"?topic=rt&partition=99999999999": 400,
	} {
		var out retOut
		if got := r.get(retRoute+query, &out); got != status {
			t.Errorf("%s: %d, want %d", query, got, status)
		}
	}
}
