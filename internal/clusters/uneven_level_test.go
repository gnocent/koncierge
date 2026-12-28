package clusters

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// skewed gives every broker the same disk at 20 %, one of them apart at `used` %, and, when leads is set, makes that
// broker lead every partition it holds.
type skewed struct {
	source.Source
	id    int32
	used  int64
	leads bool
}

func (f *skewed) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := f.Source.Topology(ctx)
	if err != nil {
		return t, err
	}
	t.LogDirs = nil
	for _, b := range t.Brokers {
		used := int64(12)
		if b.ID == f.id {
			used = f.used
		}
		t.LogDirs = append(t.LogDirs, source.LogDir{Broker: b.ID, Dir: "/data", Total: 100, Usable: 100 - used})
	}
	if f.leads {
		topics := append([]source.Topic(nil), t.Topics...)
		for i := range topics {
			ps := append([]source.Partition(nil), topics[i].Partitions...)
			for j := range ps {
				for _, id := range ps[j].ISR {
					if id == f.id {
						ps[j].Leader = id
					}
				}
			}
			topics[i].Partitions = ps
		}
		t.Topics = topics
	}
	return t, err
}

func TestAnUnevenBrokerIsToWatch(t *testing.T) {
	for _, m := range []string{"bytes_in", "bytes_out", "disk", "leaders"} {
		if !unevenCells(map[string]diag.LotCell{m: {Uneven: true}}) {
			t.Errorf("%s does not count", m)
		}
	}
	// Replicas, and a part over its threshold that the lot does not single out, are not a gap.
	if unevenCells(map[string]diag.LotCell{"replicas": {Uneven: true}, "ram": {Value: 0.9, Out: diag.LotOver}, "disk": {Value: 0.9, Out: diag.LotOver}}) {
		t.Error("replicas, memory or a threshold make a broker uneven")
	}
	mute := diag.Level{State: diag.LevelMute}
	if unevenLevel(mute, true) != mute {
		t.Error("a mute broker changes")
	}

	for name, src := range map[string]skewed{"disk": {used: 26}, "leaders": {used: 12, leads: true}} {
		r := newRig(t)
		var first mapLevelBody
		r.c.coll.CollectTopology(r.ctx)
		r.get("/api/v1/clusters/demo/map", &first)
		src.Source, src.id = r.c.src, first.Racks[0].Machines[0].Brokers[0].ID
		r.c.coll.SetSource(&src)
		r.c.coll.CollectTopology(r.ctx)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
		var m mapLevelBody
		r.get("/api/v1/clusters/demo/map", &m)
		_, _, own := m.find(src.id)
		if own == nil || *own != (mapLevelOut{"warn", causeUneven}) {
			t.Errorf("%s: broker %d: %+v", name, src.id, own)
		}
		var b struct {
			Level mapLevelOut `json:"level"`
		}
		r.get("/api/v1/clusters/demo/brokers/"+itoa(int64(src.id)), &b)
		if b.Level != (mapLevelOut{"warn", causeUneven}) {
			t.Errorf("%s: page of broker %d: %+v", name, src.id, b.Level)
		}
	}
}

// The gap is said on the objects alone: no problem, nothing on the fleet, nothing written in the shared levels.
func TestUnevenTouchesNothingElse(t *testing.T) {
	r := newRig(t)
	r.c.coll.SetSource(&skewed{Source: r.c.src, id: 1, used: 26})
	r.c.coll.CollectTopology(r.ctx)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		var fleet, issues any
		r.get("/api/v1/fleet", &fleet)
		r.get("/api/v1/clusters/demo/issues", &issues)
		snap := r.c.coll.Latest()
		lv, ok := r.c.liveLevels(&view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
		if !ok {
			t.Fatal("no live levels")
		}
		out, err := json.Marshal([]any{fleet, issues, lv})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := read()
	var m mapLevelBody
	r.get("/api/v1/clusters/demo/map", &m)
	if _, _, own := m.find(1); own == nil || own.Cause != causeUneven {
		t.Fatalf("broker 1 is not uneven: %+v", own)
	}
	if after := read(); after != before {
		t.Errorf("changed by the map:\n%s\n%s", before, after)
	}
}

// The gaps are kept: the map is built once for a reading of the topology and a slice.
func TestTheGapsAreKeptByTopologyAndSlice(t *testing.T) {
	r := newRig(t)
	r.run(2)
	h := &handlers{s: r.server, reg: r.reg}
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	builds := 0
	read := func() {
		h.unevenOf(r.ctx, r.c, v, func() diag.Map {
			builds++
			return diag.BuildMap(diag.Input{Topology: v.Topology})
		})
	}
	read()
	read()
	if builds != 1 {
		t.Errorf("%d maps for one reading", builds)
	}
	r.clk.Advance(5 * time.Minute)
	read()
	if builds != 2 {
		t.Errorf("%d maps after a slice", builds)
	}
}
