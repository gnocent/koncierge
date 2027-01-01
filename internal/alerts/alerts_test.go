package alerts

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

type rig struct {
	t    *testing.T
	ctx  context.Context
	clk  *clock.Manual
	st   *store.Store
	cfg  config.Alerts
	e    *Engine
	mu   sync.Mutex
	got  []Notification
	code int
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &rig{t: t, ctx: ctx, clk: clk, st: st, code: 200}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var n Notification
		body, _ := io.ReadAll(q.Body)
		if err := json.Unmarshal(body, &n); err != nil {
			t.Errorf("payload: %v", err)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.code == 200 {
			r.got = append(r.got, n)
		}
		w.WriteHeader(r.code)
	}))
	t.Cleanup(srv.Close)
	r.cfg = config.Alerts{MinDuration: 2 * time.Minute, Exclude: []string{"no_reader"}, Webhook: config.AlertWebhook{URL: srv.URL}}
	r.e = New(r.cfg, st, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return r
}

// tick observes the problems at this date and sends what is due.
func (r *rig) tick(issues ...diag.Issue) {
	r.t.Helper()
	if err := r.e.Observe(r.ctx, "c", issues, true); err != nil {
		r.t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
}

// Before the first reading after a restart nothing is known: an alert is not
// over for that.
func TestUnknownIsNotGone(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	for range 3 {
		r.clk.Advance(5 * time.Minute)
		if err := r.e.Observe(r.ctx, "c", nil, false); err != nil {
			t.Fatal(err)
		}
		r.e.Deliver(r.ctx)
	}
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Errorf("an end out of nothing: %s", got)
	}
}

func (r *rig) phases() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, n := range r.got {
		out = append(out, n.ID+":"+n.Phase)
	}
	return strings.Join(out, " ")
}

var lost = diag.Issue{ID: "machine_lost:kafka-b", Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: "kafka-b", Total: 1}

func TestStartAndEndOnce(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "" {
		t.Fatalf("before the minimal duration: %s", got)
	}
	r.clk.Advance(61 * time.Second)
	r.tick(lost)
	r.clk.Advance(30 * time.Second)
	r.tick(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("started: %s", got)
	}
	r.clk.Advance(30 * time.Second)
	r.tick()
	r.clk.Advance(time.Minute)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("the end waits as long as the start: %s", got)
	}
	r.clk.Advance(61 * time.Second)
	r.tick()
	r.clk.Advance(5 * time.Minute)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:end" {
		t.Fatalf("ended: %s", got)
	}
	if left, _ := r.st.Alerts(r.ctx, "c"); len(left) != 0 {
		t.Errorf("left: %+v", left)
	}
}

func TestShortProblemIsNotNotified(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(10 * time.Minute)
	r.tick()
	if got := r.phases(); got != "" {
		t.Errorf("notified: %s", got)
	}
}

func TestComingBackHoldsTheEnd(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	r.clk.Advance(30 * time.Second)
	r.tick()
	r.clk.Advance(30 * time.Second)
	r.tick(lost)
	r.clk.Advance(5 * time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Errorf("a flap rang: %s", got)
	}
}

func TestExcludedKind(t *testing.T) {
	r := newRig(t)
	reader := diag.Issue{ID: diag.KindNoReader, Kind: diag.KindNoReader, Severity: diag.Info, Total: 3}
	r.tick(reader)
	r.clk.Advance(time.Hour)
	r.tick(reader)
	if got := r.phases(); got != "" {
		t.Errorf("notified: %s", got)
	}
}

func TestRestartRepeatsNothing(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	// A new engine on the same database.
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Errorf("a restart repeated: %s", got)
	}
}

func TestChannelDown(t *testing.T) {
	r := newRig(t)
	r.code = 503
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "" {
		t.Fatalf("got %s", got)
	}
	failed, err := r.st.AuditsOf(r.ctx, "c/", 10, 0)
	if err != nil || len(failed) != 1 || failed[0].Action != "alert.failed" {
		t.Fatalf("journal: %+v %v", failed, err)
	}
	// Not yet: it has its delay. Then the channel is back.
	r.code = 200
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "" {
		t.Errorf("tried too soon: %s", got)
	}
	r.clk.Advance(2 * time.Minute)
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Errorf("not sent again: %s", got)
	}
	r.clk.Advance(time.Hour)
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Errorf("sent twice: %s", got)
	}
	sent, _ := r.st.AuditsOf(r.ctx, "c/", 10, 0)
	if len(sent) != 2 || sent[0].Action != "alert.sent" {
		t.Errorf("journal: %+v", sent)
	}
}

