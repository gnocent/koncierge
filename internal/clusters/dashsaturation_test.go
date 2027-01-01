package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/source"
)

// satBlock reads the answer of a block saturation on the brokers of the selection.
func (r *rig) satBlock(id string, sel map[string]any) blockData {
	r.t.Helper()
	return r.satBlockOf(id, "broker", sel)
}

// satBlockOf reads the answer of a block saturation on the objects of that kind.
func (r *rig) satBlockOf(id, object string, sel map[string]any) blockData {
	r.t.Helper()
	raw := r.rawData(id, map[string]any{"form": "saturation", "clusters": []string{"demo"}, "object": object,
		"selection": sel, "window": "now"})
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Saturation == nil {
		r.t.Fatalf("answer %s: %v", raw, err)
	}
	return d
}

func TestDashSaturationOffWhenTheProjectionIsCut(t *testing.T) {
	r := newRig(t)
	r.reg.SetSaturation(0)
	r.run(2)
	r.fills(collector.KindBrokerDiskRatio, "1", 72*time.Hour, 0.90, 0.20)
	d := r.satBlock("s1", map[string]any{"mode": "all"})
	if a := d.Saturation; a.State != "off" || a.Days != 0 || len(d.Objects) != 0 {
		t.Errorf("%+v %+v", a, d.Objects)
	}
}

func TestDashSaturationWithoutCollectionIsEmpty(t *testing.T) {
	r := newRig(t) // no reading yet: the projection is not cut, "off" is for alerts.saturation_days = 0 only
	d := r.satBlock("s1", map[string]any{"mode": "all"})
	if a := d.Saturation; a.State != "on" || a.Followed != 0 || a.Calm != 0 || len(d.Objects) != 0 {
		t.Errorf("%+v %+v", a, d.Objects)
	}
}

func TestDashSaturationListsTheDisksThatFillNearestFirst(t *testing.T) {
	r := newRig(t)
	r.run(2)
	d24 := 24 * time.Hour
	r.fills(collector.KindBrokerDiskRatio, "1", 7*d24, 0.75, 0.10) // full in 2.5 days
	r.fills(collector.KindBrokerDiskRatio, "2", 7*d24, 0.90, 0.15) // full in 16 hours
	r.fills(collector.KindBrokerDiskRatio, "3", 7*d24, 0.40, 0)    // steady
	r.fills(collector.KindBrokerDiskRatio, "4", d24/2, 0.60, 0.4)  // half a day of readings
	d := r.satBlock("s1", map[string]any{"mode": "names", "names": []string{"1", "2", "3", "4"}})
	a := d.Saturation
	if a.State != "on" || a.Days != 7 {
		t.Errorf("%+v", a)
	}
	if len(d.Objects) != 3 || d.Objects[0].Name != "2" || d.Objects[1].Name != "1" || d.Objects[2].Name != "4" {
		t.Fatalf("order: %+v", d.Objects)
	}
	if o := d.Objects[0]; o.Status != "full_in" || o.DaysLeft == nil || o.FullAt == 0 || o.Share == nil || *o.Share < 0.85 || *o.Share > 0.95 {
		t.Errorf("broker 2: %+v", o)
	}
	if o := d.Objects[2]; o.Status != "insufficient_history" || o.DaysLeft != nil {
		t.Errorf("broker 4: %+v", o)
	}
	if a.Followed != 4 || a.Calm != 1 {
		t.Errorf("followed %d, calm %d, listed %d", a.Followed, a.Calm, len(d.Objects))
	}
	// a selection by name follows the brokers it names only
	d = r.satBlock("s2", map[string]any{"mode": "names", "names": []string{"1", "3"}})
	if len(d.Objects) != 1 || d.Objects[0].Name != "1" || d.Saturation.Followed != 2 || d.Saturation.Calm != 1 {
		t.Errorf("names: %+v %+v", d.Saturation, d.Objects)
	}
}

