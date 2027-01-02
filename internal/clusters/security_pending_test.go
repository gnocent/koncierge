package clusters

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"io"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"net/http"
)

// A reading asked from a date on does not join one that began before it, and the older one does not take its place when it ends.
func TestAReadingFromLaterDoesNotJoinTheOneUnderWay(t *testing.T) {
	var o readOnce[int]
	var now atomic.Int64
	clock := func() time.Time { return time.Unix(now.Load(), 0) }
	release, began := make(chan struct{}), make(chan struct{})
	first := make(chan reading[int])
	now.Store(100)
	go func() {
		first <- o.get(context.Background(), clock, func(context.Context) (int, error) { close(began); <-release; return 1, nil })
	}()
	<-began
	now.Store(105)
	if r := o.getSince(context.Background(), time.Unix(103, 0), clock, func(context.Context) (int, error) { now.Store(107); return 2, nil }); r.val != 2 || r.at.Unix() != 105 || r.done.Unix() != 107 {
		t.Errorf("a reading from 103 on: %+v", r)
	}
	close(release)
	if r := <-first; r.val != 1 || r.at.Unix() != 100 {
		t.Errorf("the one under way: %+v", r)
	}
	// It ended last, and what it read is older.
	if r := o.peek(); r == nil || r.val != 2 {
		t.Errorf("kept: %+v", r)
	}
}

