package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// fakeCommenter writes from a function, after release when there is one, and keeps
// the alerts it was asked to comment.
type fakeCommenter struct {
	mu      sync.Mutex
	asked   []store.Alert
	release chan struct{}
	do      func(a store.Alert) (Comment, error)
}

func (f *fakeCommenter) Model() string { return "Model B" }

func (f *fakeCommenter) Comment(ctx context.Context, a store.Alert) (Comment, error) {
	f.mu.Lock()
	f.asked = append(f.asked, a)
	release := f.release
	f.mu.Unlock()
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return Comment{}, ctx.Err()
		}
	}
	if f.do != nil {
		return f.do(a)
	}
	return Comment{Text: "Probable cause: " + a.ID + ". [Look here](/c/c/t/orders)."}, nil
}

func (f *fakeCommenter) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

// commented sets a diagnoser and a commenter on the rig and starts the worker.
func (r *rig) commented(perHour int, f *fakeCommenter) {
	r.t.Helper()
	r.diagnoser(func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) { return kafkaB, nil })
	r.e.SetCommenter(f, perHour)
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.e.writeComments(ctx)
	}()
	r.t.Cleanup(func() {
		cancel()
		<-done
	})
}

// until waits, in real time, for what a worker does on its own.
func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	for i := 0; i < 2000; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatalf("waited for %s", what)
}

// delivered sends what is due until the channel has been told exactly want. The
// comment is stored with the alert before its follow-up is queued: a screen has
// it a moment before the channels, so a test that saw the one must wait for the
// other, not look at once.
func (r *rig) delivered(want string, sorted bool) {
	r.t.Helper()
	got := func() string {
		if sorted {
			return r.phaseSet()
		}
		return r.phases()
	}
	r.until("the channel to be told "+want, func() bool {
		r.e.Deliver(r.ctx)
		return got() == want
	})
}

// commentOf is the comment of an alert once the worker has written it.
func (r *rig) commentOf(id string) *Comment {
	list, err := r.st.Alerts(r.ctx, "c")
	if err != nil {
		r.t.Fatal(err)
	}
	for _, a := range list {
		if a.ID == id {
			return a.Comment
		}
	}
	return nil
}

func (r *rig) waitComment(id string) *Comment {
	r.t.Helper()
	r.until("the comment on "+id, func() bool { c := r.commentOf(id); return c != nil && !c.Pending })
	return r.commentOf(id)
}

func machine(host string) diag.Issue {
	return diag.Issue{ID: "machine_lost:" + host, Kind: diag.KindMachineLost, Severity: diag.Severe, Subject: host, Total: 1}
}

// The comment follows the diagnosis: the alert is notified at once, shows the
// comment as being written, then keeps it and sends it as a follow-up that the
// journal has too. It is asked once, however many times the alert rings.
func TestCommentFollowsTheDiagnosis(t *testing.T) {
	r := newRig(t)
	f := &fakeCommenter{release: make(chan struct{})}
	r.commented(20, f)
	r.confirm(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("the start waits for the comment: %q", got)
	}
	r.until("the model to be asked", func() bool { return f.count() == 1 })
	if c := r.commentOf(lost.ID); c == nil || !c.Pending || c.Model != "Model B" || c.Text != "" {
		t.Fatalf("while it is written: %+v", c)
	}
	if a := f.asked[0]; a.Diagnosis == nil || a.Diagnosis.Summary != kafkaB.Summary || a.Cluster != "c" || a.Kind != "machine_lost" || a.Comment != nil {
		t.Errorf("what the model is asked about: %+v", a)
	}

	r.clk.Advance(time.Minute)
	close(f.release)
	c := r.waitComment(lost.ID)
	if c.Text != "Probable cause: machine_lost:kafka-b. [Look here](/c/c/t/orders)." || c.Model != "Model B" || c.At != r.clk.Now().UnixMilli() {
		t.Errorf("comment: %+v", c)
	}
	r.delivered("machine_lost:kafka-b:start machine_lost:kafka-b:comment", false)
	r.mu.Lock()
	n := r.got[1]
	r.mu.Unlock()
	if n.Comment == nil || n.Comment.Text != c.Text || n.Diagnosis != nil || n.Severity != diag.Severe || n.Since != r.alert(lost.ID).Since {
		t.Errorf("follow-up: %+v", n)
	}
	if text := n.Text(); !strings.HasSuffix(text, "\nAssistant · Model B: "+c.Text) || !strings.HasPrefix(text, "[severe] c: machine_lost kafka-b, assistant comment\n") {
		t.Errorf("text: %q", text)
	}
	if mail := string(message("a@x", []string{"b@x"}, n)); !strings.Contains(mail, "Subject: [To handle] c: Machine lost, kafka-b (1 topic), assistant comment\r\n") || !strings.Contains(mail, "\r\nAssistant · Model B: Probable cause") {
		t.Errorf("mail: %q", mail)
	}
	if rows, _ := r.st.AlertEventsAfter(r.ctx, 0, 10); len(rows) != 2 || !strings.Contains(string(rows[1].Payload), `"phase":"comment"`) {
		t.Errorf("journal: %+v", rows)
	}

	// The alert grows and rings again: the comment is not asked for again.
	two := diag.Issue{ID: lost.ID, Kind: lost.Kind, Severity: diag.Severe, Subject: "kafka-b", Total: 2, Items: []diag.Item{{Name: "a"}, {Name: "b"}}}
	r.clk.Advance(3 * time.Minute)
	r.tick(two)
	r.clk.Advance(3 * time.Minute)
	r.tick(two)
	if f.count() != 1 {
		t.Errorf("asked %d times", f.count())
	}
	if c := r.commentOf(lost.ID); c == nil || c.Pending || c.Text == "" {
		t.Errorf("the comment of the first start is kept: %+v", c)
	}
}

