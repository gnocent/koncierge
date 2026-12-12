package replay

import (
	"context"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// run starts the loop of the runner, which pauses a job found running (a stop cut it short), and goes on with it as an
// operator does. The returned function stops the loop.
func (f *fixture) run(t *testing.T) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.runner.Run(ctx); close(done) }()
	for limit := time.Now().Add(5 * time.Second); f.state().State != store.ReplayPaused; {
		if time.Now().After(limit) {
			t.Fatal("the loop did not reopen the job")
		}
		time.Sleep(time.Millisecond)
	}
	if err := f.runner.Resume(context.Background(), "someone", f.job); err != nil {
		t.Fatal(err)
	}
	return func() { cancel(); <-done }
}

// timedLog is a log that notes when, on the manual clock, each lot was produced.
type timedLog struct {
	*log
	clk   *clock.Manual
	mu    sync.Mutex
	times []time.Time
}

func (l *timedLog) ProduceBatch(ctx context.Context, topic string, recs []source.Record) error {
	l.mu.Lock()
	l.times = append(l.times, l.clk.Now())
	l.mu.Unlock()
	return l.log.ProduceBatch(ctx, topic, recs)
}

// drive runs the runner until the job is done, moving the clock to each deadline that the runner waits
// for, and gives the moments (simulated) of the lots and the moment the job was seen done.
func (f *fixture) drive(t *testing.T) (lots []time.Time, done time.Time) {
	t.Helper()
	clk := f.runner.clk.(*clock.Manual)
	timed := &timedLog{log: f.src, clk: clk}
	f.runner.src = timed
	defer f.run(t)()
	begin := clk.Now()
	for f.state().State != store.ReplayDone {
		clk.BlockUntil(1)
		at, _ := clk.NextDeadline()
		clk.Set(at)
		time.Sleep(time.Millisecond) // the runner takes its next lot on a clock that has moved
		if clk.Now().Sub(begin) > time.Hour {
			t.Fatal("the job does not end")
		}
	}
	timed.mu.Lock()
	defer timed.mu.Unlock()
	return append([]time.Time(nil), timed.times...), clk.Now()
}

// A replay at 100 messages per second of 1,000 messages lasts about ten seconds: ten lots of 100 messages
// (a lot is the messages of a second, and not under 100), one second apart, and the last one is waited for
// as the others. Without a rate the lots follow one another at the same instant, as ever.
func TestAReplayAtARateTakesTheTimeItOwes(t *testing.T) {
	src := &log{records: messages(1000)}
	f := start(t, src, store.ReplayItem{From: 0, Until: 1000, Messages: 1000}, store.ReplaySpec{Keep: true, Rate: 100}, nil)
	lots, done := f.drive(t)
	if got := src.lots(); len(got) != 10 || got[0] != 100 || got[9] != 100 {
		t.Fatalf("lots: %v", got)
	}
	for i := 1; i < len(lots); i++ {
		if gap := lots[i].Sub(lots[i-1]); gap != time.Second {
			t.Errorf("lots %d and %d are %s apart, want 1s", i-1, i, gap)
		}
	}
	// From the first lot to the end of the wait that follows the last one: 10 s, the loop's own pace (2 s) apart at most.
	if took := done.Sub(lots[0]); took < 10*time.Second || took > 12*time.Second {
		t.Errorf("1,000 messages at 100 per second took %s", took)
	}

	free := &log{records: messages(5000)}
	f = start(t, free, store.ReplayItem{From: 0, Until: 5000, Messages: 5000}, store.ReplaySpec{Keep: true}, nil)
	if lots, _ := f.drive(t); len(lots) != 3 || lots[2].Sub(lots[0]) != 0 {
		t.Errorf("without a rate, the lots of 5,000 messages are at %v", lots)
	}
}

// A lot is as big as the rate in a second, never over lotMessages nor under 100 messages, and what a
// lot has already taken is not waited for twice.
func TestTheBrakeOfAReplayIsPerLot(t *testing.T) {
	for rate, want := range map[int]int{0: lotMessages, 1: 100, 99: 100, 100: 100, 500: 500, 1000: 1000, 10000: lotMessages, 100000: lotMessages} {
		if got := lotSize(rate); got != want {
			t.Errorf("rate %d: a lot of %d messages, want %d", rate, got, want)
		}
	}
	for _, tc := range []struct {
		n, rate int
		spent   time.Duration
		want    time.Duration
	}{
		{100, 100, 0, time.Second},
		{100, 100, 400 * time.Millisecond, 600 * time.Millisecond},
		{100, 100, 3 * time.Second, 0},
		{2000, 1000, 0, 2 * time.Second},
		{50, 1, 0, 50 * time.Second},
		{100, 0, 0, 0},
	} {
		if got := pace(tc.n, tc.rate, tc.spent); got != tc.want {
			t.Errorf("pace(%d, %d, %s) = %s, want %s", tc.n, tc.rate, tc.spent, got, tc.want)
		}
	}
}

