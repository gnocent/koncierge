package collector

import (
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// noPositionGrace is how long a group may have members on a topic that is written to, and no position on it,
// before it is told (group_no_position): a group that has just joined has not committed yet. It is counted on
// the clock of the collector from the later of two readings: the first that saw the pair, and the first that saw the
// end of the log of the topic rise (a consumer on a topic that nobody wrote to has had nothing to commit until then).
// A restart of Koncierge starts it again, and nothing is ever told sooner than it was seen.
const noPositionGrace = 5 * time.Minute

// NoPositionGrace is that delay, for who says the threshold.
const NoPositionGrace = noPositionGrace

// noPositionWatch follows, reading after reading, the pairs group-topic where members are assigned the topic and the
// group has no position on it: the consumer that stays on a topic deleted and made again, whose commits the broker
// refuses (UNKNOWN_TOPIC_ID), is the case. It is in memory. A pair is forgotten when a position appears, when the
// group is gone, or when no member has been assigned the topic for longer than the grace: a rebalance, which empties
// an assignment for a while and changes the epoch of the group, does not start the delay again.
type noPositionWatch struct {
	mu    sync.Mutex
	pairs map[string]map[string]*noPositionPair // group, topic
}

type noPositionPair struct {
	since int64 // the first reading that saw the pair, Unix ms
	// end is the end of the log of the topic at the first reading that knew it, written says that it rose since.
	end      int64
	endKnown bool
	written  bool
	// writtenAt is the date, Unix ms, of the last reading that knew the end of the log before it rose (the first write
	// happened between that reading and the one that saw it): the earliest the first write may have been. 0 while the
	// topic is mute. lastAt is the date of the last reading that knew the end.
	writtenAt, lastAt int64
	// unassigned is since when no member holds the topic, 0 while one does.
	unassigned int64
}

// see notes the end of the log of the topic at the reading of the date now (Unix ms). The rule: the first write is
// dated from the last reading that still saw the log unmoved, since it happened after that one, so that the grace is
// counted from the earliest moment it can have started.
func (p *noPositionPair) see(now, end int64, known bool) {
	if !known {
		return
	}
	switch {
	case !p.endKnown:
		p.end, p.endKnown = end, true
	case end > p.end && !p.written: // the first reading that saw it rise
		p.written, p.writtenAt = true, p.lastAt
	case end < p.end && !p.written: // the log began again
		p.end = end
	}
	p.lastAt = now
}

// observe takes a reading of the groups (topo) and of the positions (s), at the date now (Unix ms); end gives the
// end of the log of a topic. A group that could not be described, or whose positions could not be read, is not
// judged: nothing changes for it. A reading whose positions failed altogether says nothing.
func (w *noPositionWatch) observe(topo *source.Topology, s *source.OffsetsSample, now int64, end func(topic string) (int64, bool)) {
	if slices.ContainsFunc(s.Errors, func(e string) bool { return strings.HasPrefix(e, "commits:") }) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pairs == nil {
		w.pairs = map[string]map[string]*noPositionPair{}
	}
	listed := make(map[string]bool, len(topo.Groups))
	for i := range topo.Groups {
		g := &topo.Groups[i]
		listed[g.Name] = true
		if _, unread := s.GroupErrors[g.Name]; unread || g.Undescribed {
			continue
		}
		if g.Type != "consumer" && !classic(g) {
			delete(w.pairs, g.Name)
			continue
		}
		assigned := map[string]bool{}
		for _, m := range g.Members {
			for topic, parts := range m.Assigned {
				if len(parts) > 0 {
					assigned[topic] = true
				}
			}
		}
		commits := s.Commits[g.Name]
		for topic := range assigned {
			if len(commits[topic]) > 0 {
				delete(w.pairs[g.Name], topic)
				continue
			}
			if w.pairs[g.Name] == nil {
				w.pairs[g.Name] = map[string]*noPositionPair{}
			}
			p := w.pairs[g.Name][topic]
			if p == nil {
				p = &noPositionPair{since: now}
				w.pairs[g.Name][topic] = p
			}
			p.unassigned = 0
			e, known := end(topic)
			p.see(now, e, known)
		}
		for topic, p := range w.pairs[g.Name] {
			if assigned[topic] {
				continue
			}
			switch {
			case len(commits[topic]) > 0:
				delete(w.pairs[g.Name], topic)
			case p.unassigned == 0:
				p.unassigned = now
			case time.Duration(now-p.unassigned)*time.Millisecond > noPositionGrace:
				delete(w.pairs[g.Name], topic)
			}
		}
		if len(w.pairs[g.Name]) == 0 {
			delete(w.pairs, g.Name)
		}
	}
	if !topo.GroupsIncomplete {
		for name := range w.pairs {
			if !listed[name] && !topo.GroupUnread(name) { // a group whose partition has no leader is not forgotten
				delete(w.pairs, name)
			}
		}
	}
}

// due gives the pairs followed for longer than the grace at the date now (Unix ms), those whose members have not left
// the topic for longer than the grace, ordered by group then topic; nil when there is none. The grace of a pair whose
// topic is written to is counted from the later of its first reading and the reading that saw the log rise; the pair
// of a mute topic is counted from its first reading, and the diagnosis does not say it.
func (w *noPositionWatch) due(now int64) []diag.NoPosition {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []diag.NoPosition
	for group, topics := range w.pairs {
		for topic, p := range topics {
			if time.Duration(now-max(p.since, p.writtenAt))*time.Millisecond <= noPositionGrace ||
				p.unassigned > 0 && time.Duration(now-p.unassigned)*time.Millisecond > noPositionGrace {
				continue
			}
			out = append(out, diag.NoPosition{Group: group, Topic: topic, Since: p.since, Written: p.written})
		}
	}
	slices.SortFunc(out, func(a, b diag.NoPosition) int {
		if a.Group != b.Group {
			return strings.Compare(a.Group, b.Group)
		}
		return strings.Compare(a.Topic, b.Topic)
	})
	return out
}

// followNoPosition feeds the follower with the reading of the offsets that has just been taken, after the buffers.
func (c *Cluster) followNoPosition(topo *source.Topology, s *source.OffsetsSample) {
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	c.noPos.observe(topo, s, c.clk.Now().UnixMilli(), func(topic string) (int64, bool) {
		return c.topicEnd(topic)
	})
}
