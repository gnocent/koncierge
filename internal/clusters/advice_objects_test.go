package clusters

import (
	"encoding/json"
	"testing"
	"time"
)

// judgedBody is the state and the advice of an object as served: a nil Advice is one that is absent.
type judgedBody struct {
	State *struct {
		Level, Code, Calm string
		NoAgent           bool `json:"no_agent"`
	} `json:"state"`
	Advice json.RawMessage `json:"advice"`
}

type judgedMap struct {
	Racks []struct {
		judgedBody
		Machines []struct {
			judgedBody
			Brokers []map[string]any `json:"brokers"`
		} `json:"machines"`
	} `json:"racks"`
}

func TestAdviceOfObjects(t *testing.T) {
	r := newRig(t)
	r.run(4)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	read := func(query string, advised bool) {
		t.Helper()
		var m judgedMap
		var b judgedBody
		r.get("/api/v1/clusters/demo/map"+query, &m)
		r.get("/api/v1/clusters/demo/brokers/1"+query, &b)
		if len(m.Racks) == 0 {
			t.Fatal("no rack")
		}
		if advised && (b.State == nil || b.State.Calm != "cpu_unknown" || !b.State.NoAgent) {
			t.Errorf("broker%s: the processor is not said unmeasured: %+v", query, b.State)
		}
		all := map[string]judgedBody{"broker": b, "rack": m.Racks[0].judgedBody, "machine": m.Racks[0].Machines[0].judgedBody}
		for kind, o := range all {
			if o.State == nil || o.State.Level == "" || o.State.Code == "" {
				t.Errorf("%s%s: no state", kind, query)
				continue
			}
			if (o.Advice != nil) != advised {
				t.Errorf("%s%s: advice %q, state %+v", kind, query, o.Advice, *o.State)
			}
		}
		if _, ok := m.Racks[0].Machines[0].Brokers[0]["advice"]; ok {
			t.Error("a broker of the map says an advice")
		}
	}
	read("", true)
	past := r.clk.Now().Add(-30 * time.Second).UnixMilli()
	read("?at="+itoa(past), false)
	r.clk.Advance(6 * time.Minute)
	read("", false)
}

// A broker that falls silent between two readings of the topology: its machine and its rack no longer say it can stop.
func TestAdviceAfterSilence(t *testing.T) {
	r := newRig(t)
	r.run(4)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	// The machine of broker 5 and its rack.
	read := func() (machine, rack judgedBody) {
		t.Helper()
		var m judgedMap
		r.get("/api/v1/clusters/demo/map", &m)
		for _, x := range m.Racks {
			for _, mc := range x.Machines {
				if mc.Brokers[0]["id"] == float64(5) {
					return mc.judgedBody, x.judgedBody
				}
			}
		}
		t.Fatal("broker 5 not found")
		return
	}
	machine, rack := read()
	if machine.State.Calm != "can_stop" || rack.State.Calm != "can_stop" {
		t.Fatalf("before: %+v %+v", machine.State, rack.State)
	}
	topo := r.c.coll.Latest().Topology
	if err := r.sim.Mute(5); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectOffsets(r.ctx)
	if snap := r.c.coll.Latest(); snap.Topology != topo || snap.Stale[5].Since == 0 {
		t.Fatalf("broker 5 is to be silent on the same topology: %v", snap.Stale)
	}
	machine, rack = read()
	for kind, o := range map[string]judgedBody{"machine": machine, "rack": rack} {
		if o.State.Level == "ok" || o.State.Calm == "can_stop" {
			t.Errorf("%s of a silent broker: %+v %s", kind, o.State, o.Advice)
		}
	}
}
