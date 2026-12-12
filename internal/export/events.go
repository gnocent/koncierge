package export

import (
	"context"
	"errors"
	"time"
)

// Events leave on their own pace, apart from the figures. Each target has its
// own place in each stream of events and moves it only after the target took
// what was read: a target that is down keeps its place and gets everything when
// it is back, as long as the sources still hold it, and a slow target delays
// nothing but itself. What a target refuses for good (a Permanent error) is
// counted and given up, since sending it again would only hold back the events
// that follow.

const (
	// eventEvery is how often a target is offered the events that came since,
	// and eventPage how many it is given at a time.
	eventEvery = 10 * time.Second
	eventPage  = 1000
	// eventBackfill is how far back a target that has no place yet begins: not
	// at all. A new target gets what comes next, not the fifteen days of the
	// history, which would flood it and which it did not ask for.
	eventBackfill time.Duration = 0
)

// Cursor is a place in a stream of events: the events that follow it have not
// been read. A stream ordered by date counts TS and ID, one that counts by id
// leaves TS at 0.
type Cursor struct{ TS, ID int64 }

// Page is what a stream gives after a cursor.
type Page struct {
	// Events follow the cursor, oldest first; fewer than asked means the end of
	// the stream was reached.
	Events []Event
	// Next is the cursor after the events, or after a gap when there are none.
	Next Cursor
	// Skipped counts the events that the source no longer holds and that were
	// never read, removed by its retention while the target was away. A gap whose
	// size is not known counts for one.
	Skipped int
}

// EventSource holds the streams of events: one per cluster for the history of
// its changes, one for the audit trail and one for the phases of the alerts.
type EventSource interface {
	// Streams names the streams, the same ones each time.
	Streams() []string
	// Start gives the cursor from which a target with no place in a stream
	// begins: the events dated within back before now follow it.
	Start(ctx context.Context, stream string, back time.Duration) (Cursor, error)
	// Read gives up to limit events after the cursor.
	Read(ctx context.Context, stream string, after Cursor, limit int) (Page, error)
}

// CursorStore keeps the place of each target in each stream, over restarts.
type CursorStore interface {
	// LoadCursor gives the place of a target in a stream, false when it has none.
	LoadCursor(ctx context.Context, target, stream string) (Cursor, bool, error)
	SaveCursor(ctx context.Context, target, stream string, c Cursor) error
}

// KindSource says that the failure is that of the source of the events, not of
// the target.
const KindSource = "source"

// SetEvents has Run send the events of the source to every target, keeping their
// places in the store. It must be called before Run; without it only the figures
// are sent.
func (r *Runner) SetEvents(src EventSource, cursors CursorStore) {
	r.events, r.cursors = src, cursors
}

// PlaceEvents gives every target its place in every stream, at the end of the
// stream for a target that has none, so that what happens after it is sent
// whatever the time the first round of a target takes to begin or to get through
// the streams. A failure is logged and left to the first round, which tries again.
// It must be called after SetEvents and before Run: the places of a target are not
// guarded against a round that runs at the same time.
func (r *Runner) PlaceEvents(ctx context.Context) {
	if r.events == nil {
		return
	}
	for _, t := range r.sinks {
		for _, stream := range r.events.Streams() {
			if _, err := r.place(ctx, t, stream); err != nil {
				r.log.Warn("the place of the events could not be set", "target", t.stats.Name, "stream", stream, "err", err)
			}
		}
	}
}

// sendEvents sends the events to one target until ctx ends: at once, then every
// eventEvery.
func (r *Runner) sendEvents(ctx context.Context, t *target) {
	for {
		r.pump(ctx, t)
		select {
		case <-ctx.Done():
			return
		case <-r.clk.After(eventEvery):
		}
	}
}

// pump brings a target up to date with every stream. The first failure of the
// target ends the round: the next one tries again from the same place.
func (r *Runner) pump(ctx context.Context, t *target) {
	for _, stream := range r.events.Streams() {
		if ctx.Err() != nil || !r.pumpStream(ctx, t, stream) {
			return
		}
	}
}