func TestDashSaturationCurveHas96Points(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.fills(collector.KindBrokerDiskRatio, "1", 8*24*time.Hour, 0.75, 0.05)
	d := r.satBlock("s1", map[string]any{"mode": "names", "names": []string{"1"}})
	if len(d.Objects) != 1 || d.Objects[0].Points == nil {
		t.Fatalf("%+v", d.Objects)
	}
	pts := *d.Objects[0].Points
	if len(pts) != 96 {
		t.Fatalf("%d points", len(pts))
	}
	for i, p := range pts {
		if p.V < 0 || p.V > 1 || (i > 0 && p.T <= pts[i-1].T) {
			t.Fatalf("point %d: %+v", i, p)
		}
	}
	if pts[95].V <= pts[0].V {
		t.Errorf("the disk fills: %v then %v", pts[0].V, pts[95].V)
	}
}

func TestShareCurveLeavesOutTheSlicesWithNoMeasure(t *testing.T) {
	got := shareCurve(nil, 0, 959, 96)
	if len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestDashSaturationHostListsTheFileSystemThatFills(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3)
	key := collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: "/data/broker-5"})
	r.fills(collector.KindHostMetric, key, 72*time.Hour, 0.92, 0.10) // full in 19 hours
	for _, m := range []string{"/", "/data/broker-6", "/data/broker-7", "/data/broker-8"} {
		r.fills(collector.KindHostMetric, collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: m}), 72*time.Hour, 0.30, 0)
	}
	r.runAgents(1) // the series above moved the clock: the agents speak again, of now
	d := r.satBlockOf("h1", "host", map[string]any{"mode": "names", "names": []string{"kafka-b"}})
	if a := d.Saturation; a.State != "on" || a.Days != 7 {
		t.Errorf("%+v", a)
	}
	// the filling one first, then /var and /var/log of the simulator, which do not
	if len(d.Objects) != 3 || d.Objects[1].Status == "full_in" || d.Objects[2].Status == "full_in" {
		t.Fatalf("%+v", d.Objects)
	}
	o := d.Objects[0]
	if o.Name != "kafka-b" || o.Item != "/data/broker-5" || o.Status != "full_in" || o.DaysLeft == nil || o.FullAt == 0 ||
		o.Share == nil || *o.Share < 0.9 || *o.Share > 0.95 || o.Points != nil {
		t.Errorf("%+v", o)
	}
	// the seven file systems of the machine are followed, one of them fills, two have no history yet
	if a := d.Saturation; a.Followed != 7 || a.Calm != 4 {
		t.Errorf("followed %d, calm %d", a.Followed, a.Calm)
	}
	// the other machine has nothing that fills
}

func TestDashSaturationHostWithoutAgentFollowsNothing(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3)
	sel := map[string]any{"mode": "names", "names": []string{"kafka-b"}}
	if d := r.satBlockOf("h1", "host", sel); d.Saturation.Followed != 7 {
		t.Fatalf("with its agent: %+v", d.Saturation)
	}
	r.sim.MachineDown("kafka-b")
	r.runAgents(2)
	code, raw, err := r.server.Call(context.Background(), dashAlice, "GET", dashPath+"/blocks/h1/data", nil)
	var d blockData
	if err != nil || code != 200 || json.Unmarshal(raw, &d) != nil || d.Saturation == nil {
		t.Fatalf("%d %v %s", code, err, raw)
	}
	if a := d.Saturation; a.State != "on" || a.Followed != 0 || a.Calm != 0 || len(d.Objects) != 0 {
		t.Errorf("%+v %+v", a, d.Objects)
	}
}

