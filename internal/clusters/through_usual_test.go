package clusters

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/source"
)

func TestThroughUsual(t *testing.T) {
	r := newRig(t)
	r.run(40)
	r.clk.Advance(9 * 24 * time.Hour)
	r.run(2)
	now := r.clk.Now()
	// A small topic that broker 1 leads in part, of a known size of message.
	var name string
	for _, tp := range r.liveView().Topology.Topics {
		led := slices.ContainsFunc(tp.Partitions, func(p source.Partition) bool { return p.Leader == 1 })
		if _, ok := r.c.coll.PerMsg(tp.Name); ok && !tp.Internal && led {
			name = tp.Name
			break
		}
	}
	if name == "" {
		t.Fatal("no topic")
	}
	start, burst := now.Add(-9*24*time.Hour), now.Add(-2*time.Hour)
	rising := func(rate float64) func(time.Time) float64 {
		return func(at time.Time) float64 {
			x := at.Sub(start).Seconds() * rate
			if at.After(burst) {
				x += at.Sub(burst).Seconds() * rate * 2
			}
			return x / collector.MetricScale
		}
	}
	r.seedSeries(collector.KindTopicEnd, name, start, now, rising(100))
	r.seedSeries(collector.KindBrokerEst, "1|bytes_in", start, now, rising(1000))
	r.c.usual.pass = &usualPass{at: now, topics: map[string]*usualRef{name: {val: 100, now: 300, hasNow: true}}}

	out := r.through("scope=broker&name=1&cols=24&rows=1&q=" + name)
	if len(out.Topics.Rows) != 1 {
		t.Fatalf("rows: %+v", out.Topics)
	}
	row := out.Topics.Rows[0]
	if row.Odd == nil || row.Ratio == nil || *row.Ratio != 3 || row.Written[23] == nil || len(row.Usual) != 24 || row.Usual[12] == nil {
		t.Fatalf("line: %+v", row)
	}
	if x := *row.Written[23] / *row.Usual[23]; x < 2.7 || x > 3.3 {
		t.Errorf("written over usual %v", x)
	}
	if d := row.OddSince - burst.UnixMilli(); d < -3600_000 || d > 3600_000 {
		t.Errorf("odd since %d, burst %d", row.OddSince, burst.UnixMilli())
	}
	if f := out.Flow; f.Usual == nil || f.Usual.Written[12] == nil || f.Ratio == nil || *f.Ratio < 2.5 || f.UsualMissing != "" {
		t.Errorf("flow: ratio %v, missing %q", f.Ratio, f.UsualMissing)
	}
	// The topic that is out of its usual comes first, ahead of larger ones.
	if first := r.through("scope=broker&name=1").Topics.Rows[0]; first.Key != name {
		t.Errorf("first line: %s, want %s", first.Key, name)
	}
	// Broker 2 has a hole of a week in its series.
	if f := r.through("scope=broker&name=2").Flow; f.Usual != nil || f.Ratio != nil || f.UsualMissing != "few_days" {
		t.Errorf("holed series: %+v %q", f.Usual, f.UsualMissing)
	}
	// At a past date the ratio is found in the lines kept by rate.
	past := r.through("scope=broker&name=1&rows=20&at=" + strconv.FormatInt(now.UnixMilli(), 10))
	if !past.Topics.OddPartial {
		t.Error("odd_partial")
	}
}

// The usual part of a rack is that of its brokers in the usual of the cluster.
func TestThroughRacksUsual(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(9 * 24 * time.Hour)
	r.run(2)
	now := r.clk.Now()
	start := now.Add(-9 * 24 * time.Hour)
	topo := r.liveView().Topology
	rack := topo.Broker(1).Rack
	mine := 0
	for _, b := range topo.Brokers {
		if b.Rack == rack {
			mine++
		}
		r.seedSeries(collector.KindBrokerEst, strconv.Itoa(int(b.ID))+"|bytes_in", start, now, func(at time.Time) float64 { return at.Sub(start).Seconds() * 100 / collector.MetricScale })
	}
	out := r.through("scope=rack&cols=24&name=" + rack)
	want := float64(mine) / float64(len(topo.Brokers))
	for _, row := range out.Racks.Rows {
		if row.Name == rack && (len(row.Usual) != 24 || row.Usual[12] == nil || *row.Usual[12] < want-0.01 || *row.Usual[12] > want+0.01) {
			t.Errorf("usual part of %s: %v, want %v", rack, row.Usual, want)
		}
	}
}
