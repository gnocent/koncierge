package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// channelsAPI answers the list of the alerts with two channels, one of them failing, and two alerts that the
// webhook will repeat.
type channelsAPI struct{ calls []string }

func (s *channelsAPI) Call(_ context.Context, _ auth.User, method, target string, _ any) (int, []byte, error) {
	s.calls = append(s.calls, method+" "+target)
	ep := func(next int64) map[string]any {
		return map[string]any{"id": 1, "ref": "a-1", "cluster": "prod", "status": "seen",
			"deliveries": []map[string]any{{"channel": "webhook", "first": 1, "reminders": 1, "next_reminder": next}}}
	}
	b, _ := json.Marshal(map[string]any{
		"items":           []map[string]any{{"cluster": "prod", "episode": ep(1_790_000_900_000)}, {"cluster": "prod", "episode": ep(1_790_000_300_000)}, {"cluster": "prod"}},
		"min_duration_ms": 120_000,
		"public_url":      "https://k.local",
		"channel_settings": []map[string]any{
			{"channel": "webhook", "kind": "webhook", "destination": "hooks.example.local:8443", "min_severity": "severe", "reminder_ms": 900_000,
				"days": []map[string]any{{"sent": 0, "failing": false}, {"sent": 3, "failing": false}, {"sent": 0, "failing": false}, {"sent": 12, "failing": false}, {"sent": 1, "failing": false}, {"sent": 0, "failing": true}, {"sent": 5, "failing": true}}},
			{"channel": "team:Paiements Europe:mail", "kind": "mail", "team": "Paiements Europe", "destination": "a@x", "min_severity": "info", "reminder_ms": 0,
				"failing": map[string]any{"since": 1_790_000_100_000, "reason": "unreachable", "not_reached": 2}},
		},
	})
	return 200, b, nil
}