func TestDashSaturationRackAnswersWithItsNearestBroker(t *testing.T) {
	r := newRig(t)
	r.run(2)
	d24 := 24 * time.Hour
	r.fills(collector.KindBrokerDiskRatio, "1", 7*d24, 0.75, 0.10) // dc-a: full in 2.5 days
	r.fills(collector.KindBrokerDiskRatio, "2", 7*d24, 0.90, 0.15) // dc-a: full in 16 hours
	for _, id := range []string{"5", "6", "7", "8"} {              // dc-b: steady
		r.fills(collector.KindBrokerDiskRatio, id, 7*d24, 0.40, 0)
	}
	r.fills(collector.KindBrokerDiskRatio, "9", d24/2, 0.60, 0.4) // dc-c: half a day of readings
	r.fills(collector.KindBrokerDiskRatio, "10", d24/2, 0.30, 0.2)
	d := r.satBlockOf("r1", "rack", map[string]any{"mode": "all"})
	if a := d.Saturation; a.State != "on" || a.Followed != 3 || a.Calm != 1 {
		t.Errorf("%+v", a)
	}
	if len(d.Objects) != 2 {
		t.Fatalf("%+v", d.Objects)
	}
	if o := d.Objects[0]; o.Name != "dc-a" || o.Of != "2" || o.Status != "full_in" || o.DaysLeft == nil || *o.DaysLeft > 1 || o.FullAt == 0 || o.Share == nil || o.Points != nil {
		t.Errorf("dc-a: %+v", o)
	}
	// every listed broker of dc-c lacks history: the one with the highest share stands for the rack
	if o := d.Objects[1]; o.Name != "dc-c" || o.Of != "9" || o.Status != "insufficient_history" || o.DaysLeft != nil || o.Share == nil {
		t.Errorf("dc-c: %+v", o)
	}
}

func TestDashSaturationCalmRackHasNoRow(t *testing.T) {
	r := newRig(t)
	r.run(2)
	for _, id := range []string{"5", "6", "7", "8"} {
		r.fills(collector.KindBrokerDiskRatio, id, 7*24*time.Hour, 0.40, 0)
	}
	d := r.satBlockOf("r1", "rack", map[string]any{"mode": "names", "names": []string{"dc-b"}})
	if a := d.Saturation; a.Followed != 1 || a.Calm != 1 || len(d.Objects) != 0 {
		t.Errorf("%+v %+v", a, d.Objects)
	}
}

func TestDashSaturationGroupsListTheRetentionThatReachesThem(t *testing.T) {
	r, groups := retardRig(t)
	names := []string{"ledger-writer", "search-indexer", "reindex-nightly", "pricing-feed", "burst-consumer", "session-export", "legacy-importer", "notifier"}
	d := r.satBlockOf("g1", "group", map[string]any{"mode": "names", "names": names})
	a := d.Saturation
	if a.Limit != "retention" || a.Followed != len(names) {
		t.Fatalf("%+v", a)
	}
	rows := map[string]dataObject{}
	for _, o := range d.Objects {
		rows[o.Name] = o
	}
	want := 0
	for _, n := range names {
		left := groups[n].RetentionLeft
		o, listed := rows[n]
		switch {
		case left == nil, left.Ms == nil && !left.Lost && left.Reason != diag.RetentionAgeUnknown:
			if listed {
				t.Errorf("%s has nothing to say: %+v", n, o)
			}
			continue
		case left.Lost:
			if o.Status != "lost" {
				t.Errorf("%s: %+v", n, o)
			}
		case left.Ms != nil:
			if o.Status != "full_in" || o.DaysLeft == nil || *o.DaysLeft != float64(*left.Ms)/86400000 || o.Of != left.Topic {
				t.Errorf("%s: %+v", n, o)
			}
		default:
			if o.Status != "insufficient_history" || o.DaysLeft != nil {
				t.Errorf("%s: %+v", n, o)
			}
		}
		want++
	}
	if want == 0 {
		t.Fatal("the preset has no group that the retention reaches: the test says nothing")
	}
	if len(d.Objects) != want || a.Calm != len(names)-want {
		t.Errorf("rows %d want %d, calm %d", len(d.Objects), want, a.Calm)
	}
	seenOther := false
	for _, o := range d.Objects {
		if o.Status == "lost" && seenOther {
			t.Errorf("lost comes first: %+v", d.Objects)
		}
		seenOther = seenOther || o.Status != "lost"
	}
}

