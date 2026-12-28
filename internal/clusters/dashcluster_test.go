package clusters

import (
	"math"
	"strconv"

	"context"
	"encoding/json"
	"koncierge/internal/dashboard"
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

	r.c.fleet.Store(&fleetMemo{At: 1234, State: StateOK, Counts: FleetCounts{Severe: 1, Warn: 2, Info: 4, Upcoming: 2},
		Totals: source.Counts{Partitions: 50, Offline: 1, UnderReplicated: 3, UnderMinISR: 2}})
	v, _ = h.clusterMeasure(ctx, r.c, "cluster_issues")
	if v.State != StateOK || v.Value != 5 || v.Parts["warn"] != 2 || v.Parts["info"] != 4 || v.Parts["upcoming"] != 2 || v.At != 1234 {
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
		if a.ID != "b" { // b has not lasted: no episode yet, it is not an open alert
			if _, err := r.server.Store().EnsureEpisode(ctx, a); err != nil {
				t.Fatal(err)
			}
		}
	}
	v, err = h.clusterMeasure(ctx, r.c, "cluster_alerts")
	if err != nil || v.Value != 1 || v.Parts["severe"] != 1 || v.Parts["warn"] != 0 {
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

// the measures of a cluster that sum its brokers: the value of the indicator is the sum, the page reads it in data.cluster.
func TestClusterSeriesMeasures(t *testing.T) {
	r, h := newValuesRig(t)
	var ids []string
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		ids = append(ids, strconv.Itoa(int(b.ID)))
	}
	disks, err := h.currentValues(r.ctx, r.c, measureOf(t, "broker_disk"), ids)
	if err != nil || len(disks) == 0 {
		t.Fatalf("disks: %v %v", disks, err)
	}
	total := 0.0
	for _, v := range disks {
		total += v
	}
	b := dashboard.Block{Form: "indicator", Clusters: []string{"demo"}, Object: dashboard.ObjCluster, Measure: "cluster_size", Reduce: "each", Window: "now"}
	got, err := h.plainBlockData(r.ctx, b, false)
	if err != nil || got.Cluster == nil || math.Abs(got.Cluster.Value-total) > 1e-6*total || len(got.Objects) != 1 {
		t.Fatalf("indicator: %+v %v (brokers sum to %v)", got, err, total)
	}
	b.Form, b.Window, b.Measure = "line", "1h", "cluster_rate"
	got, err = h.plainBlockData(r.ctx, b, false)
	if err != nil || len(got.Objects) != 1 || got.Objects[0].Points == nil || len(*got.Objects[0].Points) == 0 {
		t.Fatalf("line: %+v %v", got, err)
	}
}

func TestClusterLagIsTheLagOfAllTheGroups(t *testing.T) {
	r, h := newValuesRig(t)
	r.c.fleet.Store(&fleetMemo{At: 1234, State: StateOK})
	v, err := h.clusterMeasure(r.ctx, r.c, "cluster_lag")
	if err != nil || v.State != StateOK {
		t.Fatalf("%+v %v", v, err)
	}
	snap := r.c.coll.Latest()
	vals, _ := h.currentValues(r.ctx, r.c, measureOf(t, "group_lag"), snap.Topology.GroupNames())
	want := 0.0
	for _, x := range vals {
		want += x
	}
	if len(vals) == 0 || v.Value != want {
		t.Errorf("cluster_lag = %v, groups sum to %v (%v)", v.Value, want, vals)
	}
}
