package clusters

import (
	"context"
	"encoding/json"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestClusterMeasureReadsMemoAndAlerts(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	h := &handlers{s: r.server, reg: r.reg}
	r.run(4)

	v, err := h.clusterMeasure(ctx, r.c, "cluster_issues")
	if err != nil || v.State != StateReading || v.Value != 0 || v.At != 0 {
		t.Fatalf("without memo: %+v %v", v, err)
	}

	r.c.fleet.Store(&fleetMemo{At: 1234, State: StateOK, Counts: FleetCounts{Severe: 1, Warn: 2, Info: 4},
		Totals: source.Counts{Partitions: 50, Offline: 1, UnderReplicated: 3, UnderMinISR: 2}})
	v, _ = h.clusterMeasure(ctx, r.c, "cluster_issues")
	if v.State != StateOK || v.Value != 7 || v.Parts["warn"] != 2 || v.At != 1234 {
		t.Errorf("issues: %+v", v)
	}
	v, _ = h.clusterMeasure(ctx, r.c, "cluster_partitions")
	if v.Value != 4 || v.Parts["under_min_isr"] != 2 || v.Parts["total"] != 50 || v.Parts["offline"] != 1 {
		t.Errorf("partitions: %+v", v)
	}

	for _, a := range []store.Alert{{ID: "a", Severity: "severe"}, {ID: "b", Severity: "warn"}, {ID: "c", Severity: "warn", Gone: 99}} {
		a.Cluster, a.Kind = "demo", "k"
		if err := r.server.Store().PutAlert(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	v, err = h.clusterMeasure(ctx, r.c, "cluster_alerts")
	if err != nil || v.Value != 2 || v.Parts["severe"] != 1 || v.Parts["warn"] != 1 {
		t.Errorf("alerts: %+v %v", v, err)
	}

	r.c.fleet.Store(&fleetMemo{At: 5, State: StateUnreachable, Counts: FleetCounts{Severe: 3}, Totals: source.Counts{Offline: 2}})
	for _, m := range []string{"cluster_issues", "cluster_partitions"} {
		if v, _ = h.clusterMeasure(ctx, r.c, m); v.State != StateUnreachable || v.Value != 0 || v.At != 5 {
			t.Errorf("%s unreachable: %+v", m, v)
		}
	}
	r.c.fleet.Store(&fleetMemo{State: StateNever})
	if v, _ = h.clusterMeasure(ctx, r.c, "cluster_issues"); v.State != StateNever || v.Value != 0 {
		t.Errorf("never: %+v", v)
	}
	if _, err = h.clusterMeasure(ctx, r.c, "topic_size"); err == nil {
		t.Error("an unknown measure is refused")
	}
}

func rowJSON(t *testing.T, r clusterRow) map[string]json.RawMessage {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStateRowHealthy(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.fleet.Store(&fleetMemo{At: 10, State: StateOK, LastContact: 10})
	row := stateRow(r.ctx, r.c, auth.RoleReader)
	if row.Item == nil || row.Item.ID != "demo" || row.Item.State != StateOK || len(row.Lines) != 0 || row.Inaccessible {
		t.Fatalf("%+v", row)
	}
	if string(rowJSON(t, row)["lines"]) != "[]" {
		t.Errorf("lines: %s", rowJSON(t, row)["lines"])
	}
}

func TestStateRowCarriesDiskTarget(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.fleet.Store(&fleetMemo{At: 10, State: StateOK, LastContact: 10})
	r.c.diskTarget.Store(70)
	row := stateRow(r.ctx, r.c, auth.RoleReader)
	if row.DiskTarget != 70 || string(rowJSON(t, row)["disk_target"]) != "70" {
		t.Errorf("%d %s", row.DiskTarget, rowJSON(t, row)["disk_target"])
	}
}

func TestStateRowWithProblems(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.fleet.Store(&fleetMemo{At: 10, State: StateOK, Counts: FleetCounts{Severe: 1},
		Issues: []FleetIssue{{Class: ClassProblem}, {Class: ClassOperation}}})
	row := stateRow(r.ctx, r.c, auth.RoleOperator)
	if row.Item.Counts.Severe != 1 || len(row.Lines) != 1 {
		t.Fatalf("%+v", row)
	}
}

func TestStateRowOfAnUnreachableCluster(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.fleet.Store(&fleetMemo{At: 10, State: StateUnreachable, LastContact: 77, Error: "dial tcp: refused"})
	row := stateRow(r.ctx, r.c, auth.RoleReader)
	if row.Item.State != StateUnreachable || row.Item.LastContact != 77 || row.Item.Error == "" || row.Item.Counts != (FleetCounts{}) {
		t.Fatalf("%+v", row.Item)
	}
}

func TestClusterRowInaccessibleIsAlone(t *testing.T) {
	b, err := json.Marshal(inaccessibleRow)
	if err != nil || string(b) != `{"inaccessible":true}` {
		t.Errorf("%s %v", b, err)
	}
}
