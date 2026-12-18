package clusters

import (
	"context"
	"testing"

	"koncierge/internal/source"
)

// disk96 says the disk of a broker is 96 % used, whatever the source says.
type disk96 struct {
	source.Source
	id int32
}

func (f *disk96) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := f.Source.Topology(ctx)
	if err == nil {
		t.LogDirs = append([]source.LogDir(nil), t.LogDirs...)
		t.LogDirs = append(t.LogDirs, source.LogDir{Broker: f.id, Dir: "/full", Total: 100, Usable: 4})
		kept := t.LogDirs[:0]
		for _, d := range t.LogDirs {
			if d.Broker != f.id || d.Dir == "/full" {
				kept = append(kept, d)
			}
		}
		t.LogDirs = kept
	}
	return t, err
}

type mapLevelOut struct {
	State string `json:"state"`
	Cause string `json:"cause"`
}

type mapLevelBody struct {
	Racks []struct {
		Name     string       `json:"name"`
		Level    *mapLevelOut `json:"level"`
		Machines []struct {
			Name    string       `json:"name"`
			Level   *mapLevelOut `json:"level"`
			Brokers []struct {
				ID    int32        `json:"id"`
				Level *mapLevelOut `json:"level"`
			} `json:"brokers"`
		} `json:"machines"`
	} `json:"racks"`
}

// rackOf and machineOf find where a broker stands on the map.
func (m mapLevelBody) find(id int32) (rack, mach *mapLevelOut, own *mapLevelOut) {
	for _, rk := range m.Racks {
		for _, mc := range rk.Machines {
			for _, b := range mc.Brokers {
				if b.ID == id {
					return rk.Level, mc.Level, b.Level
				}
			}
		}
	}
	return nil, nil, nil
}

// The map carries the level of every broker, machine and rack: a full disk is bad and gives its bad to its holders; a
// silent broker is mute, and its holders only warn.
func TestTheMapCarriesTheLevelOfEachObject(t *testing.T) {
	r := newMuteRig(t)
	r.topology()
	r.offsets()
	var first mapLevelBody
	if status := r.get("/api/v1/clusters/demo/map", &first); status != 200 {
		t.Fatalf("map: %d", status)
	}
	// One broker per rack: the disk of the first, the silence of the last.
	full, quiet := first.Racks[0].Machines[0].Brokers[0].ID, first.Racks[len(first.Racks)-1].Machines[0].Brokers[0].ID
	if len(first.Racks) < 2 || full == quiet {
		t.Fatalf("the demo has racks %d", len(first.Racks))
	}
	r.c.coll.SetSource(&disk96{Source: r.q, id: full})
	r.topology([]int32{quiet})
	r.offsets([]int32{quiet})
	r.topology([]int32{quiet})
	r.offsets([]int32{quiet})
	// The levels live are those of the cycle of the alerts: one has run on the last readings.
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}

	var m mapLevelBody
	if status := r.get("/api/v1/clusters/demo/map", &m); status != 200 {
		t.Fatalf("map: %d", status)
	}
	rack, mach, own := m.find(full)
	if own == nil || own.State != "bad" || own.Cause == "" || rack.State != "bad" || mach.State != "bad" {
		t.Errorf("broker %d with a disk at 96 %%: broker %+v, machine %+v, rack %+v", full, own, mach, rack)
	}
	rack, mach, own = m.find(quiet)
	if own == nil || own.State != "mute" || rack.State != "warn" || mach.State != "warn" {
		t.Errorf("silent broker %d: broker %+v, machine %+v, rack %+v", quiet, own, mach, rack)
	}
	for _, rk := range m.Racks {
		if rk.Level == nil {
			t.Errorf("rack %q without a level", rk.Name)
		}
	}
	// At a past date the same rule judges the problems of that view.
	at := r.c.coll.Latest().Topology.At
	var past mapLevelBody
	if status := r.get("/api/v1/clusters/demo/map?at="+itoa(at), &past); status != 200 {
		t.Fatalf("map at a date: %d", status)
	}
	if _, _, own = past.find(full); own == nil {
		t.Errorf("map at a date: no level")
	}
}

// Live, the map reads the levels of the last cycle of the alerts: the problems are not drawn again at each request, and the
// levels follow the next cycle.
func TestTheLiveLevelsAreTheOnesOfTheCycle(t *testing.T) {
	r := newMuteRig(t)
	r.topology()
	r.offsets()
	var first mapLevelBody
	r.get("/api/v1/clusters/demo/map", &first)
	full := first.Racks[0].Machines[0].Brokers[0].ID
	r.c.coll.SetSource(&disk96{Source: r.q, id: full})
	r.topology()
	r.offsets()
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	state := func() string {
		var m mapLevelBody
		if status := r.get("/api/v1/clusters/demo/map", &m); status != 200 {
			t.Fatalf("map: %d", status)
		}
		_, _, own := m.find(full)
		if own == nil {
			t.Fatalf("broker %d without a level", full)
		}
		return own.State
	}
	if got := state(); got != "bad" {
		t.Fatalf("after the cycle: %q, want bad", got)
	}
	// The disk is freed and read, but no cycle of the alerts has run: two readings of the map still give the memo.
	r.c.coll.SetSource(r.q)
	r.topology()
	r.offsets()
	if a, b := state(), state(); a != "bad" || b != "bad" {
		t.Errorf("between two cycles: %q then %q, want the level of the cycle (bad)", a, b)
	}
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	if got := state(); got == "bad" {
		t.Errorf("after the next cycle: still bad")
	}
}
