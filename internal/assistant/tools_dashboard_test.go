package assistant

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/dashboard"
)

const dashBlock = `{"form":"indicator","title":"Alerts","clusters":["demo"],"object":"cluster","selection":{"mode":"names","names":["demo"]},"measure":"cluster_alerts","reduce":"each","window":"now"}`

func hasTool(list []*Tool, name string) bool {
	for _, t := range list {
		if t.Name == name {
			return true
		}
	}
	return false
}

func TestDashboardOffered(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	plat := auth.User{Name: "robot", Role: auth.RoleOperator, Platform: "p"}
	writers := []string{"dashboard_set_block", "dashboard_remove", "dashboard_move", "dashboard_resize", "dashboard_undo"}
	for _, n := range append([]string{"dashboard_read"}, writers...) {
		if !hasTool(b.cat.ToolsFor(operator), n) {
			t.Errorf("%s not offered to a normal access", n)
		}
	}
	for _, n := range writers {
		if hasTool(b.cat.ToolsFor(plat), n) {
			t.Errorf("%s offered to a platform access", n)
		}
	}
}

func TestDashboardWriteThenRead(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for _, cl := range []string{"", `,"cluster":"demo"`} {
		out := b.run("dashboard_set_block", `{"block":`+dashBlock+cl+`}`)
		id, _ := out["block_id"].(string)
		if id == "" {
			t.Fatalf("no block id: %v", out)
		}
		arg := "{}"
		if cl != "" {
			arg = `{"cluster":"demo"}`
		}
		blocks, _ := b.run("dashboard_read", arg)["blocks"].([]any)
		found := false
		for _, x := range blocks {
			if m, _ := x.(map[string]any); m["id"] == id && m["measure"] == "cluster_alerts" {
				found = true
			}
		}
		if !found {
			t.Errorf("scope %q: block %s not read back: %v", cl, id, blocks)
		}
	}
}

func TestDashboardRefusalReachesModel(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	bad := strings.Replace(dashBlock, "cluster_alerts", "nope", 1)
	_, err := b.try("dashboard_set_block", `{"block":`+bad+`}`)
	if err == nil || !strings.Contains(err.Error(), "cluster_alerts") {
		t.Fatalf("refusal should list the admitted measures: %v", err)
	}
}

// A model sends a measure with a flow block (the schema names one for the other forms): the block is placed without it.
func TestDashboardFlowWithAMeasureIsPlaced(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	flow := `{"form":"flow","clusters":["demo"],"object":"topic","selection":{"mode":"names","names":["orders"]},"measure":"topic_bytes_in","reduce":"each","window":"now"}`
	out := b.run("dashboard_set_block", `{"cluster":"demo","block":`+flow+`}`)
	if id, _ := out["block_id"].(string); id == "" {
		t.Fatalf("no block id: %v", out)
	}
	blocks, _ := b.run("dashboard_read", `{"cluster":"demo"}`)["blocks"].([]any)
	if len(blocks) != 1 || blocks[0].(map[string]any)["form"] != "flow" || (blocks[0].(map[string]any)["measure"] != nil && blocks[0].(map[string]any)["measure"] != "") {
		t.Errorf("flow block read back: %v", blocks)
	}
	req := dashboardSetParams()["properties"].(map[string]any)["block"].(map[string]any)["required"].([]string)
	if slices.Contains(req, "measure") {
		t.Errorf("measure is required by the schema, which flow and cluster_state refuse: %v", req)
	}
}

func TestDashboardSchemaEnumsFollowCatalogue(t *testing.T) {
	props := dashboardSetParams()["properties"].(map[string]any)["block"].(map[string]any)["properties"].(map[string]any)
	for field, want := range map[string][]string{
		"form": formNames(), "measure": measureNames(), "object": dashboard.Objects,
		"reduce": dashboard.Reduces, "window": dashboard.Windows,
	} {
		got := props[field].(map[string]any)["enum"].([]string)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", field, got, want)
		}
	}
	d := dashboardSetDescription()
	for _, m := range dashboard.Measures {
		if !strings.Contains(d, m.Name) || !strings.Contains(d, m.Unit) {
			t.Errorf("description lacks %s", m.Name)
		}
	}
}