// On a full disk the database takes nothing: the alert goes out without it.
func TestFullDiskStillNotifies(t *testing.T) {
	r := newRig(t)
	full := diag.Issue{ID: diag.KindStorageFailed, Kind: diag.KindStorageFailed, Severity: diag.Severe, Subject: "no space left on device"}
	r.st.Close()
	if err := r.e.Observe(r.ctx, "c", []diag.Issue{full}, true); err == nil {
		t.Fatal("a closed database took the alert")
	}
	r.e.Bypass(r.ctx, "c", full)
	r.clk.Advance(time.Minute)
	r.e.Bypass(r.ctx, "c", full)
	if got := r.phases(); got != "storage_failed:start" {
		t.Errorf("sent: %q", got)
	}
	r.clk.Advance(2 * time.Hour)
	r.e.Bypass(r.ctx, "c", full)
	if got := r.phases(); got != "storage_failed:start storage_failed:start" {
		t.Errorf("sent: %q", got)
	}
}

func TestGivesUp(t *testing.T) {
	r := newRig(t)
	r.code = 503
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	for range maxTries + 2 {
		r.clk.Advance(2 * time.Hour)
		r.e.Deliver(r.ctx)
	}
	due, _ := r.st.Due(r.ctx, r.clk.Now().UnixMilli()+int64(time.Hour), 10)
	if len(due) != 0 {
		t.Errorf("still waiting: %+v", due)
	}
	journal, _ := r.st.AuditsOf(r.ctx, "c/", 10, 0)
	if len(journal) != 2 {
		t.Errorf("a failure at the first and the last try: %+v", journal)
	}
}

func TestSilence(t *testing.T) {
	r := newRig(t)
	until := r.clk.Now().Add(30 * time.Minute).UnixMilli()
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "kafka-b", Until: until, Author: "me"}); err != nil {
		t.Fatal(err)
	}
	r.tick(lost)
	r.clk.Advance(10 * time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "" {
		t.Fatalf("under a silence: %s", got)
	}
	// Another object is not silenced by it.
	other := diag.Issue{ID: "machine_lost:kafka-c", Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: "kafka-c", Total: 1}
	r.tick(lost, other)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost, other)
	if got := r.phases(); got != "machine_lost:kafka-c:start" {
		t.Fatalf("other object: %s", got)
	}
	// Past its date, what still lasts is said.
	r.clk.Advance(20 * time.Minute)
	r.tick(lost, other)
	if got := r.phases(); got != "machine_lost:kafka-c:start machine_lost:kafka-b:start" {
		t.Errorf("after the silence: %s", got)
	}
}

// Who heard the start hears the end: a silence holds it back, it does not lose it.
func TestSilenceHoldsTheEnd(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	until := r.clk.Now().Add(30 * time.Minute).UnixMilli()
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "kafka-b", Until: until, Author: "me"}); err != nil {
		t.Fatal(err)
	}
	r.tick()
	r.clk.Advance(5 * time.Minute)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("under a silence: %s", got)
	}
	r.clk.Advance(30 * time.Minute)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:end" {
		t.Errorf("after the silence: %s", got)
	}
}

// A channel that comes back receives in order: an end before its start would
// leave the incident open on the other side.
func TestEndFollowsItsStart(t *testing.T) {
	r := newRig(t)
	r.code = 503
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	for _, delay := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute} {
		r.clk.Advance(delay)
		r.tick(lost)
	}
	r.tick() // over, and the start waits 4 minutes for its next try
	r.clk.Advance(2 * time.Minute)
	r.code = 200
	r.tick() // the end is due before it
	r.clk.Advance(5 * time.Minute)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:end" {
		t.Errorf("order: %s", got)
	}
}

// A webhook usually carries its secret in its address.
func TestWebhookErrorHidesTheAddress(t *testing.T) {
	r := newRig(t)
	gone := httptest.NewServer(nil)
	gone.Close()
	r.cfg.Webhook.URL = gone.URL + "/services/T0/secret-token"
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := r.e.webhook(r.ctx, Notification{Cluster: "c"})
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Errorf("error: %v", err)
	}
}

func TestSilenceMatches(t *testing.T) {
	items := []string{"a", "b"}
	for _, c := range []struct {
		object []string
		want   bool
	}{
		{[]string{""}, true},
		{[]string{"growing_lag"}, true},
		{[]string{"a"}, false},
		{[]string{"a", "b"}, true},
		{[]string{"zz"}, false},
	} {
		var s []store.Silence
		for _, o := range c.object {
			s = append(s, store.Silence{Object: o})
		}
		if got := silenced(s, "growing_lag", "", items, 2); got != c.want {
			t.Errorf("%v: %v", c.object, got)
		}
	}
	if silenced([]store.Silence{{Object: "a"}, {Object: "b"}}, "growing_lag", "", items, 200) {
		t.Error("a list cut short is not all silenced")
	}
}

