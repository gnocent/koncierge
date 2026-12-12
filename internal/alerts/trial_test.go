package alerts

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
)

func trialEngine(t *testing.T, cfg config.Alerts) *Engine {
	t.Helper()
	r := newRig(t)
	return New(cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestTrialOfAWebhook(t *testing.T) {
	var got Notification
	code := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		got = Notification{}
		if strings.Contains(string(b), `"phase":"trial"`) {
			got.Phase = PhaseTrial
		}
		w.WriteHeader(code)
	}))
	defer srv.Close()
	e := trialEngine(t, config.Alerts{Webhook: config.AlertWebhook{URL: srv.URL + "/secret-path"}})
	res, err := e.Try(context.Background(), "webhook")
	if err != nil || !res.OK || res.Reason != "" || got.Phase != PhaseTrial {
		t.Fatalf("%+v %v %+v", res, err, got)
	}
	code = 403
	res, _ = e.Try(context.Background(), "webhook")
	if res.OK || res.Reason != ReasonStatus || res.Detail != "HTTP 403" {
		t.Errorf("403: %+v", res)
	}
	if strings.Contains(res.Detail+res.Reason, "secret-path") || strings.Contains(res.Detail, srv.URL) {
		t.Errorf("the address leaks: %+v", res)
	}
	// Nothing is queued or journaled by the engine.
	if n := outboxCount(t, e); n != 0 {
		t.Errorf("%d in the outbox", n)
	}
	if _, err := e.Try(context.Background(), "mail"); err != ErrUnknownChannel {
		t.Errorf("unknown: %v", err)
	}
}

func outboxCount(t *testing.T, e *Engine) int {
	t.Helper()
	var n int
	if err := e.st.Meta.QueryRow(`SELECT count(*) FROM alert_outbox`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTrialClosedPortAndTimeout(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	e := trialEngine(t, config.Alerts{Webhook: config.AlertWebhook{URL: "http://" + addr + "/x"}})
	res, _ := e.Try(context.Background(), "webhook")
	if res.OK || res.Reason != ReasonRefused || strings.Contains(res.Detail, addr) {
		t.Errorf("refused: %+v", res)
	}

	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)
	e = trialEngine(t, config.Alerts{Webhook: config.AlertWebhook{URL: srv.URL}})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if res, _ := e.Try(ctx, "webhook"); res.OK || res.Reason != ReasonTimeout {
		t.Errorf("timeout: %+v", res)
	}
}

// A relay that offers no STARTTLS takes the mail as it is, unless a password would go in clear text.
func TestTrialOfAMailRelayWithoutSTARTTLS(t *testing.T) {
	mail := make(chan string, 4)
	ln, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skipf("no second loopback address: %v", err)
	}
	defer ln.Close()
	go serveSMTP(ln, mail)
	base := config.AlertMail{Addr: ln.Addr().String(), From: "k@example", To: []string{"oncall@example"}}
	e := trialEngine(t, config.Alerts{Mail: base})
	if res, _ := e.Try(context.Background(), "mail"); !res.OK {
		t.Errorf("a relay without STARTTLS: %+v", res)
	}
	select {
	case m := <-mail:
		if !strings.Contains(m, "test message") {
			t.Errorf("the mail does not say it is a trial:\n%s", m)
		}
	case <-time.After(5 * time.Second):
		t.Error("no mail")
	}
	base.Username, base.Password = "koncierge", "secret"
	e = trialEngine(t, config.Alerts{Mail: base})
	res, _ := e.Try(context.Background(), "mail")
	if res.OK || res.Reason != ReasonConfig || strings.Contains(res.Detail, ln.Addr().String()) {
		t.Errorf("a password in clear text: %+v", res)
	}
}
