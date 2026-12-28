package clock

import (
	"testing"
	"time"
)

func TestScaledCatchesUp(t *testing.T) {
	t0 := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	base := NewManual(t0)
	s := NewScaled(base, time.Hour, 60)
	if got := s.Now(); !got.Equal(t0.Add(-time.Hour)) {
		t.Fatalf("start = %s", got)
	}
	base.Advance(30 * time.Second)
	if got := s.Now(); !got.Equal(t0.Add(-30 * time.Minute)) {
		t.Errorf("after 30 s of base time: %s", got)
	}
	ch := s.After(60 * time.Second) // one second of base time while catching up
	base.Advance(time.Second)
	select {
	case <-ch:
	default:
		t.Error("After did not fire at the scaled speed")
	}
	base.Advance(time.Minute)
	if got, want := s.Now(), base.Now(); !got.Equal(want) {
		t.Errorf("caught up: %s, base %s", got, want)
	}
	ch = s.After(10 * time.Second)
	base.Advance(time.Second)
	select {
	case <-ch:
		t.Error("After fired at the scaled speed once caught up")
	default:
	}
	base.Advance(9 * time.Second)
	select {
	case <-ch:
	default:
		t.Error("After did not fire at the base speed")
	}
}

// ticking moves on at each reading, as a real clock does between two calls.
type ticking struct{ *Manual }

func (c ticking) Now() time.Time {
	c.Advance(time.Microsecond)
	return c.Manual.Now()
}

// Once caught up on a clock that moves between two readings, a wait is no
// longer cut by the factor: a replayed cluster would read 60 times too often.
func TestScaledCaughtUpOnAMovingClock(t *testing.T) {
	base := ticking{NewManual(time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC))}
	s := NewScaled(base, time.Hour, 60)
	base.Advance(2 * time.Minute)
	ch := s.After(10 * time.Second)
	base.Advance(time.Second)
	select {
	case <-ch:
		t.Error("After fired at the scaled speed once caught up")
	default:
	}
}

func TestScaledRaisesASlowFactor(t *testing.T) {
	t0 := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	base := NewManual(t0)
	s := NewScaled(base, time.Minute, 1)
	base.Advance(time.Minute)
	if got := s.Now(); !got.Equal(base.Now()) {
		t.Errorf("a factor of 1 never catches up: %s, base %s", got, base.Now())
	}
}

// A date of the replay is brought back to the base clock: what the scaled clock showed an hour ago, 30 s into the catch-up, happened 30 s ago
// on the base clock, not an hour ago.
func TestScaledRealAt(t *testing.T) {
	t0 := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	base := NewManual(t0)
	s := NewScaled(base, time.Hour, 60)
	base.Advance(30 * time.Second)
	shown := s.Now() // t0 - 30 min
	if got := s.RealAt(shown); !got.Equal(base.Now()) {
		t.Errorf("RealAt(now of the scaled) = %s, base %s", got, base.Now())
	}
	if got := s.RealAt(shown.Add(-60 * time.Second)); !got.Equal(base.Now().Add(-time.Second)) {
		t.Errorf("a minute of scaled time earlier = %s, want one second of base time earlier", got)
	}
	base.Advance(time.Minute) // caught up
	now := base.Now()
	if got := s.RealAt(now.Add(-5 * time.Second)); !got.Equal(now.Add(-5 * time.Second)) {
		t.Errorf("once caught up the two clocks are one: %s", got)
	}
}

// A held clock shows its start whatever the base clock does, and runs from there once released.
func TestScaledHeldRunsFromItsRelease(t *testing.T) {
	t0 := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	base := NewManual(t0)
	s := NewScaled(base, time.Hour, 60)
	s.Hold()
	base.Advance(10 * time.Second)
	if got := s.Now(); !got.Equal(t0.Add(-time.Hour)) || s.CaughtUp() {
		t.Errorf("held clock shows %s", got)
	}
	s.Release()
	if got := s.Now(); !got.Equal(t0.Add(-time.Hour)) {
		t.Errorf("released clock starts at %s", got)
	}
	base.Advance(30 * time.Second)
	if got := s.Now(); !got.Equal(t0.Add(-30 * time.Minute)) {
		t.Errorf("30 s after its release: %s", got)
	}
	s.Release() // already running: untouched
	if got := s.Now(); !got.Equal(t0.Add(-30 * time.Minute)) {
		t.Errorf("a second release moved it: %s", got)
	}
}

