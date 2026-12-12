package clusters

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fake is a clock and a computation for the memo: each computation gives the body "n", n counting from 1.
type fakeMemo struct {
	m     orgMemo
	now   time.Time
	calls atomic.Int32
}

func (f *fakeMemo) clock() time.Time { return f.now }
func (f *fakeMemo) compute(to int64) ([]byte, int) {
	return []byte(fmt.Sprint(f.calls.Add(1))), http.StatusOK
}

func TestOrgMemoTheSecondCallIsAtOnceAndMakesNothing(t *testing.T) {
	f := &fakeMemo{now: time.Unix(1_000_000, 0)}
	body, status, hit := f.m.get(context.Background(), "k", f.clock, 0, f.compute)
	if string(body) != "1" || status != 200 || hit {
		t.Fatalf("first: %q %d %v", body, status, hit)
	}
	f.now = f.now.Add(4*time.Minute + 59*time.Second)
	body, _, hit = f.m.get(context.Background(), "k", f.clock, 0, f.compute)
	f.m.wg.Wait()
	if string(body) != "1" || !hit || f.calls.Load() != 1 {
		t.Fatalf("second: %q %v, %d computations", body, hit, f.calls.Load())
	}
}

func TestOrgMemoAKeyIsMadeAgainInTheBackgroundOnceDue(t *testing.T) {
	f := &fakeMemo{now: time.Unix(1_000_000, 0)}
	f.m.get(context.Background(), "k", f.clock, 0, f.compute)
	f.now = f.now.Add(orgMemoEvery)
	// Due: the old answer is given at once, the new one is made apart.
	body, _, hit := f.m.get(context.Background(), "k", f.clock, 0, f.compute)
	if string(body) != "1" || !hit {
		t.Fatalf("the answer that was there: %q %v", body, hit)
	}
	f.m.wg.Wait()
	body, _, _ = f.m.get(context.Background(), "k", f.clock, 0, f.compute)
	if string(body) != "2" || f.calls.Load() != 2 {
		t.Fatalf("after the refresh: %q, %d computations", body, f.calls.Load())
	}
	// And not again before it is due again.
	f.now = f.now.Add(time.Minute)
	f.m.get(context.Background(), "k", f.clock, 0, f.compute)
	f.m.wg.Wait()
	if f.calls.Load() != 2 {
		t.Errorf("made again too soon: %d", f.calls.Load())
	}
}

func TestOrgMemoAKeyNobodyAsksForIsForgotten(t *testing.T) {
	f := &fakeMemo{now: time.Unix(1_000_000, 0)}
	f.m.get(context.Background(), "a", f.clock, 0, f.compute)
	f.now = f.now.Add(10 * time.Minute)
	f.m.get(context.Background(), "b", f.clock, 0, f.compute)
	if f.m.size() != 2 {
		t.Fatalf("both are kept: %d", f.m.size())
	}
	f.now = f.now.Add(orgMemoForget - time.Minute)
	// `a` was last asked 10 + 14 minutes ago, `b` 14: asking `b` forgets `a`.
	f.m.get(context.Background(), "b", f.clock, 0, f.compute)
	f.m.wg.Wait()
	if f.m.size() != 1 {
		t.Fatalf("a is forgotten: %d keys", f.m.size())
	}
	before := f.calls.Load()
	f.m.get(context.Background(), "a", f.clock, 0, f.compute)
	if f.calls.Load() != before+1 {
		t.Errorf("a key forgotten is made again, and waits for it")
	}
}

func TestOrgMemoSimultaneousAsksWaitForTheSameComputation(t *testing.T) {
	f := &fakeMemo{now: time.Unix(1_000_000, 0)}
	release := make(chan struct{})
	var started atomic.Int32
	compute := func(to int64) ([]byte, int) {
		started.Add(1)
		<-release
		return []byte("once"), http.StatusOK
	}
	var wg sync.WaitGroup
	got := make([]string, 12)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, _, _ := f.m.get(context.Background(), "k", f.clock, 0, compute)
			got[i] = string(b)
		}()
	}
	// Let them all come to the key before the computation ends.
	for deadline := time.Now().Add(5 * time.Second); started.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	if started.Load() != 1 {
		t.Fatalf("%d computations for one key", started.Load())
	}
	for i, g := range got {
		if g != "once" {
			t.Errorf("ask %d: %q", i, g)
		}
	}
}