// A group stopped for longer than alerts.abandoned_days is judged no more, but what it has not read is erased all the same: it is never calm.
func TestDashSaturationAGroupStoppedForDaysIsNotCalm(t *testing.T) {
	r := newRig(t)
	r.run(9)
	row := func(after time.Duration) dataObject {
		r.clk.Advance(after)
		r.run(3)
		d := r.satBlockOf("g1", "group", map[string]any{"mode": "names", "names": []string{"analytics"}})
		if a := d.Saturation; a.Followed != 1 || a.Calm != 0 || len(d.Objects) != 1 {
			t.Fatalf("after %s: %+v %+v", after, a, d.Objects)
		}
		return d.Objects[0]
	}
	if o := row(4 * 24 * time.Hour); o.Status != "full_in" || o.DaysLeft == nil || *o.DaysLeft > 3.1 {
		t.Errorf("stopped for 4 days, 7 kept: %+v", o)
	}
	if o := row(5 * 24 * time.Hour); o.Status != "lost" {
		t.Errorf("stopped for 9 days, 7 kept: %+v", o)
	}
}

func TestDashSaturationFileDescriptorsProjectToOne(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3)
	d24 := 24 * time.Hour
	r.fills(collector.KindBrokerMetric, "1|fd_used_ratio", 7*d24, 0.60, 0.10) // full in 4 days
	r.fills(collector.KindBrokerMetric, "2|fd_used_ratio", 7*d24, 0.50, 0.20) // full in 2.5 days
	r.fills(collector.KindBrokerMetric, "3|fd_used_ratio", 7*d24, 0.30, 0)    // steady
	r.fills(collector.KindBrokerMetric, "4|fd_used_ratio", d24/2, 0.30, 0.1)  // half a day of readings
	raw := r.rawData("f1", map[string]any{"form": "saturation", "clusters": []string{"demo"}, "object": "broker",
		"measure": "broker_fd_used_ratio", "selection": map[string]any{"mode": "names", "names": []string{"1", "2", "3", "4"}}, "window": "now"})
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Saturation == nil {
		t.Fatalf("answer %s: %v", raw, err)
	}
	var order []string
	for _, o := range d.Objects {
		order = append(order, o.Name+":"+o.Status)
	}
	if d.Saturation.Limit != "fd" || len(order) != 4 || order[0] != "2:full_in" || order[1] != "1:full_in" ||
		order[2] != "4:insufficient_history" || order[3] != "3:stable" {
		t.Fatalf("%+v %v", d.Saturation, order)
	}
	if o := d.Objects[0]; o.DaysLeft == nil || *o.DaysLeft < 2 || *o.DaysLeft > 3 || o.Share == nil || *o.Share > 1 {
		t.Errorf("%+v", o)
	}
	if a := d.Saturation; a.Followed != 4 || a.Calm != 1 {
		t.Errorf("%+v", a)
	}
}

func TestDashSaturationMemoryOfAMachine(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3)
	r.fills(collector.KindHostMetric, collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostMemoryUsed}), 72*time.Hour, 0.80, 0.15)
	raw := r.rawData("m1", map[string]any{"form": "saturation", "clusters": []string{"demo"}, "object": "host",
		"measure": "host_memory_used_ratio", "selection": map[string]any{"mode": "names", "names": []string{"kafka-b"}}, "window": "now"})
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Saturation == nil {
		t.Fatalf("answer %s: %v", raw, err)
	}
	if d.Saturation.Limit != "memory" || len(d.Objects) != 1 || d.Objects[0].Name != "kafka-b" || d.Objects[0].Status != "full_in" ||
		d.Objects[0].DaysLeft == nil || *d.Objects[0].DaysLeft > 2 {
		t.Errorf("%+v %+v", d.Saturation, d.Objects)
	}
}

// namedCalm checks the calm lines of an answer, each stable with no curve, and names them.
func namedCalm(t *testing.T, rows []dataObject) []string {
	t.Helper()
	var out []string
	for _, o := range rows {
		out = append(out, o.Name+"/"+o.Of+"/"+o.Item)
		if o.Status != "stable" || o.Points != nil {
			t.Errorf("a calm line is stable with no curve: %+v", o)
		}
	}
	return out
}

