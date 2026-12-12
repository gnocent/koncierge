package clusters

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// smtpSink is a relay of the test: it keeps the mails it was given. refuse makes it answer 550 to a recipient; drop makes it close
// the line after the content, without the answer.
type smtpSink struct {
	addr   string
	mu     sync.Mutex
	mails  []string
	refuse atomic.Bool
	drop   atomic.Bool
	// dropQuit closes the line at the goodbye, after the mail was taken; onData is called when the content is asked for, before it comes.
	dropQuit atomic.Bool
	onData   func()
}

func newSMTPSink(t *testing.T) *smtpSink {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &smtpSink{addr: ln.Addr().String()}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *smtpSink) serve(c net.Conn) {
	defer c.Close()
	rd := bufio.NewReader(c)
	say := func(l string) { io.WriteString(c, l+"\r\n") }
	say("220 sink")
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
		case strings.HasPrefix(cmd, "RCPT") && s.refuse.Load():
			say("550 no such user")
		case strings.HasPrefix(cmd, "DATA"):
			if s.onData != nil {
				s.onData()
			}
			say("354 go")
			var b strings.Builder
			for {
				l, err := rd.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.mails = append(s.mails, b.String())
			s.mu.Unlock()
			if s.drop.Load() {
				return
			}
			say("250 queued")
		case strings.HasPrefix(cmd, "QUIT"):
			if s.dropQuit.Load() {
				return
			}
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *smtpSink) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.mails...)
}

// withRelay gives the registry of the rig an alerts engine whose mail goes to the sink: "mail" is oncall, "team:pay:mail" the team's.
func withRelay(t *testing.T, r *rolesRig) (*smtpSink, *alerts.Engine) {
	t.Helper()
	sink := newSMTPSink(t)
	e := alerts.New(config.Alerts{Mail: config.AlertMail{Addr: sink.addr, From: "k@example", To: []string{"oncall@example"}}}, r.st, r.clk,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.SetTeams([]config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{"pay@example"}}}})
	r.reg.SetAlerts(e)
	return sink, e
}

// readyDraft makes a draft of alice with a subject, the mail channel and one photo on a.
func readyDraft(t *testing.T, alice *person, channels ...string) (msgDraftOut, string) {
	t.Helper()
	_, out := alice.do("POST", "/api/v1/messages/drafts", map[string]any{"lang": "en", "subject": "Billing lag", "body": "see below", "channels": channels})
	var d msgDraftOut
	json.Unmarshal([]byte(out), &d)
	base := "/api/v1/messages/drafts/" + itoa(d.ID)
	if status, out := alice.do("POST", base+"/pieces", photo("topic", "a")); status != 201 {
		t.Fatalf("piece: %d %s", status, out)
	}
	return d, base
}

func previewOf(t *testing.T, p *person, base string) (int, msgPreviewOut) {
	t.Helper()
	status, out := p.do("POST", base+"/preview", map[string]any{})
	var v msgPreviewOut
	json.Unmarshal([]byte(out), &v)
	if status != 200 {
		t.Logf("preview: %d %s", status, out)
	}
	return status, v
}

func TestComposePreviewSameDraftSamePrintAndMaskedPhotoLeftOut(t *testing.T) {
	r, alice, bob := composeRig(t)
	_, eng := withRelay(t, r)
	d, base := readyDraft(t, alice, "mail", "team:pay:mail")
	status, one := previewOf(t, alice, base)
	_, two := previewOf(t, alice, base)
	if status != 200 || one.Print == "" || one.Print != two.Print || one.Token == two.Token || one.Token == "" {
		t.Fatalf("same draft, same print and a token each time: %+v / %+v", one, two)
	}
	if one.Count != 2 || strings.Join(one.Recipients, ",") != "oncall@example,pay@example" || one.Pieces != 1 || strings.Contains(one.HTML, "<script") ||
		!strings.Contains(one.Text, "Billing lag") || len(one.Clusters) != 1 || one.Clusters[0] != "a" {
		t.Errorf("preview: %+v", one)
	}
	// the subject, a team that changes: another print
	_ = d
	alice.do("PUT", base, map[string]any{"subject": "Other", "rev": revOf(t, alice, base)})
	if _, three := previewOf(t, alice, base); three.Print == one.Print {
		t.Error("the subject changed, the print did not")
	}
	eng.SetTeams([]config.Team{{Name: "pay", Mail: config.TeamMail{To: []string{"new@example"}}}})
	if _, four := previewOf(t, alice, base); four.Count != 2 || strings.Contains(strings.Join(four.Recipients, ","), "pay@") {
		t.Errorf("team changed: %+v", four)
	}
	// with a channel that is no mail: nothing to preview (an empty subject is a reason now, see the tests of the sheet without token)
	alice.do("PUT", base, map[string]any{"channels": []string{"webhook"}, "rev": revOf(t, alice, base)})
	if status, _ := previewOf(t, alice, base); status == 200 {
		t.Error("channels: previewed")
	}
	// the photo taken as an operator of a, read by a reader of a: left out of the sheet
	d2, base2 := readyDraft(t, alice, "mail")
	_ = d2
	if err := r.st.UpdateUserRoles(context.Background(), "alice", auth.RoleName(auth.RoleNone), map[string]string{"a": "reader", "b": "reader"}); err != nil {
		t.Fatal(err)
	}
	if status, v := previewOf(t, alice, base2); status != 200 || v.Pieces != 0 || v.Excluded != 1 || strings.Contains(v.HTML, "Lag of billing") || v.Recipients != nil {
		t.Errorf("masked photo or reader: %d %+v", status, v)
	}
	// another account has no such draft
	if status, _ := bob.do("POST", base+"/preview", map[string]any{}); status != 404 {
		t.Errorf("preview of another account's draft: %d", status)
	}
}

func revOf(t *testing.T, p *person, base string) int64 {
	t.Helper()
	_, out := p.do("GET", base, nil)
	var cur msgDraftOut
	json.Unmarshal([]byte(out), &cur)
	return cur.Rev
}