// pumpStream sends what a stream holds after the place of the target, page by
// page, and reports whether the target can go on with the next stream.
func (r *Runner) pumpStream(ctx context.Context, t *target, stream string) bool {
	cur, err := r.place(ctx, t, stream)
	if err != nil {
		if ctx.Err() == nil {
			r.eventFailed(t, stream, KindSource, err.Error())
		}
		return ctx.Err() == nil
	}
	for ctx.Err() == nil {
		var page Page
		err := r.guarded(t, func() (err error) {
			page, err = r.events.Read(ctx, stream, cur, eventPage)
			return err
		})
		if err == nil && len(page.Events) > 0 && page.Next == cur {
			err = errors.New("the stream gave events and did not move on")
		}
		if err != nil {
			if ctx.Err() == nil { // a stop is not a failure of the source
				r.eventFailed(t, stream, KindSource, err.Error())
			}
			return ctx.Err() == nil
		}
		sent := len(page.Events)
		if sent > 0 {
			sctx, cancel := context.WithTimeout(ctx, r.cfg.Interval)
			err := r.guarded(t, func() error { return t.sink.SendEvents(sctx, page.Events) })
			cancel()
			switch {
			case err == nil:
			case Permanent(err):
				// The target refuses these events and always will: the place moves
				// past them, or they would hold back the ones that follow for ever.
				rejected := refusedOf(err, sent)
				sent -= rejected
				r.eventsRejected(t, stream, rejected, KindOf(err))
			default:
				if ctx.Err() == nil { // a stop is not a failure of the target
					r.eventFailed(t, stream, KindOf(err), detailOf(err))
				}
				return false
			}
		}
		// The place moves once the target has the events, never before, and even
		// when a stop has begun since: it has them. If it cannot be kept, a
		// restart sends the last page again, which is at least once.
		if page.Next != cur {
			if err := r.cursors.SaveCursor(context.WithoutCancel(ctx), t.stats.Name, stream, page.Next); err != nil {
				t.mu.Lock()
				t.stats.EventErrors++
				t.mu.Unlock()
				r.log.Warn("the place of the events could not be kept", "target", t.stats.Name, "stream", stream, "err", err)
			}
			cur = page.Next
			t.cursors[stream] = cur
		}
		r.eventsDone(t, stream, sent, page.Skipped)
		if len(page.Events) < eventPage {
			return true
		}
	}
	return false
}

// place gives the place of the target in a stream: the one kept, or, for a
// target that has none, the start of the stream, which is kept at once so that a
// restart does not begin again from a later now.
func (r *Runner) place(ctx context.Context, t *target, stream string) (Cursor, error) {
	if c, ok := t.cursors[stream]; ok {
		return c, nil
	}
	c, ok, err := r.cursors.LoadCursor(ctx, t.stats.Name, stream)
	if err == nil && !ok {
		if c, err = r.events.Start(ctx, stream, eventBackfill); err == nil {
			err = r.cursors.SaveCursor(ctx, t.stats.Name, stream, c)
		}
	}
	if err != nil {
		return c, err
	}
	t.cursors[stream] = c
	return c, nil
}

// refusedOf says how many of the n events of a send the target refused for good,
// as the sink counted them, all of them when it did not.
func refusedOf(err error, n int) int {
	var e *Error
	if errors.As(err, &e) && e.Refused > 0 {
		return min(e.Refused, n)
	}
	return n
}

// rejectWarnEvery bounds how often a target that refuses events is told in the
// log.
const rejectWarnEvery = time.Hour

// eventsRejected counts the events that a target refused for good, and tells the
// log at most once an hour per target, with the kind and nothing of the answer:
// the detail of a refusal may quote the document.
func (r *Runner) eventsRejected(t *target, stream string, n int, kind string) {
	now := r.clk.Now()
	t.mu.Lock()
	t.stats.EventsRejected += int64(n)
	total := t.stats.EventsRejected
	tell := t.rejectTold.IsZero() || now.Sub(t.rejectTold) >= rejectWarnEvery
	if tell {
		t.rejectTold = now
	}
	t.mu.Unlock()
	if tell {
		r.log.Warn("events refused by the target for good: given up", "target", t.stats.Name, "stream", stream, "kind", kind, "rejected_total", total)
	}
}

// eventsDone counts what went through to a target, tells the log that a stream
// is back after a failure, and what retention took before it could be sent:
// once, the place is past it.
func (r *Runner) eventsDone(t *target, stream string, sent, skipped int) {
	t.mu.Lock()
	t.stats.EventsSent += int64(sent)
	t.stats.EventsSkipped += int64(skipped)
	_, failed := t.eventFailing[stream]
	delete(t.eventFailing, stream)
	t.mu.Unlock()
	if skipped > 0 {
		r.log.Warn("events lost to retention before they were sent", "target", t.stats.Name, "stream", stream, "skipped", skipped)
	}
	if failed {
		r.log.Info("events back", "target", t.stats.Name, "stream", stream)
	}
}

// eventFailed counts a failure of the events of a stream and tells the log when
// it starts and when its kind changes. The detail is what the sink vouched for,
// or the words of the source of the events, which hold no secret.
func (r *Runner) eventFailed(t *target, stream, kind, detail string) {
	t.mu.Lock()
	t.stats.EventErrors++
	tell := t.eventFailing[stream] != kind
	t.eventFailing[stream] = kind
	t.mu.Unlock()
	if tell {
		r.log.Warn("events not sent", "target", t.stats.Name, "stream", stream, "kind", kind, "detail", detail)
	}
}
