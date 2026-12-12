package collector

import (
	"testing"
	"time"

	"koncierge/internal/store"
)

// The rows are written at the due date of the marks; a restart after 3 h moves the judged dates by the stop, keeps the true
// last sight, and a first start says nothing.
func TestClientsWrittenAndShiftedAtRestart(t *testing.T) {
	r := newRig(t)
	r.run(20)
	topo, err := r.sim.Topology(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if d := r.coll.observeClients(topo); len(d) != 0 {
		t.Fatalf("a first start announces: %+v", d)
	}
	r.coll.flush(r.ctx)
	rows, err := r.hist.LoadClientSeen(r.ctx)
	if err != nil || len(rows) == 0 {
		t.Fatalf("nothing written: %v %v", rows, err)
	}
	var before store.ClientSeen
	for _, row := range rows {
		if row.Kind == store.ClientKindSince && row.Grp != "" {
			before = row
		}
	}
	if before.Grp == "" {
		t.Fatalf("no since row: %+v", rows)
	}
	r.hist.Close()
	r.clk.Advance(3 * time.Hour)
	r.open()
	rows, err = r.hist.LoadClientSeen(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var after store.ClientSeen
	for _, row := range rows {
		if row.Kind == store.ClientKindSince && row.Grp == before.Grp {
			after = row
		}
	}
	if after.LastMs != before.LastMs {
		t.Errorf("last_ms moved: %d -> %d", before.LastMs, after.LastMs)
	}
	if after.JudgedMs <= before.JudgedMs {
		t.Errorf("judged_ms did not move on by the stop: %d -> %d", before.JudgedMs, after.JudgedMs)
	}
	// The new run starts with the rows, in its window without "gone".
	if r.coll.clients == nil || !r.coll.clients.InWindow(r.clk.Now().UnixMilli()) {
		t.Error("the window of a start is not open")
	}
	if _, _, ok := r.coll.clients.Since(before.Grp, r.clk.Now().UnixMilli()); !ok {
		t.Error("the follow of the group was not loaded")
	}
}
