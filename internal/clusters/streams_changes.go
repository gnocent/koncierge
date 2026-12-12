package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"koncierge/internal/store"
	"koncierge/internal/streams"
)

// streamsHistory is what the 15 days of history say of the internal topics: the events of their creation and
// deletion by application, and when each one first appeared (0: not known, it was there at the first capture).
type streamsHistory struct {
	Events   map[string][]streams.TopicEvent
	Appeared map[string]int64
	// Before holds the topics seen at the first capture: they existed before every change seen after it.
	Before map[string]bool
	// Read is false when the history could not be read: no change is then told.
	Read bool
	// First is the date of the first capture that read the cluster (ms), the start of what the history can say.
	First int64
}

// streamsHistoryStart is the date from which the history of the internal topics is told on the pages: the first capture
// that read the cluster, no older than the 15 days shown; 0 when the history was not read.
func streamsHistoryStart(h streamsHistory, now int64) int64 {
	if !h.Read || h.First == 0 {
		return 0
	}
	return max(h.First, now-streamsHistoryMs)
}

// streamsHistoryFrom builds the events of the internal topics of the applications from the journal (which dates a change
// between two captures) and from the intervals of the topics (which hold the identifiers, and tell a creation or a
// deletion that the journal does not hold: the journal says nothing of the first reading, nor when it could not be
// written). A deletion followed by a creation with the same identifier is not told apart here: ChangesOf drops it.
func streamsHistoryFrom(apps []string, journal []store.Event, lives []store.TopicLife, first int64) streamsHistory {
	return streamsHistoryFromSeen(apps, nil, journal, lives, first)
}

// streamsHistoryFromSeen is streamsHistoryFrom with the groups seen in 15 days: a topic belongs to the longest group
// among those of now and those seen, as the deduction says, so the leftovers of a gone group are not its neighbour's.
func streamsHistoryFromSeen(apps, seen []string, journal []store.Event, lives []store.TopicLife, first int64) streamsHistory {
	h := streamsHistory{Events: map[string][]streams.TopicEvent{}, Appeared: map[string]int64{}, Before: map[string]bool{}, Read: true, First: first}
	// told holds what the journal says, by topic, direction and identifier of the topic: the interval of the same topic
	// tells it again at another date (the capture that read it), which is not a second change. Without an identifier,
	// the date of the end of the stretch is the key.
	type at struct {
		topic   string
		created bool
		id      string
		hi      int64
	}
	told := map[at]bool{}
	appOf := streams.TopicAttacher(apps, seen)
	for _, ev := range journal {
		created := ev.Type == store.EvTopicCreated
		app := appOf(ev.Subject)
		if app == "" || (!created && ev.Type != store.EvTopicDeleted) {
			continue
		}
		var d struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(ev.Details, &d)
		h.Events[app] = append(h.Events[app], streams.TopicEvent{Topic: ev.Subject, Created: created, Lo: ev.TsLo, Hi: ev.TsHi, ID: d.ID})
		told[at{ev.Subject, created, "", ev.TsHi}] = true
		if d.ID != "" {
			told[at{ev.Subject, created, d.ID, 0}] = true
		}
	}
	// A life closed and reopened with the same identifier is one topic whose record was rewritten (a config, a min ISR,
	// a partition count changed): neither its end nor its next start is a change, whatever the journal told before.
	type lifeKey struct{ name, id string }
	opens, closes := map[lifeKey][]int64{}, map[lifeKey][]int64{}
	for _, l := range lives {
		if l.ID == "" {
			continue
		}
		opens[lifeKey{l.Name, l.ID}] = append(opens[lifeKey{l.Name, l.ID}], l.From)
		if l.To != 0 {
			closes[lifeKey{l.Name, l.ID}] = append(closes[lifeKey{l.Name, l.ID}], l.To)
		}
	}
	reopened := func(l store.TopicLife) bool {
		return l.ID != "" && l.To != 0 && slices.ContainsFunc(opens[lifeKey{l.Name, l.ID}], func(f int64) bool { return f >= l.To })
	}
	continued := func(l store.TopicLife) bool {
		return l.ID != "" && slices.ContainsFunc(closes[lifeKey{l.Name, l.ID}], func(t int64) bool { return t <= l.From })
	}
	earliest := map[string]int64{}
	for _, l := range lives {
		app := appOf(l.Name)
		if app == "" {
			continue
		}
		if old, ok := earliest[l.Name]; !ok || l.From < old {
			earliest[l.Name] = l.From
		}
		if l.From > first && !continued(l) {
			if !(l.ID != "" && told[at{l.Name, true, l.ID, 0}]) && !told[at{l.Name, true, "", l.From}] {
				h.Events[app] = append(h.Events[app], streams.TopicEvent{Topic: l.Name, Created: true, Hi: l.From, ID: l.ID})
			}
		}
		if l.To != 0 && !reopened(l) && !(l.ID != "" && told[at{l.Name, false, l.ID, 0}]) && !told[at{l.Name, false, "", l.To}] {
			h.Events[app] = append(h.Events[app], streams.TopicEvent{Topic: l.Name, Hi: l.To, ID: l.ID})
		}
	}
	for name, from := range earliest {
		if from > first {
			h.Appeared[name] = from
		} else {
			h.Before[name] = true
		}
	}
	return h
}

