package assistant

import (
	"context"
	"encoding/json"
	"koncierge/internal/auth"
	"koncierge/internal/store"
	"strconv"
	"strings"
	"testing"
)

// addApproval keeps a request of the bench with the preview it was asked with.
func (b *bench) addApproval(author, state string) store.Approval {
	b.t.Helper()
	ctx := context.Background()
	a, err := b.st.AddApproval(ctx, store.Approval{Cluster: "atelier", Kind: "topic.config", Target: "orders", Author: author, Reason: "retention for the audit",
		Request: json.RawMessage(`{"kind":"topic.config","topic":"orders"}`), Preview: json.RawMessage(`{"fingerprint":"kept-1","blockers":[]}`)})
	if err != nil {
		b.t.Fatal(err)
	}
	if state != store.ApprovalPending {
		if ok, err := b.st.DecideApproval(ctx, a.ID, state, "dave", "no", ""); err != nil || !ok {
			b.t.Fatalf("decide: %v %v", ok, err)
		}
	}
	return a
}

// The list is by state (pending by default), with the counts of every state, and a request comes with the preview kept.
func TestApprovalsToolListsByStateAndGivesTheKeptPreview(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	waiting := b.addApproval("carol", store.ApprovalPending)
	refused := b.addApproval("carol", store.ApprovalRefused)

	items := func(out map[string]any) []int64 {
		var ids []int64
		for _, it := range out["items"].([]any) {
			ids = append(ids, int64(it.(map[string]any)["id"].(float64)))
		}
		return ids
	}
	out := b.run("approvals", `{"cluster":"atelier"}`)
	if ids := items(out); len(ids) != 1 || ids[0] != waiting.ID || out["state"] != "pending" {
		t.Fatalf("pending by default: %v", out)
	}
	if c, _ := out["counts"].(map[string]any); c["pending"] != float64(1) || c["refused"] != float64(1) {
		t.Fatalf("counts: %v", out["counts"])
	}
	if st, _ := out["stats"].(map[string]any); st["decided"] != float64(1) || st["days"] != float64(7) {
		t.Fatalf("stats: %v", out["stats"])
	}
	if it := out["items"].([]any)[0].(map[string]any); it["preview"] != nil {
		t.Fatalf("the list carries no preview: %v", it)
	}
	if ids := items(b.run("approvals", `{"cluster":"atelier","state":"refused"}`)); len(ids) != 1 || ids[0] != refused.ID {
		t.Fatalf("refused: %v", ids)
	}
	if ids := items(b.run("approvals", `{"cluster":"atelier","state":"all"}`)); len(ids) != 2 {
		t.Fatalf("all: %v", ids)
	}

	// A request that waits: the preview kept, and nothing of now.
	one := b.run("approvals", `{"cluster":"atelier","request":`+strconv.FormatInt(waiting.ID, 10)+`}`)
	if p, _ := one["preview"].(map[string]any); p["fingerprint"] != "kept-1" {
		t.Fatalf("preview kept: %v", one["preview"])
	}
	for _, k := range []string{"preview_now", "can_approve", "plan_moved"} {
		if _, has := one[k]; has {
			t.Fatalf("%s is the preview of now: %v", k, one)
		}
	}
	if one["link"] != "/c/atelier/approvals?approval="+strconv.FormatInt(waiting.ID, 10) {
		t.Fatalf("link %v", one["link"])
	}

	// An unknown request, a bad state and a bad number are said.
	for args, want := range map[string]string{
		`{"cluster":"atelier","request":999}`:     "unknown request",
		`{"cluster":"atelier","state":"someday"}`: "state is one of",
		`{"cluster":"atelier","request":"x"}`:     "request must be",
		`{"cluster":"atelier","request":0}`:       "request must be",
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "approvals", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}

// Whoever does not read the requests on the route does not read them by the tool: the same refusal.
func TestApprovalsToolRefusesWhoDoesNotOperate(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	a := b.addApproval("carol", store.ApprovalPending)
	bob := auth.User{Name: "bob", Role: auth.RoleReader}
	for _, args := range []string{`{"cluster":"atelier"}`, `{"cluster":"atelier","request":` + strconv.FormatInt(a.ID, 10) + `}`} {
		if _, err := b.cat.Run(context.Background(), b.env(bob), "approvals", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "operator role required") {
			t.Errorf("%s: %v", args, err)
		}
	}
}

// The tool reads and decides nothing: no kind of action, no body, only the cluster, a state and a number.
func TestApprovalsToolTakesNoActionBody(t *testing.T) {
	for _, tool := range New(nil).Tools() {
		if tool.Name != "approvals" {
			continue
		}
		props, _ := tool.Params["properties"].(map[string]any)
		if len(props) != 3 {
			t.Fatalf("parameters: %v", props)
		}
		for _, k := range []string{"cluster", "state", "request"} {
			if _, ok := props[k]; !ok {
				t.Errorf("missing %s", k)
			}
		}
		raw, _ := json.Marshal(tool.Params)
		for _, bad := range []string{`"kind"`, `"body"`, `"decision"`, `"approve"`} {
			if strings.Contains(string(raw), bad) {
				t.Errorf("schema has %s: %s", bad, raw)
			}
		}
		return
	}
	t.Fatal("no tool approvals")
}

// askedOf records the target of every call that a tool makes to the API.
type askedOf struct {
	Caller
	targets *[]string
}

func (a askedOf) Call(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error) {
	*a.targets = append(*a.targets, method+" "+target)
	return a.Caller.Call(ctx, u, method, target, body)
}

// A request is read as it is kept (stored=1: the route works out nothing of now, so the cluster is not asked), and what the kept
// preview of a message to produce has of its content (the digest of the value, a key, a header) is not given.
func TestApprovalsToolReadsTheRequestAsKept(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	ctx := context.Background()
	a, err := b.st.AddApproval(ctx, store.Approval{Cluster: "atelier", Kind: "message.produce", Target: "orders", Author: "carol", Reason: "replay",
		Request: json.RawMessage(`{"kind":"message.produce","topic":"orders"}`),
		Preview: json.RawMessage(`{"fingerprint":"kept-2","after":{"count":1,"messages":[{"index":0,"size":12,"key_size":5,"sha256":"zz-digest","key":"cus-1","value":"v","headers":{"h":"x"},"content":{"key":"cus-1"}}]}}`)})
	if err != nil {
		t.Fatal(err)
	}
	var targets []string
	cat := New(askedOf{b.srv, &targets})
	out, err := cat.Run(ctx, b.env(operator), "approvals", json.RawMessage(`{"cluster":"atelier","request":`+strconv.FormatInt(a.ID, 10)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || !strings.HasSuffix(targets[0], "/approvals/"+strconv.FormatInt(a.ID, 10)+"?stored=1") {
		t.Fatalf("the route is called with stored=1: %v", targets)
	}
	for _, leak := range []string{"zz-digest", "cus-1", `"headers"`, `"content"`, `"value"`} {
		if strings.Contains(string(out), leak) {
			t.Errorf("%s in the preview given: %s", leak, out)
		}
	}
	for _, kept := range []string{`"fingerprint"`, `"key_size":5`, `"size":12`} {
		if !strings.Contains(string(out), kept) {
			t.Errorf("%s is not in the preview given: %s", kept, out)
		}
	}
}

// The preview of a setting of configuration says the name and the value of the setting (`key`, `value`): they are not a message's content.
func TestApprovalsToolKeepsTheKeyOfAConfigurationRequest(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	ctx := context.Background()
	a, err := b.st.AddApproval(ctx, store.Approval{Cluster: "atelier", Kind: "topic.config", Target: "orders", Author: "carol", Reason: "retention",
		Request: json.RawMessage(`{"kind":"topic.config","topic":"orders"}`),
		Preview: json.RawMessage(`{"fingerprint":"kept-3","before":{"key":"retention.ms","value":"1000"},"after":{"key":"retention.ms","value":"2000"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	cat := New(b.srv)
	out, err := cat.Run(ctx, b.env(operator), "approvals", json.RawMessage(`{"cluster":"atelier","request":`+strconv.FormatInt(a.ID, 10)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{`"key":"retention.ms"`, `"value":"1000"`, `"value":"2000"`} {
		if !strings.Contains(string(out), kept) {
			t.Errorf("%s is not in the preview given: %s", kept, out)
		}
	}
}
