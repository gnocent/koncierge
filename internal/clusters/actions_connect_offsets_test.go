package clusters

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	connectfake "koncierge/internal/connect/fake"
)

func offsetsBody(connector string) actionBody {
	return connectBody(actConnectorOffsets, connector)
}

func twoTables() []connectfake.Offset {
	return []connectfake.Offset{
		{Partition: map[string]any{"protocol": "1", "table": "orders"}, Offset: map[string]any{"incrementing": float64(48120)}},
		{Partition: map[string]any{"protocol": "1", "table": "lines"}, Offset: map[string]any{"incrementing": float64(9)}},
	}
}

func sourceViewOf(t *testing.T, raw json.RawMessage) offsetsView {
	t.Helper()
	var v offsetsView
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("view %s: %v", raw, err)
	}
	return v
}

func TestTheOffsetsOfASourceChangeOnlyWhileItIsStopped(t *testing.T) {
	f := connectfake.Demo()
	f.SetOffsets("orders-source", twoTables())
	r := connectActing(t, f)
	reset := offsetsBody("orders-source")
	reset.ResetOffsets = true

	// Running, then paused: refused, and the plan still says what is there.
	p := r.plan(reset)
	if !p.blockedBy("not_stopped") || !p.Destructive || p.Confirm != "orders-source" || p.Reversible {
		t.Fatalf("running: %+v", p)
	}
	if v := sourceViewOf(t, p.Before); v.State != "RUNNING" || len(v.Offsets) != 2 {
		t.Errorf("before: %+v", v)
	}
	f.Pause("orders-source")
	if p := r.plan(reset); !p.blockedBy("not_stopped") {
		t.Errorf("paused: %+v", p.Blockers)
	}
	if status, out := r.execute(reset, r.plan(reset).Fingerprint, "orders-source"); status != 409 {
		t.Errorf("a blocked plan ran: %d %s", status, out)
	}
	if len(f.Offsets("orders-source")) != 2 {
		t.Fatal("something was erased")
	}

	// Stopped: the reset passes, the name is typed again, the result is read again.
	r.apply(connectBody(actConnectorStop, "orders-source"))
	p = r.plan(reset)
	if len(p.Blockers) != 0 || len(p.Warnings) != 1 || p.Warnings[0].Code != "offsets_reset" {
		t.Fatalf("stopped: %+v %+v", p.Blockers, p.Warnings)
	}
	if v := sourceViewOf(t, p.After); len(v.Offsets) != 0 {
		t.Errorf("after: %+v", v)
	}
	if status, out := r.execute(reset, p.Fingerprint, ""); status == 200 {
		t.Fatalf("a reset without the name typed: %d %s", status, out)
	}
	status, out := r.execute(reset, p.Fingerprint, "orders-source")
	if status != 200 {
		t.Fatalf("reset: %d %s", status, out)
	}
	var done struct{ Result offsetsResult }
	if err := json.Unmarshal(out, &done); err != nil || len(done.Result.Offsets) != 0 || done.Result.FrameworkOnly {
		t.Errorf("answer: %s", out)
	}
	if len(f.Offsets("orders-source")) != 0 {
		t.Error("Connect still has offsets")
	}
	var d connectorOut
	r.get("/api/v1/clusters/demo/connect/main/orders-source", &d)
	if d.Offsets == nil || len(d.Offsets.Items) != 0 {
		t.Errorf("the detail after the reset shows the old ones: %+v", d.Offsets)
	}
	if a := r.lastAudit(); a.Action != "action.connector.offsets" || a.Target != "demo/main/orders-source" || !strings.Contains(string(a.Details), `"lines"`) {
		t.Errorf("audit: %+v %s", a, a.Details)
	}
	if !r.plan(reset).blockedBy("no_change") {
		t.Error("nothing to reset")
	}
}

func TestOnePartitionOfASourceIsChangedOrErasedAndTheOthersStay(t *testing.T) {
	f := connectfake.Demo()
	f.SetOffsets("orders-source", twoTables())
	r := connectActing(t, f)
	r.apply(connectBody(actConnectorStop, "orders-source"))
	body := offsetsBody("orders-source")
	body.SourceOffsets = []sourceOffsetBody{
		{Partition: map[string]any{"protocol": "1", "table": "orders"}, Offset: map[string]any{"incrementing": float64(100)}},
		{Partition: map[string]any{"protocol": "1", "table": "lines"}, Offset: nil},
	}
	p := r.plan(body)
	if p.Destructive || len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	if v := sourceViewOf(t, p.After); len(v.Offsets) != 1 || v.Offsets[0].Offset["incrementing"] != float64(100) {
		t.Fatalf("after: %+v", v)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	got := f.Offsets("orders-source")
	if len(got) != 1 || got[0].Partition["table"] != "orders" || got[0].Offset["incrementing"] != float64(100) {
		t.Errorf("Connect: %+v", got)
	}
	// Another partition is added, the one in place stays.
	add := offsetsBody("orders-source")
	add.SourceOffsets = []sourceOffsetBody{{Partition: map[string]any{"protocol": "1", "table": "refunds"}, Offset: map[string]any{"incrementing": float64(1)}}}
	r.apply(add)
	if len(f.Offsets("orders-source")) != 2 {
		t.Errorf("added: %+v", f.Offsets("orders-source"))
	}
}

func TestThePlanOfAChangeOfOffsetsGoesStaleWhenConnectMoves(t *testing.T) {
	f := connectfake.Demo()
	f.SetOffsets("orders-source", twoTables())
	r := connectActing(t, f)
	r.apply(connectBody(actConnectorStop, "orders-source"))
	reset := offsetsBody("orders-source")
	reset.ResetOffsets = true
	p := r.plan(reset)
	f.SetOffsets("orders-source", twoTables()[:1]) // someone changed them through Connect
	if status, out := r.execute(reset, p.Fingerprint, "orders-source"); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("moved meanwhile: %d %s", status, out)
	}
	if len(f.Offsets("orders-source")) != 1 {
		t.Error("the stale plan wrote")
	}
}

