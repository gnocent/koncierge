package clusters

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"koncierge/internal/collector"
)

type currentOut struct {
	Current *FleetOperation `json:"current"`
}

// The declared operation under way comes first in the operations of the cluster and in GET operations/current; a programmed one
// is absent; a cluster out of reach still has it, with no error; without any, the list is unchanged.
func TestOperationCurrentAndFleetOp(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	var cur currentOut
	if st := r.get("/api/v1/clusters/demo/operations/current", &cur); st != 200 || cur.Current != nil {
		t.Fatalf("none: %d %+v", st, cur)
	}
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	before := r.c.fleetNow().Operations
	for _, o := range before {
		if o.Kind == OpDeclared {
			t.Fatalf("declared without operation: %+v", before)
		}
	}
	in := r.clk.Now().Add(2 * time.Hour).UnixMilli()
	if st, out := r.post("/api/v1/clusters/demo/operations", opBody("rack", 3, in)); st != http.StatusCreated {
		t.Fatalf("programmed: %d %s", st, out)
	}
	if st := r.get("/api/v1/clusters/demo/operations/current", &cur); st != 200 || cur.Current != nil {
		t.Fatalf("programmed is not in progress: %d %+v", st, cur)
	}
	st, out := r.post("/api/v1/clusters/demo/operations", opBody("machine", 1, 0))
	if st != http.StatusCreated {
		t.Fatalf("declare: %d %s", st, out)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(out, &made)
	r.clk.Advance(time.Second)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	cur = currentOut{}
	if st := r.get("/api/v1/clusters/demo/operations/current", &cur); st != 200 || cur.Current == nil {
		t.Fatalf("current: %d %+v", st, cur)
	}
	d := cur.Current
	if d.Kind != OpDeclared || d.Operation != made.ID || d.Op != "rolling_restart" || d.Of != 3 || d.Done != 0 {
		t.Fatalf("fields: %+v", d)
	}
	ops := r.c.fleetNow().Operations
	if len(ops) != len(before)+1 || ops[0].Kind != OpDeclared || ops[0].Operation != made.ID {
		t.Fatalf("first: %+v (before %+v)", ops, before)
	}
	for i, o := range before {
		if ops[i+1].Kind != o.Kind {
			t.Fatalf("order changed: %+v vs %+v", ops, before)
		}
	}
	// Out of reach: the engine alone says it, without an error.
	r.c.health = func() collector.Health {
		return collector.Health{LastTopologyAt: r.clk.Now().UnixMilli(), TopologyError: "dial tcp: refused", LastOffsetsAt: 1}
	}
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	m := r.c.fleetNow()
	if m.State != StateUnreachable || len(m.Operations) != 1 || m.Operations[0].Kind != OpDeclared {
		t.Fatalf("unreachable: %s %+v", m.State, m.Operations)
	}
	if st := r.get("/api/v1/clusters/demo/operations/current", &cur); st != 200 || cur.Current == nil {
		t.Fatalf("current unreachable: %d", st)
	}
	// Ended: absent.
	if st, _ := r.post("/api/v1/clusters/demo/operations/"+itoa(made.ID)+"/end", nil); st != http.StatusNoContent {
		t.Fatalf("end: %d", st)
	}
	cur = currentOut{}
	if st := r.get("/api/v1/clusters/demo/operations/current", &cur); st != 200 || cur.Current != nil {
		t.Fatalf("ended: %d %+v", st, cur)
	}
}
