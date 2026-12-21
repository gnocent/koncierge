package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

var (
	dashAlice = auth.User{Name: "alice", Role: auth.RoleReader}
	dashBob   = auth.User{Name: "bob", Role: auth.RoleReader}
)

const dashPath = "/api/v1/clusters/demo/dashboard"

func dashBlock(cluster string) map[string]any {
	return map[string]any{"form": "bars", "clusters": []string{cluster}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{"orders", "payments", "clickstream"}}, "measure": "topic_size", "reduce": "each", "window": "now"}
}

type dashAnswer struct {
	Version int64 `json:"version"`
	Blocks  []struct {
		ID  string `json:"id"`
		W   int    `json:"w"`
		H   int    `json:"h"`
		Col int    `json:"col"`
		Row int    `json:"row"`
	} `json:"blocks"`
	Rows   int                      `json:"rows"`
	Layout []struct{ Col, Row int } `json:"layout"`
	Forms  []struct{ Name string }  `json:"forms"`
}

func (a dashAnswer) ids() string {
	var s []string
	for _, b := range a.Blocks {
		s = append(s, b.ID)
	}
	return strings.Join(s, ",")
}

func (r *rig) dash(ctx context.Context, u auth.User, method, path string, body any) (int, dashAnswer, string) {
	r.t.Helper()
	code, raw, err := r.server.Call(ctx, u, method, dashPath+path, body)
	if err != nil {
		r.t.Fatal(err)
	}
	var a dashAnswer
	if code == 200 {
		if err := json.Unmarshal(raw, &a); err != nil {
			r.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
	}
	return code, a, string(raw)
}

func (r *rig) putBlock(u auth.User, id string, b map[string]any) int {
	r.t.Helper()
	code, _, _ := r.dash(context.Background(), u, "PUT", "/blocks/"+id, b)
	return code
}

func TestDashboardReaderWritesAndReads(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if code, a, _ := r.dash(ctx, dashAlice, "GET", "", nil); code != 200 || a.Version != 0 || len(a.Blocks) != 0 || len(a.Forms) == 0 {
		t.Fatalf("empty: %d %+v", code, a)
	}
	if code := r.putBlock(dashAlice, "b1", dashBlock("demo")); code != 200 {
		t.Fatalf("put: %d", code)
	}
	code, a, _ := r.dash(ctx, dashAlice, "GET", "", nil)
	if code != 200 || a.ids() != "b1" || a.Version == 0 || a.Blocks[0].W == 0 || len(a.Layout) != 1 {
		t.Fatalf("read: %d %+v", code, a)
	}
	r.putBlock(dashAlice, "b2", dashBlock("demo"))
	if code, a, _ := r.dash(ctx, dashAlice, "POST", "/blocks/b2/move", map[string]int{"col": 0, "row": 0}); code != 200 || a.ids() != "b2,b1" {
		t.Errorf("move: %d %s", code, a.ids())
	}
	if code, a, _ := r.dash(ctx, dashAlice, "POST", "/blocks/b2/resize", map[string]int{"w": 99, "h": 99}); code != 200 || a.Blocks[0].W != 6 || a.Blocks[0].H != 5 {
		t.Errorf("resize: %d %+v", code, a.Blocks)
	}
	if code, a, _ := r.dash(ctx, dashAlice, "DELETE", "/blocks/b2", nil); code != 200 || a.ids() != "b1" {
		t.Errorf("delete: %d %s", code, a.ids())
	}
	if code, _, _ := r.dash(ctx, dashAlice, "DELETE", "/blocks/nope", nil); code != 404 {
		t.Errorf("delete unknown: %d", code)
	}
}

// cells lists "id@col,row" of the blocks, in the order of the view.
func (a dashAnswer) cells() string {
	var s []string
	for _, b := range a.Blocks {
		s = append(s, fmt.Sprintf("%s@%d,%d", b.ID, b.Col, b.Row))
	}
	return strings.Join(s, " ")
}

// sized is a bars block of a size given, on the cell given when col is not negative.
func sized(w, h, col, row int) map[string]any {
	b := dashBlock("demo")
	b["w"], b["h"] = w, h
	if col >= 0 {
		b["col"], b["row"] = col, row
	}
	return b
}

func TestDashboardReadsSchema1AndWritesSchema2(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	st := r.server.Store()
	raw := `{"schema":1,"blocks":[` + strings.Join([]string{
		`{"id":"a","form":"bars","w":6,"h":3,"clusters":["demo"],"object":"topic","selection":{"mode":"names","names":["orders"]},"measure":"topic_size","reduce":"each","window":"now"}`,
		`{"id":"b","form":"bars","w":6,"h":3,"clusters":["demo"],"object":"topic","selection":{"mode":"names","names":["orders"]},"measure":"topic_size","reduce":"each","window":"now"}`,
		`{"id":"c","form":"bars","w":6,"h":3,"clusters":["demo"],"object":"topic","selection":{"mode":"names","names":["orders"]},"measure":"topic_size","reduce":"each","window":"now"}`,
	}, ",") + `]}`
	if _, err := st.UpdateDashboard(ctx, store.DashboardWrite{User: "alice", Scope: "demo", Actor: "alice", Source: "ui"}, func([]byte) ([]byte, error) { return []byte(raw), nil }); err != nil {
		t.Fatal(err)
	}
	code, a, _ := r.dash(ctx, dashAlice, "GET", "", nil)
	if code != 200 || a.cells() != "a@0,0 b@6,0 c@0,3" || len(a.Layout) != 3 || a.Layout[2].Row != 3 {
		t.Fatalf("schema 1 read: %d %s %+v", code, a.cells(), a.Layout)
	}
	if v, _ := st.CurrentDashboard(ctx, "alice", "demo"); !strings.Contains(string(v.Doc), `"schema":1`) {
		t.Errorf("a read must not write: %s", v.Doc)
	}
	if code := r.putBlock(dashAlice, "d", sized(6, 3, -1, 0)); code != 200 {
		t.Fatalf("put: %d", code)
	}
	if v, _ := st.CurrentDashboard(ctx, "alice", "demo"); !strings.Contains(string(v.Doc), `"schema":2`) || !strings.Contains(string(v.Doc), `"col":6`) {
		t.Errorf("the write is in schema 2 with its cells: %s", v.Doc)
	}
}

func TestDashboardPutWithAndWithoutACell(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.dash(ctx, dashAlice, "PUT", "/blocks/a", sized(4, 2, 2, 3))
	_, a, _ := r.dash(ctx, dashAlice, "GET", "", nil)
	if a.cells() != "a@2,0" {
		t.Errorf("a cell asked on an empty board settles up: %s", a.cells())
	}
	r.dash(ctx, dashAlice, "PUT", "/blocks/b", sized(4, 2, -1, 0)) // no cell: the first free one
	if _, a, _ = r.dash(ctx, dashAlice, "GET", "", nil); a.cells() != "a@2,0 b@6,0" {
		t.Errorf("first free cell (0 would overlap a): %s", a.cells())
	}
	if code, _, body := r.dash(ctx, dashAlice, "PUT", "/blocks/half", func() map[string]any { b := sized(4, 2, -1, 0); b["col"] = 1; return b }()); code != 400 || !strings.Contains(body, "col and row go together") {
		t.Errorf("col without row: %d %s", code, body)
	}
	if code, _, body := r.dash(ctx, dashAlice, "PUT", "/blocks/out", sized(4, 2, 10, 0)); code != 400 || !strings.Contains(body, "outside the grid") {
		t.Errorf("outside the grid: %d %s", code, body)
	}
}

func TestDashboardPutOfAnExistingBlockKeepsItsCell(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.dash(ctx, dashAlice, "PUT", "/blocks/a", sized(6, 3, 0, 0))
	r.dash(ctx, dashAlice, "PUT", "/blocks/b", sized(6, 3, 6, 0))
	again := sized(6, 3, -1, 0)
	again["title"] = "renamed"
	code, a, body := r.dash(ctx, dashAlice, "PUT", "/blocks/b", again)
	if code != 200 || a.cells() != "a@0,0 b@6,0" {
		t.Errorf("same size, no cell: %d %s %s", code, a.cells(), body)
	}
	nosize := dashBlock("demo")
	if code, a, _ = r.dash(ctx, dashAlice, "PUT", "/blocks/b", nosize); code != 200 || a.Blocks[1].W != 6 || a.Blocks[1].H != 3 || a.cells() != "a@0,0 b@6,0" {
		t.Errorf("no size: it keeps its own: %d %+v", code, a.Blocks)
	}
	if code, a, _ = r.dash(ctx, dashAlice, "PUT", "/blocks/b", sized(6, 3, 0, 3)); code != 200 || a.cells() != "a@0,0 b@0,3" {
		t.Errorf("a cell given moves it: %d %s", code, a.cells())
	}
}

func TestDashboardRowsComeFromTheCells(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	ind := func(col, row int) map[string]any {
		return map[string]any{"form": "indicator", "clusters": []string{"demo"}, "object": "topic", "w": 2, "h": 1, "col": col, "row": row,
			"selection": map[string]any{"mode": "names", "names": []string{"orders"}}, "measure": "topic_size", "reduce": "each", "window": "now"}
	}
	r.dash(ctx, dashAlice, "PUT", "/blocks/a", ind(0, 0))
	code, a, body := r.dash(ctx, dashAlice, "PUT", "/blocks/b", ind(0, 1))
	if code != 200 || a.Rows != 2 || a.cells() != "a@0,0 b@0,1" {
		t.Errorf("two 1-row blocks one above the other: %d rows=%d %s %s", code, a.Rows, a.cells(), body)
	}
}

func TestDashboardDeletePacksTheBlocksBelow(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.dash(ctx, dashAlice, "PUT", "/blocks/a", sized(6, 3, 0, 0))
	r.dash(ctx, dashAlice, "PUT", "/blocks/b", sized(6, 3, 0, 3))
	if code, a, _ := r.dash(ctx, dashAlice, "DELETE", "/blocks/a", nil); code != 200 || a.cells() != "b@0,0" {
		t.Errorf("delete: %d %s", code, a.cells())
	}
}

func TestDashboardMoveBySizeAndCell(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.dash(ctx, dashAlice, "PUT", "/blocks/a", sized(6, 3, 0, 0))
	r.dash(ctx, dashAlice, "PUT", "/blocks/b", sized(6, 3, 6, 0))
	if code, a, body := r.dash(ctx, dashAlice, "POST", "/blocks/b/move", map[string]int{"col": 0, "row": 0}); code != 200 || a.cells() != "b@0,0 a@0,3" {
		t.Errorf("move by cell: %d %s %s", code, a.cells(), body)
	}
	if code, _, _ := r.dash(ctx, dashAlice, "POST", "/blocks/a/move", map[string]int{"to": 0}); code != 400 {
		t.Errorf("to alone: %d", code)
	}
	if code, _, _ := r.dash(ctx, dashAlice, "POST", "/blocks/a/move", map[string]int{"col": 0}); code != 400 {
		t.Errorf("col alone: %d", code)
	}
	if code, _, _ := r.dash(ctx, dashAlice, "POST", "/blocks/a/move", map[string]int{}); code != 400 {
		t.Errorf("nothing: %d", code)
	}
	if code, _, _ := r.dash(ctx, dashAlice, "POST", "/blocks/nope/move", map[string]int{"col": 0, "row": 0}); code != 404 {
		t.Errorf("unknown: %d", code)
	}
	if code, _, body := r.dash(ctx, dashAlice, "POST", "/blocks/a/move", map[string]int{"col": 7, "row": 0}); code != 400 || !strings.Contains(body, "outside the grid") {
		t.Errorf("out of the grid: %d %s", code, body)
	}
}

func TestDashboardMoveRefusesRow16AndUndoRestores(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.dash(ctx, dashAlice, "PUT", "/blocks/a", sized(6, 3, 0, 0))
	r.dash(ctx, dashAlice, "PUT", "/blocks/b", sized(6, 3, 6, 0))
	if code, _, body := r.dash(ctx, dashAlice, "POST", "/blocks/a/move", map[string]int{"col": 0, "row": 16}); code != 400 || !strings.Contains(body, "rows go from 0 to 15") {
		t.Errorf("row 16: %d %s", code, body)
	}
	_, before, _ := r.dash(ctx, dashAlice, "GET", "", nil)
	if code, a, _ := r.dash(ctx, dashAlice, "POST", "/blocks/b/move", map[string]int{"col": 0, "row": 0}); code != 200 || a.cells() == before.cells() {
		t.Fatalf("move: %d %s", code, a.cells())
	}
	if code, a, _ := r.dash(ctx, dashAlice, "POST", "/undo", nil); code != 200 || a.cells() != before.cells() {
		t.Errorf("undo: %d %s, want %s", code, a.cells(), before.cells())
	}
}

func TestDashboardGestureWithoutChangeWritesNothing(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.dash(ctx, dashAlice, "PUT", "/blocks/a", sized(6, 3, 0, 0))
	_, before, _ := r.dash(ctx, dashAlice, "PUT", "/blocks/b", sized(6, 3, 6, 0))
	code, a, _ := r.dash(ctx, dashAlice, "POST", "/blocks/b/move", map[string]int{"col": 6, "row": 0})
	if code != 200 || a.Version != before.Version || a.cells() != before.cells() {
		t.Errorf("move on its own cell: %d version %d, was %d", code, a.Version, before.Version)
	}
	// the one undo still undoes the last real change: the addition of b
	if code, u, _ := r.dash(ctx, dashAlice, "POST", "/undo", nil); code != 200 || u.ids() != "a" {
		t.Errorf("undo: %d %s", code, u.ids())
	}
}

func TestDashboardResizeIsBroughtBackAndRowsAreCapped(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.dash(ctx, dashAlice, "PUT", "/blocks/a", sized(6, 5, 0, 0))
	if code, a, body := r.dash(ctx, dashAlice, "POST", "/blocks/a/resize", map[string]int{"w": 99, "h": 99}); code != 200 || a.Blocks[0].W != 6 || a.Blocks[0].H != 5 {
		t.Errorf("resize out of bounds: %d %+v %s", code, a.Blocks, body)
	}
	r.dash(ctx, dashAlice, "PUT", "/blocks/b", sized(6, 5, 0, 5))
	r.dash(ctx, dashAlice, "PUT", "/blocks/c", sized(6, 5, 0, 10))
	r.dash(ctx, dashAlice, "PUT", "/blocks/d", sized(6, 5, 6, 0))
	if code, _, body := r.dash(ctx, dashAlice, "POST", "/blocks/d/move", map[string]int{"col": 0, "row": 0}); code != 400 || !strings.Contains(body, "16 rows") {
		t.Errorf("the 17th row: %d %s", code, body)
	}
}

func TestDashboardPlatformAccessCannotWrite(t *testing.T) {
	r := newRig(t)
	agent := auth.User{Name: "alice", Role: auth.RoleReader, Platform: "agent"}
	if code := r.putBlock(agent, "b1", dashBlock("demo")); code != 403 {
		t.Errorf("put: %d", code)
	}
	if code, _, _ := r.dash(context.Background(), agent, "POST", "/undo", nil); code != 403 {
		t.Errorf("undo: %d", code)
	}
	if code, _, _ := r.dash(context.Background(), agent, "GET", "", nil); code != 200 {
		t.Errorf("get: %d", code)
	}
}

func TestDashboardUndoGoesBackOneBatchAtATime(t *testing.T) {
	r := newRig(t)
	batch := api.WithBatch(context.Background(), "one-batch", "assistant")
	r.dash(batch, dashAlice, "PUT", "/blocks/a", dashBlock("demo"))
	r.dash(batch, dashAlice, "PUT", "/blocks/b", dashBlock("demo"))
	ctx := context.Background()
	if _, a, _ := r.dash(ctx, dashAlice, "GET", "", nil); a.ids() != "a,b" {
		t.Fatalf("before: %s", a.ids())
	}
	if code, a, _ := r.dash(ctx, dashAlice, "POST", "/undo", nil); code != 200 || a.ids() != "" {
		t.Errorf("one undo of the batch: %d %q", code, a.ids())
	}
	if code, _, body := r.dash(ctx, dashAlice, "POST", "/undo", nil); code != 409 || !strings.Contains(body, "nothing_to_undo") {
		t.Errorf("nothing left: %d %s", code, body)
	}

	// Two separate writes: two undos, a third has nothing left.
	r.putBlock(dashBob, "x", dashBlock("demo"))
	r.putBlock(dashBob, "y", dashBlock("demo"))
	if _, a, _ := r.dash(ctx, dashBob, "POST", "/undo", nil); a.ids() != "x" {
		t.Errorf("first undo: %s", a.ids())
	}
	if _, a, _ := r.dash(ctx, dashBob, "POST", "/undo", nil); a.ids() != "" {
		t.Errorf("second undo: %s", a.ids())
	}
	if code, _, _ := r.dash(ctx, dashBob, "POST", "/undo", nil); code != 409 {
		t.Errorf("third undo: %d", code)
	}
}

func TestDashboardRefusals(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if code, _, body := r.dash(ctx, dashAlice, "PUT", "/blocks/other", dashBlock("elsewhere")); code != 400 || !strings.Contains(body, "belongs to the cluster") {
		t.Errorf("other cluster: %d %s", code, body)
	}
	for i := 1; i <= 12; i++ {
		b := dashBlock("demo")
		b["w"], b["h"] = 3, 2 // small blocks: the 12 fit in the rows allowed
		if code := r.putBlock(dashAlice, fmt.Sprintf("b%d", i), b); code != 200 {
			t.Fatalf("block %d: %d", i, code)
		}
	}
	if code, _, body := r.dash(ctx, dashAlice, "PUT", "/blocks/b13", dashBlock("demo")); code != 400 || !strings.Contains(body, "already has 12 blocks") {
		t.Errorf("13th: %d %s", code, body)
	}
}

func TestDashboardIsPersonal(t *testing.T) {
	r := newRig(t)
	r.putBlock(dashAlice, "mine", dashBlock("demo"))
	if _, a, _ := r.dash(context.Background(), dashBob, "GET", "", nil); len(a.Blocks) != 0 {
		t.Errorf("bob sees %s", a.ids())
	}
	if _, a, _ := r.dash(context.Background(), dashAlice, "GET", "", nil); a.ids() != "mine" {
		t.Errorf("alice sees %q", a.ids())
	}
}

const globalPath = "/api/v1/dashboard"

func (r *rig) global(u auth.User, method, path string, body any) (int, string) {
	r.t.Helper()
	code, raw, err := r.server.Call(context.Background(), u, method, globalPath+path, body)
	if err != nil {
		r.t.Fatal(err)
	}
	return code, string(raw)
}

func TestDashboardGlobalWritesAndUndoes(t *testing.T) {
	r := newRig(t)
	if code, body := r.global(dashAlice, "PUT", "/blocks/g1", dashBlock("demo")); code != 200 || !strings.Contains(body, `"g1"`) {
		t.Fatalf("put: %d %s", code, body)
	}
	if code, body := r.global(dashAlice, "GET", "", nil); code != 200 || !strings.Contains(body, `"g1"`) || strings.Contains(body, "inaccessible\":true") {
		t.Fatalf("get: %d %s", code, body)
	}
	if _, a, _ := r.dash(context.Background(), dashAlice, "GET", "", nil); len(a.Blocks) != 0 {
		t.Errorf("the cluster dashboard shows the global block: %s", a.ids())
	}
	if code, body := r.global(dashAlice, "POST", "/undo", nil); code != 200 || strings.Contains(body, `"g1"`) {
		t.Errorf("undo: %d %s", code, body)
	}
	if code, _ := r.global(dashAlice, "POST", "/undo", nil); code != 409 {
		t.Errorf("nothing left: %d", code)
	}
	agent := auth.User{Name: "alice", Role: auth.RoleReader, Platform: "agent"}
	if code, _ := r.global(agent, "PUT", "/blocks/g2", dashBlock("demo")); code != 403 {
		t.Errorf("platform access: %d", code)
	}
}

func TestDashboardGlobalVisibility(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden Name\n    sim: small\n")
	blind := auth.User{Name: "carol", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	if code, body := r.global(blind, "PUT", "/blocks/x", dashBlock("secret")); code != 400 || !strings.Contains(body, "the cluster secret is not accessible") {
		t.Errorf("invisible: %d %s", code, body)
	}
	if code, body := r.global(blind, "PUT", "/blocks/x", dashBlock("ghost")); code != 400 || !strings.Contains(body, "the cluster ghost is not accessible") {
		t.Errorf("unknown: %d %s", code, body)
	}

	// Alice sees both, writes a block on each (and on the dashboard of the cluster secret), then loses secret.
	if code, body := r.global(dashAlice, "PUT", "/blocks/ok", dashBlock("demo")); code != 200 {
		t.Fatalf("demo: %d %s", code, body)
	}
	if code, body := r.global(dashAlice, "PUT", "/blocks/hid", dashBlock("secret")); code != 200 {
		t.Fatalf("secret: %d %s", code, body)
	}
	if code, _, body := r.dash(context.Background(), dashAlice, "PUT", "/blocks/c1", dashBlock("demo")); code != 200 {
		t.Fatalf("demo board: %d %s", code, body)
	}
	_, body := r.global(dashAlice, "GET", "/scopes", nil)
	if body = strings.Join(strings.Fields(body), ""); body != `{"scopes":["","demo"]}` {
		t.Errorf("scopes: %s", body)
	}
	alice := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	code, raw := r.global(alice, "GET", "", nil)
	var v struct {
		Blocks []map[string]any `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil || code != 200 || len(v.Blocks) != 2 {
		t.Fatalf("read: %d %s", code, raw)
	}
	if v.Blocks[0]["id"] != "ok" || v.Blocks[0]["inaccessible"] != nil {
		t.Errorf("visible block: %v", v.Blocks[0])
	}
	if hid := v.Blocks[1]; hid["id"] != "hid" || hid["inaccessible"] != true || hid["form"] != "bars" || len(hid) != 7 || hid["col"] == nil || hid["row"] == nil {
		t.Errorf("reduced block: %v", hid)
	}
	if red, _ := json.Marshal(v.Blocks[1]); strings.Contains(string(red), "secret") || strings.Contains(raw, "Hidden Name") {
		t.Errorf("the reduced block leaks: %s", raw)
	}
	if code, _ := r.global(alice, "DELETE", "/blocks/hid", nil); code != 200 {
		t.Errorf("a reduced block can be removed: %d", code)
	}
	r.global(dashAlice, "PUT", "/blocks/again", dashBlock("secret"))
	_, body = r.global(alice, "GET", "/scopes", nil)
	if body = strings.Join(strings.Fields(body), ""); body != `{"scopes":["","demo"]}` {
		t.Errorf("scopes after: %s", body)
	}
}

func TestDashboardScopesHideAClusterLost(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden\n    sim: small\n")
	if code, _, body := r.dash(context.Background(), dashAlice, "PUT", "/blocks/c", dashBlock("demo")); code != 200 {
		t.Fatal(body)
	}
	lost := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"demo": auth.RoleNone}}
	_, body := r.global(lost, "GET", "/scopes", nil)
	if strings.Contains(body, "demo") {
		t.Errorf("scopes show a cluster lost: %s", body)
	}
}

func TestDashboardReduceAndPatternAtLot1(t *testing.T) {
	r := newRig(t)
	ind := map[string]any{"form": "indicator", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{"orders.a", "orders.b", "orders.c"}}, "measure": "topic_size", "reduce": "max", "window": "24h"}
	if code := r.putBlock(dashAlice, "i", ind); code != 200 {
		t.Errorf("indicator max over 3 names: %d", code)
	}
	ind["reduce"] = "foo"
	if code, _, body := r.dash(context.Background(), dashAlice, "PUT", "/blocks/j", ind); code != 400 || !strings.Contains(body, "unknown reduce") {
		t.Errorf("reduce foo: %d %s", code, body)
	}
	bars := dashBlock("demo")
	bars["selection"] = map[string]any{"mode": "pattern", "pattern": "orders.*"}
	code, a, body := r.dash(context.Background(), dashAlice, "PUT", "/blocks/p", bars)
	if code != 200 || a.Blocks[1].W != 4 || a.Blocks[1].H != 3 {
		t.Errorf("bars on a pattern: %d %s", code, body)
	}
}

func TestDashboardRecordedBlocksAreNotCheckedAgain(t *testing.T) {
	r := newRig(t)
	// A block recorded under a retention that the cluster no longer keeps: it stays, and does not block a new block.
	r.putBlock(dashAlice, "old", func() map[string]any {
		b := dashBlock("demo")
		b["form"], b["window"] = "heat", "15d"
		b["measure"] = "topic_rate"
		return b
	}())
	c, _ := r.reg.Get("demo")
	c.Cfg.Retention.Aggregates = time.Hour
	if code := r.putBlock(dashAlice, "new", dashBlock("demo")); code != 200 {
		t.Errorf("new block next to a stale one: %d", code)
	}
	long := dashBlock("demo")
	long["form"], long["window"], long["measure"] = "heat", "15d", "topic_rate"
	if code, _, body := r.dash(context.Background(), dashAlice, "PUT", "/blocks/long", long); code != 400 || !strings.Contains(body, "keeps") {
		t.Errorf("the block written is checked: %d %s", code, body)
	}
}

func TestDashboardRefusalDoesNotNameAnotherCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden\n    sim: small\n")
	if code, body := r.global(dashAlice, "PUT", "/blocks/s", dashBlock("secret")); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	bad := dashBlock("demo")
	bad["reduce"] = "foo"
	if code, body := r.global(dashAlice, "PUT", "/blocks/d", bad); code != 400 || strings.Contains(body, "secret") {
		t.Errorf("%d %s", code, body)
	}
}

func TestDashboardOfAClusterNotStarted(t *testing.T) {
	r := newRig(t)
	r.putBlock(dashAlice, "b1", dashBlock("demo"))
	r.c.coll = nil
	if code, a, _ := r.dash(context.Background(), dashAlice, "GET", "", nil); code != 200 || a.ids() != "b1" {
		t.Errorf("read: %d %s", code, a.ids())
	}
	if code := r.putBlock(dashAlice, "b2", dashBlock("demo")); code != 200 {
		t.Errorf("write: %d", code)
	}
}

func TestDashboardClusterStateKeepsVisibleLines(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden Name\n    sim: small\n")
	block := map[string]any{"form": "cluster_state", "clusters": []string{"demo", "secret"}, "object": "cluster",
		"selection": map[string]any{"mode": "names", "names": []string{}}, "reduce": "each", "window": "now"}
	if code, body := r.global(dashAlice, "PUT", "/blocks/cs", block); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	alice := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	code, raw := r.global(alice, "GET", "", nil)
	var v struct {
		Blocks []map[string]any `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil || code != 200 || len(v.Blocks) != 1 {
		t.Fatalf("view: %d %s", code, raw)
	}
	if v.Blocks[0]["inaccessible"] != nil || fmt.Sprint(v.Blocks[0]["clusters"]) != "[demo]" {
		t.Errorf("block: %v", v.Blocks[0])
	}
	if strings.Contains(raw, "secret") || strings.Contains(raw, "Hidden Name") {
		t.Errorf("the view leaks: %s", raw)
	}
	code, raw = r.global(alice, "GET", "/blocks/cs/data", nil)
	var d struct {
		Clusters []json.RawMessage `json:"clusters"`
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil || code != 200 || len(d.Clusters) != 2 {
		t.Fatalf("data: %d %s", code, raw)
	}
	if !strings.Contains(string(d.Clusters[0]), `"item"`) || string(d.Clusters[1]) != `{"inaccessible":true}` {
		t.Errorf("lines: %s %s", d.Clusters[0], d.Clusters[1])
	}
	if strings.Contains(raw, "secret") || strings.Contains(raw, "Hidden Name") {
		t.Errorf("the data leaks: %s", raw)
	}
	blind := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"demo": auth.RoleNone, "secret": auth.RoleNone}}
	_, raw = r.global(blind, "GET", "", nil)
	if err := json.Unmarshal([]byte(raw), &v); err != nil || len(v.Blocks) != 1 || v.Blocks[0]["inaccessible"] != true {
		t.Errorf("all hidden view: %s", raw)
	}
	if code, _ := r.global(blind, "GET", "/blocks/cs/data", nil); code != 404 {
		t.Errorf("all hidden data: %d", code)
	}
}

func TestDashboardClusterStateRewriteKeepsHiddenClusters(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden Name\n    sim: small\n")
	block := func(title string, clusters ...string) map[string]any {
		return map[string]any{"form": "cluster_state", "title": title, "clusters": clusters, "object": "cluster",
			"selection": map[string]any{"mode": "names", "names": []string{}}, "reduce": "each", "window": "now"}
	}
	if code, body := r.global(dashAlice, "PUT", "/blocks/cs", block("first", "demo", "secret")); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	alice := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	if code, body := r.global(alice, "PUT", "/blocks/cs", block("second", "demo")); code != 200 {
		t.Fatalf("rewrite: %d %s", code, body)
	}
	_, raw := r.global(dashAlice, "GET", "", nil)
	var v struct {
		Blocks []struct {
			Title    string
			Clusters []string
		} `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil || len(v.Blocks) != 1 {
		t.Fatalf("stored: %v %s", err, raw)
	}
	if v.Blocks[0].Title != "second" || fmt.Sprint(v.Blocks[0].Clusters) != "[demo secret]" {
		t.Errorf("stored block: %+v", v.Blocks[0])
	}
	_, raw = r.global(alice, "GET", "", nil)
	if strings.Contains(raw, "secret") || strings.Contains(raw, "Hidden Name") {
		t.Errorf("the view leaks: %s", raw)
	}
}

func TestDashboardAgentMeasureOnAClusterNotStarted(t *testing.T) {
	r := newRig(t)
	r.c.coll = nil
	b := map[string]any{"form": "bars", "clusters": []string{"demo"}, "object": "broker",
		"selection": map[string]any{"mode": "all"}, "measure": "broker_disk", "reduce": "each", "window": "now"}
	if code, _, body := r.dash(context.Background(), dashAlice, "PUT", "/blocks/b1", b); code == 500 {
		t.Errorf("write: %d %s", code, body)
	}
	if code, _, raw := r.draft(dashAlice, dashPath, b); code != 200 {
		t.Errorf("draft: %d %s", code, raw)
	}
}
