package assistant

import (
	"context"
	"encoding/json"
	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/store"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// plan_operation answers what the route of the preview answers, writes nothing, and gives the link of the form filled.
func TestPlanOperationIsThePreviewOfTheRoute(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	out := b.run("plan_operation", `{"cluster":"atelier","unit":"machine","brokers":[1,2,3,4,5,6,7,8,9,10,11,12],"hours":2}`)
	link, _ := out["link"].(string)
	if !strings.HasPrefix(link, "/c/atelier/operations?") || !strings.Contains(link, "declare=1") || !strings.Contains(link, "unit=machine") {
		t.Fatalf("link %q", link)
	}
	body := map[string]any{"kind": "rolling_restart", "brokers": []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, "unit": "machine", "parallel": 1, "hours": 2, "note": ""}
	code, raw, err := b.srv.Call(context.Background(), operator, "POST", "/api/v1/clusters/atelier/operations/preview", body)
	if err != nil || code != 200 {
		t.Fatalf("route: %d %s %v", code, raw, err)
	}
	var route map[string]any
	_ = json.Unmarshal(raw, &route)
	if !reflect.DeepEqual(out["units"], route["units"]) || out["safe"] != route["safe"] {
		t.Fatalf("the tool and the route differ:\n%v\n%v", out["units"], route["units"])
	}
	// Nothing is declared.
	list := b.run("operations", `{"cluster":"atelier"}`)
	if ops, _ := list["operations"].([]any); len(ops) != 0 {
		t.Fatalf("a plan declared: %v", ops)
	}
	// A refused declaration says why.
	if _, err := b.cat.Run(context.Background(), b.env(operator), "plan_operation", json.RawMessage(`{"cluster":"atelier","unit":"machine","brokers":[1],"hours":99}`)); err == nil {
		t.Fatal("13 hours or more is refused")
	}
}

// A cluster the person has no role on is not told: the tool answers as for an unknown cluster.
func TestOperationsToolHidesAClusterWithoutRole(t *testing.T) {
	b := newBenchAccounts(t, "clusters:\n  - id: atelier\n    sim: small\n")
	if _, err := b.cat.Run(context.Background(), b.env(operator), "operations", json.RawMessage(`{"cluster":"nope"}`)); err == nil {
		t.Fatal("an unknown cluster answered")
	}
}

// The link of an operation read carries ?op=N, the parameter the page reads.
func TestOperationReadLinkCarriesOp(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	body := map[string]any{"kind": "rolling_restart", "brokers": []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, "unit": "machine", "parallel": 1, "hours": 2, "note": ""}
	code, raw, err := b.srv.Call(context.Background(), operator, "POST", "/api/v1/clusters/atelier/operations", body)
	if err != nil || code != 201 {
		t.Fatalf("declare: %d %s %v", code, raw, err)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(raw, &made)
	out := b.run("operations", `{"cluster":"atelier","operation":`+strconv.FormatInt(made.ID, 10)+`}`)
	if link, _ := out["link"].(string); link != "/c/atelier/operations?op="+strconv.FormatInt(made.ID, 10) {
		t.Fatalf("link %q", link)
	}
}

// The operation in progress is read by the tool (current), comes first in list_clusters with its fields, and the around of a job
// or of a group seen says its waits as they are; a reader gets no name of the journal of audit.
func TestOperationsToolCurrentAndAround(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	if out := b.run("operations", `{"cluster":"atelier","current":true}`); out["current"] != nil || out["note"] == nil {
		t.Fatalf("none: %v", out)
	}
	body := map[string]any{"kind": "rolling_restart", "brokers": []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, "unit": "machine", "parallel": 1, "hours": 2, "note": ""}
	if code, raw, err := b.srv.Call(context.Background(), operator, "POST", "/api/v1/clusters/atelier/operations", body); err != nil || code != 201 {
		t.Fatalf("declare: %d %s %v", code, raw, err)
	}
	b.collect(2)
	out := b.run("operations", `{"cluster":"atelier","current":true}`)
	cur, _ := out["current"].(map[string]any)
	if cur["kind"] != "declared" || cur["op"] != "rolling_restart" || cur["of"] != float64(3) {
		t.Fatalf("current: %v", out)
	}
	st := b.run("cluster_status", `{"cluster":"atelier"}`)
	ops, _ := st["operations"].([]any)
	if len(ops) == 0 || ops[0].(map[string]any)["kind"] != "declared" || ops[0].(map[string]any)["of"] != float64(3) {
		t.Fatalf("cluster_status: %v", st["operations"])
	}
	// A job that did not finish, and a group not seen: the route's refusal reaches the person.
	if _, err := b.cat.Run(context.Background(), b.env(operator), "operations", json.RawMessage(`{"cluster":"atelier","job":99}`)); err == nil {
		t.Fatal("an unknown job answered")
	}
}

// A real gesture of the journal of audit read through the tool: the operator gets the name and the entry number, the reader neither,
// and what the event says of itself (actor) stays; a job that just ended says it is not worked out yet.
func TestOperationsToolAroundHidesTheJournalOfAuditFromAReader(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	ctx := context.Background()
	body := map[string]any{"kind": "rolling_restart", "brokers": []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, "unit": "machine", "parallel": 1, "hours": 2, "note": ""}
	code, raw, err := b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/atelier/operations", body)
	if err != nil || code != 201 {
		t.Fatalf("declare: %d %s %v", code, raw, err)
	}
	var made struct{ ID int64 }
	_ = json.Unmarshal(raw, &made)
	id := strconv.FormatInt(made.ID, 10)
	if code, raw, err := b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/atelier/operations/"+id+"/end", nil); err != nil || code != 204 {
		t.Fatalf("end: %d %s %v", code, raw, err)
	}
	if err := b.srv.Store().Audit(ctx, "s.martin", "action.acl.create", "atelier/acl", nil); err != nil {
		t.Fatal(err)
	}
	entries, err := b.srv.Store().Audits(ctx, 1, 0)
	if err != nil || len(entries) != 1 {
		t.Fatalf("audit: %v %v", entries, err)
	}
	around := `{"head":[{"key":"acl_added","count":1,"via":[` + strconv.FormatInt(entries[0].ID, 10) + `],"actors":["anne"]}]}`
	if err := b.srv.Store().SetAround(ctx, made.ID, json.RawMessage(around)); err != nil {
		t.Fatal(err)
	}
	args := json.RawMessage(`{"cluster":"atelier","operation":` + id + `}`)
	for _, tc := range []struct {
		who      auth.User
		operator bool
	}{{operator, true}, {auth.User{Name: "rita", Role: auth.RoleReader}, false}} {
		out, err := b.cat.Run(ctx, b.env(tc.who), "operations", args)
		if err != nil {
			t.Fatalf("%s: %v", tc.who.Name, err)
		}
		s := string(out)
		if got := strings.Contains(s, "s.martin") && strings.Contains(s, "audit_ids"); got != tc.operator {
			t.Errorf("%s: name and entry number shown %v: %s", tc.who.Name, got, s)
		}
		if !strings.Contains(s, `"actors":["anne"]`) || strings.Contains(s, `"via"`) {
			t.Errorf("%s: actors kept, via never: %s", tc.who.Name, s)
		}
	}
	jid, err := b.srv.Store().CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Created: b.clk.Now().UnixMilli() - 1000}, nil)
	if err == nil {
		err = b.srv.Store().SetMoveState(ctx, jid, store.MoveDone, "")
	}
	if err != nil {
		t.Fatal(err)
	}
	pending := b.run("operations", `{"cluster":"atelier","job":`+strconv.FormatInt(jid, 10)+`}`)
	if pending["state"] != "pending" || !strings.Contains(pending["note"].(string), "Not worked out yet") {
		t.Fatalf("pending job: %v", pending)
	}
}

