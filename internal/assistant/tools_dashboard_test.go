package assistant

import (
	"context"
	"encoding/json"
	"fmt"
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
	for _, cl := range []string{"", `,"board":"demo"`} {
		out := b.run("dashboard_set_block", `{"block":`+dashBlock+cl+`}`)
		id, _ := out["block_id"].(string)
		if id == "" {
			t.Fatalf("no block id: %v", out)
		}
		arg := "{}"
		if cl != "" {
			arg = `{"board":"demo"}`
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
	out := b.run("dashboard_set_block", `{"board":"demo","block":`+flow+`}`)
	if id, _ := out["block_id"].(string); id == "" {
		t.Fatalf("no block id: %v", out)
	}
	blocks, _ := b.run("dashboard_read", `{"board":"demo"}`)["blocks"].([]any)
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
	// added with the forms multiples, treemap and topology: the selection modes (all included) and the scale of the block
	if got := props["scale"].(map[string]any)["enum"].([]string); !slices.Equal(got, []string{"shared", "own"}) {
		t.Errorf("scale: %v", got)
	}
	sel := props["selection"].(map[string]any)["properties"].(map[string]any)["mode"].(map[string]any)["enum"].([]string)
	if !slices.Equal(sel, dashboard.Selections) || !slices.Contains(sel, "all") {
		t.Errorf("selection mode: %v", sel)
	}
	d := dashboardSetDescription()
	for _, m := range dashboard.Measures {
		if !strings.Contains(d, m.Name) || !strings.Contains(d, m.Unit) {
			t.Errorf("description lacks %s", m.Name)
		}
	}
}

// withCell adds fields to the object of a block.
func withCell(block, fields string) string {
	return strings.TrimSuffix(block, "}") + "," + fields + "}"
}

func (b *bench) blockField(id, field string) float64 {
	blocks, _ := b.run("dashboard_read", "{}")["blocks"].([]any)
	for _, x := range blocks {
		if m, _ := x.(map[string]any); m["id"] == id {
			v, _ := m[field].(float64)
			return v
		}
	}
	b.t.Fatalf("block %s not read", id)
	return 0
}

// cell is the top left corner of a block of the global dashboard, as dashboard_read shows it.
func (b *bench) cell(id string) (int, int) {
	return int(b.blockField(id, "col")), int(b.blockField(id, "row"))
}

func (b *bench) size(id string) float64 { return b.blockField(id, "w") }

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
	b.run("dashboard_move", `{"block_id":"`+ids[2]+`","col":0,"row":0}`)
	if col, row := b.cell(ids[2]); col != 0 || row != 0 {
		t.Errorf("after move: the block is at (%d,%d)", col, row)
	}
	if col, row := b.cell(ids[0]); col == 0 && row == 0 {
		t.Error("after move: the block covered did not move aside")
	}
	if _, err := b.try("dashboard_move", `{"block_id":"`+ids[0]+`","col":0}`); err == nil {
		t.Error("a move without row should be refused")
	}
	if _, err := b.try("dashboard_set_block", `{"block":`+withCell(dashBlock, `"col":3`)+`}`); err == nil {
		t.Error("col without row should be refused")
	}
	placed := b.run("dashboard_set_block", `{"block":`+withCell(dashBlock, `"col":2,"row":2`)+`}`)["block_id"].(string)
	if col, row := b.cell(placed); col != 2 || row != 2 {
		t.Errorf("block with a cell: (%d,%d)", col, row)
	}
	b.run("dashboard_remove", `{"block_id":"`+placed+`"}`)
	b.run("dashboard_resize", `{"block_id":"`+ids[0]+`","w":1,"h":1}`)
	if w := b.size(ids[0]); w != 2 { // the minimum of the indicator
		t.Errorf("after resize: w=%v, want 2", w)
	}
	b.run("dashboard_remove", `{"block_id":"`+ids[1]+`"}`)
	got := b.blockIDs()
	slices.Sort(got)
	want := []string{ids[0], ids[2]}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("after remove: %v, want %v", got, want)
	}
	if _, err := b.try("dashboard_move", `{"block_id":"`+ids[0]+`","col":0,"row":16}`); err == nil {
		t.Error("a move to row 16 should be refused")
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

// The forms thread, events and saturation: a valid call is placed (a measure sent anyway is dropped for thread and events), a faulty one is refused with the message of the catalogue.
func TestDashboardThreadEventsSaturation(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	blk := func(form, object, sel, window string) string {
		m := `"measure":"topic_bytes_in",` // saturation takes its own measures now: none is sent for it
		if form == "saturation" {
			m = ""
		}
		return `{"board":"demo","block":{"form":"` + form + `","clusters":["demo"],"object":"` + object + `","selection":` + sel + `,` + m + `"reduce":"each","window":"` + window + `"}}`
	}
	one := `{"mode":"names","names":["orders"]}`
	all := `{"mode":"all"}`
	for _, c := range []struct{ name, form, object, sel, window string }{
		{"thread", "thread", "topic", one, "24h"},
		{"events", "events", "cluster", one, "7d"},
		{"saturation broker", "saturation", "broker", all, "now"},
		{"saturation host", "saturation", "host", all, "now"},
	} {
		if id, _ := b.run("dashboard_set_block", blk(c.form, c.object, c.sel, c.window))["block_id"].(string); id == "" {
			t.Errorf("%s: not placed", c.name)
		}
	}
	for _, c := range []struct{ name, form, object, sel, window, want string }{
		{"thread two names", "thread", "topic", `{"mode":"names","names":["orders","payments"]}`, "24h", "exactly one"},
		{"thread window", "thread", "topic", one, "15d", "thread shows 1h, 6h, 24h, 72h or 7d"},
		{"events on a topic", "events", "topic", one, "7d", "events takes the cluster"},
		{"events window", "events", "cluster", one, "1h", "events shows 6h, 24h, 72h, 7d or 15d"},
		{"saturation window", "saturation", "broker", all, "24h", "only shows the present"},
		{"host on a thread", "thread", "host", one, "24h", "takes one topic or one group"},
	} {
		_, err := b.try("dashboard_set_block", blk(c.form, c.object, c.sel, c.window))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want a refusal with %q, got %v", c.name, c.want, err)
		}
	}
	// events without any selection
	if id, _ := b.run("dashboard_set_block", `{"board":"demo","block":{"form":"events","clusters":["demo"],"object":"cluster","reduce":"each","window":"24h"}}`)["block_id"].(string); id == "" {
		t.Errorf("events without selection: not placed")
	}
}

func (b *bench) blocksOf(args string) []any {
	blocks, _ := b.run("dashboard_read", args)["blocks"].([]any)
	return blocks
}

// board absent, empty or global is the global dashboard; an id of cluster is the dashboard of that cluster.
func TestDashboardBoardChoice(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for _, bd := range []string{``, `,"board":""`, `,"board":"global"`} {
		b.run("dashboard_set_block", `{"block":`+dashBlock+bd+`}`)
	}
	if n := len(b.blocksOf(`{"board":"global"}`)); n != 3 {
		t.Errorf("global board has %d blocks, want 3", n)
	}
	if n := len(b.blocksOf(`{"board":""}`)); n != 3 {
		t.Errorf("empty board reads %d blocks, want 3", n)
	}
	if n := len(b.blocksOf(`{"board":"demo"}`)); n != 0 {
		t.Errorf("the dashboard of the cluster has %d blocks, want 0", n)
	}
	b.run("dashboard_set_block", `{"board":"demo","block":`+dashBlock+`}`)
	if n := len(b.blocksOf(`{"board":"demo"}`)); n != 1 {
		t.Errorf("the dashboard of the cluster has %d blocks, want 1", n)
	}
	if n := len(b.blocksOf(`{}`)); n != 3 {
		t.Errorf("the global board changed: %d blocks", n)
	}
}

// Without board, the dashboard is the one of the page the person looks at: that of a cluster on its dashboard page,
// the global one anywhere else; board named wins over the page.
func TestDashboardBoardOfThePage(t *testing.T) {
	for _, c := range []struct{ board, page, want string }{
		{"", "", ""}, {"", "/", ""}, {"", "/dashboard", ""}, {"", "/c/demo/topics", ""}, {"", "/c/demo/dashboards", ""},
		{"", "/c/demo/dashboard", "demo"}, {"", "/c/demo/dashboard?wall=1", "demo"}, {"", "/c/kafka%20a/dashboard/", "kafka a"},
		{"global", "/c/demo/dashboard", ""}, {"other", "/c/demo/dashboard", "other"}, {"demo", "/dashboard", "demo"},
	} {
		if got := boardOf(c.board, c.page); got != c.want {
			t.Errorf("boardOf(%q, %q) = %q, want %q", c.board, c.page, got, c.want)
		}
	}
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	at := func(page, name, args string) {
		t.Helper()
		env := b.env(operator)
		env.page = page
		if _, err := b.cat.Run(context.Background(), env, name, json.RawMessage(args)); err != nil {
			t.Fatalf("%s at %s: %v", name, page, err)
		}
	}
	count := func(want string, global, demo int) {
		t.Helper()
		if g, d := len(b.blocksOf(`{"board":"global"}`)), len(b.blocksOf(`{"board":"demo"}`)); g != global || d != demo {
			t.Errorf("%s: global %d, demo %d; want %d and %d", want, g, d, global, demo)
		}
	}
	at("/c/demo/dashboard", "dashboard_set_block", `{"block":`+dashBlock+`}`)
	count("on the dashboard page of the cluster", 0, 1)
	at("/c/demo/topics", "dashboard_set_block", `{"block":`+dashBlock+`}`)
	count("on another page of the cluster", 1, 1)
	at("/c/demo/dashboard", "dashboard_set_block", `{"board":"global","block":`+dashBlock+`}`)
	count("global named on the page of the cluster", 2, 1)
	at("/dashboard", "dashboard_set_block", `{"board":"demo","block":`+dashBlock+`}`)
	count("the cluster named on the global page", 2, 2)
	at("/c/demo/dashboard", "dashboard_undo", `{}`)
	count("undo on the page of the cluster", 2, 1)
	if c := dashboardEffect("dashboard_undo", "/c/demo/dashboard", json.RawMessage(`{}`), nil); c == nil || c.Scope != "demo" {
		t.Errorf("the effect of a call without board on the page of the cluster: %+v", c)
	}
	if c := dashboardEffect("dashboard_undo", "/c/demo/dashboard", json.RawMessage(`{"board":"global"}`), nil); c == nil || c.Scope != "" {
		t.Errorf("the effect of a call on the global board: %+v", c)
	}
}

// A top-level cluster is refused, nothing written; an empty one is ignored.
func TestDashboardClusterParamRefused(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for _, c := range []struct{ tool, args string }{
		{"dashboard_set_block", `{"cluster":"demo","block":` + dashBlock + `}`},
		{"dashboard_read", `{"cluster":"demo"}`},
		{"dashboard_undo", `{"cluster":"demo"}`},
		{"dashboard_remove", `{"cluster":"demo","block_id":"x"}`},
		{"dashboard_move", `{"cluster":"demo","block_id":"x","col":0,"row":0}`},
		{"dashboard_resize", `{"cluster":"demo","block_id":"x","w":3,"h":2}`},
	} {
		_, err := b.try(c.tool, c.args)
		if err == nil || !strings.Contains(err.Error(), "cluster is not a parameter of this tool") || !strings.Contains(err.Error(), "block.clusters") {
			t.Errorf("%s: want the refusal of cluster, got %v", c.tool, err)
		}
	}
	if n := len(b.blocksOf(`{}`)) + len(b.blocksOf(`{"board":"demo"}`)); n != 0 {
		t.Errorf("a refused call wrote %d blocks", n)
	}
	if id, _ := b.run("dashboard_set_block", `{"cluster":"","block":`+dashBlock+`}`)["block_id"].(string); id == "" {
		t.Errorf("an empty cluster should be ignored")
	}
	if n := len(b.blocksOf(`{"cluster":""}`)); n != 1 {
		t.Errorf("global board has %d blocks, want 1", n)
	}
}

// The answer of dashboard_set_block says where the block is, and which blocks were shortened (none here).
func TestDashboardSetBlockPlaced(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	out := b.run("dashboard_set_block", `{"block":`+withCell(dashBlock, `"col":2,"row":0`)+`}`)
	p, _ := out["placed"].(map[string]any)
	if p == nil || p["col"] != float64(2) || p["row"] != float64(0) || p["w"] != float64(3) || p["h"] != float64(1) {
		t.Errorf("placed: %v", out["placed"])
	}
	if _, ok := out["shortened"]; ok {
		t.Errorf("nothing was shortened: %v", out["shortened"])
	}
}

// The description gives the smallest size of every form and the rules of size and of selection.
func TestDashboardSetDescriptionSizes(t *testing.T) {
	d := dashboardSetDescription()
	for _, f := range dashboard.Forms {
		want := fmt.Sprintf("smallest %dx%d cells", f.Min.W, f.Min.H)
		if !strings.Contains(d, f.Name+" (") || !strings.Contains(d, want) {
			t.Errorf("description lacks the smallest size of %s (%s)", f.Name, want)
		}
	}
	for _, w := range []string{"line (1 to 4 objects, default 6x3, smallest 4x2 cells)", "no room", "shortened", "global", "block.clusters", "never takes the window now"} {
		if !strings.Contains(d, w) {
			t.Errorf("description lacks %q", w)
		}
	}
}

// dry_run answers what the block would do (verdicts, count, place) and writes nothing.
func TestDashboardSetBlockDryRun(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	out := b.run("dashboard_set_block", `{"dry_run":true,"block":`+dashBlock+`}`)
	if out["dry_run"] != true {
		t.Fatalf("not a dry run: %v", out)
	}
	vs, _ := out["verdicts"].([]any)
	if len(vs) != len(dashboard.Forms) {
		t.Errorf("verdicts: %d, want one per form (%d)", len(vs), len(dashboard.Forms))
	}
	if p, _ := out["placed"].(map[string]any); p == nil || p["w"] != float64(3) {
		t.Errorf("placed: %v", out["placed"])
	}
	if _, ok := out["count"]; !ok {
		t.Errorf("no count: %v", out)
	}
	if _, ok := out["data"]; ok {
		t.Errorf("the preview data is left out: %v", out["data"])
	}
	if ids := b.blockIDs(); len(ids) != 0 {
		t.Errorf("a dry run wrote %v", ids)
	}
}

// dry_run on a full dashboard: refused for the place, so no place is given.
func TestDashboardSetBlockDryRunFullGivesNoPlace(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	for i := 0; i < 12; i++ {
		b.run("dashboard_set_block", `{"block":`+dashBlock+`}`)
	}
	out := b.run("dashboard_set_block", `{"dry_run":true,"block":`+dashBlock+`}`)
	if out["refuse"] == nil {
		t.Fatalf("a 13th block is not refused: %v", out)
	}
	if _, ok := out["placed"]; ok {
		t.Errorf("refused, yet placed: %v", out["placed"])
	}
}

// The schema offers usual and dry_run; the description names the usual range, the new forms and the agent of the measures.
func TestDashboardSetSchemaNewForms(t *testing.T) {
	top := dashboardSetParams()["properties"].(map[string]any)
	if top["dry_run"] == nil {
		t.Error("no dry_run parameter")
	}
	if top["block"].(map[string]any)["properties"].(map[string]any)["usual"] == nil {
		t.Error("no usual field")
	}
	for _, k := range []string{"measure_y", "measure_size", "measures"} {
		if top["block"].(map[string]any)["properties"].(map[string]any)[k] == nil {
			t.Errorf("no %s field", k)
		}
	}
	forms := top["block"].(map[string]any)["properties"].(map[string]any)["form"].(map[string]any)["enum"].([]string)
	for _, f := range []string{"partitions", "matrix", "calendar", "quadrant", "ranking", "beforeafter", "waterfall", "deviation", "balance", "horizon", "cumulative", "candles", "ridges", "parallel", "marimekko"} {
		if !slices.Contains(forms, f) {
			t.Errorf("form %s not offered", f)
		}
	}
	d := dashboardSetDescription()
	for _, w := range []string{"partitions is", "matrix is", "calendar is", "quadrant puts", "ranking is", "beforeafter is", "waterfall is", "deviation is", "balance is", "horizon is", "cumulative is", "candles is", "ridges is", "parallel is", "marimekko is", "usual: true", "dry_run: true", "Measures by family", "lag: group_lag"} {
		if !strings.Contains(d, w) {
			t.Errorf("description lacks %q", w)
		}
	}
	for _, m := range dashboard.Measures {
		if m.Agent != "" && !strings.Contains(d, m.Name+" ("+m.Object+", in "+m.Unit+"; needs the "+m.Agent+" agent") {
			t.Errorf("description lacks the agent of %s", m.Name)
		}
	}
}

const parallelBlock = `{"form":"parallel","clusters":["demo"],"object":"topic","selection":{"mode":"top","n":5,"by":"topic_size"},"measure":"topic_size","measures":["topic_rate","topic_bytes_in"],"reduce":"each","window":"now"}`

// The five forms of one object or of several measures are set by the tool; measures is read back with the block.
func TestDashboardSetFiveForms(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	one := func(form, object, name, measure, window string) string {
		return fmt.Sprintf(`{"form":%q,"clusters":["demo"],"object":%q,"selection":{"mode":"names","names":[%q]},%s"reduce":"each","window":%q}`, form, object, name, measure, window)
	}
	for _, block := range []string{
		one("cumulative", "group", "billing", `"measure":"group_lag",`, "24h"), // a measure given anyway is dropped
		one("candles", "topic", "orders", `"measure":"topic_rate",`, "24h"),
		one("ridges", "topic", "orders", `"measure":"topic_rate",`, "7d"),
		parallelBlock,
		`{"form":"marimekko","clusters":["demo"],"object":"topic","selection":{"mode":"top","n":5,"by":"topic_size"},"measure":"topic_size","reduce":"each","window":"now"}`,
	} {
		if id, _ := b.run("dashboard_set_block", `{"block":`+block+`}`)["block_id"].(string); id == "" {
			t.Errorf("not placed: %s", block)
		}
	}
	blocks := b.blocksOf("{}")
	if len(blocks) != 5 {
		t.Fatalf("%d blocks, want 5: %v", len(blocks), blocks)
	}
	for _, x := range blocks {
		m := x.(map[string]any)
		switch m["form"] {
		case "cumulative":
			if m["measure"] != nil && m["measure"] != "" {
				t.Errorf("cumulative kept a measure: %v", m["measure"])
			}
		case "parallel":
			if got := fmt.Sprint(m["measures"]); got != "[topic_rate topic_bytes_in]" {
				t.Errorf("measures read back: %s", got)
			}
		}
	}
}

// parallel without its other axes: the refusal lists the measures that are admitted.
func TestDashboardParallelWithoutMeasures(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	_, err := b.try("dashboard_set_block", `{"block":`+strings.Replace(parallelBlock, `"measures":["topic_rate","topic_bytes_in"],`, "", 1)+`}`)
	if err == nil {
		t.Fatal("placed without measures")
	}
	for _, w := range []string{"measures", "topic_size", "topic_rate", "topic_bytes_in"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("the refusal lacks %q: %v", w, err)
		}
	}
}

// A block replaced changes of form: measures belongs to parallel alone and goes with it.
func TestDashboardParallelChangesForm(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(4)
	id, _ := b.run("dashboard_set_block", `{"block":`+parallelBlock+`}`)["block_id"].(string)
	bars := withCell(strings.Replace(parallelBlock, `"form":"parallel"`, `"form":"bars"`, 1), `"id":"`+id+`"`)
	if _, err := b.try("dashboard_set_block", `{"block":`+bars+`}`); err == nil || !strings.Contains(err.Error(), "measures belongs to parallel only") {
		t.Errorf("measures kept on bars: %v", err)
	}
	b.run("dashboard_set_block", `{"block":`+strings.Replace(bars, `"measures":["topic_rate","topic_bytes_in"],`, "", 1)+`}`)
	blocks := b.blocksOf("{}")
	if len(blocks) != 1 {
		t.Fatalf("blocks: %v", blocks)
	}
	if m := blocks[0].(map[string]any); m["form"] != "bars" || m["measures"] != nil {
		t.Errorf("after the change of form: %v", m)
	}
}
