package clusters

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestFoldSaysMissing(t *testing.T) {
	points := []CurvePoint{{300, 30}, {600, 20}, {900, 30}}
	all := map[int64]bool{300: true, 600: true, 900: true}
	seen := map[string]map[int64]bool{"1": all, "2": all, "3": {300: true, 900: true}}
	got := partialSlices(points, []string{"1", "2", "3"}, seen)
	want := []dataPartial{{600, dataCount{Measured: 2, Of: 3, Stopped: 0}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("partial %+v, want %+v", got, want)
	}
}

// stoppedFold is the object of a sum over the three brokers of the demo, one of them stopped for the last half hour.
func stoppedFold(t *testing.T, measure string) (object dataObject, body string) {
	r := newRig(t)
	r.run(4 * 20)
	b := dataBlock("line", measure, "sum", "1h", "1", "2", "3")
	b["object"] = "broker"
	if code := r.putBlock(dashAlice, "s", b); code != 200 { // while the three are in the topology
		t.Fatalf("put: %d", code)
	}
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 30)
	code, _, body := r.readData(dashAlice, dashPath, "s")
	var a struct {
		Objects []dataObject `json:"objects"`
	}
	if err := json.Unmarshal([]byte(body), &a); code != 200 || err != nil || len(a.Objects) != 1 ||
		a.Objects[0].Points == nil || len(*a.Objects[0].Points) < 8 || a.Objects[0].Value == nil {
		t.Fatalf("%d %v: %s", code, err, body)
	}
	return a.Objects[0], body
}

func TestFoldStoppedBrokerIsWhole(t *testing.T) {
	o, body := stoppedFold(t, "broker_in")
	if o.Partial != nil || o.ValuePartial != nil {
		t.Errorf("a stopped broker takes in nothing, the total is whole: %s", body)
	}
}

func TestFoldStoppedBrokerDiskIsPartial(t *testing.T) {
	o, body := stoppedFold(t, "broker_disk")
	want := dataCount{Measured: 2, Of: 3, Stopped: 1}
	if len(o.Partial) == 0 || o.Partial[len(o.Partial)-1].dataCount != want {
		t.Errorf("partial, want the last %+v: %s", want, body)
	}
	if o.ValuePartial == nil || *o.ValuePartial != want {
		t.Errorf("value_partial, want %+v: %s", want, body)
	}
}

// A stopped broker stays a member of its rack: the traffic of the rack is whole, its disk is not.
func TestRackKeepsItsStoppedBroker(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	rack := brokerRacks(r.c)["2"]
	size := len(rackMembers(r.c, []string{rack})[rack])
	if size < 2 {
		t.Fatalf("the rack %q holds %d brokers", rack, size)
	}
	for id, measure := range map[string]string{"in": "rack_in", "disk": "rack_disk"} {
		b := dataBlock("line", measure, "sum", "1h", rack)
		b["object"] = "rack"
		if code := r.putBlock(dashAlice, id, b); code != 200 {
			t.Fatalf("put %s: %d", measure, code)
		}
	}
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 30)
	read := func(id string) (dataObject, string) {
		code, _, body := r.readData(dashAlice, dashPath, id)
		var a struct {
			Objects []dataObject `json:"objects"`
		}
		if err := json.Unmarshal([]byte(body), &a); code != 200 || err != nil || len(a.Objects) != 1 || a.Objects[0].Value == nil {
			t.Fatalf("%d %v: %s", code, err, body)
		}
		return a.Objects[0], body
	}
	if o, body := read("in"); o.Partial != nil || o.ValuePartial != nil {
		t.Errorf("the traffic of the rack is whole: %s", body)
	}
	want := dataCount{Measured: size - 1, Of: size, Stopped: 1}
	o, body := read("disk")
	if len(o.Partial) == 0 || o.Partial[len(o.Partial)-1].dataCount != want {
		t.Errorf("partial, want the last %+v: %s", want, body)
	}
	if o.ValuePartial == nil || *o.ValuePartial != want {
		t.Errorf("value_partial, want %+v: %s", want, body)
	}
}

// The cluster is the sum of its racks: a stopped broker counts among its brokers, and what it holds on disk is missing from the size.
func TestClusterKeepsItsStoppedBroker(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	size := len(clusterMembers(r.c, []string{"demo"})["demo"])
	b := dataBlock("line", "cluster_size", "sum", "1h", "demo")
	b["object"] = "cluster"
	if code := r.putBlock(dashAlice, "size", b); code != 200 {
		t.Fatalf("put: %d", code)
	}
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 30)
	if n := len(clusterMembers(r.c, []string{"demo"})["demo"]); n != size {
		t.Errorf("the cluster counts %d brokers, had %d before one stopped", n, size)
	}
	code, _, body := r.readData(dashAlice, dashPath, "size")
	var a struct {
		Objects []dataObject `json:"objects"`
	}
	if err := json.Unmarshal([]byte(body), &a); code != 200 || err != nil || len(a.Objects) != 1 {
		t.Fatalf("%d %v: %s", code, err, body)
	}
	want := dataCount{Measured: size - 1, Of: size, Stopped: 1}
	if o := a.Objects[0]; o.ValuePartial == nil || *o.ValuePartial != want {
		t.Errorf("value_partial, want %+v: %s", want, body)
	}
}
