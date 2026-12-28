package clusters

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// A lost broker keeps its usual in that of its rack; only a scope lost whole has none.
func TestThroughUsualOfLost(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(9 * 24 * time.Hour)
	r.run(2)
	start := r.clk.Now().Add(-9 * 24 * time.Hour)
	topo := r.liveView().Topology
	rack := topo.Broker(1).Rack
	mine := 0
	for _, b := range topo.Brokers {
		if b.Rack == rack {
			mine++
		}
		r.seedSeries(collector.KindBrokerEst, strconv.Itoa(int(b.ID))+"|bytes_in", start, r.clk.Now(), func(at time.Time) float64 { return at.Sub(start).Seconds() * 100 / collector.MetricScale })
	}
	if mine < 2 {
		t.Fatalf("rack of one broker")
	}
	if err := r.sim.BrokerDown(1); err != nil {
		t.Fatal(err)
	}
	r.run(120)
	out := r.through("scope=rack&cols=24&name=" + rack)
	want := float64(mine) / float64(len(topo.Brokers))
	for _, row := range out.Racks.Rows {
		if row.Name == rack && (len(row.Usual) != 24 || row.Usual[12] == nil || *row.Usual[12] < want-0.01 || *row.Usual[12] > want+0.01) {
			t.Errorf("usual part of %s: %v, want %v", rack, row.Usual[12], want)
		}
	}
	if u := out.Flow.Usual; u == nil || u.Written[12] == nil || *u.Written[12] < float64(mine)*99 {
		t.Errorf("usual of the rack: %+v, want %d brokers", u, mine)
	}
	if f := r.through("scope=broker&name=1&cols=24").Flow; f.Usual != nil || f.Ratio != nil {
		t.Errorf("lost broker alone: %+v", f.Usual)
	}
}

// A column of a usual is known only when every member has it, and a ratio takes the columns known on both sides.
func TestThroughUsualColumns(t *testing.T) {
	one, three := 1.0, 3.0
	sum := sumWhole(2, [][]*float64{{&one, &one}, {&one, nil}})
	if len(sum) != 2 || sum[0] == nil || *sum[0] != 2 || sum[1] != nil {
		t.Errorf("sum: %v", sum)
	}
	if got := ratioOf([]*float64{&three, &three}, []*float64{&one, nil}, 2); got == nil || *got != 3 {
		t.Errorf("ratio: %v", got)
	}
	if got := ratioOf([]*float64{nil, &three}, []*float64{&one, nil}, 2); got != nil {
		t.Errorf("ratio without a common column: %v", *got)
	}
}

