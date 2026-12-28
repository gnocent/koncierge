package clusters

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// The gestures are for the operators of the cluster: whoever asks first, a reader gets nothing of the journal, not even the
// memory of what an operator was served; the annotations are for both, and a new one drops that memory.
func TestChronicleLanesGestures(t *testing.T) {
	for _, order := range [][]string{{"alice", "bob"}, {"bob", "alice"}} {
		r := sharedRolesRig(t)
		who := map[string]*person{"alice": r.must("alice", ldaptest.AlicePassword), "bob": r.must("bob", ldaptest.BobPassword)}
		now := r.clk.Now().UnixMilli()
		for _, e := range []struct{ action, target, details string }{
			{"action.topic.config", "e/orders", `{}`},
			{"action.failed.topic.delete", "e/orders", `{"error":"boom"}`},
			{"auth.denied", "e/orders", `{}`},
			{"action.topic.config", "elsewhere/orders", `{}`},
		} {
			if _, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?, 'carol', ?, ?, ?)`, now-1000, e.action, e.target, e.details); err != nil {
				t.Fatal(err)
			}
		}
		get := func(name string) string {
			status, out := who[name].do("GET", "/api/v1/clusters/e/chronicle/lanes", nil)
			if status != 200 {
				t.Fatalf("%s: %d %s", name, status, out)
			}
			return out
		}
		check := func(name, out string) {
			if name == "bob" {
				if strings.Contains(out, `"gestures"`) || strings.Contains(out, "carol") {
					t.Errorf("%v: the reader gets the journal: %s", order, out)
				}
				return
			}
			for _, want := range []string{`"gestures":{"total":3,`, `"denied":1`, `"actor":"carol"`, `"failed":true`, `"target":"orders"`} {
				if !strings.Contains(out, want) {
					t.Errorf("%v: the operator misses %s: %s", order, want, out)
				}
			}
			if strings.Contains(out, "elsewhere") {
				t.Errorf("%v: another cluster: %s", order, out)
			}
		}
		for _, name := range order {
			check(name, get(name))
		}
		if status, out := who["alice"].do("POST", "/api/v1/clusters/e/annotations", map[string]any{"nature": "note", "scope": "cluster",
			"from": now - 1000, "text": "switch changed"}); status >= 300 {
			t.Fatalf("annotation: %d %s", status, out)
		}
		for _, name := range order {
			if out := get(name); !strings.Contains(out, "switch changed") {
				t.Errorf("%v: %s misses the note: %s", order, name, out)
			}
		}
	}
}

// More events than one reading takes: those nearest to the moment are kept, not the newest.
func TestNearestSpan(t *testing.T) {
	r := notesRig(t)
	c, _ := r.reg.Get("b")
	hist := c.History()
	now := r.clk.Now().UnixMilli()
	weeks, _ := filepath.Glob(filepath.Join(hist.Dir(), "20*.db"))
	db := weekDB(t, weeks[0])
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	const n = 3 * levelEvents
	for i := range n {
		at := now - int64(n-i)*100
		if _, err := tx.Exec(`INSERT INTO event(ts_lo, ts_hi, type, severity, subject) VALUES (?, ?, ?, 'warn', ?)`, at, at, store.EvISRShrunk, fmt.Sprintf("t/%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	f := store.EventFilter{Types: []string{store.EvISRShrunk}}
	from := now - n*100
	at := from + 1000*100 // near the start
	lo, hi, err := nearestSpan(context.Background(), hist, f, from, now, at)
	if err != nil {
		t.Fatal(err)
	}
	events, next, err := hist.SearchEvents(context.Background(), lo, hi, f, levelEvents, nil)
	if err != nil {
		t.Fatal(err)
	}
	if lo != from || at > hi || hi >= now || next != nil || len(events) < levelEvents-100 {
		t.Errorf("span %d %d around %d: %d events, more %v", lo-from, hi-from, at-from, len(events), next != nil)
	}
}
