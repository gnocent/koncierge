package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"koncierge/internal/config"
)

// The generic form is what the webhook has always sent, byte for byte.
func TestTheGenericBodyIsWhatTheWebhookAlwaysSent(t *testing.T) {
	n := sampleStart()
	want, _ := json.Marshal(struct {
		Notification
		Text string `json:"text"`
	}{n, n.Text()})
	for _, kind := range []string{"generic", "", "unknown"} {
		got, err := webhookBody(kind, n)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%q: %s (%v)", kind, got, err)
		}
	}
}

// A channel sends the form it is set to, read at each send: a change is in force at once.
func TestAChannelSendsTheFormItIsSetTo(t *testing.T) {
	var mu sync.Mutex
	var last []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		mu.Lock()
		last = b
		mu.Unlock()
	}))
	defer srv.Close()
	r := newRig(t)
	tm := payments
	tm.Webhook.URL = srv.URL
	r.e.SetTeams([]config.Team{tm})
	ch := TeamChannel(tm.Name, ChannelWebhook)
	try := func() map[string]any {
		if res, err := r.e.Try(context.Background(), ch); err != nil || !res.OK {
			t.Fatalf("try: %+v %v", res, err)
		}
		mu.Lock()
		defer mu.Unlock()
		var m map[string]any
		if err := json.Unmarshal(last, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := try(); m["phase"] != "trial" {
		t.Errorf("generic: %v", m)
	}
	r.e.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: ch, Type: "mattermost"}}})
	if m := try(); len(m) != 1 || m["text"] == nil {
		t.Errorf("mattermost: %v", m)
	}
	r.e.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: ch, Type: "teams"}}})
	if m := try(); m["type"] != "message" {
		t.Errorf("teams: %v", m)
	}
}
