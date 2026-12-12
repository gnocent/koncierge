package collector

import (
	"context"
	"slices"
	"strings"
	"sync"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// coordLostReadings is how many readings in a row must miss a known group, its partition of __consumer_offsets explaining
// it, before it is told: a leader that changes during a rolling restart does not show.
const coordLostReadings = 2

// coordLostWatch follows the groups whose coordinator is not reached any more. It is in memory. "Known" is judged group by
// group: a group is known from the last reading where it was listed; it stops being known when the partition that holds
// it has a leader the collection reaches and the group is not listed (it was deleted, possibly while another partition was
// in trouble, and it will never be named if its own partition falls later). At the start the groups of the last capture
// are known.
type coordLostWatch struct {
	mu    sync.Mutex
	known map[string]int32 // group -> coordinator at the last reading that listed it
	lost  map[string]*coordLostGroup
}

type coordLostGroup struct {
	count int
	cause string
	since int64
}

// seed makes known the groups of the last capture, only when nothing was read since the start.
func (w *coordLostWatch) seed(groups map[string]int32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.known == nil {
		w.known = map[string]int32{}
	}
	for g, b := range groups {
		if _, in := w.known[g]; !in {
			w.known[g] = b
		}
	}
}

// observe takes a reading of the topology at the date now (Unix ms). A reading without the topic __consumer_offsets says
// nothing. When the groups could not all be listed (GroupsIncomplete), a missing group is not judged deleted, but a group
// whose partition has no leader reached is still counted: the partition explains it.
func (w *coordLostWatch) observe(topo *source.Topology, now int64) {
	if topo.Topic(source.OffsetsTopic) == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.known == nil {
		w.known = map[string]int32{}
	}
	if w.lost == nil {
		w.lost = map[string]*coordLostGroup{}
	}
	listed := make(map[string]bool, len(topo.Groups))
	for i := range topo.Groups {
		g := &topo.Groups[i]
		listed[g.Name] = true
		w.known[g.Name] = g.Coordinator
		delete(w.lost, g.Name)
	}
	for name := range w.known {
		if listed[name] {
			continue
		}
		cause := diag.CoordLostCause(topo, name)
		switch {
		case cause != "":
			l := w.lost[name]
			if l == nil {
				l = &coordLostGroup{since: now}
				w.lost[name] = l
			}
			l.count++
			l.cause = cause
		case !topo.GroupsIncomplete: // its partition is reached and it is not there: gone
			delete(w.known, name)
			delete(w.lost, name)
		default: // not judged
			delete(w.lost, name)
		}
	}
}

// due gives the groups missed by coordLostReadings readings in a row, ordered by group; nil when there is none.
func (w *coordLostWatch) due() []diag.CoordLost {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []diag.CoordLost
	for name, l := range w.lost {
		if l.count < coordLostReadings {
			continue
		}
		b, ok := w.known[name]
		if !ok {
			b = -1
		}
		out = append(out, diag.CoordLost{Group: name, Broker: b, Cause: l.cause, Since: l.since})
	}
	slices.SortFunc(out, func(a, b diag.CoordLost) int { return strings.Compare(a.Group, b.Group) })
	return out
}

// readCoordinators picks up the groups of the last capture as the known ones.
func (c *Cluster) readCoordinators(ctx context.Context) {
	groups, err := c.hist.LastGroups(ctx)
	if err != nil {
		c.log.Warn("the groups of the last capture are not read, the coordinators lost are not seeded", "err", err)
		return
	}
	c.coordLost.seed(groups)
}
