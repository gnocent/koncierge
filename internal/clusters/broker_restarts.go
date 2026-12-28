package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"

	"koncierge/internal/store"
)

// restartCounts counts the returns (broker_restarted) of each broker after a date (ms): the one count of the route of the life of a
// broker and of the seuil broker_restarts.
func restartCounts(events []store.Event, from int64) map[string]int {
	out := map[string]int{}
	for _, e := range events {
		if e.Type == store.EvBrokerRestarted && restartAt(e) > from {
			out[e.Subject]++
		}
	}
	return out
}

// eventsPage is the size of a page of events read for the runs.
var eventsPage = 5000

// errTooManyEvents says that eventsOf gave up: there is more than it reads.
var errTooManyEvents = errors.New("more than 20 pages of events")

// eventsOf reads every event of the filter between two dates (newest first), page after page: a broker that restarts in a loop does
// not push the others out of one page. Too many pages is an error, never a short list taken for the whole.
func (c *Cluster) eventsOf(ctx context.Context, from, to int64, f store.EventFilter) ([]store.Event, error) {
	var all []store.Event
	var cur *store.EventCursor
	for range 20 {
		page, next, err := c.hist.SearchEvents(ctx, from, to, f, eventsPage, cur)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if next == nil {
			return all, nil
		}
		cur = next
	}
	return nil, errTooManyEvents
}

// restartAt is the date of a return: the one the details keep when the event is written at the bounds of a capture (a return
// from before the week of the file), the end of its window otherwise.
func restartAt(e store.Event) int64 {
	var d struct {
		At int64 `json:"at"`
	}
	if json.Unmarshal(e.Details, &d) == nil && d.At > 0 {
		return d.At
	}
	return e.TsHi
}

// restartsMemo keeps the counts of the last capture: the history is read once per capture, not once per rule or per request.
type restartsMemo struct {
	mu     sync.Mutex
	at     int64
	values map[int32]float64
	ok     bool
}

// restartValues gives the number of returns over 24 hours of each broker of the reading; none when the log of the metadata is not
// read (a cluster without controllers declared, a refusal, a failure) or the history is not there: that is no 0.
func (c *Cluster) restartValues(at int64, brokers []int32) (map[int32]float64, bool) {
	m := &c.restarts
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.at == at && m.values != nil {
		return m.values, m.ok
	}
	m.at, m.values, m.ok = at, nil, false
	if c.hist == nil || c.runsState() != runsLive {
		return nil, false
	}
	now := c.clk.Now().UnixMilli()
	from := now - runsCountWindow.Milliseconds()
	if since, known := c.runsSince(); !known || since >= now {
		return nil, false // nothing was observed yet: that is no 0
	}
	events, err := c.eventsOf(context.Background(), from, now, store.EventFilter{Types: []string{store.EvBrokerRestarted}})
	if err != nil {
		return nil, false
	}
	counts := restartCounts(events, from)
	m.values = make(map[int32]float64, len(brokers))
	for _, id := range brokers {
		m.values[id] = float64(counts[strconv.Itoa(int(id))])
	}
	// A broker that restarts in a loop is absent from some captures: the tracker would break its count and never reach
	// the delay of the rule. Every broker that came back over the window is read, listed or not.
	for subject, n := range counts {
		if id, err := strconv.ParseInt(subject, 10, 32); err == nil {
			m.values[int32(id)] = float64(n)
		}
	}
	m.ok = true
	return m.values, true
}

// restartValues is the reading of a rule on broker.restarts_24h, for the brokers of the topology.
func (s *ruleSources) restartValues() map[int32]float64 {
	t := s.v.Topology
	if t == nil {
		return nil
	}
	ids := make([]int32, 0, len(t.Brokers))
	for _, b := range t.Brokers {
		ids = append(ids, b.ID)
	}
	values, _ := s.c.restartValues(t.At, ids)
	return values
}
