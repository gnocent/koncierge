package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

type behindPage struct {
	Summary struct {
		Behind *diag.Behind `json:"behind"`
	} `json:"summary"`
	Positions []struct {
		Lag    *int64 `json:"lag"`
		Behind *int64 `json:"behind"`
	} `json:"positions"`
}

// The page of a group says how late each position is, and the worst of them, by the estimated age of the oldest message
// not read.
func TestGroupPageSaysTheAgeOfTheOldestUnread(t *testing.T) {
	r := newRig(t)
	r.run(48)
	var late, done behindPage
	r.get("/api/v1/clusters/demo/groups/clickstream-agg", &late)
	b := late.Summary.Behind
	if b == nil || b.Est <= 0 || b.Est >= b.Hi {
		t.Fatalf("no estimate inside the bounds: %+v", b)
	}
	var worst int64
	for _, p := range late.Positions {
		if p.Behind == nil {
			t.Fatalf("a position with no age: %+v", p)
		}
		worst = max(worst, *p.Behind)
	}
	if worst != b.Est {
		t.Errorf("the oldest position is at %d ms, the group at %d", worst, b.Est)
	}
	r.get("/api/v1/clusters/demo/groups/payments-svc", &done)
	if done.Summary.Behind == nil || done.Summary.Behind.Est != 0 {
		t.Errorf("up to date: %+v", done.Summary.Behind)
	}
	for _, p := range done.Positions {
		if p.Behind == nil || *p.Behind != 0 {
			t.Errorf("up to date: %v", p.Behind)
		}
	}
}

// A group that keeps up with a few messages waiting is late by their age, not by the period of the readings.
func TestGroupPageOfAGroupThatKeepsUp(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
	r.run(6)
	var page behindPage
	r.get("/api/v1/clusters/demo/groups/billing.audit-app-0086", &page)
	if b := page.Summary.Behind; b == nil || b.Hi < 15_000 || b.Age() <= 0 || b.Age() >= 15_000 {
		t.Errorf("the group: %+v", b)
	}
	late := 0
	for _, p := range page.Positions {
		if p.Lag != nil && *p.Lag > 0 {
			late++
			if p.Behind == nil || *p.Behind <= 0 || *p.Behind >= 15_000 {
				t.Errorf("a late position: %v", p.Behind)
			}
		}
	}
	if late == 0 {
		t.Error("no position waits")
	}
}