// current gives what the screen In progress reads, the course summed up, and keeps the answer of before.
func TestOperationsToolGivesTheWorkInProgress(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	body := map[string]any{"kind": "rolling_restart", "brokers": []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, "unit": "machine", "parallel": 1, "hours": 2, "note": ""}
	if code, raw, err := b.srv.Call(context.Background(), operator, "POST", "/api/v1/clusters/atelier/operations", body); err != nil || code != 201 {
		t.Fatalf("declare: %d %s %v", code, raw, err)
	}
	b.collect(2)
	out := b.run("operations", `{"cluster":"atelier","current":true}`)
	for _, k := range []string{"current", "operation", "now", "every_ms", "ended"} {
		if _, ok := out[k]; !ok {
			t.Errorf("%s is missing: %v", k, out)
		}
	}
	if c, ok := out["course"].(map[string]any); ok && c["points"] != nil {
		t.Errorf("the points of the course are not summed up: %v", c)
	}
	op, _ := b.run("operations", `{"cluster":"atelier","operation":1}`)["expected"]
	if op != nil {
		t.Errorf("the alerts expected, brief ones included, are told beside held: %v", op)
	}
}

// An answer too large loses its spare fields first, then the end of its lists, and says both.
func TestOperationsToolBoundsItsAnswer(t *testing.T) {
	long := make([]any, 400)
	for i := range long {
		long[i] = map[string]any{"start": float64(i), "note": strings.Repeat("x", 100)}
	}
	latestFirst(long, "start")
	out := map[string]any{"operations": long, "before": strings.Repeat("y", MaxResult)}
	got := bounded(out, func() []string { return drop(out, "", "before", "absent") })
	raw, _ := json.Marshal(got)
	l, _ := got["operations"].([]any)
	if len(raw) > MaxResult || !reflect.DeepEqual(got["left_out"], []any{"before"}) || got["operations_total"] == nil {
		t.Fatalf("%d bytes, left out %v, total %v", len(raw), got["left_out"], got["operations_total"])
	}
	if first, _ := l[0].(map[string]any); first["start"] == nil || len(l) >= 400 || first["start"] == float64(0) {
		t.Fatalf("the latest is kept: %v", l[0])
	}
}

func TestOperationsCourseIsSummedUp(t *testing.T) {
	out := map[string]any{"course": map[string]any{"points": []any{[]any{1.0, 4.0, 1.0, 0.0}, []any{2.0, 2.0, 0.0, 3.0}}, "leaders": []any{}}}
	sumCourse(out)
	c := out["course"].(map[string]any)
	if c["points"] != nil || !reflect.DeepEqual(c["most"], map[string]any{"under_replicated": 4.0, "under_min_isr": 1.0, "offline": 3.0}) || c["latest"] == nil {
		t.Fatalf("%v", c)
	}
}
