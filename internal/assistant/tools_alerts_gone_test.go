package assistant

import (
	"context"
	"encoding/json"
	"testing"

	"koncierge/internal/auth"
)

// closingAPI answers one alert whose problem is gone and that is not closed yet.
type closingAPI struct{}

func (closingAPI) Call(context.Context, auth.User, string, string, any) (int, []byte, error) {
	b, _ := json.Marshal(map[string]any{"items": []map[string]any{{"cluster": "prod", "id": "x", "kind": "disk_full", "severity": "warn", "total": 1,
		"gone":    1_790_000_300_000,
		"episode": map[string]any{"id": 1, "ref": "a-1", "cluster": "prod", "alert": "x", "kind": "disk_full", "severity": "warn", "opened": 1_790_000_000_000, "status": "not_seen"}}}})
	return 200, b, nil
}

func TestAlertsToolSaysAnAlertIsGone(t *testing.T) {
	out, err := New(closingAPI{}).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "alerts", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Items []struct {
			Gone string `json:"gone"`
		} `json:"items"`
	}
	if err := json.Unmarshal(out, &ans); err != nil {
		t.Fatal(err)
	}
	if len(ans.Items) != 1 || ans.Items[0].Gone == "" {
		t.Errorf("gone not said: %s", out)
	}
}
