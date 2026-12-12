package alerts

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func stopped(severity string, names ...string) diag.Issue {
	iss := diag.Issue{ID: diag.KindStoppedWithLag, Kind: diag.KindStoppedWithLag, Severity: severity, Total: len(names)}
	for _, name := range names {
		iss.Items = append(iss.Items, diag.Item{Name: name})
	}
	return iss
}

func (r *rig) starts() int {
	return strings.Count(r.phases(), ":"+PhaseStart)
}

// last is the last notification received.
func (r *rig) last() Notification {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.got[len(r.got)-1]
}

// lasting observes an issue long enough for it to be told.
func (r *rig) lasting(iss diag.Issue) {
	r.t.Helper()
	for range 3 {
		r.tick(iss)
		r.clk.Advance(61 * time.Second)
	}
}

// An object that joins an open alert rings like a start, after waiting like one:
// an old stopped group must not hide the production one that stops after it.
func TestNewObjectRingsAgain(t *testing.T) {
	r := newRig(t)
	r.lasting(stopped(diag.Warn, "old"))
	if got := r.starts(); got != 1 {
		t.Fatalf("starts: %d", got)
	}
	two := stopped(diag.Warn, "old", "payments")
	r.tick(two)
	r.clk.Advance(time.Minute)
	r.tick(two)
	if got := r.starts(); got != 1 {
		t.Fatalf("before the minimal duration: %s", r.phases())
	}
	r.clk.Advance(61 * time.Second)
	r.tick(two)
	if got := r.starts(); got != 2 {
		t.Fatalf("the new object stays silent: %s", r.phases())
	}
	if n := r.last(); n.Total != 2 || !strings.Contains(n.Text(), "payments") {
		t.Errorf("notification: %+v", n)
	}
	r.lasting(two)
	if got := r.starts(); got != 2 {
		t.Errorf("rings once per change: %s", r.phases())
	}
}

// An object that does not last rings no more than a problem that does not.
func TestBriefObjectIsNotNotified(t *testing.T) {
	r := newRig(t)
	one := stopped(diag.Warn, "old")
	r.lasting(one)
	r.tick(stopped(diag.Warn, "old", "payments"))
	r.clk.Advance(time.Minute)
	r.lasting(one)
	if got := r.starts(); got != 1 {
		t.Errorf("notified: %s", r.phases())
	}
}

// What was told once is told: going on and off does not ring at each return.
func TestToldObjectComingBackIsSilent(t *testing.T) {
	r := newRig(t)
	one, two := stopped(diag.Warn, "old"), stopped(diag.Warn, "old", "payments")
	r.lasting(one)
	r.lasting(two)
	r.lasting(one)
	r.lasting(two)
	if got := r.starts(); got != 2 {
		t.Errorf("starts: %s", r.phases())
	}
}

// A problem that gets worse rings; one that gets better and worse again does not.
func TestHigherSeverityRingsAgain(t *testing.T) {
	r := newRig(t)
	r.lasting(stopped(diag.Warn, "old"))
	r.lasting(stopped(diag.Severe, "old"))
	if got := r.starts(); got != 2 {
		t.Fatalf("starts: %s", r.phases())
	}
	if n := r.last(); n.Severity != diag.Severe {
		t.Errorf("notification: %+v", n)
	}
	r.lasting(stopped(diag.Warn, "old"))
	r.lasting(stopped(diag.Severe, "old"))
	if got := r.starts(); got != 2 {
		t.Errorf("starts: %s", r.phases())
	}
}

// A list cut short shows its biggest objects: one that climbs into it is not
// new. Only the total says that one joined.
func TestCutListRingsOnItsTotal(t *testing.T) {
	r := newRig(t)
	cut := func(first, total int) diag.Issue {
		iss := diag.Issue{ID: diag.KindStoppedWithLag, Kind: diag.KindStoppedWithLag, Severity: diag.Warn, Total: total}
		for i := range 50 {
			iss.Items = append(iss.Items, diag.Item{Name: fmt.Sprintf("g%d", first+i)})
		}
		return iss
	}
	r.lasting(cut(0, 80))
	r.lasting(cut(5, 80))
	if got := r.starts(); got != 1 {
		t.Fatalf("a rotation of the list rang: %s", r.phases())
	}
	r.lasting(cut(5, 81))
	if got := r.starts(); got != 2 {
		t.Errorf("one more object stays silent: %s", r.phases())
	}
}

// A silence holds what joins an alert, as it holds a start, until its date.
func TestSilenceHoldsWhatJoins(t *testing.T) {
	r := newRig(t)
	r.lasting(stopped(diag.Warn, "old"))
	until := r.clk.Now().Add(10 * time.Minute).UnixMilli()
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: diag.KindStoppedWithLag, Until: until, Author: "me"}); err != nil {
		t.Fatal(err)
	}
	two := stopped(diag.Warn, "old", "payments")
	r.lasting(two)
	if got := r.starts(); got != 1 {
		t.Fatalf("under a silence: %s", r.phases())
	}
	r.clk.Advance(10 * time.Minute)
	r.tick(two)
	if got := r.starts(); got != 2 {
		t.Errorf("after the silence: %s", r.phases())
	}
}

// A restart repeats nothing, what was told being in the database.
func TestRestartRemembersWhatWasTold(t *testing.T) {
	r := newRig(t)
	one, two := stopped(diag.Warn, "old"), stopped(diag.Warn, "old", "payments")
	r.lasting(one)
	r.lasting(two)
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.lasting(two)
	r.lasting(one)
	if got := r.starts(); got != 2 {
		t.Errorf("starts: %s", r.phases())
	}
}