func TestOrgMemoKeepsAtMostTheBoundAndOnlyWhatSucceeded(t *testing.T) {
	f := &fakeMemo{now: time.Unix(1_000_000, 0)}
	for i := range orgMemoKeys + 10 {
		f.now = f.now.Add(time.Second)
		f.m.get(context.Background(), fmt.Sprint("k", i), f.clock, 0, f.compute)
	}
	if f.m.size() != orgMemoKeys {
		t.Fatalf("%d keys, the bound is %d", f.m.size(), orgMemoKeys)
	}
	// The newest are kept, the oldest gone.
	before := f.calls.Load()
	f.m.get(context.Background(), fmt.Sprint("k", orgMemoKeys+9), f.clock, 0, f.compute)
	if f.calls.Load() != before {
		t.Errorf("the newest key was not kept")
	}
	f.m.get(context.Background(), "k0", f.clock, 0, f.compute)
	if f.calls.Load() != before+1 {
		t.Errorf("the oldest key was kept")
	}
	// A refused question is not kept.
	n := f.m.size()
	body, status, _ := f.m.get(context.Background(), "bad", f.clock, 0, func(int64) ([]byte, int) { return []byte("no"), http.StatusBadRequest })
	if status != 400 || string(body) != "no" || f.m.size() != n {
		t.Errorf("a failure: %d %q, %d keys", status, body, f.m.size())
	}
}

// The grid over 7 days is kept by the server: the second answer is the first, said with its date, and made again once due; over a day
// nothing is kept.
func TestOrgHeatOver7DaysIsKeptAndMadeAgain(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	week := func() (orgOut, int) {
		var g orgOut
		now := r.clk.Now()
		status := r.get(fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=topics&by=produced&cols=84&from=%d&to=%d", now.Add(-7*24*time.Hour).UnixMilli(), now.UnixMilli()), &g)
		return g, status
	}
	first, status := week()
	if status != 200 || first.ComputedAt == 0 || len(first.Rows) == 0 {
		t.Fatalf("%d %+v", status, first)
	}
	if r.reg.orgMemo.size() != 1 {
		t.Fatalf("%d keys kept", r.reg.orgMemo.size())
	}
	r.clk.Advance(time.Minute)
	second, _ := week()
	if second.ComputedAt != first.ComputedAt || second.From != first.From {
		t.Errorf("the second answer is the first: computed at %d then %d", first.ComputedAt, second.ComputedAt)
	}
	// Due: the old one comes, and the new one has the date of the clock then.
	r.clk.Advance(orgMemoEvery)
	stale, _ := week()
	r.reg.orgMemo.wg.Wait()
	fresh, _ := week()
	if stale.ComputedAt != first.ComputedAt || fresh.ComputedAt <= first.ComputedAt || fresh.From <= first.From {
		t.Errorf("computed at %d, then %d, then %d; from %d then %d", first.ComputedAt, stale.ComputedAt, fresh.ComputedAt, first.From, fresh.From)
	}
	// A question of another key, and a day, which is not kept.
	var day orgOut
	now := r.clk.Now()
	r.get(fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=topics&by=read&cols=96&from=%d&to=%d", now.Add(-24*time.Hour).UnixMilli(), now.UnixMilli()), &day)
	if r.reg.orgMemo.size() != 1 || day.ComputedAt != now.UnixMilli() {
		t.Errorf("a day is made each time: %d keys, computed at %d, now %d", r.reg.orgMemo.size(), day.ComputedAt, now.UnixMilli())
	}
	var other orgOut
	r.get(fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=topics&by=read&cols=84&from=%d&to=%d", now.Add(-7*24*time.Hour).UnixMilli(), now.UnixMilli()), &other)
	if r.reg.orgMemo.size() != 2 {
		t.Errorf("another measure is another key: %d keys", r.reg.orgMemo.size())
	}
}
