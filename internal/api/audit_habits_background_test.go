package api

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// Once the hours are prepared in the background, a period that lacks them says so instead of waiting.
func TestHabitsComputing(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir(), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := &habitMemo{background: true}
	day := 20_000 * int64(dayMs)
	if _, ready, err := m.before(context.Background(), st, day); err != nil || ready {
		t.Fatalf("first: ready=%v err=%v", ready, err)
	}
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if _, ready, err := m.before(context.Background(), st, day); err != nil {
			t.Fatal(err)
		} else if ready {
			break
		}
		if time.Since(start) > 30*time.Second {
			t.Fatal("never ready")
		}
	}
	m.ready = keptHours{from: day - 100*dayMs, to: day + dayMs, hours: []store.AuditHour{{Actor: "a", At: day - dayMs}, {Actor: "a", At: day}}}
	if hours, ready, _ := m.before(context.Background(), st, day+dayMs); !ready || len(hours) != 2 {
		t.Errorf("prepared: ready=%v %v", ready, hours)
	}
}
