package assistant

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// cutHistoryAPI answers the second page of a cut history: an episode that closed after the end of what it reads.
type cutHistoryAPI struct{ target string }

func (s *cutHistoryAPI) Call(_ context.Context, _ auth.User, _, target string, _ any) (int, []byte, error) {
	if !strings.HasPrefix(target, "/api/v1/alerts/history") {
		return 404, []byte(`{}`), nil
	}
	s.target = target
	b, _ := json.Marshal(map[string]any{"episodes": []map[string]any{{"id": 1, "ref": "a-1", "cluster": "prod", "alert": "x", "kind": "disk_full",
		"severity": "warn", "opened": 1_790_000_000_000, "closed": 1_790_000_600_000, "status": "closed", "items": []string{"1"}, "total": 1}}})
	return 200, b, nil
}

func TestAlertsToolReadsTheRestAsOfTheFirstPage(t *testing.T) {
	api := &cutHistoryAPI{}
	out, err := New(api).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "alerts", json.RawMessage(
		`{"cluster":"prod","state":"closed","since":"1789900000000","until":"1790000100000","judged_at":"1790001000000"}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans map[string]any
	if err := json.Unmarshal(out, &ans); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(api.target)
	if err != nil || u.Query().Get("to") != "1790000100000" || u.Query().Get("judged_at") != "1790001000000" {
		t.Errorf("asked: %s", api.target)
	}
	if items, _ := ans["items"].([]any); len(items) != 1 || items[0].(map[string]any)["status"] != "closed" {
		t.Errorf("the closed one is gone: %s", out)
	}
}
