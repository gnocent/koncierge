package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// historyRig is a cluster with a Connect, a journal that holds the history of a connector, and the audit trail of the gestures
// on it, read by an operator, a reader and a person with no role.
type historyRig struct {
	*rolesRig
	oscar, rita, nobody *person
	now                 int64
}

func newHistoryRig(t *testing.T) *historyRig {
	t.Helper()
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, connect: [{name: main, sim: true}]}
  - {id: b, sim: small}
`)
	rr.addLocal("rita", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	rr.addLocal("oscar", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	rr.addLocal("nobody", auth.RoleNone, map[string]auth.Role{"b": auth.RoleReader})
	return &historyRig{rolesRig: rr, oscar: rr.must("oscar", localPassword), rita: rr.must("rita", localPassword), nobody: rr.must("nobody", localPassword), now: t0.UnixMilli()}
}

func (h *historyRig) cluster() *Cluster { c, _ := h.reg.Get("a"); return c }

// audit writes an entry of the trail at a date and gives its id.
func (h *historyRig) audit(ts int64, actor, action, target string) int64 {
	h.t.Helper()
	h.clk.Set(time.UnixMilli(ts))
	if err := h.st.Audit(context.Background(), actor, action, target, nil); err != nil {
		h.t.Fatal(err)
	}
	entries, err := h.st.AuditsOf(context.Background(), target, 1, 0)
	if err != nil || len(entries) == 0 {
		h.t.Fatal(err)
	}
	return entries[0].ID
}

// event writes an event of the journal of the connector, dated at the last capture.
func (h *historyRig) event(typ string, details map[string]any) {
	h.t.Helper()
	if _, err := h.cluster().History().RecordEvent(context.Background(), typ, store.SevInfo, "main/orders-sink", 0, details); err != nil {
		h.t.Fatal(err)
	}
}

func (h *historyRig) history(p *person, query string) (int, connectHistoryOut) {
	h.t.Helper()
	status, body := p.do("GET", "/api/v1/clusters/a/connect/main/orders-sink/history"+query, nil)
	var out connectHistoryOut
	if status == 200 {
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			h.t.Fatalf("%v: %s", err, body)
		}
	}
	return status, out
}

// A reader sees what happened and who did it, and not the entry of the audit trail, which is for an operator; a person with
// no role on the cluster finds nothing.
func TestTheHistoryOfAConnectorTellsTheAuthorToAReaderAndTheEntryToAnOperator(t *testing.T) {
	h := newHistoryRig(t)
	// The capture the events are dated at is at t0: the audit entries stand before it.
	id := h.audit(t0.UnixMilli()-60_000, "anne", "action.connector.pause", "a/main/orders-sink")
	h.event("connector.state_changed", map[string]any{"connect": "main", "connector": "orders-sink", "read_lo": t0.UnixMilli() - 90_000, "read_hi": t0.UnixMilli(),
		"by": "koncierge", "actor": "anne", "audit_id": id, "moved": []map[string]any{{"from": "RUNNING", "to": "PAUSED"}}})
	h.event("connector.config_changed", map[string]any{"connect": "main", "connector": "orders-sink", "read_lo": t0.UnixMilli() - 90_000, "read_hi": t0.UnixMilli(),
		"by": "outside", "changed": []map[string]any{{"key": "tasks.max", "before": "1", "after": "2"}}})

	status, op := h.history(h.oscar, "?from="+fmt.Sprint(t0.UnixMilli()-3_600_000)+"&to="+fmt.Sprint(t0.UnixMilli()+1000))
	if status != 200 || len(op.Items) != 2 || !op.AuditReadable {
		t.Fatalf("operator: %d %+v", status, op)
	}
	var pause, cfg *connectHistoryItem
	for i := range op.Items {
		switch op.Items[i].Type {
		case "connector.state_changed":
			pause = &op.Items[i]
		case "connector.config_changed":
			cfg = &op.Items[i]
		}
	}
	if pause == nil || pause.By != "koncierge" || pause.Actor != "anne" || pause.AuditID != id || pause.Action != "connector.pause" {
		t.Errorf("the pause for an operator: %+v", pause)
	}
	if cfg == nil || cfg.By != "outside" || cfg.AuditID != 0 {
		t.Errorf("the change made outside: %+v", cfg)
	}
	_, rd := h.history(h.rita, "?from="+fmt.Sprint(t0.UnixMilli()-3_600_000)+"&to="+fmt.Sprint(t0.UnixMilli()+1000))
	for _, it := range rd.Items {
		if it.AuditID != 0 || it.Details["audit_id"] != nil {
			t.Errorf("a reader sees the entry of the audit trail: %+v", it)
		}
		if it.Type == "connector.state_changed" && (it.By != "koncierge" || it.Actor != "anne") {
			t.Errorf("a reader does not see who: %+v", it)
		}
	}
	if status, _ := h.history(h.nobody, ""); status != 404 {
		t.Errorf("a cluster the person has no role on: %d", status)
	}
	if status, _ := h.history(h.oscar, "?from=0&to=99999999999999"); status != 400 {
		t.Errorf("a window of 3,000 years: %d", status)
	}
}

// A restart has a result: it held when nothing failed in the 30 minutes after it, it relapsed when something did, it is under
// observation before that. A gesture that Connect refused is a line of its own, with its failure, and explains no change.
func TestTheResultOfARestartAndAGestureThatFailed(t *testing.T) {
	h := newHistoryRig(t)
	at := t0.UnixMilli() + 4*3_600_000 // the clock only goes forward: the gestures stand after the capture that dates the events
	held := h.audit(at-2*3_600_000, "anne", "action.connector.restart", "a/main/orders-sink")
	relapse := h.audit(at-3_600_000, "anne", "action.task.restart", "a/main/orders-sink/1")
	h.audit(at-1_800_000, "bob", "action.failed.connector.restart", "a/main/orders-sink")
	recent := h.audit(at-5*60_000, "carl", "action.connector.restart", "a/main/orders-sink")
	// Events at the dates of their readings: the journal dates them at the last capture, the readings are in the details.
	for _, e := range []struct {
		typ   string
		at    int64
		audit int64
		by    string
	}{{"connector.recovered", at - 2*3_600_000 + 40_000, held, "koncierge"}, {"connector.recovered", at - 3_600_000 + 40_000, relapse, "koncierge"},
		{"connector.failed", at - 3_600_000 + 6*60_000, 0, ""}, {"connector.recovered", at - 5*60_000 + 40_000, recent, "koncierge"}} {
		d := map[string]any{"connect": "main", "connector": "orders-sink", "read_lo": e.at - 30_000, "read_hi": e.at}
		if e.audit != 0 {
			d["by"], d["actor"], d["audit_id"] = e.by, "x", e.audit
		}
		h.event(e.typ, d)
	}
	h.clk.Set(time.UnixMilli(at))
	_, out := h.history(h.oscar, "?from="+fmt.Sprint(at-4*3_600_000)+"&to="+fmt.Sprint(at+1000))
	results := map[string]string{}
	var refused *connectHistoryItem
	for i, it := range out.Items {
		if it.Result != nil {
			results[it.Actor+"/"+it.Action] = it.Result.Kind
			if it.Result.Kind == resultRelapse && it.Result.AfterMs != 6*60_000 {
				t.Errorf("relapse after %d ms", it.Result.AfterMs)
			}
		}
		if it.Failed {
			refused = &out.Items[i]
		}
	}
	want := map[string]string{"x/task.restart": resultRelapse}
	for k, v := range want {
		if results[k] != v {
			t.Errorf("%s: %q, want %q (%v)", k, results[k], v, results)
		}
	}
	kinds := []string{}
	for _, it := range out.Items {
		if it.Result != nil && it.Action == "connector.restart" && !it.Failed {
			kinds = append(kinds, it.Result.Kind)
		}
	}
	if strings.Join(kinds, ",") != "observing,held" {
		t.Errorf("the restarts, newest first: %v", kinds)
	}
	if refused == nil || refused.Kind != "gesture" || refused.Result == nil || refused.Result.Kind != resultGestureFailed || refused.Actor != "bob" {
		t.Errorf("the gesture that failed: %+v", refused)
	}
	// A refused gesture explains nothing: no event is tied to it.
	for _, it := range out.Items {
		if it.Kind == "event" && it.Action == "failed.connector.restart" {
			t.Errorf("an event tied to a gesture that failed: %+v", it)
		}
	}
}

// The audit trail is read in the window asked, on the exact target: the gestures of another connector whose name starts alike do not use
// the quota of this one, an old gesture is not read, and a window that holds more entries than are read says the trail is not whole.
func TestTheAuditTrailOfTheHistoryIsReadInTheWindowOnTheExactTarget(t *testing.T) {
	h := newHistoryRig(t)
	ctx := context.Background()
	day := int64(24 * 3600 * 1000)
	h.audit(t0.UnixMilli(), "old", "action.connector.restart", "a/main/orders-sink") // 10 days before the window
	h.clk.Set(t0.Add(10 * 24 * time.Hour))
	h.oscar = h.must("oscar", localPassword) // the sessions of the days before are over
	for range 250 {
		if err := h.st.Audit(ctx, "bob", "action.connector.config", "a/main/orders-sink-v2", nil); err != nil {
			t.Fatal(err)
		}
	}
	now := h.clk.Now().UnixMilli() + 90_000
	h.audit(now, "anne", "action.connector.pause", "a/main/orders-sink")
	now += 30_000
	q := fmt.Sprintf("?from=%d&to=%d", now-3*day, now)
	status, out := h.history(h.oscar, q)
	if status != 200 || !out.AuditReadable {
		t.Fatalf("%d, the audit trail is not readable: %+v", status, out.AuditReadable)
	}
	var actors []string
	for _, it := range out.Items {
		actors = append(actors, it.Actor)
	}
	if strings.Join(actors, ",") != "anne" {
		t.Errorf("the lines: %v (an old gesture and another connector's are not this one's)", actors)
	}
	for range 205 {
		if err := h.st.Audit(ctx, "carl", "action.task.restart", "a/main/orders-sink/0", nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, out = h.history(h.oscar, q); out.AuditReadable {
		t.Error("a window that holds more entries than are read says nothing of it")
	}
}

// A connector with no event in the window has an empty list of lines: the screen spreads it, and null would stop the page.
func TestTheHistoryOfAConnectorWithNoEventHasAnEmptyList(t *testing.T) {
	h := newHistoryRig(t)
	status, body := h.oscar.do("GET", "/api/v1/clusters/a/connect/main/orders-sink/history?from="+fmt.Sprint(t0.UnixMilli()-3_600_000)+"&to="+fmt.Sprint(t0.UnixMilli()+1000), nil)
	if status != 200 || !strings.Contains(body, `"items":[]`) {
		t.Fatalf("%d: %s", status, body)
	}
}

// The person who asked for a temporary level is said to an operator, never to a reader (the route and so the MCP tool, which reads it).
func TestConnectHealthTellsWhoAskedForALevelToAnOperatorOnly(t *testing.T) {
	h := newHistoryRig(t)
	line := store.ConnectLog{Cluster: "a", Connect: "main", Logger: "org.x", Level: "DEBUG", Before: "INFO", Addresses: "h", Children: "{}", Author: "anne", FromMs: 1, DueMs: 2}
	if _, err := h.st.TakeConnectLog(context.Background(), line); err != nil {
		t.Fatal(err)
	}
	author := func(p *person) (string, int) {
		status, body := p.do("GET", "/api/v1/clusters/a/connect-health", nil)
		var out connectHealthOut
		if status != 200 || json.Unmarshal([]byte(body), &out) != nil || len(out.Clusters) != 1 {
			t.Fatalf("%d %s", status, body)
		}
		if strings.Contains(body, `"author"`) != (len(out.Clusters[0].Levels) > 0 && out.Clusters[0].Levels[0].Author != "") {
			t.Errorf("the field and its value disagree: %s", body)
		}
		return func() string {
			if len(out.Clusters[0].Levels) == 0 {
				return "<none>"
			}
			return out.Clusters[0].Levels[0].Author
		}(), len(out.Clusters[0].Levels)
	}
	if a, n := author(h.oscar); a != "anne" || n != 1 {
		t.Errorf("operator: %q %d", a, n)
	}
	if a, n := author(h.rita); a != "" || n != 1 {
		t.Errorf("reader: %q %d", a, n)
	}
}