// At a past date, a consumer group that is stopped stays, late and stopped.
func TestThroughGroupsAtPastDate(t *testing.T) {
	r := newRig(t)
	r.run(40)
	if err := r.sim.SetGroupBehaviour("clickstream-agg", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.run(200)
	live := r.through("scope=broker&name=1&cols=8").Groups
	past := r.through("scope=broker&name=1&cols=8&at=" + strconv.FormatInt(r.clk.Now().UnixMilli(), 10)).Groups
	find := func(g *throughGroups) *throughGroup {
		i := slices.IndexFunc(g.Rows, func(x *throughGroup) bool { return x.Name == "clickstream-agg" })
		if i < 0 {
			return nil
		}
		return g.Rows[i]
	}
	was, got := find(live), find(past)
	if was == nil || got == nil {
		t.Fatalf("live %+v, past %+v", live, past)
	}
	if got.Late != was.Late || past.Stopped != live.Stopped || past.Late != live.Late || past.Total != live.Total {
		t.Errorf("live %d/%d/%d late %v, past %d/%d/%d late %v", live.Total, live.Late, live.Stopped, was.Late, past.Total, past.Late, past.Stopped, got.Late)
	}
}

// A present broker without a value leaves the parts of the racks unknown, and makes the copies a minimum, as messages of
// unknown size do.
func TestThroughRacksShort(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(24 * time.Hour)
	r.run(40)
	now := r.clk.Now()
	from := now.Add(-6 * time.Hour)
	topo := r.liveView().Topology
	rack := topo.Broker(1).Rack
	other := int32(0)
	for _, b := range topo.Brokers {
		if b.Rack == rack && b.ID != 1 {
			other = b.ID
		}
	}
	// Broker `other` has nothing in the first half.
	for _, b := range topo.Brokers {
		since := from
		if b.ID == other {
			since = from.Add(3 * time.Hour)
		}
		for _, name := range []string{"bytes_in", "bytes_served", "bytes_replicated"} {
			r.seedSeries(collector.KindBrokerEst, strconv.Itoa(int(b.ID))+"|"+name, since, now, func(at time.Time) float64 { return at.Sub(from).Seconds() * 10 / collector.MetricScale })
		}
	}
	r.seedSeries(collector.KindBrokerEst, "1|unsized_in", from, now, func(at time.Time) float64 { return at.Sub(from).Seconds() / collector.MetricScale })
	r.seedSeries(collector.KindBrokerEst, "1|unsized_replicated", from, now, func(at time.Time) float64 { return at.Sub(from).Seconds() / collector.MetricScale })
	out := r.through("scope=rack&cols=6&name=" + rack + "&from=" + strconv.FormatInt(from.UnixMilli(), 10) + "&to=" + strconv.FormatInt(now.UnixMilli(), 10))
	for _, row := range out.Racks.Rows {
		if row.Share[1] != nil || row.Share[5] == nil {
			t.Errorf("part of %s: %v then %v", row.Name, row.Share[1], row.Share[5])
		}
	}
	if x := out.Crossing; x.Sent[1] == nil || x.Received[1] == nil || !slices.Contains(x.PartialCols, 1) || x.Sent[5] == nil {
		t.Errorf("crossing: %v %v %v, a minimum in %v", x.Sent[1], x.Received[1], x.Sent[5], x.PartialCols)
	}
	if !slices.Contains(out.Racks.PartialCols, 5) || !slices.Contains(out.Crossing.PartialCols, 5) || slices.Contains(out.Racks.PartialCols, 1) {
		t.Errorf("partial columns: racks %v, crossing %v", out.Racks.PartialCols, out.Crossing.PartialCols)
	}
}

// The columns of a silence are a minimum for the topics that the silent broker leads in part, unknown for those it
// leads alone, and its return is not a peak.
func TestThroughSilentTopics(t *testing.T) {
	r := newRig(t)
	r.run(40)
	start := r.clk.Now()
	r.clk.Advance(3 * time.Hour)
	r.run(40)
	var part, alone string
	for _, tp := range r.liveView().Topology.Topics {
		if _, ok := r.c.coll.PerMsg(tp.Name); !ok || tp.Internal {
			continue
		}
		n := 0
		for _, p := range tp.Partitions {
			if p.Leader == 1 {
				n++
			}
		}
		if n > 0 && n < len(tp.Partitions) && part == "" {
			part = tp.Name
		}
		if n > 0 && n == len(tp.Partitions) && alone == "" {
			alone = tp.Name
		}
	}
	if part == "" {
		t.Fatal("no topic led in part by broker 1")
	}
	if err := r.sim.Mute(1); err != nil {
		t.Fatal(err)
	}
	since := r.clk.Now()
	r.run(4)
	r.clk.Advance(2 * time.Hour)
	r.run(4)
	if err := r.sim.Unmute(1); err != nil {
		t.Fatal(err)
	}
	back := r.clk.Now()
	r.run(4)
	r.clk.Advance(2 * time.Hour)
	r.run(2)
	now := r.clk.Now()
	for _, name := range []string{part, alone} {
		if name == "" {
			continue
		}
		// The end stays still for what is muted, then takes it all at once.
		r.seedSeries(collector.KindTopicEnd, name, start, now, func(at time.Time) float64 {
			x := at.Sub(start).Seconds() * 100
			if !at.Before(since) && at.Before(back) {
				x -= at.Sub(since).Seconds() * 50
			}
			return x / collector.MetricScale
		})
	}
	query := "scope=broker&name=1&rows=1&cols=28&from=" + strconv.FormatInt(start.UnixMilli(), 10) + "&to=" + strconv.FormatInt(start.Add(7*time.Hour).UnixMilli(), 10) + "&q="
	col := func(at time.Time) int { return int(at.Sub(start) / (15 * time.Minute)) }
	rows := r.through(query + part).Topics
	var written []*float64
	var cols []int
	if len(rows.Rows) == 1 {
		written, cols = rows.Rows[0].Written, rows.Rows[0].PartialCols
	} else {
		written, cols = rows.Others.Written, rows.Others.PartialCols
	}
	during, after, before := col(since)+4, col(back), col(since)-4
	if written[during] == nil || written[before] == nil || !slices.Contains(cols, during) || slices.Contains(cols, before) {
		t.Errorf("led in part: %v then %v, partial %v", written[before], written[during], cols)
	}
	if written[after] != nil {
		t.Errorf("at the return: %v, %v before", *written[after], *written[before])
	}
	if alone != "" {
		rows = r.through(query + alone).Topics
		if len(rows.Rows) == 1 {
			written = rows.Rows[0].Written
		} else {
			written = rows.Others.Written
		}
		if written[during] != nil {
			t.Errorf("led alone: %v during the silence", *written[during])
		}
	}
}

// The groups folded into one line count the same in what they read and what they want, and say what is left out.
func TestThroughGroupOthersPartial(t *testing.T) {
	v, w := 1.0, 10.0
	all := []*throughGroup{
		{Name: "a", Read: []*float64{&w}, Wanted: []*float64{&w}},
		{Name: "b", Read: []*float64{&v}, Wanted: []*float64{&v}},
		{Name: "c", Wanted: []*float64{&v}},
	}
	o := groupLines(all, 1, 1, 0, 3600_000).Others
	if o == nil || o.N != 2 || !o.Partial || o.Read[0] == nil || *o.Read[0] != 1 || o.Wanted[0] == nil || *o.Wanted[0] != 1 {
		t.Errorf("others: %+v", o)
	}
	if o := groupLines(all[:2], 1, 1, 0, 3600_000).Others; o != nil && o.Partial {
		t.Errorf("whole others: %+v", o)
	}
}

// The hot partition is told only from measured rates.
func TestThroughHot(t *testing.T) {
	topic := &source.Topic{Name: "a", Partitions: []source.Partition{{ID: 0, Leader: 1}, {ID: 1, Leader: 1}, {ID: 2, Leader: 2}}}
	in := map[int32]bool{1: true}
	for what, rates := range map[string]map[string]float64{"no rate": {"b/0": 1}, "all 0": {"a/0": 0, "a/1": 0}, "none here": {"a/2": 3}} {
		if got := hotOf(topic, rates, in); got != nil {
			t.Errorf("%s: %+v", what, got)
		}
	}
	if got := hotOf(topic, map[string]float64{"a/1": 3, "a/2": 3}, in); got == nil || got.Partition != 1 || got.Rate != 3 || got.Share != 0.5 {
		t.Errorf("hot: %+v", got)
	}
}
