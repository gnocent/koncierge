package clock

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)

func TestManualAfterFiresOnAdvance(t *testing.T) {
	m := NewManual(t0)
	ch := m.After(5 * time.Minute)
	m.Advance(4 * time.Minute)
	select {
	case <-ch:
		t.Fatal("fired too early")
	default:
	}
	m.Advance(time.Minute)
	select {
	case got := <-ch:
		if !got.Equal(t0.Add(5 * time.Minute)) {
			t.Errorf("fired at %v", got)
		}
	default:
		t.Fatal("did not fire")
	}
}

func TestManualNeverGoesBackwards(t *testing.T) {
	m := NewManual(t0)
	m.Set(t0.Add(-time.Hour))
	if !m.Now().Equal(t0) {
		t.Errorf("clock went backwards: %v", m.Now())
	}
}

func TestManualNextDeadlineAndBlockUntil(t *testing.T) {
	m := NewManual(t0)
	done := make(chan struct{})
	go func() {
		<-m.After(10 * time.Minute)
		close(done)
	}()
	m.BlockUntil(1)
	m.After(time.Minute)
	at, ok := m.NextDeadline()
	if !ok || !at.Equal(t0.Add(time.Minute)) {
		t.Fatalf("NextDeadline = %v, %v", at, ok)
	}
	m.Advance(10 * time.Minute)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waiter not released")
	}
	if _, ok := m.NextDeadline(); ok {
		t.Error("waiters left after advancing past all deadlines")
	}
}

func TestRealIsUTC(t *testing.T) {
	if now := (Real{}).Now(); now.Location() != time.UTC {
		t.Errorf("location %v", now.Location())
	}
	select {
	case <-(Real{}).After(time.Millisecond):
	case <-time.After(time.Second):
		t.Fatal("After did not fire")
	}
}
