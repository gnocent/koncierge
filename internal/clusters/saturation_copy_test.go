package clusters

import (
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/store"
	"math"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

const copyDay = int64(86400)

func copyTopo(replicas map[string][]int32, sizes ...source.ReplicaSize) *source.Topology {
	t := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}, ReplicaSizes: sizes,
		LogDirs: []source.LogDir{{Broker: 1, Dir: "/d", Total: 1000, Usable: 500}, {Broker: 2, Dir: "/d", Total: 1000, Usable: 500}}}
	for name, r := range replicas {
		t.Topics = append(t.Topics, source.Topic{Name: name, Partitions: []source.Partition{{ID: 0, Replicas: r, Leader: r[0]}}})
	}
	return t
}

// readings is a week of a disk every hour, flat at level, then climbing by perDay over the last day only when asked.
func readings(level, lastDay float64) []diag.Sample {
	var out []diag.Sample
	for h := int64(0); h <= 7*24; h++ {
		v := level
		if d := float64(h-6*24) / 24; d > 0 {
			v += lastDay * d
		}
		out = append(out, diag.Sample{T: 1_800_000_000 + h*3600, V: v})
	}
	return out
}

func dateOf(samples []diag.Sample, cp brokerCopy) int64 {
	now := samples[len(samples)-1].T
	pace, p := projectDisk(samples, now, 0.85, cp)
	on, _, _ := diag.FullDate(p, pace)
	return on
}

// A broker flat for a week that is given 60 of its 1000 bytes in the day has no date; the same with a real growth on top has the
// date of that growth alone; a broker that gave partitions away and whose rest grows has its date.
func TestACopyIsNotAGrowthOfTheDisk(t *testing.T) {
	old := copyTopo(map[string][]int32{"a": {2}, "b": {2}})
	now := copyTopo(map[string][]int32{"a": {2, 1}, "b": {2}}, source.ReplicaSize{Topic: "a", Partition: 0, Broker: 1, Size: 60})
	cps := diskCopies(old, now, func(string, int32) (int64, bool, bool) { return 0, false, false })
	if got := cps[1].Net; math.Abs(got-0.06) > 1e-9 {
		t.Fatalf("what came: %v", got)
	}
	if on := dateOf(readings(0.5, 0.06), cps[1]); on != 0 {
		t.Errorf("a copy of 60 bytes gives the date %d", on)
	}
	if on := dateOf(readings(0.5, 0.06), brokerCopy{}); on == 0 {
		t.Error("without the correction the copy is growth")
	}
	// 6 points of copy and 6 of growth in the day: 0.06 a day from 62 % is full in 6.3 days.
	pts := readings(0.5, 0.12)
	on := dateOf(pts, cps[1])
	days := float64(on/1000-pts[len(pts)-1].T) / float64(copyDay)
	if on == 0 || math.Abs(days-(1-0.62)/0.06) > 0.5 {
		t.Errorf("growth alone fills in %.1f days (%d)", days, on)
	}
	// Broker 2 gave "a" away: 60 bytes left at once, and the rest grows by 3 points in the day.
	was := copyTopo(map[string][]int32{"a": {1, 2}, "b": {1}})
	then := func(topic string, _ int32) (int64, bool, bool) { return 60, topic == "a", false }
	cps = diskCopies(was, copyTopo(map[string][]int32{"a": {1}, "b": {1}}), then)
	if got := cps[2].Net; math.Abs(got+0.06) > 1e-9 {
		t.Fatalf("what left: %v", got)
	}
	left := make([]diag.Sample, 0)
	for _, s := range readings(0.5, 0.03) {
		left = append(left, diag.Sample{T: s.T, V: s.V - 0.06*math.Min(1, math.Max(0, float64(s.T-1_800_000_000-6*24*3600)/float64(copyDay)))})
	}
	if on := dateOf(left, brokerCopy{}); on != 0 {
		t.Logf("without the correction the date is %d", on)
	}
	if on := dateOf(left, cps[2]); on == 0 {
		t.Error("the growth hidden by what left is not dated")
	}
}

// A topic created since the capture before holds data written, not copies: its 120 bytes on broker 1 leave the date as it is.
func TestANewTopicIsNotTakenForACopy(t *testing.T) {
	old := copyTopo(map[string][]int32{"a": {2}})
	now := copyTopo(map[string][]int32{"a": {2}, "fresh": {1, 2}},
		source.ReplicaSize{Topic: "fresh", Partition: 0, Broker: 1, Size: 120}, source.ReplicaSize{Topic: "fresh", Partition: 0, Broker: 2, Size: 120})
	cps := diskCopies(old, now, func(string, int32) (int64, bool, bool) { return 0, false, false })
	if got := cps[1].Net; got != 0 {
		t.Errorf("written data counted as copied: %v", got)
	}
	if on := dateOf(readings(0.5, 0.12), cps[1]); on == 0 {
		t.Error("the growth of a new topic is taken out of the date")
	}
}

// A copy under way is counted from where it leads: the date is that of the disk once the copy has come.
func TestADateStartsFromTheLevelACopyLeadsTo(t *testing.T) {
	pts := readings(0.5, 0.1) // 10 points a day
	near := dateOf(pts, brokerCopy{Ahead: 0.2})
	far := dateOf(pts, brokerCopy{})
	if near == 0 || far == 0 || near >= far {
		t.Errorf("with 20 points to come %d, without %d", near, far)
	}
}

// The pace of a disk with one directory is read in bytes: 0.14 % of the disk a day, which the thousandths of the share cannot tell,
// comes out within 5 %.
func TestThePaceOfAOneDirectoryDiskIsReadInBytes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.c.coll.Latest().Topology
	total := soleDirTotal(topo, 1)
	if total <= 0 {
		t.Skip("the simulated broker 1 has not one directory")
	}
	r.clk.Advance(time.Hour)
	now := r.clk.Now()
	const step = int64(collector.StepAgg)
	var blocks []store.SeriesBlock
	for day := series.DayStart(now.Add(-7 * 24 * time.Hour).Unix()); day <= now.Unix(); day += 86400 {
		vals := make([]int64, 86400/step)
		for i := range vals {
			ts := day + int64(i)*step
			vals[i] = series.Missing
			if ts >= now.Add(-7*24*time.Hour).Unix() && ts <= now.Unix() {
				days := float64(now.Unix()-ts) / 86400
				vals[i] = int64((0.5 - 0.0014*days) * float64(total))
			}
		}
		blocks = append(blocks, store.SeriesBlock{Key: "1", Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
	}
	if err := r.c.hist.PutSeries(r.ctx, collector.KindBrokerDisk, blocks); err != nil {
		t.Fatal(err)
	}
	from, to := now.Add(-7*24*time.Hour).Unix(), now.Unix()
	samples, err := r.c.brokerDiskSamples(r.ctx, topo, 1, from, to)
	if err != nil {
		t.Fatal(err)
	}
	pace := diag.DiskPace(samples, to, 0.85)
	if pace.TakenDay == nil || math.Abs(*pace.TakenDay-0.0014)/0.0014 > 0.05 {
		t.Errorf("0.14 %% a day read as %v", pace.TakenDay)
	}
}