// streamsEventsFrom is where the journal is read from: the 15 days, or further back when an internal topic lives
// since before them. A topic left by a change older than the 15 days keeps its verdict as long as nothing writes
// it, which needs the date of that change: the first life known of the topic is already in the base.
func streamsEventsFrom(lives []store.TopicLife, from int64) int64 {
	for _, l := range lives {
		if l.From > 0 && l.From < from {
			from = l.From
		}
	}
	return from
}

// streamsHistoryOf reads the journal and the intervals of the internal topics over the 15 days up to now (ms).
func (c *Cluster) streamsHistoryOf(ctx context.Context, apps, seen []string, now int64) streamsHistory {
	if c.hist == nil {
		return streamsHistory{}
	}
	from := now - streamsHistoryMs
	first, err := c.hist.FirstCaptureRead(ctx)
	if err != nil || first == 0 {
		return streamsHistory{}
	}
	lives, err := c.hist.InternalTopicLives(ctx, from, now)
	if err != nil {
		return streamsHistory{}
	}
	from = streamsEventsFrom(lives, from)
	journal, err := c.streamsMemo.journal.readCovered(from, now, c.streamsLastReadAt(ctx), func(from, to int64) ([]store.Event, error) {
		var out []store.Event
		var cur *store.EventCursor
		for {
			page, next, err := c.hist.Events(ctx, from, to, []string{store.EvTopicCreated, store.EvTopicDeleted}, 1000, cur)
			if err != nil {
				return nil, err
			}
			out = append(out, page...)
			if next == nil || len(page) == 0 {
				return out, nil
			}
			cur = next
		}
	})
	if err != nil {
		return streamsHistory{}
	}
	return streamsHistoryFromSeen(apps, seen, journal, lives, first)
}

// streamsLastReadAt is the date of the last capture that read the cluster; 0 when it is not known (the journal is then read whole).
func (c *Cluster) streamsLastReadAt(ctx context.Context) int64 {
	k, err := c.hist.LastReadCapture(ctx)
	if err != nil || k == nil {
		return 0
	}
	return k.TS
}

// streamsChanges gives the changes of topology of an application over the 15 days, oldest first, from a history that was
// read; nil when it could not be. The page of the application tells them, and the timeline of the cluster will put them
// on its strip (D4b, v34).
func (c *Cluster) streamsChanges(h streamsHistory, app string) []streams.Change {
	if !h.Read {
		return nil
	}
	return streams.ChangesOf(slices.Clone(h.Events[app]))
}

// streamsChangesSince keeps the changes of the 15 days shown up to now: the history reads further back, for the verdict
// of the abandoned topics only, and the page and the repartitions do not tell what is older.
func streamsChangesSince(ch []streams.Change, now int64) []streams.Change {
	if ch == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(ch), func(c streams.Change) bool { return c.At < now-streamsHistoryMs })
}

// streamsJournalLate is how far before the end of the last reading an increment starts again: a capture stamped before
// that date may be written after the reading.
const streamsJournalLate = 3_600_000

// streamsJournal keeps the journal of the topics read by the passes: what precedes the last reading does not change, the
// next pass reads the increment only.
type streamsJournal struct {
	mu     sync.Mutex
	ok     bool
	from   int64
	upTo   int64
	events []store.Event // newest first, as a whole reading gives them
}

// read gives the events of [from, now], the same as one reading of all of it: a window that starts earlier than the
// memory, or that goes back in time, reads everything again.
func (j *streamsJournal) read(from, now int64, fetch func(from, to int64) ([]store.Event, error)) ([]store.Event, error) {
	return j.readCovered(from, now, now, fetch)
}

// readCovered is read when the history is known to be written up to covered only (the last capture that read, before now):
// the next increment starts from there, less the margin, so an event dated before a stop but written after it is not lost.
func (j *streamsJournal) readCovered(from, now, covered int64, fetch func(from, to int64) ([]store.Event, error)) ([]store.Event, error) {
	covered = min(covered, now)
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.ok || from < j.from || now < j.upTo {
		all, err := fetch(from, now)
		if err != nil {
			return nil, err
		}
		j.ok, j.from, j.upTo, j.events = true, from, covered, all
		return slices.Clone(all), nil
	}
	start := max(j.upTo-streamsJournalLate, from)
	fresh, err := fetch(start, now)
	if err != nil {
		return nil, err
	}
	kept := make([]store.Event, 0, len(j.events))
	for _, e := range j.events {
		if e.TsHi >= from && e.TsHi < start {
			kept = append(kept, e)
		}
	}
	j.from, j.upTo, j.events = from, covered, append(fresh, kept...)
	return slices.Clone(j.events), nil
}
