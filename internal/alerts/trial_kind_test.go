package alerts

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The trial of a channel is sent in the form of its type, and its answer holds no value of a header.
func TestTrialIsSentInTheFormOfTheChannel(t *testing.T) {
	got := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		got <- string(b)
	}))
	defer srv.Close()
	e := trialEngine(t, config.Alerts{Webhook: config.AlertWebhook{URL: srv.URL, Headers: map[string]string{"Authorization": "s3cret-value"}}})
	e.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", Type: "mattermost"}}})
	res, _ := e.Try(context.Background(), "webhook")
	if !res.OK || !strings.HasPrefix(<-got, `{"text":"Koncierge: test message`) {
		t.Fatalf("mattermost trial: %+v", res)
	}
	e.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", Type: "template", Template: `{"t": "{{.Titre}}", "g": "{{.Gravite}}"}`}}})
	res, _ = e.Try(context.Background(), "webhook")
	if b := <-got; !res.OK || !strings.HasPrefix(b, `{"t": "Koncierge: test message`) || !strings.HasSuffix(b, `"g": "info"}`) {
		t.Errorf("template trial: %+v %s", res, b)
	}
	if strings.Contains(res.Detail, "s3cret-value") || strings.Contains(res.Detail, srv.URL) {
		t.Errorf("detail: %q", res.Detail)
	}
}
