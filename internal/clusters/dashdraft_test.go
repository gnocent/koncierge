package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/dashboard"
	"koncierge/internal/store"
)

type draftReply struct {
	Verdicts []struct {
		Form    string   `json:"form"`
		OK      bool     `json:"ok"`
		Reduces []string `json:"reduces"`
		Code    string   `json:"code"`
	} `json:"verdicts"`
	Count     int      `json:"count"`
	Refuse    string   `json:"refuse"`
	Shortened []string `json:"shortened"`
	Block     *struct {
		ID           string `json:"id"`
		Col, Row     int
		W, H         int
		Form, Window string
	} `json:"block"`
	Cells []struct {
		ID       string `json:"id"`
		Col, Row int
		W, H     int
	} `json:"cells"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code, Message string
	} `json:"error"`
}

func (a draftReply) verdict(form string) (ok bool, code string) {
	for _, v := range a.Verdicts {
		if v.Form == form {
			return v.OK, v.Code
		}
	}
	return false, "missing"
}

func (r *rig) draft(u auth.User, base string, body map[string]any) (int, draftReply, string) {
	r.t.Helper()
	code, raw, err := r.server.Call(context.Background(), u, "POST", base+"/draft", body)
	if err != nil {
		r.t.Fatal(err)
	}
	var a draftReply
	if code == 200 {
		if err := json.Unmarshal(raw, &a); err != nil {
			r.t.Fatalf("%v: %s", err, raw)
		}
	}
	return code, a, string(raw)
}

func (r *rig) nothingStored() {
	r.t.Helper()
	if _, err := r.server.Store().CurrentDashboard(context.Background(), "alice", "demo"); err != store.ErrNotFound {
		r.t.Errorf("a board is stored: %v", err)
	}
	if sc, err := r.server.Store().DashboardScopes(context.Background(), "alice"); err != nil || len(sc) != 0 {
		r.t.Errorf("scopes: %v %v", sc, err)
	}
}

func TestDraftAnswersWithoutWritingAnything(t *testing.T) {
	r := newRig(t)
	r.run(4)
	b := dashBlock("demo")
	b["id"] = "n1"
	code, a, raw := r.draft(dashAlice, dashPath, b)
	if code != 200 || a.Error != nil || a.Count != 3 || a.Block == nil || a.Block.W == 0 || len(a.Cells) != 1 || a.Data == nil {
		t.Fatalf("%d %s", code, raw)
	}
	if ok, c := a.verdict("bars"); !ok || c != "" {
		t.Errorf("bars: %v %q", ok, c)
	}
	if ok, c := a.verdict("treemap"); ok || c == "" || len(a.Verdicts) != len(dashboard.Forms) {
		t.Errorf("treemap: %v %q (%d verdicts)", ok, c, len(a.Verdicts))
	}
	r.nothingStored()
}

func TestDraftRefusedBlockKeepsItsVerdicts(t *testing.T) {
	r := newRig(t)
	r.run(4)
	b := dashBlock("demo")
	b["id"] = "n1"
	b["form"] = "topology" // an object it does not take
	code, a, raw := r.draft(dashAlice, dashPath, b)
	if code != 200 || a.Error == nil || a.Error.Code == "" || a.Count == 0 || a.Block != nil || a.Cells != nil || a.Data != nil || len(a.Verdicts) != len(dashboard.Forms) {
		t.Fatalf("%d %s", code, raw)
	}
	if ok, _ := a.verdict("bars"); !ok {
		t.Errorf("bars should be admitted: %s", raw)
	}
	r.nothingStored()
}

func TestDraftChecksTheVisibilityBeforeAnyResolution(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden\n    sim: small\n")
	alice := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	b := dashBlock("secret")
	b["id"] = "n1"
	b["selection"] = map[string]any{"mode": "names", "names": []string{"no-such-topic-in-secret"}}
	code, _, raw := r.draft(alice, "/api/v1/dashboard", b)
	if code != 400 {
		t.Fatalf("%d %s", code, raw)
	}
	for _, leak := range []string{"no-such-topic", "(cluster secret)"} {
		if strings.Contains(raw, leak) {
			t.Errorf("the answer leaks %q: %s", leak, raw)
		}
	}
	if code, _, _ := r.draft(alice, "/api/v1/clusters/secret/dashboard", b); code != 404 {
		t.Errorf("a cluster board of a hidden cluster: %d", code)
	}
}

func TestDraftClusterState(t *testing.T) {
	r := newRig(t)
	r.run(4)
	b := map[string]any{"id": "s1", "form": "cluster_state", "clusters": []string{"demo"}, "object": "cluster",
		"selection": map[string]any{"mode": "names", "names": []string{"demo"}}, "reduce": "each", "window": "now"}
	code, a, raw := r.draft(dashAlice, dashPath, b)
	if code != 200 || a.Error != nil || a.Block == nil || a.Block.Form != "cluster_state" || a.Data == nil {
		t.Fatalf("%d %s", code, raw)
	}
	if ok, _ := a.verdict("cluster_state"); !ok {
		t.Errorf("cluster_state: %s", raw)
	}
	r.nothingStored()
}

func TestDraftRefusesAThirteenthBlock(t *testing.T) {
	r := newRig(t)
	r.run(4)
	for i := 0; i < 12; i++ {
		if code := r.putBlock(dashAlice, fmt.Sprintf("b%d", i), dashBlock("demo")); code != 200 {
			t.Fatalf("put %d: %d", i, code)
		}
	}
	b := dashBlock("demo")
	b["id"] = "extra"
	code, a, raw := r.draft(dashAlice, dashPath, b)
	if code != 200 || a.Refuse != "blocks" || a.Cells != nil || a.Shortened != nil || a.Block == nil || a.Data == nil || a.Error != nil {
		t.Fatalf("%d %s", code, raw)
	}
	// An id already on the board is a replacement: it always has its place.
	b["id"] = "b3"
	if code, a, raw = r.draft(dashAlice, dashPath, b); code != 200 || a.Refuse != "" || len(a.Cells) != 12 {
		t.Fatalf("replace: %d %s", code, raw)
	}
}

func TestDraftOfAKnownBlockKeepsItsPlace(t *testing.T) {
	r := newRig(t)
	r.run(4)
	for _, id := range []string{"a", "b"} {
		if code := r.putBlock(dashAlice, id, dashBlock("demo")); code != 200 {
			t.Fatalf("put: %d", code)
		}
	}
	_, before, _ := r.dash(context.Background(), dashAlice, "GET", "", nil)
	var was struct{ Col, Row, W, H int }
	for _, x := range before.Blocks {
		if x.ID == "b" {
			was = struct{ Col, Row, W, H int }{x.Col, x.Row, x.W, x.H}
		}
	}
	b := dashBlock("demo")
	b["id"] = "b"
	b["window"] = "now"
	b["measure"] = "topic_size"
	code, a, raw := r.draft(dashAlice, dashPath, b)
	if code != 200 || a.Block == nil || a.Block.Col != was.Col || a.Block.Row != was.Row || a.Block.W != was.W || a.Block.H != was.H || len(a.Cells) != 2 {
		t.Fatalf("%d %+v %s", code, was, raw)
	}
	_, after, _ := r.dash(context.Background(), dashAlice, "GET", "", nil)
	if after.Version != before.Version {
		t.Errorf("version %d -> %d: the draft wrote", before.Version, after.Version)
	}
}

func TestDraftCountDoesNotLeakAnotherCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden Name\n    sim: small\n")
	r.run(4)
	blind := auth.User{Name: "carol", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	// A cluster the caller does not see, on the board of a cluster they see: no count.
	if code, a, raw := r.draft(blind, dashPath, dashBlock("secret")); code != 200 || a.Count != 0 {
		t.Errorf("hidden cluster: %d count=%d %s", code, a.Count, raw)
	}
	// A cluster they see but outside the scope of the board: no count either.
	if code, a, raw := r.draft(dashAlice, dashPath, dashBlock("secret")); code != 200 || a.Count != 0 {
		t.Errorf("other cluster: %d count=%d %s", code, a.Count, raw)
	}
	if code, a, raw := r.draft(dashAlice, dashPath, dashBlock("demo")); code != 200 || a.Count == 0 {
		t.Errorf("own cluster: %d count=%d %s", code, a.Count, raw)
	}
}

func TestDraftPlatformAccessIsRefused(t *testing.T) {
	r := newRig(t)
	agent := auth.User{Name: "alice", Role: auth.RoleReader, Platform: "agent"}
	if code, _, raw := r.draft(agent, dashPath, dashBlock("demo")); code != 403 {
		t.Errorf("draft: %d %s", code, raw)
	}
}

func TestDraftBareFormIgnoresTheMeasureOfTheBlock(t *testing.T) {
	r := newRig(t)
	r.run(4)
	b := dashBlock("demo")
	b["id"] = "n1"
	b["form"] = "cluster_state" // the block carries a measure the form does not take
	b["object"] = "cluster"
	b["selection"] = map[string]any{"mode": "names", "names": []string{"demo"}}
	b["window"] = "now"
	code, a, raw := r.draft(dashAlice, dashPath, b)
	if code != 200 || a.Error != nil || a.Block == nil || a.Block.Form != "cluster_state" || a.Data == nil || len(a.Cells) != 1 {
		t.Fatalf("%d %s", code, raw)
	}
	r.nothingStored()
}

// Over « now » the partitions draw no measure: the one still chosen in the menu does not refuse them.
func TestDraftPartitionsNowWithAMeasureOverTime(t *testing.T) {
	r := newRig(t)
	r.run(4)
	b := dashBlock("demo")
	b["id"], b["form"], b["object"], b["measure"], b["window"] = "n1", "partitions", "topic", "topic_rate", "now"
	b["selection"] = map[string]any{"mode": "names", "names": []string{"orders"}}
	code, a, raw := r.draft(dashAlice, dashPath, b)
	if code != 200 || a.Error != nil || a.Block == nil || a.Block.Form != "partitions" || a.Data == nil || len(a.Cells) != 1 {
		t.Fatalf("%d %s", code, raw)
	}
	r.nothingStored()
}
