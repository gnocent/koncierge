package alerts

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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

// tlsRelay is a relay that offers STARTTLS with a certificate of a private authority, written to caFile. It notes whether a mail
// command was received after the greeting.
func tlsRelay(t *testing.T, offer bool) (addr, caFile string, mailSeen *atomic.Bool) {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test ca"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	ca, _ := x509.ParseCertificate(caDER)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "relay"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, ca, &key.PublicKey, caKey)
	caFile = filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	mailSeen = new(atomic.Bool)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var conn net.Conn = c
				rd := bufio.NewReader(conn)
				w := func(s string) { fmt.Fprint(conn, s+"\r\n") }
				w("220 test")
				for {
					line, err := rd.ReadString('\n')
					if err != nil {
						return
					}
					switch up := strings.ToUpper(line); {
					case strings.HasPrefix(up, "EHLO"):
						if offer {
							w("250-test")
							w("250 STARTTLS")
						} else {
							w("250 test")
						}
					case strings.HasPrefix(up, "STARTTLS"):
						w("220 go")
						conn = tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
						rd = bufio.NewReader(conn)
					case strings.HasPrefix(up, "QUIT"):
						w("221 bye")
						return
					case strings.HasPrefix(up, "MAIL"):
						mailSeen.Store(true)
						w("250 ok")
					default:
						w("250 ok")
					}
				}
			}()
		}
	}()
	return ln.Addr().String(), caFile, mailSeen
}

// A relay with a private authority is refused without alerts.mail.ca_file, and reached with it.
func TestRelayTrustsThePrivateAuthorityOfCAFile(t *testing.T) {
	addr, caFile, _ := tlsRelay(t, true)
	m := config.AlertMail{Addr: addr, From: "k@example"}
	if _, err := CheckRelay(context.Background(), m); err == nil || errors.Is(err, errPermanent) {
		t.Errorf("without the authority: %v, want an ordinary failure", err)
	}
	m.CAFile = caFile
	if secure, err := CheckRelay(context.Background(), m); err != nil || !secure {
		t.Errorf("with the authority: secure %v, %v", secure, err)
	}
	m.CAFile = filepath.Join(t.TempDir(), "absent.pem")
	if _, err := CheckRelay(context.Background(), m); err == nil || errors.Is(err, errPermanent) {
		t.Errorf("an unreadable authority: %v, want an ordinary failure", err)
	}
	bad := filepath.Join(t.TempDir(), "bad.pem")
	os.WriteFile(bad, []byte("not a certificate"), 0o600)
	m.CAFile = bad
	if _, err := CheckRelay(context.Background(), m); err == nil || errors.Is(err, errPermanent) {
		t.Errorf("a file without certificate: %v, want an ordinary failure", err)
	}
}

// With require_tls a relay without STARTTLS gets nothing after the greeting, and the failure is final; without it the mail goes in clear.
func TestRelayRequireTLSRefusesAClearRelay(t *testing.T) {
	addr, _, mailSeen := tlsRelay(t, false)
	m := config.AlertMail{Addr: addr, From: "k@example", To: []string{"a@example"}, RequireTLS: true}
	e := relayEngine(t, addr)
	e.cfg.Mail = m
	err := e.sendMail(context.Background(), m.To, Notification{Cluster: "c", Kind: "k", Severity: "warn"})
	if !errors.Is(err, errPermanent) || !strings.Contains(err.Error(), "alerts.mail.require_tls") || mailSeen.Load() {
		t.Errorf("err %v, mail command seen %v", err, mailSeen.Load())
	}
	m.RequireTLS = false
	if secure, err := CheckRelay(context.Background(), m); err != nil || secure {
		t.Errorf("without require_tls: secure %v, %v", secure, err)
	}
	if mailSeen.Load() {
		t.Error("CheckRelay named a sender")
	}
}

func TestMailInClear(t *testing.T) {
	for name, c := range map[string]struct {
		m    config.AlertMail
		warn bool
	}{
		"none":        {config.AlertMail{}, false},
		"relay":       {config.AlertMail{Addr: "smtp.example:25"}, true},
		"required":    {config.AlertMail{Addr: "smtp.example:25", RequireTLS: true}, false},
		"username":    {config.AlertMail{Addr: "smtp.example:25", Username: "k"}, false},
		"this host":   {config.AlertMail{Addr: "127.0.0.1:25"}, false},
		"not an addr": {config.AlertMail{Addr: "smtp.example"}, false},
	} {
		if got := MailInClear(c.m) != ""; got != c.warn {
			t.Errorf("%s: warned %v, want %v", name, got, c.warn)
		}
	}
}