// At most so many comments in a rolling hour; the others are counted and said
// once, and the hour gives the place back.
func TestCommentsAreCapped(t *testing.T) {
	r := newRig(t)
	var logs bytes.Buffer
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(&logs, nil)))
	f := &fakeCommenter{}
	r.commented(1, f)
	issues := []diag.Issue{machine("a"), machine("b"), machine("c")}
	r.confirm(issues...)
	r.waitComment("machine_lost:a")
	if c := r.commentOf("machine_lost:b"); c != nil {
		t.Errorf("beyond the cap: %+v", c)
	}
	if c := r.commentOf("machine_lost:c"); c != nil {
		t.Errorf("beyond the cap: %+v", c)
	}
	if n := r.e.CommentsSkipped(); n != 2 || f.count() != 1 {
		t.Errorf("skipped %d, asked %d", n, f.count())
	}
	if n := strings.Count(logs.String(), "the cap of comments per hour"); n != 1 {
		t.Errorf("said %d times:\n%s", n, logs.String())
	}
	// The alerts are notified all the same, each with its diagnosis.
	r.delivered("machine_lost:a:comment machine_lost:a:start machine_lost:b:start machine_lost:c:start", true)

	// An hour later the first comment is out of the window.
	r.clk.Advance(61 * time.Minute)
	d := machine("d")
	r.confirm(append(issues, d)...)
	r.waitComment("machine_lost:d")
	if n := r.e.CommentsSkipped(); n != 2 {
		t.Errorf("skipped %d", n)
	}
	// Off: 0 an hour, or no commenter, asks nothing.
	for _, off := range []func(e *Engine){func(e *Engine) { e.SetCommenter(f, 0) }, func(e *Engine) { e.SetCommenter(nil, 5) }} {
		r.e = New(r.cfg, r.st, r.clk, quietLog())
		r.diagnoser(func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) { return kafkaB, nil })
		off(r.e)
		r.confirm(machine("e"))
		if c := r.commentOf("machine_lost:e"); c != nil {
			t.Errorf("commented while off: %+v", c)
		}
	}
	if f.count() != 2 {
		t.Errorf("asked %d times", f.count())
	}
}

// An alert that ends before its comment arrives takes none: nothing is stored,
// nothing is sent.
func TestCommentOnAnAlertThatEnded(t *testing.T) {
	r := newRig(t)
	f := &fakeCommenter{release: make(chan struct{})}
	r.commented(20, f)
	r.confirm(lost)
	r.until("the model to be asked", func() bool { return f.count() == 1 })
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:end" {
		t.Fatalf("sent: %q", got)
	}
	// Another alert comes after it: when its comment is there, the first has been dealt with.
	other := machine("kafka-c")
	r.confirm(other)
	close(f.release)
	r.waitComment(other.ID)
	r.delivered("machine_lost:kafka-b:start machine_lost:kafka-b:end machine_lost:kafka-c:start machine_lost:kafka-c:comment", false)
	if c := r.commentOf(lost.ID); c != nil {
		t.Errorf("the alert is gone: %+v", c)
	}
}

// A model that fails leaves the alert as if it had not been asked.
func TestCommentThatFails(t *testing.T) {
	r := newRig(t)
	f := &fakeCommenter{}
	f.do = func(a store.Alert) (Comment, error) {
		if f.count() == 1 {
			return Comment{}, errors.New("the endpoint answered 503")
		}
		return Comment{Text: "  "}, nil
	}
	r.commented(20, f)
	r.confirm(lost)
	r.until("the model to be asked", func() bool { return f.count() == 1 })
	r.until("the pending comment to go", func() bool { return r.commentOf(lost.ID) == nil })
	other := machine("kafka-c")
	r.confirm(lost, other)
	r.until("the model to be asked", func() bool { return f.count() == 2 })
	r.until("the pending comment to go", func() bool { return r.commentOf(other.ID) == nil })
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-c:start" {
		t.Errorf("sent: %q", got)
	}
}