// The wait of the brake ends with a pause or a cancellation of the job: the loop is on its pace again,
// not held for the wait that was left (a hundred seconds at one message per second).
func TestThePauseOrTheCancelEndsTheWaitOfTheBrake(t *testing.T) {
	for name, stop := range map[string]func(f *fixture) error{
		"pause":  func(f *fixture) error { return f.runner.Pause(context.Background(), "someone", f.job) },
		"cancel": func(f *fixture) error { return f.runner.Cancel(context.Background(), "someone", f.job) },
	} {
		t.Run(name, func(t *testing.T) {
			src := &log{records: messages(1000)}
			f := start(t, src, store.ReplayItem{From: 0, Until: 1000, Messages: 1000}, store.ReplaySpec{Keep: true, Rate: 1}, nil)
			clk := f.runner.clk.(*clock.Manual)
			defer f.run(t)()

			// The loop waits its pace (Every) once, then makes a lot and waits for what it owes: 100 s.
			for {
				clk.BlockUntil(1)
				at, _ := clk.NextDeadline()
				if wait := at.Sub(clk.Now()); wait == 100*time.Second {
					break
				} else if wait != Every {
					t.Fatalf("the wait after a lot of 100 messages at 1 per second: %s", wait)
				}
				clk.Set(at)
				time.Sleep(time.Millisecond)
			}
			if err := stop(f); err != nil {
				t.Fatal(err)
			}
			// The loop leaves the wait, finds nothing to do and waits Every: that deadline comes before the stale one.
			limit := time.Now().Add(5 * time.Second)
			for {
				if at, _ := clk.NextDeadline(); at.Sub(clk.Now()) == Every {
					return
				}
				if time.Now().After(limit) {
					t.Fatal("the runner is still in the wait of the brake after the command")
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
}

// A pause then a resume during the wait of the brake does not bring the next lot forward: the wait still owed
// is worked out again from the moment of the last lot, here 100 s for a lot of 100 messages at 1 per second.
func TestAResumeDuringTheWaitOfTheBrakeDoesNotBringTheNextLotForward(t *testing.T) {
	src := &log{records: messages(1000)}
	f := start(t, src, store.ReplayItem{From: 0, Until: 1000, Messages: 1000}, store.ReplaySpec{Keep: true, Rate: 1}, nil)
	clk := f.runner.clk.(*clock.Manual)
	timed := &timedLog{log: f.src, clk: clk}
	f.runner.src = timed
	defer f.run(t)()

	for { // the loop makes the first lot, then waits what it owes
		clk.BlockUntil(1)
		at, _ := clk.NextDeadline()
		if at.Sub(clk.Now()) == 100*time.Second {
			break
		}
		clk.Set(at)
		time.Sleep(time.Millisecond)
	}
	first := clk.Now()
	ctx := context.Background()
	if err := f.runner.Pause(ctx, "someone", f.job); err != nil {
		t.Fatal(err)
	}
	if err := f.runner.Resume(ctx, "someone", f.job); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // the loop leaves the wait and takes its step on the clock as it stands
	for clk.Now().Sub(first) < 100*time.Second {
		clk.BlockUntil(1)
		at, _ := clk.NextDeadline()
		clk.Set(at)
		time.Sleep(time.Millisecond)
	}
	// Give the loop the time to make the lot it may now make.
	for limit := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		timed.mu.Lock()
		n := len(timed.times)
		timed.mu.Unlock()
		if n >= 2 || time.Now().After(limit) {
			break
		}
	}
	timed.mu.Lock()
	defer timed.mu.Unlock()
	if len(timed.times) < 2 {
		t.Fatalf("no second lot: %v", timed.times)
	}
	if gap := timed.times[1].Sub(timed.times[0]); gap < 100*time.Second {
		t.Errorf("the second lot is %s after the first, 100s is owed", gap)
	}
}