func TestDashSaturationNamesTheFullestOfTheCalmOnes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	d24 := 24 * time.Hour
	r.fills(collector.KindBrokerDiskRatio, "1", 7*d24, 0.75, 0.10) // fills
	r.fills(collector.KindBrokerDiskRatio, "3", 7*d24, 0.40, 0)    // steady
	r.fills(collector.KindBrokerDiskRatio, "4", 7*d24, 0.60, 0)    // steady, fuller
	for _, id := range []string{"5", "6", "7", "8"} {
		r.fills(collector.KindBrokerDiskRatio, id, 7*d24, 0.40, 0)
	}
	named := func(rows []dataObject) []string { return namedCalm(t, rows) }
	// brokers: the fuller first, then by name, with their share
	d := r.satBlock("s1", map[string]any{"mode": "names", "names": []string{"1", "3", "4"}})
	named(d.Saturation.Steady)
	if a := d.Saturation; a.Calm != 2 || len(a.Steady) != 2 || a.Steady[0].Name != "4" || a.Steady[1].Name != "3" || len(d.Objects) != 1 {
		t.Fatalf("brokers: %+v %v", d.Saturation, named(d.Saturation.Steady))
	}
	if s := d.Saturation.Steady[0].Share; s == nil || *s < 0 || *s > 1 {
		t.Errorf("share of broker 4: %v", s)
	}
	// racks: a rack stands for its fullest broker
	d = r.satBlockOf("r1", "rack", map[string]any{"mode": "names", "names": []string{"dc-a", "dc-b"}})
	named(d.Saturation.Steady)
	if a := d.Saturation; a.Calm != 1 || len(a.Steady) != 1 || a.Steady[0].Name != "dc-b" || a.Steady[0].Of == "" || a.Steady[0].Share == nil {
		t.Errorf("racks: %+v %v", a, named(d.Saturation.Steady))
	}
	// more lines than a block can draw: the fullest are named, and none when the listed ones take them all
	d = r.satBlock("s2", map[string]any{"mode": "all"})
	if a := d.Saturation; a.Calm != len(a.Steady) || a.Calm == 0 || a.Calm+len(d.Objects) > saturationSteadyMax {
		t.Errorf("all the brokers: %+v", a)
	}
	big := d.Saturation
	big.Steady = nil
	big.nameTheCalm(len(d.Objects)+saturationSteadyMax, []dataObject{{Name: "x"}})
	if big.Steady != nil {
		t.Errorf("too many lines: %+v", big.Steady)
	}
	many := make([]dataObject, saturationSteadyMax+5)
	for i := range many {
		many[i].Name = fmt.Sprintf("b%02d", i)
		many[i].setShare(float64(i) / 100)
	}
	big.nameTheCalm(3, many)
	if n := len(big.Steady); n != saturationSteadyMax-3 || big.Steady[0].Name != "b44" || big.Steady[n-1].Name != "b08" || big.Steady[n-1].Status != "stable" {
		t.Errorf("the fullest, as many as there is room for: %+v", big.Steady)
	}
}

func TestDashSaturationNamesTheCalmFileSystemsAndGroups(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3)
	key := collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: "/data/broker-5"})
	r.fills(collector.KindHostMetric, key, 72*time.Hour, 0.92, 0.10)
	for _, m := range []string{"/", "/data/broker-6", "/data/broker-7", "/data/broker-8"} {
		r.fills(collector.KindHostMetric, collector.HostSeriesKey("kafka-b", hostmetrics.Key{Metric: collector.HostFSUsed, Item: m}), 72*time.Hour, 0.30, 0)
	}
	r.runAgents(1)
	d := r.satBlockOf("h1", "host", map[string]any{"mode": "names", "names": []string{"kafka-b"}})
	namedCalm(t, d.Saturation.Steady)
	if a := d.Saturation; a.Followed != 7 || a.Calm != 4 || len(a.Steady) != 4 || a.Steady[0].Item == "" || a.Steady[0].Name != "kafka-b" {
		t.Errorf("file systems: %+v", a)
	}
	g, groups := retardRig(t)
	var names []string
	for n, g := range groups { // the groups the retention does not reach, and a few that it does
		if left := g.RetentionLeft; (left == nil || left.Ms == nil && !left.Lost) && len(names) < 6 {
			names = append(names, n)
		}
	}
	names = append(names, "ledger-writer", "search-indexer")
	gd := g.satBlockOf("g1", "group", map[string]any{"mode": "names", "names": names})
	if len(gd.Saturation.Steady) != gd.Saturation.Calm || gd.Saturation.Calm == 0 {
		t.Fatalf("groups: %+v of %d", gd.Saturation, len(groups))
	}
	for _, o := range gd.Saturation.Steady {
		if o.Share != nil || o.Status != "stable" {
			t.Errorf("a calm group has no share: %+v", o)
		}
	}
}

