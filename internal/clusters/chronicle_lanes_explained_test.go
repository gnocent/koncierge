package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// The fault is told unexplained only when neither a gesture nor a started operation came before it, and a hole still going on
// keeps its true start.
func TestChronicleLanesExplainedAndSince(t *testing.T) {
	r := notesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	c, _ := r.reg.Get("a")
	weeks, _ := filepath.Glob(filepath.Join(c.History().Dir(), "20*.db"))
	if len(weeks) != 1 {
		t.Fatalf("one week: %v", weeks)
	}
	const min = int64(60_000)
	now := r.clk.Now().UnixMilli() / min * min
	fault := now - 30*min
	if _, err := weekDB(t, weeks[0]).Exec(`INSERT INTO event(ts_lo, ts_hi, type, severity, subject) VALUES (?, ?, ?, ?, ?)`,
		fault, fault, store.EvBrokerLeft, store.SevSevere, "1"); err != nil {
		t.Fatal(err)
	}
	get := func(from, to int64) lanesAnswer {
		status, out := alice.do("GET", fmt.Sprintf("/api/v1/clusters/a/chronicle/lanes?from=%s&to=%s", iso(from), iso(to)), nil)
		var a lanesAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil || status != 200 {
			t.Fatalf("%d %s", status, out)
		}
		return a
	}
	explained := func(want, why string) {
		t.Helper()
		r.clk.Advance(2 * time.Minute) // the server keeps an answer a minute
		if a := get(now-600*min, r.clk.Now().UnixMilli()); a.Moment == nil || a.Moment.Explained != want {
			t.Fatalf("%s: %+v", why, a.Moment)
		}
	}
	ctx := context.Background()
	journal := func(actor, action string) {
		t.Helper()
		if err := r.st.Audit(ctx, actor, action, "a/payments", nil); err != nil {
			t.Fatal(err)
		}
	}
	explained("none", "nothing")
	// move puts the fault a little after now: what has just been written comes before it.
	move := func() {
		at := r.clk.Now().UnixMilli() + min/2
		if _, err := weekDB(t, weeks[0]).Exec(`UPDATE event SET ts_lo = ?, ts_hi = ? WHERE type = ?`, at, at, store.EvBrokerLeft); err != nil {
			t.Fatal(err)
		}
		fault = at
	}
	journal("koncierge", "alert.sent")
	journal("t.durand", "alert.take")
	journal("system", "action.topic.create")
	move()
	if err := r.st.PutSeenRestart(ctx, store.SeenRestart{Cluster: "a", Broker: 1, Down: fault, State: "down"}); err != nil {
		t.Fatal(err)
	}
	explained("none", "what Koncierge wrote of the fault, and the restart it saw")
	id, err := r.st.AddOperation(ctx, store.Operation{Cluster: "a", Kind: "restart", Scope: json.RawMessage(`{"brokers":[1]}`), Unit: "broker",
		Start: fault, End: fault + 60*min, Author: "t.durand"}, []string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	explained("none", "an operation that never started")
	journal("t.durand", "action.topic.create")
	explained("none", "a gesture after the fault")
	move()
	explained("gesture", "a gesture before the fault")
	if ok, err := r.st.StartOperation(ctx, id, fault-1000, nil); err != nil || !ok {
		t.Fatal(ok, err)
	}
	explained("operation", "a started operation")
	// Hours later nothing was captured: the hole began before a period of one minute.
	r.clk.Advance(3 * time.Hour)
	later := r.clk.Now().UnixMilli()
	a := get(later-min, later)
	if len(a.Gaps) != 1 || !a.Gaps[0].Ongoing || a.Gaps[0].Since == 0 || a.Gaps[0].Since >= later-min {
		t.Fatalf("gaps: %+v", a.Gaps)
	}
}