func TestMail(t *testing.T) {
	r := newRig(t)
	mail := make(chan string, 4)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go serveSMTP(ln, mail)
	r.cfg.Webhook = config.AlertWebhook{}
	r.cfg.Mail = config.AlertMail{Addr: ln.Addr().String(), From: "k@example", To: []string{"oncall@example"}}
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if got := fmt.Sprint(r.e.Channels()); got != "[mail]" {
		t.Fatalf("channels: %s", got)
	}
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	select {
	case m := <-mail:
		if !strings.Contains(m, "Subject: [To handle] c: Machine lost, kafka-b (1 topic)") || !strings.Contains(m, "To: oncall@example") {
			t.Errorf("mail:\n%s", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no mail")
	}
}

// serveSMTP is the least of a relay: it takes one mail per connection.
func serveSMTP(ln net.Listener, mail chan<- string) {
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
			inData := false
			for {
				line, err := rd.ReadString('\n')
				if err != nil {
					return
				}
				switch up := strings.ToUpper(line); {
				case inData && line == ".\r\n":
					inData = false
					mail <- data.String()
					w("250 ok")
				case inData:
					data.WriteString(line)
				case strings.HasPrefix(up, "DATA"):
					inData = true
					w("354 go")
				case strings.HasPrefix(up, "QUIT"):
					w("221 bye")
					return
				default:
					w("250 ok")
				}
			}
		}()
	}
}

func TestMessageHasNoInjectedHeader(t *testing.T) {
	m := message("a@b", []string{"c@d"}, Notification{Cluster: "c", Kind: "k", Severity: "warn", Subject: "x\r\nBcc: evil@example"})
	head, _, _ := strings.Cut(string(m), "\r\n\r\n")
	for _, line := range strings.Split(head, "\r\n") {
		if strings.HasPrefix(line, "Bcc") {
			t.Fatalf("injected: %q", head)
		}
	}
}

// A channel that does not answer is not tried again in the round: each try
// waits its timeout, and a round of 100 would wait 25 minutes. One that answers
// with a refusal is tried for each notification.
func TestSilentChannelIsHeldForTheRound(t *testing.T) {
	for _, tc := range []struct {
		err   error
		tries int
	}{
		{context.DeadlineExceeded, 1},
		{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, 1},
		{errors.New("webhook answered 503 Service Unavailable"), 3},
	} {
		r := newRig(t)
		tries := 0
		r.e.send[ChannelWebhook] = func(context.Context, Notification) error {
			tries++
			return tc.err
		}
		var issues []diag.Issue
		for _, host := range []string{"kafka-a", "kafka-b", "kafka-c"} {
			issues = append(issues, diag.Issue{ID: "machine_lost:" + host, Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: host, Total: 1})
		}
		r.tick(issues...)
		r.clk.Advance(3 * time.Minute)
		r.tick(issues...)
		if tries != tc.tries {
			t.Errorf("%v: %d tries", tc.err, tries)
		}
	}
}

// What is told of an alert keeps its newest objects, not all those it showed.
func TestToldIsBounded(t *testing.T) {
	a := &store.Alert{Severity: diag.Severe}
	for i := range 250 {
		a.Items = []string{fmt.Sprintf("o%03d", i)}
		a.Told = told(a)
	}
	if n := len(a.Told.Items); n != maxTold {
		t.Fatalf("%d objects told", n)
	}
	if a.Told.Items[0] != "o050" || a.Told.Items[maxTold-1] != "o249" {
		t.Errorf("kept %s to %s", a.Told.Items[0], a.Told.Items[maxTold-1])
	}
}

// A username on a relay without STARTTLS fails each mail alike: it is said
// once, with what to change, and not tried again for a day.
func TestMailPasswordWithoutTLSIsPermanent(t *testing.T) {
	r := newRig(t)
	mail := make(chan string, 4)
	ln, err := net.Listen("tcp", "127.0.0.2:0") // a loopback address that net/smtp does not take for local
	if err != nil {
		t.Skipf("no second loopback address: %v", err)
	}
	defer ln.Close()
	go serveSMTP(ln, mail)
	r.cfg.Webhook = config.AlertWebhook{}
	r.cfg.Mail = config.AlertMail{Addr: ln.Addr().String(), From: "k@example", To: []string{"oncall@example"}, Username: "koncierge", Password: "secret"}
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	due, _ := r.st.Due(r.ctx, r.clk.Now().Add(48*time.Hour).UnixMilli(), 10)
	if len(due) != 0 {
		t.Errorf("tried again: %+v", due)
	}
	journal, _ := r.st.AuditsOf(r.ctx, "c/", 10, 0)
	if len(journal) != 1 || journal[0].Action != "alert.failed" || !strings.Contains(string(journal[0].Details), "remove the username") {
		t.Errorf("journal: %+v", journal)
	}
}

