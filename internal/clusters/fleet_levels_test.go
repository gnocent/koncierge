package clusters

import (
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/diag"
)

type levelsOut struct {
	Items []struct {
		ID     string
		Levels *struct {
			Span   string
			FromMs int64 `json:"from_ms"`
			ToMs   int64 `json:"to_ms"`
			Slots  []struct {
				Level     string
				NoHistory bool `json:"no_history"`
			}
		}
	}
}

func (rr *rolesRig) levelsOf(query, id string) *struct {
	Span   string
	FromMs int64 `json:"from_ms"`
	ToMs   int64 `json:"to_ms"`
	Slots  []struct {
		Level     string
		NoHistory bool `json:"no_history"`
	}
} {
	rr.t.Helper()
	status, body := rr.must("root", localPassword).do("GET", "/api/v1/fleet"+query, nil)
	if status != 200 {
		rr.t.Fatalf("%s: %d %s", query, status, body)
	}
	var out levelsOut
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		rr.t.Fatal(err)
	}
	for _, it := range out.Items {
		if it.ID == id {
			return it.Levels
		}
	}
	rr.t.Fatalf("no %s in %s", id, body)
	return nil
}

func TestFleetLevelsSlotsAndMemo(t *testing.T) {
	rr := fleetRig(t)
	c, _ := rr.reg.Get("prod-a")
	now := rr.clk.Now().UnixMilli()
	h := int64(time.Hour / time.Millisecond)
	if err := c.hist.OpenIssue(t.Context(), "k", "broker_lost", "high", now-5*h); err != nil {
		t.Fatal(err)
	}
	if err := c.hist.CloseIssue(t.Context(), "k", now-5*h+h/2); err != nil {
		t.Fatal(err)
	}

	d := rr.levelsOf("", "prod-a")
	if d == nil || d.Span != "24h" || len(d.Slots) != 48 || d.ToMs != now || d.FromMs != now-24*h {
		t.Fatalf("24h: %+v", d)
	}
	if d.Slots[38].Level != "high" || d.Slots[37].Level != "" || d.Slots[39].Level != "" {
		t.Errorf("24h slots 37..39: %q %q %q", d.Slots[37].Level, d.Slots[38].Level, d.Slots[39].Level)
	}
	if !d.Slots[0].NoHistory || d.Slots[47].NoHistory {
		t.Errorf("no_history: first %v, last %v", d.Slots[0].NoHistory, d.Slots[47].NoHistory)
	}

	w := rr.levelsOf("?span=7d", "prod-a")
	if w == nil || w.Span != "7d" || len(w.Slots) != 56 || w.FromMs != now-168*h {
		t.Fatalf("7d: %+v", w)
	}
	if w.Slots[54].Level != "high" || w.Slots[53].Level != "" {
		t.Errorf("7d slots 53, 54: %q %q", w.Slots[53].Level, w.Slots[54].Level)
	}
	if !w.Slots[0].NoHistory {
		t.Error("7d: the first slot has a history")
	}

	// The memo: within a minute the same answer, after it a new one.
	rr.clk.Advance(30 * time.Second)
	if m := rr.levelsOf("", "prod-a"); m.ToMs != now {
		t.Errorf("memo: to_ms %d, want %d", m.ToMs, now)
	}
	rr.clk.Advance(31 * time.Second)
	if m := rr.levelsOf("", "prod-a"); m.ToMs != now+61000 {
		t.Errorf("after the memo: to_ms %d, want %d", m.ToMs, now+61000)
	}
}

func TestFleetLevelsBadSpan(t *testing.T) {
	rr := fleetRig(t)
	status, body := rr.must("root", localPassword).do("GET", "/api/v1/fleet?span=30d", nil)
	if status != 400 {
		t.Errorf("status %d: %s", status, body)
	}
}

// The strip of a cluster counts the health kinds only: a point of attention does not colour it, an unreachable
// cluster does.
func TestLevelsStripKeepsHealthKindsOnly(t *testing.T) {
	r := newRig(t)
	now := r.clk.Now().UnixMilli()
	b := now - 10*ivHour
	r.c.syncIntervals(r.ctx, StateOK, []FleetIssue{ivIssue("exposed_machine", diag.Warn, ClassProblem)}, b)
	r.c.syncIntervals(r.ctx, StateOK, nil, b+ivHour)
	r.c.syncIntervals(r.ctx, StateUnreachable, nil, b+2*ivHour)
	r.c.syncIntervals(r.ctx, StateOK, nil, b+3*ivHour)
	lv := r.c.levels(r.ctx, "24h")
	if lv == nil {
		t.Fatal("no strip")
	}
	var got []string
	for _, s := range lv.Slots {
		if s.Level != "" {
			got = append(got, s.Level)
		}
	}
	// the unreachable hour spans 2 slots of 30 minutes; the exposed machine none
	if len(got) == 0 {
		t.Fatalf("unreachable not counted: %v", lv.Slots)
	}
	for _, l := range got {
		if l != "unreachable" {
			t.Errorf("level %q coloured the strip: %v", l, lv.Slots)
		}
	}
}
