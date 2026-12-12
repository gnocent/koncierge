package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// eventsRig follows the journal of the cluster demo for some rules, on the manual clock.
type eventsRig struct {
	*rig
	st    *store.Store
	eng   *alerts.Engine
	rules []config.EventRule
	tr    *eventTracker
}

var (
	createdRule = config.EventRule{Name: "topics-crees", Types: []string{store.EvTopicCreated}}
	anyTopic    = config.EventRule{Name: "tout-topic", Types: []string{store.EvTopicCreated, store.EvTopicDeleted}, Match: "^prod\\."}
)

func newEventsRig(t *testing.T, rules ...config.EventRule) *eventsRig {
	t.Helper()
	r, _ := exportRig(t, openCluster)
	r.run(2) // the journal has a capture to date its events by
	st := r.server.Store()
	e := &eventsRig{rig: r, st: st, rules: rules}
	e.eng = alerts.New(config.Alerts{}, st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.restart()
	return e
}

// restart is a new process: a tracker that knows only what the store keeps.
func (e *eventsRig) restart() {
	e.tr = newEventTracker("demo", e.c.hist, e.st, e.eng, e.rules, e.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// record writes n events of a type into the journal, named prefix0 to prefix<n-1>.
func (e *eventsRig) record(typ, prefix string, n int) {
	e.t.Helper()
	for i := range n {
		if _, err := e.c.hist.RecordEvent(e.ctx, typ, store.SevInfo, fmt.Sprintf("%s%d", prefix, i), 0, nil); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *eventsRig) step() {
	e.t.Helper()
	if err := e.tr.step(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

// told gives the notifications of events that were queued, oldest first.
func (e *eventsRig) told() []alerts.Notification {
	e.t.Helper()
	rows, err := e.st.AlertEventsAfter(e.ctx, 0, 10_000)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []alerts.Notification
	for _, row := range rows {
		var n alerts.Notification
		if err := json.Unmarshal(row.Payload, &n); err != nil {
			e.t.Fatal(err)
		}
		if n.Phase == alerts.PhaseEvent {
			out = append(out, n)
		}
	}
	return out
}

func (e *eventsRig) wait(d time.Duration) { e.clk.Advance(d) }

// One event is told once, a window after it was read, not before.
func TestAnEventIsToldAfterItsWindow(t *testing.T) {
	e := newEventsRig(t, createdRule)
	e.step() // the first start: the end of the journal
	e.record(store.EvTopicCreated, "fresh", 1)
	e.step()
	e.wait(eventWindow - time.Second)
	e.step()
	if got := e.told(); len(got) != 0 {
		t.Fatalf("told before the end of the window: %+v", got)
	}
	e.wait(time.Second)
	e.step()
	got := e.told()
	if len(got) != 1 || got[0].Rule != "topics-crees" || got[0].Total != 1 || got[0].Items[0] != "fresh0" {
		t.Fatalf("told: %+v", got)
	}
	e.wait(time.Hour)
	e.step()
	if len(e.told()) != 1 {
		t.Errorf("told again: %+v", e.told())
	}
}

// 400 topics created across two cycles of reading are one notification of 400 (criterion 10).
func TestABurstAcrossTwoCyclesIsOneNotification(t *testing.T) {
	e := newEventsRig(t, createdRule)
	e.step()
	e.record(store.EvTopicCreated, "prod.a", 250)
	e.step()
	e.wait(eventsEvery)
	e.run(2) // a capture later, the rest is dated later
	e.record(store.EvTopicCreated, "prod.b", 150)
	e.step()
	e.wait(eventWindow)
	e.step()
	got := e.told()
	if len(got) != 1 || got[0].Total != 400 || len(got[0].Items) != 3 {
		t.Fatalf("told: %+v", got)
	}
	// And no more later.
	e.wait(time.Hour)
	e.step()
	if n := len(e.told()); n != 1 {
		t.Errorf("%d notifications", n)
	}
}

// Two rules that watch the same event tell it each.
func TestTwoRulesTellTheSameEvent(t *testing.T) {
	e := newEventsRig(t, createdRule, anyTopic)
	e.step()
	e.record(store.EvTopicCreated, "prod.x", 1)
	e.step()
	e.wait(eventWindow)
	e.step()
	got := e.told()
	if len(got) != 2 || got[0].Rule == got[1].Rule {
		t.Fatalf("told: %+v", got)
	}
	// The journal says which rules told each event.
	notified, err := e.st.NotifiedBetween(e.ctx, "demo", 0, e.clk.Now().UnixMilli())
	if err != nil || len(notified) != 1 {
		t.Fatalf("notified: %v %v", notified, err)
	}
	for _, rules := range notified {
		if len(rules) != 2 {
			t.Errorf("rules: %+v", rules)
		}
	}
}

// A stop in the middle of a window tells the whole batch once, from the events read again.
func TestARestartInTheMiddleOfAWindow(t *testing.T) {
	e := newEventsRig(t, createdRule)
	e.step()
	e.record(store.EvTopicCreated, "a", 3)
	e.step()
	e.wait(10 * time.Second)
	e.run(2) // 30 s more, and the rest is dated later
	e.record(store.EvTopicCreated, "b", 2)
	e.step()
	e.restart()
	e.step() // reads the five again, a new window opens
	e.wait(eventWindow - time.Second)
	e.step()
	if got := e.told(); len(got) != 0 {
		t.Fatalf("told before the window: %+v", got)
	}
	e.wait(time.Second)
	e.step()
	got := e.told()
	if len(got) != 1 || got[0].Total != 5 {
		t.Fatalf("told: %+v", got)
	}
	// Stopped again after the batch was told, whatever the place that was kept: no repeat.
	if err := e.st.SaveEventsCursor(e.ctx, "demo", store.EventCursor{}); err != nil {
		t.Fatal(err)
	}
	e.restart()
	e.step()
	e.wait(eventWindow)
	e.step()
	if n := len(e.told()); n != 1 {
		t.Errorf("%d notifications after a stop between the batch and the place", n)
	}
}

// The first start reads nothing of what the journal holds, and a rule that comes later wakes
// nothing of the past: only what is written after.
func TestTheFirstStartTellsNothingOfThePast(t *testing.T) {
	e := newEventsRig(t, createdRule)
	e.record(store.EvTopicCreated, "old", 20)
	e.step()
	e.wait(time.Hour)
	e.step()
	if got := e.told(); len(got) != 0 {
		t.Fatalf("told: %+v", got)
	}
	e.record(store.EvTopicCreated, "new", 1)
	e.step()
	e.wait(eventWindow)
	e.step()
	if got := e.told(); len(got) != 1 || got[0].Total != 1 || got[0].Items[0] != "new0" {
		t.Fatalf("told: %+v", got)
	}

	// With no rule the place goes on all the same: a rule added by a restart does not wake the
	// events of the days in between.
	none := newEventsRig(t)
	none.record(store.EvTopicCreated, "gone", 5)
	none.step()
	none.rules = []config.EventRule{createdRule}
	none.restart()
	none.step()
	none.wait(eventWindow)
	none.step()
	if got := none.told(); len(got) != 0 {
		t.Errorf("told: %+v", got)
	}
}

// A rule of another cluster tells nothing.
func TestARuleOfAnotherClusterTellsNothing(t *testing.T) {
	other := createdRule
	other.Clusters = []string{"elsewhere"}
	e := newEventsRig(t, other)
	e.step()
	e.record(store.EvTopicCreated, "fresh", 3)
	e.step()
	e.wait(eventWindow)
	e.step()
	if got := e.told(); len(got) != 0 {
		t.Errorf("told: %+v", got)
	}
}

// An event under a silence is not told, and the place goes on past it.
func TestASilencedEventIsNotToldAndThePlaceGoesOn(t *testing.T) {
	e := newEventsRig(t, createdRule)
	e.step()
	if _, err := e.st.AddSilence(e.ctx, store.Silence{Cluster: "demo", Until: e.clk.Now().Add(time.Hour).UnixMilli(), Author: "alice"}); err != nil {
		t.Fatal(err)
	}
	e.record(store.EvTopicCreated, "quiet", 2)
	e.step()
	e.wait(eventWindow)
	e.step()
	if got := e.told(); len(got) != 0 {
		t.Fatalf("told: %+v", got)
	}
	end, _, err := e.c.hist.LastEvent(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cur, ok, err := e.st.EventsCursor(e.ctx, "demo"); err != nil || !ok || cur != end {
		t.Errorf("place %+v (%v, %v), the journal ends at %+v", cur, ok, err, end)
	}
}

// What notified is forgotten with the weeks of the journal that go.
func TestWhatNotifiedGoesWithItsWeek(t *testing.T) {
	e := newEventsRig(t, createdRule)
	e.step()
	e.record(store.EvTopicCreated, "fresh", 2)
	e.step()
	e.wait(eventWindow)
	e.step()
	now := e.clk.Now().UnixMilli()
	if got, _ := e.st.NotifiedBetween(e.ctx, "demo", 0, now); len(got) != 2 {
		t.Fatalf("notified: %v", got)
	}
	if err := e.st.PruneEventNotified(e.ctx, "demo", now+1); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.st.NotifiedBetween(e.ctx, "demo", 0, now); len(got) != 0 {
		t.Errorf("notified after the prune: %v", got)
	}
}

// The read of what a rule already notified fails for the second rule of an event: the event, already in the batch
// of the first, comes again at the next cycle and is not added twice.
func TestAnEventIsNotAddedTwiceToABatchAfterAnError(t *testing.T) {
	e := newEventsRig(t, createdRule, anyTopic)
	e.step()
	failed := false
	e.tr.wasNotified = func(ctx context.Context, cluster string, ev store.Event, rule string) (bool, error) {
		if rule == anyTopic.Name && !failed {
			failed = true
			return false, errors.New("the store is busy")
		}
		return e.st.EventWasNotified(ctx, cluster, ev, rule)
	}
	e.record(store.EvTopicCreated, "prod.x", 1)
	if err := e.tr.step(e.ctx); err == nil {
		t.Fatal("no error to start from")
	}
	e.step()
	e.wait(eventWindow)
	e.step()
	got := e.told()
	if len(got) != 2 {
		t.Fatalf("told: %+v", got)
	}
	for _, n := range got {
		if n.Total != 1 {
			t.Errorf("%s told %d events for one: %+v", n.Rule, n.Total, n)
		}
	}
}
