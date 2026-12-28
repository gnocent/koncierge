package clusters

import (
	"encoding/json"
	"path"
	"strconv"
	"testing"

	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// The alerts held back of an ended operation are those of its frozen report, whatever became of the episodes.
func TestOperationHeldComesFromTheReport(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	url := r.declare(0)
	r.run(2)
	if err := r.c.ops.Step(r.ctx); err != nil {
		t.Fatal(err)
	}
	id, _ := strconv.ParseInt(path.Base(url), 10, 64)
	now := r.clk.Now().UnixMilli()
	expected, _ := json.Marshal([]operations.ExpectedAlert{{ID: "broker_lost:2", Kind: "broker_lost", Unit: []string{"m2"}, From: now - 2000, To: now}})
	report, _ := json.Marshal(operations.Report{Expected: []operations.EpisodeRef{{ID: 1, Alert: "broker_lost:2", Kind: "broker_lost", From: now - 1000, To: now}}})
	if err := r.server.Store().SetExpected(r.ctx, id, expected); err != nil {
		t.Fatal(err)
	}
	if _, err := r.server.Store().EndOperation(r.ctx, id, now, store.OperationEndedByPerson, "a", report); err != nil {
		t.Fatal(err)
	}
	var d operationDetail
	if st := r.get(url, &d); st != 200 || len(d.Held) != 1 || d.Held[0].ID != "broker_lost:2" || d.Held[0].From != now-1000 || len(d.Held[0].Unit) != 1 {
		t.Fatalf("held: %d %+v", st, d.Held)
	}
}
