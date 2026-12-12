package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// linkedAPI answers the list of the open alerts with a root and an alert linked to it, and the history with an episode that was linked.
type linkedAPI struct{}

func (linkedAPI) Call(_ context.Context, _ auth.User, _, target string, _ any) (int, []byte, error) {
	var v any
	ep := func(id int, alert, kind string) map[string]any {
		return map[string]any{"id": id, "ref": "a-x", "cluster": "prod", "alert": alert, "kind": kind, "severity": "warn", "opened": 1_790_000_000_000, "status": "not_seen"}
	}
	switch {
	case strings.HasPrefix(target, "/api/v1/alerts/history"):
		h := ep(31, "growing_lag", "growing_lag")
		h["root"], h["root_touch"], h["root_of"] = 30, 2, 3
		v = map[string]any{"episodes": []any{h, ep(32, "disk_full:x", "disk_full")}}
	case strings.HasPrefix(target, "/api/v1/alerts"):
		root := map[string]any{"cluster": "prod", "id": "rack_lost:dc-b", "kind": "rack_lost", "subject": "dc-b", "total": 1, "episode": ep(30, "rack_lost:dc-b", "rack_lost"),
			"linked": []any{map[string]any{"alert": "growing_lag", "episode": 31, "kind": "growing_lag", "touch": 2, "of": 3, "held": []string{"webhook"}, "taken": true}}}
		lag := map[string]any{"cluster": "prod", "id": "growing_lag", "kind": "growing_lag", "total": 3, "episode": ep(31, "growing_lag", "growing_lag"),
			"link": map[string]any{"root": "rack_lost:dc-b", "root_episode": 30, "root_kind": "rack_lost", "root_subject": "dc-b", "touch": 2, "of": 3, "held": []string{"webhook"}, "ended": false}}
		v = map[string]any{"items": []any{root, lag, map[string]any{"cluster": "prod", "id": "disk_full:x", "kind": "disk_full", "total": 1, "episode": ep(32, "disk_full:x", "disk_full")}}}
	default:
		return 404, []byte(`{}`), nil
	}
	b, _ := json.Marshal(v)
	return 200, b, nil
}

// The tool says what an alert coincides with and what coincides with a root, and nothing for an alert with no link.
func TestAlertsToolSaysTheLinks(t *testing.T) {
	cat := New(linkedAPI{})
	for _, args := range []string{`{}`, `{"state":"all"}`} {
		out, err := cat.Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "alerts", json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		var ans struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(out, &ans); err != nil {
			t.Fatal(err)
		}
		// The items say a coincidence, never a cause (the note says that the tool does not say it).
		raw, _ := json.Marshal(ans.Items)
		if low := strings.ToLower(string(raw)); strings.Contains(low, "cause") || !strings.Contains(low, "linked_to") {
			t.Errorf("a cause is said, or no link: %s", raw)
		}
		if !strings.Contains(string(out), "does not say that the root causes it") {
			t.Errorf("the note does not say that a link is no cause: %s", out)
		}
		by := map[string]map[string]any{}
		for _, a := range ans.Items {
			by[a["kind"].(string)] = a
		}
		lt, _ := by["growing_lag"]["linked_to"].(map[string]any)
		if lt["root"] != "a-30" || lt["objects_touching_the_root"] != "2 of 3" {
			t.Errorf("%s: linked_to %v", args, lt)
		}
		if _, ok := by["disk_full"]["linked_to"]; ok {
			t.Error("an alert with no link says one")
		}
		if args == `{}` {
			la, _ := by["rack_lost"]["linked_alerts"].([]any)
			if len(la) != 1 || la[0].(map[string]any)["id"] != "a-31" || la[0].(map[string]any)["taken"] != true {
				t.Errorf("linked_alerts: %v", by["rack_lost"]["linked_alerts"])
			}
			if h, _ := lt["start_not_sent_to"].([]any); len(h) != 1 || h[0] != "webhook" {
				t.Errorf("held: %v", lt)
			}
		}
	}
}
