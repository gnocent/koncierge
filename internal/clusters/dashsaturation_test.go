package clusters

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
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
