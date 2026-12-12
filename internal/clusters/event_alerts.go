package clusters

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The alerts on events (alerts.events): a tracker per cluster reads the new events of its journal
// and gives each rule the ones it watches. A rule does not notify at the first event: its first
// event opens a window of eventWindow, everything the rule sees meanwhile joins it, and one
// notification tells the whole batch when the window ends (a burst of 400 topics is one message,
// whichever cycles of reading it falls across). So a notification leaves eventWindow after the
// first event of its batch at the soonest, and eventsEvery later at the latest.
//
// The place reached in the journal is kept per cluster and moves only past what is dealt with: an
// event that matches no rule, or that a sent batch holds. While a window is open the kept place
// stays before its first event, so that a restart reads the window again and groups it whole;
// what a rule already notified is in event_notified and is not told twice.

const (
	eventsEvery = 10 * time.Second // how often the journal is read
	eventWindow = time.Minute      // how long a rule waits after its first event
	eventPage   = 500              // events read at once
)

// eventAlerts is what the registry keeps to follow the journals: the store that holds the places
// and the record of what notified, and the rules.
type eventAlerts struct {
	st *store.Store
	// rules is the list of the file, replaced as a whole when the settings change (SwapEventRules): the followers read it at each pass.
	rules atomic.Pointer[[]config.EventRule]
}

// SetEventRules has Run follow the journal of every cluster for the rules of alerts.events, which
// notify through the engine of SetAlerts. st keeps the place reached in each journal and what each
// event notified. It must be called after SetAlerts and before Run.
func (r *Registry) SetEventRules(st *store.Store, rules []config.EventRule) {
	e := &eventAlerts{st: st}
	e.rules.Store(&rules)
	r.events = e
}

// SwapEventRules puts a new list of rules on events in force while the server runs: the followers of the journals read it at their
// next pass (a window that is open keeps its events, filtered by the new rule; a rule that was taken out or is cut here loses its
// batch without a message), and the replays of the rules that are gone are forgotten. A registry that follows no events does nothing.
func (r *Registry) SwapEventRules(rules []config.EventRule) {
	if r.events == nil {
		return
	}
	r.events.rules.Store(&rules)
	for _, c := range r.list {
		c.forgetEventReplays(r.eventRulesOf(c.Cfg.ID))
	}
}

// forgetEventReplays drops the replays of the rules on events that the cluster does not follow any more.
func (c *Cluster) forgetEventReplays(kept []config.EventRule) {
	keep := map[string]bool{}
	for i := range kept {
		keep[eventJob(&kept[i]).key] = true
	}
	c.replay.forget(func(key string) bool { return !strings.HasPrefix(key, "e|") || keep[key] })
}

// followEvents reads the journal of a cluster until ctx ends.
func (r *Registry) followEvents(ctx context.Context, c *Cluster) {
	t := newEventTracker(c.Cfg.ID, c.hist, r.events.st, r.alerts, r.eventRulesOf(c.Cfg.ID), r.clk, r.log)
	t.list = func() []config.EventRule { return r.eventRulesOf(c.Cfg.ID) }
	for {
		t.safeStep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-r.clk.After(eventsEvery):
		}
	}
}

// eventBatch is what a rule has seen since its first event, not told yet.
type eventBatch struct {
	rule   config.EventRule
	opened time.Time
	// before is the place just before its first event: where a reader that starts again reads it.
	before store.EventCursor
	events []store.Event
}

// eventTracker follows the journal of one cluster.
type eventTracker struct {
	cluster string
	hist    *store.History
	st      *store.Store
	eng     *alerts.Engine
	rules   []config.EventRule
	// list gives the rules of the cluster as they are now; nil: the rules never change (the tests).
	list func() []config.EventRule
	clk  clock.Clock
	log  *slog.Logger

	// wasNotified says whether a rule already notified an event: the store's, a field for the tests.
	wasNotified func(ctx context.Context, cluster string, ev store.Event, rule string) (bool, error)

	started bool
	read    store.EventCursor // the journal is read up to there
	saved   store.EventCursor // what the store keeps
	batches map[string]*eventBatch
	pruned  time.Time
}

func newEventTracker(cluster string, hist *store.History, st *store.Store, eng *alerts.Engine, rules []config.EventRule, clk clock.Clock, log *slog.Logger) *eventTracker {
	return &eventTracker{cluster: cluster, hist: hist, st: st, eng: eng, rules: rules, clk: clk, log: log, batches: map[string]*eventBatch{}, wasNotified: st.EventWasNotified}
}

// safeStep is step, whose fault stays there, like one in a cycle of alerts.
func (t *eventTracker) safeStep(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			t.log.Error("alerts on events: the reading broke", "cluster", t.cluster, "panic", p)
		}
	}()
	if err := t.step(ctx); err != nil && ctx.Err() == nil {
		t.log.Error("alerts on events", "cluster", t.cluster, "err", err)
	}
}

// before says whether a place of the journal comes before another: the pair (date, id) is the order.
func before(a, b store.EventCursor) bool {
	return cmp.Or(cmp.Compare(a.TS, b.TS), cmp.Compare(a.ID, b.ID)) < 0
}

// step reads what the journal gained, hands it to the rules, and tells the batches whose window
// has ended.
func (t *eventTracker) step(ctx context.Context) error {
	if t.list != nil {
		t.swap(t.list())
	}
	if !t.started {
		if err := t.start(ctx); err != nil {
			return err
		}
	}
	if len(t.rules) == 0 {
		// Nothing to tell, but the place goes on: a rule added later does not wake what came before.
		if err := t.skipToEnd(ctx); err != nil {
			return err
		}
	} else if err := t.readNew(ctx); err != nil {
		return err
	}
	if err := t.flush(ctx); err != nil {
		return err
	}
	if err := t.save(ctx); err != nil {
		return err
	}
	t.prune(ctx)
	return nil
}

