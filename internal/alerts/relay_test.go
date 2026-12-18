package alerts

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
)

// relayServer is a relay that can say no to a recipient (rcpt, a reply line) or lose its answer after the content (cut).
func relayServer(t *testing.T, rcpt string, cut bool) (addr string, got chan string) {
	t.Helper()
	return relayServerQuit(t, rcpt, cut, "221 bye")
}

// relayServerQuit is relayServer with the answer to the goodbye (a failure of it comes after the mail is taken).
func relayServerQuit(t *testing.T, rcpt string, cut bool, quit string) (addr string, got chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				w := func(s string) { fmt.Fprint(c, s+"\r\n") }
				rd := bufio.NewReader(c)
				w("220 test")
				var data strings.Builder
				in := false
				for {
					line, err := rd.ReadString('\n')
					if err != nil {
						return
					}
					switch up := strings.ToUpper(line); {
					case in && line == ".\r\n":
						got <- data.String()
						if cut {
							return
						}
						in = false
						w("250 ok")
					case in:
						data.WriteString(line)
					case strings.HasPrefix(up, "RCPT"):
						w(rcpt)
					case strings.HasPrefix(up, "DATA"):
						in = true
						w("354 go")
					case strings.HasPrefix(up, "QUIT"):
						w(quit)
						return
					default:
						w("250 ok")
					}
				}
			}()
		}
	}()
	return ln.Addr().String(), got
}

func relayEngine(t *testing.T, addr string) *Engine {
	r := newRig(t)
	r.cfg.Webhook = config.AlertWebhook{}
	r.cfg.Mail = config.AlertMail{Addr: addr, From: "k@example", To: []string{"oncall@example"}}
	return New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// The mail of an alert goes through the relay byte for byte as message() makes it.
func TestRelayCarriesTheMailOfAnAlertUnchanged(t *testing.T) {
	addr, got := relayServer(t, "250 ok", false)
	e := relayEngine(t, addr)
	n := Notification{Cluster: "c", Kind: "k", Severity: "warn", Subject: "x\r\nBcc: evil@example", Since: 1700000000000}
	if err := e.sendMail(context.Background(), []string{"a@example", "b@example"}, n); err != nil {
		t.Fatal(err)
	}
	if want := string(message("k@example", []string{"a@example", "b@example"}, n)); <-got != want {
		t.Error("the mail changed on its way")
	}
}

// A refused recipient stops before the content goes; the failure is the answer of the relay.
func TestRelayRefusedRecipientSendsNothing(t *testing.T) {
	addr, got := relayServer(t, "550 no such user", false)
	err := relayEngine(t, addr).relay(context.Background(), []string{"x@example"}, []byte("Subject: s\r\n\r\nb\r\n"))
	var pe *textproto.Error
	if !errors.As(err, &pe) || pe.Code != 550 || errors.As(err, new(lostAnswer)) {
		t.Fatalf("err %v", err)
	}
	select {
	case m := <-got:
		t.Errorf("content sent: %q", m)
	default:
	}
}

// The content went and the answer did not come: the outcome is unknown.
func TestRelayLostAnswerIsUnknown(t *testing.T) {
	addr, got := relayServer(t, "250 ok", true)
	err := relayEngine(t, addr).relay(context.Background(), []string{"x@example"}, []byte("Subject: s\r\n\r\nb\r\n"))
	if !errors.As(err, new(lostAnswer)) {
		t.Fatalf("err %v", err)
	}
	<-got
}

// A relay that takes the mail and fails only the goodbye has sent it: one send, no new try.
func TestRelayFailedGoodbyeCountsAsSent(t *testing.T) {
	addr, got := relayServerQuit(t, "250 ok", false, "421 closing badly")
	r := newRig(t)
	r.cfg.Webhook = config.AlertWebhook{}
	r.cfg.Mail = config.AlertMail{Addr: addr, From: "k@example", To: []string{"oncall@example"}}
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.confirm(lost)
	r.clk.Advance(2 * time.Hour)
	r.e.Deliver(r.ctx)
	if n := len(got); n != 1 {
		t.Errorf("%d mails taken, want one", n)
	}
	if st, _ := r.st.ChannelStates(r.ctx, nil); len(st) != 0 {
		t.Errorf("the channel is noted as failing: %+v", st)
	}
}

// A mail of a notification without a start has no line "Since".
func TestMessageWithoutStartHasNoSinceLine(t *testing.T) {
	if m := string(message("k@example", []string{"a@example"}, Notification{Cluster: "c", Kind: "k", Severity: "warn"})); strings.Contains(m, "Since") {
		t.Errorf("mail: %q", m)
	}
}

// An answer 4xx of a webhook is final, except "request timeout" and "too many requests"; a 5xx is tried again.
func TestWebhookAnswerIsFinalOrTriedAgain(t *testing.T) {
	for code, tried := range map[int]bool{400: false, 404: false, 408: true, 429: true, 503: true} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			r := newRig(t)
			r.code = code
			r.confirm(lost)
			r.code = 200
			r.clk.Advance(2 * time.Hour)
			r.e.Deliver(r.ctx)
			if got := r.phases() != ""; got != tried {
				t.Errorf("after %d, told later: %v, want %v", code, got, tried)
			}
		})
	}
}