// A disk that is measured now but has no sample in the window of the projection is not said steady: nothing proves it.
func TestDashSaturationADiskWithNoSampleIsUnreadNotCalm(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(9 * 24 * time.Hour) // the readings of the simulator leave the window of the projection
	r.fills(collector.KindBrokerDiskRatio, "1", 7*24*time.Hour, 0.40, 0)
	d := r.satBlock("u1", map[string]any{"mode": "names", "names": []string{"1", "2"}})
	a := d.Saturation
	if a.Followed != 2 || a.Calm != 1 || len(a.Steady) != 1 || a.Steady[0].Name != "1" {
		t.Fatalf("calm: %+v %v", a, a.Steady)
	}
	if len(d.Objects) != 1 || d.Objects[0].Name != "2" || d.Objects[0].Status != "unread" || d.Objects[0].Points != nil || d.Objects[0].DaysLeft != nil {
		t.Errorf("the broker with no sample is a line not read: %+v", d.Objects)
	}
	// a rack with a disk that was not read is no more calm than the disk
	rk := r.satBlockOf("u2", "rack", map[string]any{"mode": "names", "names": []string{"dc-a"}})
	if len(rk.Saturation.Steady) != 0 || len(rk.Objects) != 1 || rk.Objects[0].Status != "unread" {
		t.Errorf("rack: %+v %+v", rk.Saturation, rk.Objects)
	}
}

// With the projection cut nothing is said calm; a consumer group already lost, whose retention is not the projection, is still given.
func TestDashSaturationOffSaysNothingCalm(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.fills(collector.KindBrokerDiskRatio, "1", 7*24*time.Hour, 0.40, 0)
	r.reg.SetSaturation(0)
	for object, name := range map[string]string{"broker": "1", "rack": "dc-a", "group": "analytics"} {
		d := r.satBlockOf("o"+object, object, map[string]any{"mode": "names", "names": []string{name}})
		if a := d.Saturation; a.State != "off" || a.Calm != 0 || len(a.Steady) != 0 {
			t.Errorf("%s: %+v %+v", object, a, d.Objects)
		}
	}
	g, groups := retardRig(t)
	g.reg.SetSaturation(0)
	var names []string
	for n := range groups {
		names = append(names, n)
	}
	slices.Sort(names)
	d := g.satBlockOf("g1", "group", map[string]any{"mode": "names", "names": names[:min(12, len(names))]})
	if a := d.Saturation; a.State != "off" || a.Calm != 0 || len(a.Steady) != 0 || len(d.Objects) == 0 {
		t.Errorf("groups: the retention is given, nothing is said calm: %+v %+v", a, d.Objects)
	}
}