func (b *bench) blockIDs() []string {
	var ids []string
	blocks, _ := b.run("dashboard_read", "{}")["blocks"].([]any)
	for _, x := range blocks {
		m, _ := x.(map[string]any)
		ids = append(ids, m["id"].(string))
	}
	return ids
}

func TestDashboardRemoveMoveResize(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	var ids []string
	for i := 0; i < 3; i++ {
		ids = append(ids, b.run("dashboard_set_block", `{"block":`+dashBlock+`}`)["block_id"].(string))
	}
	b.run("dashboard_move", `{"block_id":"`+ids[2]+`","to":0}`)
	if got := b.blockIDs(); !slices.Equal(got, []string{ids[2], ids[0], ids[1]}) {
		t.Errorf("after move: %v", got)
	}
	b.run("dashboard_resize", `{"block_id":"`+ids[0]+`","w":1,"h":1}`)
	blocks, _ := b.run("dashboard_read", "{}")["blocks"].([]any)
	if m, _ := blocks[1].(map[string]any); m["id"] != ids[0] || m["w"] == nil || m["w"].(float64) < 1 {
		t.Errorf("after resize: %v", m)
	}
	b.run("dashboard_remove", `{"block_id":"`+ids[1]+`"}`)
	if got := b.blockIDs(); !slices.Equal(got, []string{ids[2], ids[0]}) {
		t.Errorf("after remove: %v", got)
	}
	if _, err := b.try("dashboard_remove", `{"block_id":"nope"}`); err == nil {
		t.Error("removing an unknown block should be refused")
	}
}

// Two blocks added while one message is answered form one batch: one undo removes both.
func TestDashboardUndoLastMessage(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	if _, err := b.try("dashboard_undo", `{}`); err == nil {
		t.Error("nothing to undo should be refused")
	}
	fake := &fakeLLM{}
	fake.script = func(msgs []map[string]any) (int, string) {
		tools := 0
		for _, m := range msgs {
			if m["role"] == "tool" {
				tools++
			}
		}
		if tools < 2 {
			return 200, callTool("c"+string(rune('1'+tools)), "dashboard_set_block", `{"block":`+dashBlock+`}`)
		}
		return 200, say("done")
	}
	srv := b.chatServer(fake.serve(t))
	code, _, raw := ask(t, srv, `{"messages":[{"role":"user","content":"two blocks"}]}`)
	if code != 200 {
		t.Fatalf("chat: %d %s", code, raw)
	}
	// the chat runs as the anonymous user (no authentication), whose dashboard is read back as such
	as := func(name, args string) map[string]any {
		out, err := b.cat.Run(context.Background(), b.env(auth.Anonymous()), name, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var m map[string]any
		json.Unmarshal(out, &m)
		return m
	}
	if blocks, _ := as("dashboard_read", "{}")["blocks"].([]any); len(blocks) != 2 {
		t.Fatalf("blocks after the chat: %v", blocks)
	}
	as("dashboard_undo", "{}")
	if blocks, _ := as("dashboard_read", "{}")["blocks"].([]any); len(blocks) != 0 {
		t.Errorf("blocks after undo: %v", blocks)
	}
}

func TestDashboardReaderWrites(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	reader := auth.User{Name: "carol", Role: auth.RoleReader}
	call := func(name, args string) map[string]any {
		t.Helper()
		raw, err := b.cat.Run(context.Background(), b.env(reader), name, json.RawMessage(args))
		if err != nil {
			t.Fatalf("a reader should reach %s: %v", name, err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("%s: %v: %s", name, err, raw)
		}
		return m
	}
	id, _ := call("dashboard_set_block", `{"block":`+dashBlock+`}`)["block_id"].(string)
	if id == "" {
		t.Fatal("no block id")
	}
	blocks, _ := call("dashboard_read", `{}`)["blocks"].([]any)
	found := false
	for _, x := range blocks {
		if m, _ := x.(map[string]any); m["id"] == id {
			found = true
		}
	}
	if !found {
		t.Errorf("block %s not read back by the reader: %v", id, blocks)
	}
}
