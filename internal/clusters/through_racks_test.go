package clusters

import (
	"slices"
	"strconv"
	"testing"
	"time"
)

// rackUp puts the brokers of the latest reading in the racks that of gives, and forgets the exchanges made before.
func (r *rig) rackUp(of func(id int32) string) {
	topo := r.c.coll.Latest().Topology
	for i := range topo.Brokers {
		topo.Brokers[i].Rack = of(topo.Brokers[i].ID)
	}
	r.c.exchangeMemo.drop()
	r.reg.orgMemo.entries = nil // the answer kept for a minute
}

func TestThroughRacksWithoutPart(t *testing.T) {
	r := newRig(t)
	r.run(40)
	for state, of := range map[string]func(int32) string{
		"alone": func(int32) string { return "a" },
		"undeclared": func(id int32) string {
			if id == 2 {
				return ""
			}
			return "a"
		},
	} {
		r.rackUp(of)
		out := r.through("scope=rack&name=a")
		if out.Racks == nil || out.Racks.State != state || out.Racks.Expected != nil || out.Racks.Rows != nil || out.Crossing != nil {
			t.Errorf("%s: %+v, crossing %+v", state, out.Racks, out.Crossing)
		}
	}
	if out := r.through("scope=broker&name=1"); out.Racks != nil || out.Crossing != nil {
		t.Errorf("broker: %+v %+v", out.Racks, out.Crossing)
	}
}

func TestThroughRacksAndCrossing(t *testing.T) {
	r := newRig(t)
	r.run(40)
	// At a past date, nothing is said of the copies with each rack now.
	at := strconv.FormatInt(r.clk.Now().Add(-time.Minute).UnixMilli(), 10)
	past := r.through("scope=rack&at=" + at + "&name=" + r.c.coll.Latest().Topology.Broker(1).Rack)
	if past.Crossing == nil || past.Crossing.By != nil || past.Racks.State != "ok" {
		t.Errorf("past: %+v, crossing %+v", past.Racks, past.Crossing)
	}
	// Two brokers in a row share a rack: some copies stay inside it.
	r.rackUp(func(id int32) string { return []string{"a", "b", "c", "d"}[(id-1)/2%4] })
	out := r.through("scope=rack&name=a")
	racks := out.Racks
	if racks == nil || racks.State != "ok" || len(racks.Rows) != 4 || racks.Expected == nil {
		t.Fatalf("racks: %+v", racks)
	}
	total := 0.0
	for _, row := range racks.Rows {
		if row.Share[0] != nil || row.Share[95] == nil {
			t.Fatalf("rack %s: %v then %v", row.Name, row.Share[0], row.Share[95])
		}
		total += *row.Share[95]
	}
	if total < 0.999 || total > 1.001 {
		t.Errorf("shares add up to %v", total)
	}
	brokers := len(r.c.coll.Latest().Topology.Brokers)
	if want := float64(len(out.Brokers)) / float64(brokers); *racks.Expected < want-0.001 || *racks.Expected > want+0.001 {
		t.Errorf("expected %v, want %v", *racks.Expected, want)
	}

	var ex exchangesOut
	r.get("/api/v1/clusters/demo/exchanges", &ex)
	var away, all float64
	for _, c := range ex.Copies {
		if c.From == "a" {
			all += *c.Rate
			if c.To != "a" {
				away += *c.Rate
			}
		}
	}
	if away == 0 || away == all {
		t.Fatalf("copies of rack a: %v away of %v", away, all)
	}
	x := out.Crossing
	if x == nil || x.Sent[0] != nil || x.Sent[95] == nil || x.Received[95] == nil || len(x.By) != 3 {
		t.Fatalf("crossing: %+v", x)
	}
	// The copies inside the rack are left out of what is received, as of what is sent.
	if *x.Received[95] >= *out.Flow.Copied[95] {
		t.Errorf("received %v of %v copied", *x.Received[95], *out.Flow.Copied[95])
	}
	sent := 0.0
	for _, by := range x.By {
		if by.Rack == "a" || by.Sent == nil || by.Received == nil {
			t.Fatalf("by: %+v", by)
		}
		sent += *by.Sent
	}
	if d := sent - *x.Sent[95]; d > sent/100 || d < -sent/100 {
		t.Errorf("by adds up to %v, sent %v", sent, *x.Sent[95])
	}
}

// A rack that is lost has no part of what is written, and none is expected of it.
func TestThroughLostRack(t *testing.T) {
	r := newRig(t)
	r.run(40)
	topo := r.c.coll.Latest().Topology
	rack := topo.Broker(1).Rack
	var ids []int32
	for _, b := range topo.Brokers {
		if b.Rack == rack {
			ids = append(ids, b.ID)
		}
	}
	for _, id := range ids {
		if err := r.sim.BrokerDown(id); err != nil {
			t.Fatal(err)
		}
	}
	r.run(120)
	out := r.through("scope=rack&cols=2&from=" + strconv.FormatInt(r.clk.Now().Add(-20*time.Minute).UnixMilli(), 10) + "&name=" + rack)
	i := slices.IndexFunc(out.Racks.Rows, func(row throughRack) bool { return row.Name == rack })
	if out.Racks.Expected != nil || i < 0 || out.Racks.Rows[i].Share[1] == nil || *out.Racks.Rows[i].Share[1] != 0 {
		t.Errorf("lost rack: expected %v, %+v", out.Racks.Expected, out.Racks.Rows)
	}
}
