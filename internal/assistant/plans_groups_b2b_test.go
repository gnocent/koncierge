package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The machine, the new group and the file of lot B2b, prepared through the preview of the API like the other gestures: the body the
// form takes is the one the web would send, and nothing runs.
func TestPlansOfTheMachineTheNewGroupAndTheFile(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: gestes\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)

	// The machine: its partitions come from the assignment the API serves, dated.
	var as struct {
		Hosts []struct {
			Host  string `json:"host"`
			Parts []struct {
				Topic      string  `json:"topic"`
				Partitions []int32 `json:"partitions"`
			} `json:"parts"`
		} `json:"hosts"`
	}
	code, raw, _ := b.srv.Call(context.Background(), operator, "GET", "/api/v1/clusters/atelier/groups/invoices-static/assignment", nil)
	if code != 200 || json.Unmarshal(raw, &as) != nil || len(as.Hosts) != 2 {
		t.Fatalf("assignment: %d %s", code, raw)
	}
	host := as.Hosts[0]
	out := b.run("plan_offsets_reset", `{"cluster":"atelier","group":"invoices-static","host":"`+host.Host+`","shift_messages":-1}`)
	kept := b.keptBody(out)
	enc, _ := json.Marshal(kept["parts"])
	var want []map[string]any
	for _, p := range host.Parts {
		want = append(want, map[string]any{"topic": p.Topic, "partitions": p.Partitions})
	}
	wantEnc, _ := json.Marshal(want)
	if string(enc) != string(wantEnc) || kept["to"] != "shift:-1" || out["scope_assignment_at"] == nil {
		t.Errorf("host kept: %s, want %s (%v)", enc, wantEnc, out["scope_assignment_at"])
	}

	// A new group, from the end of the log of a topic, from a date, from positions; the origin is a label.
	end := b.keptBody(b.run("plan_offsets_reset", `{"cluster":"atelier","group":"brand-new","new_group":true,"topics":["orders.retry"],"start":"end","like_group":"billing-sink"}`))
	positions, _ := end["positions"].([]any)
	if end["fresh"] != true || end["to"] != "positions" || len(positions) != 6 || end["source"] != "billing-sink" || end["force"] != nil {
		t.Errorf("new group at the end: %v", end)
	}
	at := b.keptBody(b.run("plan_offsets_reset", `{"cluster":"atelier","group":"brand-new","new_group":true,"topics":["orders.retry"],"start":"at","at":"-2h"}`))
	if p, _ := at["positions"].([]any); at["fresh"] != true || len(p) != 6 {
		t.Errorf("new group at a date: %v", at)
	}
	given := b.keptBody(b.run("plan_offsets_reset", `{"cluster":"atelier","group":"brand-new","new_group":true,"topics":["orders.retry"],"start":"positions","positions":[{"topic":"orders.retry","partition":0,"offset":3}]}`))
	if p, _ := given["positions"].([]any); len(p) != 1 {
		t.Errorf("new group at positions: %v", given)
	}

	// The file of the plan: a line for every partition of the topic, no header.
	csv := b.run("plan_offsets_reset", `{"cluster":"atelier","group":"orders-archive","topics":["orders"],"shift_messages":-2,"as_csv":true}`)
	text, _ := csv["csv"].(string)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != 24 || !strings.HasPrefix(lines[0], "orders,0,") || strings.Contains(text, "topic,partition") {
		t.Errorf("csv: %d lines, %q", len(lines), text)
	}

	for name, args := range map[string]string{
		"new group without topics":      `{"cluster":"atelier","group":"x","new_group":true,"start":"end"}`,
		"new group without start":       `{"cluster":"atelier","group":"x","new_group":true,"topics":["orders.retry"]}`,
		"new group and a target":        `{"cluster":"atelier","group":"x","new_group":true,"topics":["orders.retry"],"start":"end","to":"latest"}`,
		"unknown machine":               `{"cluster":"atelier","group":"invoices-static","host":"/9.9.9.9","shift_messages":1}`,
		"machine of a group never seen": `{"cluster":"atelier","group":"legacy-reporting","host":"/1.1.1.1","shift_messages":1}`,
		"host and parts":                `{"cluster":"atelier","group":"invoices-static","host":"/1.1.1.1","parts":[{"topic":"orders.retry","partitions":[0]}],"shift_messages":1}`,
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "plan_offsets_reset", json.RawMessage(args)); err == nil {
			t.Errorf("%s: no refusal", name)
		}
	}
	entries, _ := b.st.Audits(context.Background(), 100, 0)
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "action.") {
			t.Errorf("an action ran: %+v", e)
		}
	}
}