// With no diagnosis to comment on, the model is not asked.
func TestNoCommentWithoutADiagnosis(t *testing.T) {
	oldTimeout := diagnoseTimeout
	t.Cleanup(func() { diagnoseTimeout = oldTimeout })
	diagnoseTimeout = 50 * time.Millisecond
	r := newRig(t)
	f := &fakeCommenter{}
	r.commented(20, f)
	r.e.SetDiagnoser(&fakeDiagnoser{do: func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
		return Diagnosis{}, errors.New("down")
	}})
	r.confirm(lost) // whether to ask is decided inside the reading
	if f.count() != 0 || r.commentOf(lost.ID) != nil {
		t.Errorf("asked %d times: %+v", f.count(), r.commentOf(lost.ID))
	}
}

// A silence stops the follow-up as it stops the start; the screen still has the comment.
func TestCommentUnderASilence(t *testing.T) {
	r := newRig(t)
	f := &fakeCommenter{release: make(chan struct{})}
	r.commented(20, f)
	r.confirm(lost)
	r.until("the model to be asked", func() bool { return f.count() == 1 })
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "kafka-b", Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "me"}); err != nil {
		t.Fatal(err)
	}
	close(f.release)
	if c := r.waitComment(lost.ID); c.Text == "" {
		t.Fatalf("comment: %+v", c)
	}
	// The next comment tells the worker is through with this one.
	other := machine("kafka-c")
	r.confirm(other)
	r.waitComment(other.ID)
	r.delivered("machine_lost:kafka-b:start machine_lost:kafka-c:start machine_lost:kafka-c:comment", false)
}

// Run starts the worker, and forgets the comments the last process was writing.
func TestRunStartsTheWorker(t *testing.T) {
	r := newRig(t)
	f := &fakeCommenter{}
	r.diagnoser(func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) { return kafkaB, nil })
	r.e.SetCommenter(f, 20)
	r.confirm(lost)
	if c := r.commentOf(lost.ID); c == nil || !c.Pending {
		t.Fatalf("queued: %+v", c)
	}
	// Nobody works on the queue, and the process restarts.
	r.e = New(r.cfg, r.st, r.clk, quietLog())
	r.e.SetCommenter(f, 20)
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.e.Run(ctx)
	}()
	r.until("the pending comment to be forgotten", func() bool { return r.commentOf(lost.ID) == nil })
	cancel()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("Run does not stop")
	}
}

func TestNotificationJSONCarriesDiagnosisAndComment(t *testing.T) {
	n := Notification{Cluster: "c", ID: "x", Kind: "k", Phase: PhaseStart, Diagnosis: &kafkaB}
	b, _ := json.Marshal(n)
	if !strings.Contains(string(b), `"diagnosis":{"summary":"Host kafka-b is lost; partitions affected: 12.","facts":[{"label":"Brokers","value":"3"}`) {
		t.Errorf("json: %s", b)
	}
	n = Notification{Cluster: "c", ID: "x", Kind: "k", Phase: PhaseEnd}
	if b, _ := json.Marshal(n); strings.Contains(string(b), "diagnosis") || strings.Contains(string(b), "comment") {
		t.Errorf("json: %s", b)
	}
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// phaseSet lists what was sent in the order of the names: a comment may be sent
// between two starts of the same reading.
func (r *rig) phaseSet() string {
	got := strings.Fields(r.phases())
	slices.Sort(got)
	return strings.Join(got, " ")
}

// A comment is sent to the channels as the alert is now: a severity told since the job was queued opens a channel for it.
func TestCommentGoesByTheSeverityToldNow(t *testing.T) {
	r := newRig(t)
	r.setNotify(config.AlertNotify{Channels: []config.NotifyChannel{{Channel: "webhook", MinSeverity: "severe"}}})
	r.confirm(lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Fatalf("start: %q", got)
	}
	stale := r.alert(lost.ID) // the alert as it was read when the comment was queued: before it escalated
	stale.Severity, stale.Told.Severity = diag.Warn, ""
	f := &fakeCommenter{}
	r.e.SetCommenter(f, 20)
	r.e.writeComment(r.ctx, r.e.comments, stale)
	r.e.Deliver(r.ctx)
	if got := r.phases(); got != "machine_lost:kafka-b:start machine_lost:kafka-b:comment" {
		t.Errorf("phases: %q", got)
	}
}