// The tool reads the settings of the channels, their failures and their next reminder, and nothing else than
// a GET goes to the API.
func TestAlertChannelsTool(t *testing.T) {
	api := &channelsAPI{}
	out, err := New(api).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "alert_channels", json.RawMessage(`{"cluster":"prod"}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		PublicURL   string `json:"public_url"`
		MinDuration string `json:"min_duration"`
		Channels    []struct {
			Channel       string `json:"channel"`
			Team          string `json:"team"`
			MinSeverity   string `json:"min_severity"`
			ReminderEvery string `json:"reminder_every"`
			NextReminder  string `json:"next_reminder"`
			Failing       *struct {
				Reason     string `json:"reason"`
				NotReached int    `json:"alerts_not_received"`
			} `json:"failing"`
			Days []struct {
				Sent    int  `json:"sent"`
				Failing bool `json:"failing"`
			} `json:"days"`
		} `json:"channels"`
	}
	if err := json.Unmarshal(out, &ans); err != nil || len(ans.Channels) != 2 {
		t.Fatalf("%v %s", err, out)
	}
	w, m := ans.Channels[0], ans.Channels[1]
	if ans.PublicURL != "https://k.local" || ans.MinDuration != "2m0s" || w.MinSeverity != "severe" || w.ReminderEvery != "15m0s" || w.Failing != nil {
		t.Errorf("webhook: %+v", w)
	}
	// The soonest of the two alerts it will repeat.
	if at, err := time.Parse(time.RFC3339, w.NextReminder); err != nil || at.UnixMilli() != 1_790_000_300_000 {
		t.Errorf("next reminder: %q, %v", w.NextReminder, err)
	}
	if m.Team != "Paiements Europe" || m.ReminderEvery != "none" || m.NextReminder != "" || m.Failing == nil || m.Failing.Reason != "unreachable" || m.Failing.NotReached != 2 {
		t.Errorf("team mail: %+v", m)
	}
	// The 7 days of the API, in its order and under its names; a channel without days says none.
	sent := []int{}
	for _, d := range w.Days {
		sent = append(sent, d.Sent)
	}
	if len(w.Days) != 7 || fmt.Sprint(sent) != "[0 3 0 12 1 0 5]" || w.Days[4].Failing || !w.Days[5].Failing || !w.Days[6].Failing || len(m.Days) != 0 {
		t.Errorf("days: %+v / %+v", w.Days, m.Days)
	}
	if len(api.calls) != 1 || api.calls[0] != "GET /api/v1/alerts?cluster=prod" {
		t.Errorf("calls: %v", api.calls)
	}
}

// The type, the cap and the names of the headers are told; what the API keeps for a super administrator (the paths
// of the secret files, the template) and every value never reach the model.
func TestAlertChannelsToolTypeAndCap(t *testing.T) {
	api := &capAPI{}
	out, err := New(api).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, "alert_channels", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		Channels []struct {
			Type        string   `json:"type"`
			MaxPerHour  int      `json:"max_per_hour"`
			HeaderNames []string `json:"header_names"`
			Capped      *struct {
				Alerts int    `json:"alerts"`
				Until  string `json:"until"`
			} `json:"capped"`
		} `json:"channels"`
	}
	if err := json.Unmarshal(out, &ans); err != nil || len(ans.Channels) != 1 {
		t.Fatalf("%v %s", err, out)
	}
	c := ans.Channels[0]
	if c.Type != "teams" || c.MaxPerHour != 20 || len(c.HeaderNames) != 1 || c.HeaderNames[0] != "Authorization" || c.Capped == nil || c.Capped.Alerts != 37 || c.Capped.Until == "" {
		t.Errorf("channel: %+v", c)
	}
	for _, secret := range []string{"/run/secrets/itsm-token", "titre", "header_files", "template\":"} {
		if strings.Contains(string(out), secret) {
			t.Errorf("%q reaches the model: %s", secret, out)
		}
	}
}

// capAPI answers as for a super administrator: with the paths of the files and the template.
type capAPI struct{}

func (capAPI) Call(context.Context, auth.User, string, string, any) (int, []byte, error) {
	b, _ := json.Marshal(map[string]any{
		"items": []any{}, "min_duration_ms": 120_000,
		"channel_settings": []map[string]any{{"channel": "webhook", "kind": "webhook", "destination": "itsm.exemple.local", "min_severity": "warn", "reminder_ms": 0,
			"type": "teams", "max_per_hour": 20, "header_names": []string{"Authorization"}, "header_files": map[string]string{"Authorization": "/run/secrets/itsm-token"},
			"template": `{"titre": "{{.Titre}}"}`, "capped": map[string]any{"n": 37, "until": 1_790_003_600_000}}},
	})
	return 200, b, nil
}

// outgoingAPI answers what left by the channels, and the alerts with their delay.
type outgoingAPI struct{}

func (outgoingAPI) Call(_ context.Context, _ auth.User, _, path string, _ any) (int, []byte, error) {
	switch {
	case strings.HasPrefix(path, "/api/v1/messages/outgoing"):
		return 200, []byte(`{"channels":[{"id":"webhook","kind":"webhook","state":"ok","alerts":{"severe":2,"warn":1,"info":0},"undelivered":{"waiting":1,"given_up":3},` +
			`"refused":0,"unsure":1,"lost":2,"failing":{"since":1790000000000,"reason":"status","max":8,"message":{"cluster":"a","kind":"approval","title":"Refused by bob: topic.delete orders","approval":{"id":3,"state":"refused","kind":"topic.delete","target":"orders"}}},"last_trial":{"at":1790000000000,"ok":false,"reason":"timeout","duration_ms":10000},"last_title":"topic_offline orders"}],` +
			`"messages":[{"cluster":"a","kind":"approval","title":"Refused by bob: topic.delete orders","channel":"webhook","at":1790000000000,"error":"status","tries":1}],"messages_partial":true,` +
			`"rung":{"severe":{"n":2},"warn":{"n":1},"info":{"n":0}},"scope":{"clusters":1,"all":false},"counted_since":0,"total":{"sent":0,"waiting":2,"failed":0,"unsure":0,"alerts_waiting":1}}`), nil
	case strings.HasPrefix(path, "/api/v1/alerts"):
		return 200, []byte(`{"items":[],"channel_settings":[],"delay":{"hold_ms":120000,"watch_ms":30000,"send_ms":5000,"rule":"disks-full"}}`), nil
	}
	return 200, []byte(`{"items":[]}`), nil
}

// The last trial of a channel, what it counts and how much of the estate that speaks of reach the model, and so does
// the delay of the alerts.
func TestChannelsToolSaysTheLastTrial(t *testing.T) {
	for tool, wants := range map[string][]string{
		"message_sends": {`"last_trial":{"at":1790000000000,"ok":false,"reason":"timeout","duration_ms":10000}`, `"undelivered":{"waiting":1,"given_up":3}`,
			`"alerts":{"severe":2,"warn":1,"info":0}`, `"unsure":1`, `"lost":2`,
			`"message":{"cluster":"a","kind":"approval","title":"Refused by bob: topic.delete orders","approval":{"id":3,"state":"refused","kind":"topic.delete","target":"orders"}}`, `"messages":[{"cluster":"a","kind":"approval"`, `"messages_partial":true`, `"rung":{"severe":{"n":2}`, `"scope":{"clusters":1,"all":false}`},
		"alert_channels": {`"delay":{"hold_ms":120000,"watch_ms":30000,"send_ms":5000,"rule":"disks-full"}`},
	} {
		out, err := New(outgoingAPI{}).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, tool, json.RawMessage(`{}`))
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		for _, want := range wants {
			if !strings.Contains(string(out), want) {
				t.Errorf("%s: no %s in %s", tool, want, out)
			}
		}
	}
}

// What the screen says of a channel beyond its counts reaches the model: the last title, the alerts that wait once
// each, the rule that makes the delay, and that a cap holds what passes it.
func TestChannelsToolSaysWhatTheScreenSays(t *testing.T) {
	for tool, wants := range map[string][]string{
		"message_sends":  {`"last_title":"topic_offline orders"`, `"alerts_waiting":1`},
		"alert_channels": {`"rule":"disks-full"`, `max_per_hour: what passes it waits for the end of the hour`},
	} {
		out, err := New(outgoingAPI{}).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, tool, json.RawMessage(`{}`))
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		for _, want := range wants {
			if !strings.Contains(string(out), want) {
				t.Errorf("%s: no %s in %s", tool, want, out)
			}
		}
	}
}