// The deletion of a group, the removal of a static member and the restoration are prepared through the preview of the API: the member's
// identifier is read by the tool, nothing runs, and group_detail gives the instance and the dated assignment.
func TestPlansOfTheGroupDeletionTheRemovalAndTheRestoration(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: gestes\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)

	del := b.run("plan_group_deletion", `{"cluster":"atelier","group":"legacy-reporting"}`)
	kept := b.keptBody(del)
	if kept["kind"] != "group.delete" || kept["group"] != "legacy-reporting" || del["destructive"] != true || !strings.Contains(del["link"].(string), "/g/legacy-reporting?plan=") {
		t.Errorf("deletion: %v %v", kept, del)
	}
	if busy := b.run("plan_group_deletion", `{"cluster":"atelier","group":"invoices-static"}`); len(busy["blockers"].([]any)) == 0 {
		t.Errorf("a group with members is blocked: %v", busy)
	}

	detail := b.run("group_detail", `{"cluster":"atelier","group":"invoices-static"}`)
	members, _ := detail["members"].([]any)
	instance := ""
	for _, m := range members {
		if id, _ := m.(map[string]any)["instance_id"].(string); id != "" {
			instance = id
		}
	}
	if instance != "invoices-pod-2" {
		t.Fatalf("group_detail does not give the instance: %v", detail["members"])
	}
	if as, _ := detail["assignment"].(map[string]any); as == nil || as["known"] != true || as["live"] != true || as["at"] == nil {
		t.Errorf("group_detail does not give the dated assignment: %v", detail["assignment"])
	}
	rm := b.run("plan_group_remove_member", `{"cluster":"atelier","group":"invoices-static","instance_id":"`+instance+`"}`)
	body := b.keptBody(rm)
	if body["kind"] != "group.remove_member" || body["instance"] != instance || body["member"] == "" || body["member"] == nil {
		t.Errorf("removal kept: %v", body)
	}
	if none := b.run("plan_group_remove_member", `{"cluster":"atelier","group":"invoices-static","instance_id":"pod-nobody"}`); none["link"] != nil || len(none["blockers"].([]any)) == 0 {
		t.Errorf("an instance that nobody holds: %v", none)
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "plan_group_remove_member", json.RawMessage(`{"cluster":"atelier","group":"invoices-static"}`)); err == nil {
		t.Error("no instance: no refusal")
	}
	if bad := b.run("plan_offsets_restore", `{"cluster":"atelier","audit_id":999}`); bad["link"] != nil {
		t.Errorf("an entry that does not exist: %v", bad)
	}
	entries, _ := b.st.Audits(context.Background(), 100, 0)
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "action.") {
			t.Errorf("an action ran: %+v", e)
		}
	}
}

// A new group at a date is positioned on every partition of its topics or not prepared: the preview of the API that resolves the date
// names a partition it could not read (offsets_unread, fresh_date_unresolved) and the tool refuses with it, as the form does.
func TestANewGroupAtADateRefusesAPartitionWithoutPosition(t *testing.T) {
	plan := func(blockers ...map[string]any) map[string]any {
		all := append([]map[string]any{{"code": "fresh_positions_only", "detail": "brand-new"}}, blockers...)
		return map[string]any{"kind": "offsets.reset", "target": "brand-new", "blockers": all, "changes_total": 2,
			"changes": []any{map[string]any{"topic": "orders", "partition": 0, "new": 5}, map[string]any{"topic": "orders", "partition": 1, "new": 7}}}
	}
	call := func(p map[string]any) (map[string]any, error) {
		api := &fakeAPI{bodies: map[string]any{"/clusters/atelier/actions/plan": p}}
		out, err := New(api).Run(context.Background(), Env{Now: t0}, "plan_offsets_reset",
			json.RawMessage(`{"cluster":"atelier","group":"brand-new","new_group":true,"topics":["orders"],"start":"at","at":"-2h"}`))
		if err != nil {
			return nil, err
		}
		var m map[string]any
		_ = json.Unmarshal(out, &m)
		return m, nil
	}
	for _, code := range []string{"offsets_unread", "fresh_date_unresolved"} {
		if _, err := call(plan(map[string]any{"code": code, "detail": "orders/2, orders/3"})); err == nil || !strings.Contains(err.Error(), "orders/2") {
			t.Errorf("%s: the date was taken with a partition left out: %v", code, err)
		}
	}
	// Without such a blocker the positions of the date are the ones the preview listed, and the tool goes on to the plan that is kept.
	if _, err := call(plan()); err != nil && strings.Contains(err.Error(), "does not resolve every partition") {
		t.Errorf("a date that every partition answers is refused: %v", err)
	}
}