// swap puts the rules in force. A rule that stays under the same name keeps its window: its events are filtered again by the new
// rule (types, objects, environments), a window that is left empty goes, and what leaves is told with the severity of the new rule.
// A rule that was taken out, or is cut in this cluster, loses its window, and nothing is told of it. A rule that is added sees the
// events read from now on, not those that came before.
func (t *eventTracker) swap(next []config.EventRule) {
	if sameEventRules(t.rules, next) {
		return
	}
	t.rules = next
	for name, b := range t.batches {
		i := slices.IndexFunc(next, func(r config.EventRule) bool { return r.Name == name })
		if i < 0 {
			delete(t.batches, name)
			continue
		}
		b.rule = next[i]
		b.events = slices.DeleteFunc(b.events, func(ev store.Event) bool { return !b.rule.Matches(t.cluster, ev.Type, ev.Subject) })
		if len(b.events) == 0 {
			delete(t.batches, name)
		}
	}
}

func sameEventRules(a, b []config.EventRule) bool {
	return slices.EqualFunc(a, b, func(x, y config.EventRule) bool {
		return x.Name == y.Name && x.Match == y.Match && x.Except == y.Except && x.Severity == y.Severity &&
			slices.Equal(x.Types, y.Types) && slices.Equal(x.Clusters, y.Clusters) && slices.Equal(x.OffIn, y.OffIn)
	})
}

// start takes the place the store keeps. The first time, with none, it is the end of the journal: the
// events already in it are not told.
func (t *eventTracker) start(ctx context.Context) error {
	cur, ok, err := t.st.EventsCursor(ctx, t.cluster)
	if err != nil {
		return err
	}
	if !ok {
		if cur, err = t.end(ctx); err != nil {
			return err
		}
		if err := t.st.SaveEventsCursor(ctx, t.cluster, cur); err != nil {
			return err
		}
	}
	t.read, t.saved, t.started = cur, cur, true
	return nil
}

// end is the place of the last event of the journal; with none, its start.
func (t *eventTracker) end(ctx context.Context) (store.EventCursor, error) {
	cur, _, err := t.hist.LastEvent(ctx)
	return cur, err
}

func (t *eventTracker) skipToEnd(ctx context.Context) error {
	cur, err := t.end(ctx)
	if err == nil && before(t.read, cur) {
		t.read = cur
	}
	return err
}

// readNew reads the events written since the last place, to the end of the journal.
func (t *eventTracker) readNew(ctx context.Context) error {
	for {
		fw, err := t.hist.EventsAfter(ctx, t.read, eventPage)
		if err != nil {
			return err
		}
		for _, ev := range fw.Events {
			if err := t.take(ctx, ev); err != nil {
				return err
			}
			t.read = store.EventCursor{TS: ev.TsHi, ID: ev.ID}
		}
		if len(fw.Events) < eventPage {
			return nil
		}
	}
}

// take gives an event to each rule that watches it. A rule that already notified it (the batch was
// sent, then the place was not kept: a stop between the two) does not see it again.
func (t *eventTracker) take(ctx context.Context, ev store.Event) error {
	for _, rule := range t.rules {
		if !rule.Matches(t.cluster, ev.Type, ev.Subject) {
			continue
		}
		if done, err := t.wasNotified(ctx, t.cluster, ev, rule.Name); err != nil || done {
			if err != nil {
				return err
			}
			continue
		}
		b := t.batches[rule.Name]
		if b == nil {
			b = &eventBatch{rule: rule, opened: t.clk.Now(), before: t.read}
			t.batches[rule.Name] = b
		}
		// An error on a later rule left the place before this event: it comes again, and this batch has it.
		if n := len(b.events); n > 0 && b.events[n-1].ID == ev.ID {
			continue
		}
		b.events = append(b.events, ev)
	}
	return nil
}

// flush tells the batches whose window has ended, the oldest first. A batch that could not be
// queued stays, and is tried again at the next step.
func (t *eventTracker) flush(ctx context.Context) error {
	now := t.clk.Now()
	var due []*eventBatch
	for _, b := range t.batches {
		if !now.Before(b.opened.Add(eventWindow)) {
			due = append(due, b)
		}
	}
	slices.SortFunc(due, func(a, b *eventBatch) int {
		return cmp.Or(a.opened.Compare(b.opened), cmp.Compare(a.rule.Name, b.rule.Name))
	})
	for _, b := range due {
		if _, err := t.eng.NotifyEvents(ctx, t.cluster, b.rule, b.events); err != nil {
			return err
		}
		delete(t.batches, b.rule.Name)
	}
	return nil
}

// save keeps the place that a restart reads from: where the journal is read, or just before the
// first event of the oldest window still open.
func (t *eventTracker) save(ctx context.Context) error {
	at := t.read
	for _, b := range t.batches {
		if before(b.before, at) {
			at = b.before
		}
	}
	if at == t.saved {
		return nil
	}
	if err := t.st.SaveEventsCursor(ctx, t.cluster, at); err != nil {
		return err
	}
	t.saved = at
	return nil
}

// prune forgets, once an hour, what notified for the events of the weeks the journal no longer holds.
func (t *eventTracker) prune(ctx context.Context) {
	now := t.clk.Now()
	if now.Sub(t.pruned) < time.Hour {
		return
	}
	t.pruned = now
	if from := t.hist.JournalStart(); from > 0 {
		if err := t.st.PruneEventNotified(ctx, t.cluster, from); err != nil {
			t.log.Error("alerts on events: the record of what notified could not be pruned", "cluster", t.cluster, "err", err)
		}
	}
}