func TestScaledCap(t *testing.T) {
	t0 := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	base := NewManual(t0)
	s := NewScaled(base, time.Hour, 60) // shows 11:00, 1 s of base is 1 min
	s.Cap(t0.Add(-50 * time.Minute))    // behind the shown time: held where it is
	if got := s.Now(); !got.Equal(t0.Add(-time.Hour)) {
		t.Fatalf("held: %s", got)
	}
	s.Cap(t0.Add(-50 * time.Minute))
	base.Advance(10 * time.Second) // 10 min of shown time, to the ceiling
	if got := s.Now(); !got.Equal(t0.Add(-50 * time.Minute)) {
		t.Fatalf("at the ceiling: %s", got)
	}
	base.Advance(20 * time.Second) // 20 s of pause
	if got := s.Now(); !got.Equal(t0.Add(-50 * time.Minute)) {
		t.Errorf("Now moved while capped: %s", got)
	}
	if got, want := s.ShownAt(base.Now()), s.Now(); !got.Equal(want) {
		t.Errorf("ShownAt(base.Now()) = %s, Now() = %s", got, want)
	}
	if s.CaughtUp() {
		t.Error("CaughtUp while capped")
	}
	if real := s.RealAt(s.Now()); real.After(base.Now()) {
		t.Errorf("RealAt(Now()) = %s, after the base %s", real, base.Now())
	}
	s.Cap(t0.Add(-40 * time.Minute)) // the pause (20 s) moves the origin on
	if got := s.Now(); !got.Equal(t0.Add(-50 * time.Minute)) {
		t.Fatalf("jump at the next Cap: %s", got)
	}
	base.Advance(5 * time.Second)
	if got := s.Now(); !got.Equal(t0.Add(-45 * time.Minute)) {
		t.Errorf("set off again: %s", got)
	}
	tt := s.Now()
	if got := s.ShownAt(s.RealAt(tt)); !got.Equal(tt) {
		t.Errorf("ShownAt(RealAt(t)) = %s, want %s", got, tt)
	}
	// A date shown before the pause is given later than it was, and never after the base.
	early := t0.Add(-55 * time.Minute)
	if got := s.RealAt(early); got.Before(t0.Add(5*time.Second)) || got.After(base.Now()) {
		t.Errorf("RealAt(early) = %s", got)
	}
	// Caught up: the ceiling does nothing more.
	s.Cap(t0.Add(-time.Minute))
	base.Advance(time.Hour)
	s.Cap(base.Now().Add(time.Hour)) // the loops are up to date: the ceiling lets go
	base.Advance(2 * time.Minute)
	if !s.CaughtUp() {
		t.Error("never caught up")
	}
	s.Cap(t0)
	if got, want := s.Now(), base.Now(); !got.Equal(want) {
		t.Errorf("caught up: %s, base %s", got, want)
	}
}

// A fast clock left on for days stays with its base: its product overflowed after thirteen hours at 200,000 times, the date went back
// 292 years and every task that waits on the clock ran without a pause.
func TestScaledStaysCaughtUpForDays(t *testing.T) {
	base := NewManual(time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC))
	s := NewScaled(base, 960*time.Hour, 200000)
	for range 60 {
		base.Advance(12 * time.Hour)
		if got, want := s.Now(), base.Now(); !got.Equal(want) || !s.CaughtUp() {
			t.Fatalf("%s: shows %s, caught up %t", want, got, s.CaughtUp())
		}
	}
	ch := s.After(10 * time.Second)
	base.Advance(9 * time.Second)
	select {
	case <-ch:
		t.Error("After fired before its time")
	default:
	}
	base.Advance(time.Second)
	select {
	case <-ch:
	default:
		t.Error("After did not fire at the base speed")
	}
}