func TestASinkHasItsOffsetsInItsGroupAndAnOldConnectHasNone(t *testing.T) {
	f := connectfake.Demo()
	r := connectActing(t, f)
	reset := offsetsBody("warehouse-sink")
	reset.ResetOffsets = true
	p := r.plan(reset)
	if !p.blockedBy("not_source") || p.Blockers[0].Detail != "connect-warehouse-sink" {
		t.Errorf("a sink: %+v", p.Blockers)
	}
	// Both ways at once, or neither, and the fields of another kind, are refused.
	both := offsetsBody("orders-source")
	both.ResetOffsets, both.SourceOffsets = true, []sourceOffsetBody{{Partition: map[string]any{"a": 1}}}
	if status := r.statusOf(both); status != 400 {
		t.Errorf("both: %d", status)
	}
	if status := r.statusOf(offsetsBody("orders-source")); status != 400 {
		t.Errorf("neither: %d", status)
	}
	other := connectBody(actConnectorPause, "orders-source")
	other.ResetOffsets = true
	if status := r.statusOf(other); status != 400 {
		t.Errorf("a field of another kind: %d", status)
	}

	old := connectfake.Demo()
	old.SetVersion("3.5.1")
	r2 := connectActing(t, old)
	r2.apply(connectBody(actConnectorStop, "orders-source"))
	if p := r2.plan(reset); slices.Contains(warnCodes(p), "x") || p.blockedBy("unsupported") {
		t.Errorf("3.5 reads, the sink says not_source first: %+v", p.Blockers)
	}
	reset.Connector = "orders-source"
	if p := r2.plan(reset); !p.blockedBy("unsupported") {
		t.Errorf("3.5 cannot change the offsets: %+v", p.Blockers)
	}
}

func TestTheGroupOfASinkNamesItsConnectorInTheResetOfItsPositions(t *testing.T) {
	f := connectfake.Demo()
	// The sink reads with the group that its settings give: a group of the cluster.
	f.SetConfig("warehouse-sink", map[string]string{"connector.class": "x.Sink", "consumer.override.group.id": "analytics"})
	r := connectActing(t, f)
	body := actionBody{Kind: actOffsetsReset, Group: "analytics", To: "latest"}
	p := r.plan(body)
	var found *note
	for i, n := range p.Warnings {
		if n.Code == "connector_group" {
			found = &p.Warnings[i]
		}
	}
	if found == nil || found.Detail != "warehouse-sink" || len(found.Names) == 0 {
		t.Fatalf("warnings: %+v", p.Warnings)
	}
	if !slices.ContainsFunc(p.Blockers, func(n note) bool { return n.Code == "group_active" }) && len(p.Blockers) == 0 {
		t.Log("the group of the preset has no member: the reset passes, and still names the connector")
	}
	f.SetConfig("warehouse-sink", map[string]string{"connector.class": "x.Sink"})
	r.c.ReadConnectNow(r.ctx)
	for _, n := range r.plan(body).Warnings {
		if n.Code == "connector_group" {
			t.Errorf("a group that no connector has: %+v", n)
		}
	}
}

// An offset that has other keys than the one before is blocked at the preview, for an existing partition and for a new one.
func TestAnOffsetWithOtherKeysThanTheOneBeforeIsBlockedAtThePreview(t *testing.T) {
	f := connectfake.Demo()
	f.SetOffsets("orders-source", twoTables())
	r := connectActing(t, f)
	r.apply(connectBody(actConnectorStop, "orders-source"))
	body := offsetsBody("orders-source")
	body.SourceOffsets = []sourceOffsetBody{{Partition: map[string]any{"protocol": "1", "table": "orders"}, Offset: map[string]any{"offset": float64(5)}}}
	if p := r.plan(body); !p.blockedBy("offset_shape") {
		t.Errorf("another key: %+v", p.Blockers)
	}
	body.SourceOffsets = []sourceOffsetBody{{Partition: map[string]any{"protocol": "1", "table": "refunds"}, Offset: map[string]any{"incrementing": float64(1), "extra": true}}}
	if p := r.plan(body); !p.blockedBy("offset_shape") {
		t.Errorf("a new partition with more keys: %+v", p.Blockers)
	}
	body.SourceOffsets = []sourceOffsetBody{{Partition: map[string]any{"protocol": "1", "table": "orders"}, Offset: map[string]any{"incrementing": float64(5)}}}
	if p := r.plan(body); p.blockedBy("offset_shape") || len(p.Blockers) != 0 {
		t.Errorf("same keys: %+v", p.Blockers)
	}
}