// A reading that is longer than the budget of the route is not lost: the route answers that it is in progress (with the last value kept),
// the reading goes on apart from the request, and the call that follows gets its result without asking the cluster again.
func TestAReadingLongerThanTheBudgetGoesOnAndTheNextCallGetsIt(t *testing.T) {
	var o readOnce[int]
	var calls atomic.Int32
	release := make(chan struct{})
	now := time.Now()
	clock := func() time.Time { return now }
	// A first reading is kept, then goes stale.
	if r := o.get(context.Background(), clock, func(context.Context) (int, error) { calls.Add(1); return 1, nil }); r.err != nil || r.val != 1 {
		t.Fatalf("%+v", r)
	}
	now = now.Add(securityTTL + time.Second)
	slow := func(ctx context.Context) (int, error) {
		calls.Add(1)
		select {
		case <-release:
			return 2, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	short, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	got := o.get(short, clock, slow)
	if !got.pending || !got.usable() || got.val != 1 || !errors.Is(got.err, errReadPending) || !strings.Contains(got.err.Error(), "did not answer within") {
		t.Fatalf("the route does not say that the reading is in progress, with the last value: %+v", got)
	}
	if s := stateOf(got.err, got.at); s.State != security.StatePending {
		t.Errorf("state %s", s.State)
	}
	// The caller left; the reading did not stop.
	close(release)
	var next reading[int]
	for i := 0; i < 100; i++ {
		next = o.get(context.Background(), clock, func(context.Context) (int, error) { calls.Add(1); return 3, nil })
		if next.val == 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if next.err != nil || next.val != 2 || next.pending {
		t.Errorf("the next call does not get the result of the reading that went on: %+v", next)
	}
	if calls.Load() != 2 {
		t.Errorf("%d readings of the cluster, want 2 (the first, then the long one)", calls.Load())
	}
}

// The reading that goes on is bounded: past readDetached it fails, and says so.
func TestTheReadingThatGoesOnIsBounded(t *testing.T) {
	was := readDetached
	readDetached = 100 * time.Millisecond
	t.Cleanup(func() { readDetached = was })
	var o readOnce[int]
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	o.get(short, time.Now, func(ctx context.Context) (int, error) { <-ctx.Done(); return 0, ctx.Err() })
	deadline := time.Now().Add(3 * time.Second)
	for o.attempt() == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if a := o.attempt(); a == nil || a.err == nil || !strings.Contains(a.err.Error(), "did not answer within") {
		t.Errorf("%+v", a)
	}
}

// A reading that a caller left, or that was cancelled, is no failure of the source: the last attempt stays what it was. A true failure
// of the past stays too, until the first reading that comes: that one takes its place (the source then reads as it should).
func TestAnAbandonedReadingMarksNoFailureAndARealOneClearsAtTheFirstSuccess(t *testing.T) {
	var o readOnce[int]
	boom := errors.New("registry: connection refused")
	o.get(context.Background(), time.Now, func(context.Context) (int, error) { return 0, boom })
	if a := o.attempt(); a == nil || !errors.Is(a.err, boom) {
		t.Fatalf("the real failure is not recorded: %+v", a)
	}
	// A reading cancelled from inside (the client closed): not an attempt.
	o.get(context.Background(), time.Now, func(context.Context) (int, error) { return 0, context.Canceled })
	if a := o.attempt(); a == nil || !errors.Is(a.err, boom) {
		t.Errorf("a cancelled reading replaced the last attempt: %+v", a)
	}
	// A caller that leaves while the reading runs: the attempt is the one of the reading, which came.
	release := make(chan struct{})
	gone, leave := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); leave() }()
	got := o.get(gone, time.Now, func(context.Context) (int, error) { <-release; return 7, nil })
	if !got.pending {
		t.Fatalf("%+v", got)
	}
	if a := o.attempt(); a == nil || !errors.Is(a.err, boom) {
		t.Errorf("a caller that left marked the source: %+v", a)
	}
	close(release)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a := o.attempt(); a != nil && a.err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a := o.attempt(); a == nil || a.err != nil {
		t.Errorf("the first reading that came did not clear the failure: %+v", a)
	}
}

// slowACLs answers the ACLs after a delay that the budget of the route does not leave.
type slowACLs struct {
	source.Source
	delay time.Duration
	calls *atomic.Int32
}

func (s slowACLs) ACLs(ctx context.Context) ([]security.ACL, error) {
	s.calls.Add(1)
	select {
	case <-time.After(s.delay):
		return []security.ACL{{Principal: "User:alice", ResourceType: security.Topic, Name: "orders", Pattern: security.Literal, Operation: security.Read, Permission: security.Allow, Host: "*"}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// On the route: the first call says "pending" within the budget, the next one (after the reading ended) has the ACL, and the cluster was asked once.
func TestTheRouteSaysPendingThenGivesTheResult(t *testing.T) {
	shortBudget(t, 100*time.Millisecond)
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	calls := &atomic.Int32{}
	r.c.src = slowACLs{r.c.src, 500 * time.Millisecond, calls}
	get := func() (string, time.Duration) {
		start := time.Now()
		resp, err := http.Get(r.http.URL + "/api/v1/clusters/demo/security/acls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), time.Since(start)
	}
	body, took := get()
	if took > 2*time.Second || !strings.Contains(body, `"state":"pending"`) || !strings.Contains(body, "did not answer within") {
		t.Fatalf("%s in %s", body, took)
	}
	time.Sleep(700 * time.Millisecond)
	body, _ = get()
	if !strings.Contains(body, `"state":"ok"`) || !strings.Contains(body, "alice") || calls.Load() != 1 {
		t.Errorf("%d readings: %s", calls.Load(), body)
	}
}

// A change of the security (forget) while a reading is under way: the call that follows does not join the old reading, which began before the
// change, but makes its own.
func TestACallAfterAChangeDoesNotJoinTheReadingOfBefore(t *testing.T) {
	var o readOnce[int]
	release := make(chan struct{})
	started := make(chan struct{})
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		o.get(context.Background(), time.Now, func(context.Context) (int, error) { close(started); <-release; return 1, nil })
	}()
	<-started
	o.forget(time.Now().Add(-time.Second))
	got := o.get(context.Background(), time.Now, func(context.Context) (int, error) { return 2, nil })
	close(release)
	<-ended
	if got.val != 2 || got.err != nil {
		t.Errorf("joined the reading of before the change: %+v", got)
	}
}

// A refusal that was kept stays a refusal when the reading that follows it is slow: there is no value to serve.
func TestAKeptRefusalIsNotServedAsAValue(t *testing.T) {
	var o readOnce[*int]
	now := time.Now()
	clock := func() time.Time { return now }
	o.get(context.Background(), clock, func(context.Context) (*int, error) { return nil, security.ErrDenied })
	now = now.Add(securityTTL + time.Second)
	release := make(chan struct{})
	short, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	got := o.get(short, clock, func(context.Context) (*int, error) { <-release; return new(int), nil })
	o.mu.Lock()
	f := o.flight
	o.mu.Unlock()
	close(release)
	<-f.done
	if got.usable() || !errors.Is(got.err, security.ErrDenied) {
		t.Errorf("usable %v: %+v", got.usable(), got)
	}
}