// A stop between the notification and the write of its alert leaves neither: the
// alert is not marked told with its message still to come, and the message is not
// queued with the alert still unmarked, which a restart would send again. The
// same for the end, which deletes the alert.
func TestAStopBetweenTheNotificationAndTheAlertRepeatsNothing(t *testing.T) {
	r := newRig(t)
	stopOn := func(event string) {
		t.Helper()
		if _, err := r.st.Meta.Exec(`CREATE TRIGGER stop BEFORE ` + event + ` ON alert BEGIN SELECT RAISE(ABORT, 'stopped'); END`); err != nil {
			t.Fatal(err)
		}
	}
	restart := func() {
		t.Helper()
		if _, err := r.st.Meta.Exec(`DROP TRIGGER stop`); err != nil {
			t.Fatal(err)
		}
		r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}

	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	stopOn("UPDATE")
	if err := r.e.Observe(r.ctx, "c", []diag.Issue{lost}, true); err == nil {
		t.Fatal("the write of the alert did not fail: the test says nothing")
	}
	restart()
	r.tick(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Errorf("after a stop at the start: %q", got)
	}

	r.clk.Advance(time.Minute)
	r.tick() // gone
	r.clk.Advance(3 * time.Minute)
	stopOn("DELETE")
	if err := r.e.Observe(r.ctx, "c", nil, true); err == nil {
		t.Fatal("the removal of the alert did not fail: the test says nothing")
	}
	restart()
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:end" {
		t.Errorf("after a stop at the end: %q", got)
	}
	if left, _ := r.st.Alerts(r.ctx, "c"); len(left) != 0 {
		t.Errorf("the alert stays: %+v", left)
	}
}

// A stop during a send is not a failure of the channel: the line keeps its tries, nothing is said as
// failed, and the next round sends it.
func TestStopDuringASendCountsNoFailure(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	if err := r.e.Observe(r.ctx, "c", []diag.Issue{lost}, true); err != nil {
		t.Fatal(err)
	}
	began, release := make(chan struct{}, 1), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		began <- struct{}{}
		select {
		case <-q.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	cfg := r.cfg
	cfg.Webhook.URL = srv.URL
	e := New(cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, stop := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Deliver(ctx)
	}()
	<-began
	stop()
	<-done
	due, err := r.st.Due(r.ctx, r.clk.Now().UnixMilli(), 10)
	if err != nil || len(due) == 0 {
		t.Fatalf("due: %+v %v", due, err)
	}
	for _, o := range due {
		if o.Tries != 0 {
			t.Errorf("line %d has %d tries after a stop", o.ID, o.Tries)
		}
	}
	if journal, _ := r.st.AuditsOf(r.ctx, "c/", 10, 0); len(journal) != 0 {
		t.Errorf("a stop is said as a failure: %+v", journal)
	}
}

func TestAProblemGoneDuringAStopEndsUnknownAtItsLastPass(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(2 * time.Minute)
	r.tick(lost)
	r.clk.Advance(30 * time.Second)
	r.tick(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("started: %s", got)
	}
	last := r.clk.Now().UnixMilli()
	r.clk.Advance(8 * time.Hour) // Koncierge was stopped
	r.e.Resume("c", last)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("ended at the first pass after the stop: %s", got)
	}
	r.clk.Advance(6 * time.Minute) // the wait of 2 minutes, not yet the 5 that judging it again takes
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("ended before it could be judged again: %s", got)
	}
	r.clk.Advance(2 * time.Minute)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:end" {
		t.Fatalf("not ended once judged again: %s", got)
	}
	eps, err := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli())
	if err != nil || len(eps) != 1 || eps[0].ClosedBy != store.ClosedByEndUnknown || eps[0].Closed != last {
		t.Errorf("episode: %+v %v (last pass %d)", eps, err, last)
	}
}

func TestAProblemBackAfterAStopIsNotEnded(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(2 * time.Minute)
	r.tick(lost)
	r.clk.Advance(30 * time.Second)
	r.tick(lost)
	last := r.clk.Now().UnixMilli()
	r.clk.Advance(5 * time.Minute) // Koncierge was stopped
	r.e.Resume("c", last)
	r.tick() // a pass that cannot judge it yet
	r.clk.Advance(30 * time.Second)
	r.tick(lost)
	r.clk.Advance(10 * time.Minute)
	r.tick(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("an end or a second start was told: %s", got)
	}
	eps, err := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli())
	if err != nil || len(eps) != 1 || eps[0].ClosedBy != "" && eps[0].Closed != 0 {
		t.Errorf("episode cut: %+v %v", eps, err)
	}
}