// What the retention does to a group is told only from positions that were read; a topic that keeps no time limit but a limit in
// bytes is calm all the same (the screen says no loss is expected, not that there is nothing to lose).
func TestGroupSaturationTellsWhatIsNotRead(t *testing.T) {
	late := diag.GroupLag{Group: "g", Topic: "t", Lag: 40, Retention: 3600_000, Behind: &diag.Behind{Lo: 1000, Hi: 1000, Est: 1000}}
	if o, listed := groupSaturation("g", []diag.GroupLag{late}, false, 0); !listed || o.Status != "full_in" || o.DaysLeft == nil {
		t.Fatalf("a position read: %+v %v", o, listed)
	}
	unreadable := diag.GroupLag{Group: "g", Topic: "t", Unreadable: "no answer"}
	if o, listed := groupSaturation("g", []diag.GroupLag{unreadable}, false, 0); !listed || o.Status != "unread" || o.Of != "t" {
		t.Errorf("positions that cannot be read: %+v %v", o, listed)
	}
	// The date known on one topic stands beside another that was not read: hiding it would hide the loss that comes first.
	other := diag.GroupLag{Group: "g", Topic: "u", Unreadable: "no answer"}
	for _, lags := range [][]diag.GroupLag{{late, other}, {other, late}} {
		if o, listed := groupSaturation("g", lags, false, 0); !listed || o.Status != "full_in" || o.Of != "t" || o.DaysLeft == nil {
			t.Errorf("a date known beside an unread topic: %+v %v", o, listed)
		}
	}
	if o, listed := groupSaturation("g", nil, true, 0); !listed || o.Status != "unread" {
		t.Errorf("positions not read yet: %+v %v", o, listed)
	}
	if o, listed := groupSaturation("g", []diag.GroupLag{{Group: "g", Topic: "t", Lag: 0, Retention: 3600_000}}, false, 0); listed || o.Name != "g" {
		t.Errorf("nothing waits: %+v %v", o, listed)
	}
	sizeOnly := diag.GroupLag{Group: "g", Topic: "t", Lag: 40, BytesToo: true, Behind: &diag.Behind{Lo: 1000, Hi: 1000, Est: 1000}}
	if o, listed := groupSaturation("g", []diag.GroupLag{sizeOnly}, false, 0); listed {
		t.Errorf("no time limit and no purge projected by size: %+v", o)
	}
	off := &source.OffsetsSample{Commits: map[string]map[string]map[int32]int64{"g": {"t": {0: 5}}, "idle": {}}}
	refused := &source.OffsetsSample{Commits: off.Commits, GroupErrors: map[string]string{"idle": "refused"}}
	commits := &source.OffsetsSample{Commits: off.Commits, Errors: []string{"commits: coordinators not found"}}
	for _, tc := range []struct {
		name string
		in   diag.Input
		off  *source.OffsetsSample
		g    string
		lags []diag.GroupLag
		want bool
	}{
		{"offsets not read", diag.Input{}, nil, "g", nil, true},
		{"positions without a lag", diag.Input{}, off, "g", nil, true},
		{"positions with a lag", diag.Input{}, off, "g", []diag.GroupLag{late}, false},
		{"no position at all", diag.Input{}, off, "idle", nil, false},
		{"positions refused", diag.Input{}, refused, "idle", nil, true},
		{"the commits of no group were read", diag.Input{}, commits, "g", []diag.GroupLag{late}, true},
		{"a share group not read", diag.Input{ShareNotRead: map[string]bool{"idle": true}}, off, "idle", nil, true},
		{"a share group unreadable", diag.Input{ShareUnreadable: map[string]string{"idle": "not allowed"}}, off, "idle", nil, true},
	} {
		if got := positionsUnread(tc.in, tc.off, tc.g, tc.lags); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

// A group whose positions the brokers refuse is not said calm, from the start or after a first reading: what the collection kept
// of it (a lag of 0) says nothing.
func TestDashSaturationARefusedGroupIsUnreadNotCalm(t *testing.T) {
	// refused from the start
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: split31\n")
	r.run(4)
	d := r.satBlockOf("g1", "group", map[string]any{"mode": "names", "names": []string{"fraude-refuse"}})
	if a := d.Saturation; a.Calm != 0 || len(a.Steady) != 0 || len(d.Objects) != 1 || d.Objects[0].Status != "unread" {
		t.Errorf("refused from the start: %+v %+v", a, d.Objects)
	}
	// refused after a reading that saw no lag
	r = newRig(t)
	r.run(4)
	topo := r.c.coll.Latest().Topology
	calm := ""
	for _, g := range topo.Groups { // a group that the retention does not reach: calm, so far
		d := r.satBlockOf("g2", "group", map[string]any{"mode": "names", "names": []string{g.Name}})
		if calm == "" && len(d.Objects) == 0 && len(d.Saturation.Steady) == 1 {
			calm = g.Name
		}
	}
	if calm == "" {
		t.Fatal("no group is calm: the test says nothing")
	}
	if err := r.sim.BrokerDown(topo.Group(calm).Coordinator); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectOffsets(r.ctx)
	d = r.satBlockOf("g2", "group", map[string]any{"mode": "names", "names": []string{calm}})
	if a := d.Saturation; a.Calm != 0 || len(a.Steady) != 0 || len(d.Objects) != 1 || d.Objects[0].Status != "unread" {
		t.Errorf("refused after a reading: %+v %+v", a, d.Objects)
	}
}

// The lines not read come in the same order at every answer: machines by name then mount point, brokers by number.
func TestDashSaturationUnreadLinesKeepTheirOrder(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3) // the file systems are measured, but nothing has written their series yet
	var first []string
	for i := range 10 {
		d := r.satBlockOf(fmt.Sprintf("h%d", i), "host", map[string]any{"mode": "names", "names": []string{"kafka-b"}})
		var got []string
		for _, o := range d.Objects {
			got = append(got, o.Name+o.Item+"/"+o.Status)
		}
		if i == 0 {
			if len(got) < 3 {
				t.Fatalf("a machine with several mounts not read: %v", got)
			}
			first = got
		} else if !slices.Equal(got, first) {
			t.Fatalf("answer %d: %v, was %v", i, got, first)
		}
	}
	if !slices.IsSortedFunc(first, strings.Compare) {
		t.Errorf("machine then mount point: %v", first)
	}
}

// A rack with a broker that nothing proves steady is not said steady, and it names that broker.
func TestDashSaturationARackWithABrokerNotReadIsUnread(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(9 * 24 * time.Hour)
	for _, id := range []string{"5", "6", "7"} {
		r.fills(collector.KindBrokerDiskRatio, id, 7*24*time.Hour, 0.80, 0)
	}
	d := r.satBlockOf("r1", "rack", map[string]any{"mode": "names", "names": []string{"dc-b"}})
	if len(d.Saturation.Steady) != 0 || len(d.Objects) != 1 || d.Objects[0].Status != "unread" || d.Objects[0].Of != "8" {
		t.Errorf("the rack stands for broker 8: %+v %+v", d.Saturation, d.Objects)
	}
	// Stopped, it is not measured at all: the disks of the others say nothing of its own.
	if err := r.sim.BrokerDown(8); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	d = r.satBlockOf("r2", "rack", map[string]any{"mode": "names", "names": []string{"dc-b"}})
	if len(d.Saturation.Steady) != 0 || len(d.Objects) != 1 || d.Objects[0].Status != "unread" || d.Objects[0].Of != "8" || d.Objects[0].Share != nil {
		t.Errorf("broker 8 stopped: %+v %+v", d.Saturation, d.Objects)
	}
}

// A projection that has not been read for a long time proves nothing: its stable disks are not said calm.
func TestSteadyDisksOnlyOfAFreshProjection(t *testing.T) {
	items := []satItem{{Scope: scopeBroker, Name: "1", Item: "/data", Status: statusStable}, {Scope: scopeHost, Name: "kafka-b", Item: "/data", Status: statusStable}, {Scope: scopeBroker, Name: "2", Status: diag.StateFull}}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	got := steadyDisks(items, now.Add(-saturationEvery), now)
	if len(got) != 2 || !got[satKey{scopeBroker, "1", ""}] || !got[satKey{scopeHost, "kafka-b", "/data"}] {
		t.Errorf("fresh: %v", got)
	}
	if got := steadyDisks(items, now.Add(-2*saturationEvery), now); len(got) != 0 {
		t.Errorf("old: %v", got)
	}
	if got := steadyDisks(items, time.Time{}, now); len(got) != 0 {
		t.Errorf("never read: %v", got)
	}
}
