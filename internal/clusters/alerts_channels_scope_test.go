package clusters

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
)

// The failure of a channel counts the alerts of the cluster asked for, and of the clusters the caller may
// see: not those of a cluster she has no role on, nor those of another cluster than the one named.
func TestChannelFailureCountsWhatTheCallerMaySee(t *testing.T) {
	r, ids := alertRoleRig(t) // alice operates a, reads b, has nothing on c
	r.reg.SetAlerts(alerts.New(config.Alerts{Webhook: config.AlertWebhook{URL: "https://hooks.example.local/x"}}, r.st, r.clk,
		slog.New(slog.NewTextHandler(io.Discard, nil))))
	for _, c := range []string{"a", "b", "c"} { // the webhook never received any of them
		if err := r.st.RecordDelivery(t.Context(), ids[c], "webhook", r.clk.Now().UnixMilli(), "unreachable"); err != nil {
			t.Fatal(err)
		}
	}
	alice := r.must("alice", ldaptest.AlicePassword)
	notReached := func(path string) int {
		t.Helper()
		status, body := alice.do("GET", path, nil)
		if status != 200 {
			t.Fatalf("%s: %d %s", path, status, body)
		}
		var got struct {
			ChannelSettings []struct {
				Failing *struct {
					NotReached int `json:"not_reached"`
				} `json:"failing"`
			} `json:"channel_settings"`
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil || len(got.ChannelSettings) != 1 || got.ChannelSettings[0].Failing == nil {
			t.Fatalf("%s: %v %s", path, err, body)
		}
		return got.ChannelSettings[0].Failing.NotReached
	}
	if n := notReached("/api/v1/alerts"); n != 2 {
		t.Errorf("all the clusters she sees: %d, want 2 (a and b, not c)", n)
	}
	if n := notReached("/api/v1/alerts?cluster=a"); n != 1 {
		t.Errorf("the cluster asked for: %d, want 1", n)
	}
}
