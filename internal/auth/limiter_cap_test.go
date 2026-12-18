package auth

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// At the cap, a new key is accepted and the oldest key goes; the table never
// grows past the cap.
func TestLimiterCapEvictsOldest(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC))
	l := NewLimiter(clk)
	l.maxKeys = 50
	for i := 0; i < 50; i++ {
		clk.Advance(time.Second)
		if ok, _ := l.Reserve(fmt.Sprintf("k%d", i)); !ok {
			t.Fatalf("key %d refused", i)
		}
	}
	clk.Advance(time.Second)
	if ok, _ := l.Reserve("new"); !ok {
		t.Fatal("a new key must be accepted at the cap")
	}
	if len(l.keys) > 50 {
		t.Fatalf("size %d over the cap", len(l.keys))
	}
	if _, has := l.keys["k0"]; has {
		t.Fatal("the oldest key should have been evicted")
	}
	if _, has := l.keys["new"]; !has || l.keys["k49"] == nil {
		t.Fatal("the new key and the younger ones must stay")
	}
}

// At the cap, the keys that block someone are the last to go, the keys of the attempt never go, and the table
// comes down to 90 % of the cap.
func TestLimiterCapKeepsTheBlockedKeysAndTheKeysOfTheAttempt(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC))
	l := NewLimiter(clk)
	l.maxKeys = 50
	// The oldest key is blocked: free failures plus one.
	for i := 0; i <= l.free; i++ {
		l.Reserve("blocked")
	}
	if ok, _ := l.Allowed("blocked"); ok {
		t.Fatal("the key should be blocked")
	}
	for i := 0; i < 49; i++ {
		clk.Advance(time.Millisecond)
		l.Reserve(fmt.Sprintf("k%d", i))
	}
	// The oldest of the free keys is part of this attempt: it stays.
	clk.Advance(time.Millisecond)
	if ok, _ := l.Reserve("k0", "new"); !ok {
		t.Fatal("the attempt was refused")
	}
	if len(l.keys) > 45 {
		t.Fatalf("size %d over 90 %% of the cap", len(l.keys))
	}
	if l.keys["blocked"] == nil {
		t.Fatal("a blocked key was evicted before the free ones")
	}
	if l.keys["k0"] == nil || l.keys["new"] == nil {
		t.Fatal("a key of the attempt in progress was evicted")
	}
	if l.keys["k1"] != nil {
		t.Fatal("the oldest free key should have gone")
	}
}
