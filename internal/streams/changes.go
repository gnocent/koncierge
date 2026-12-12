package streams

import "sort"

// ChangeGroupMs: the events of internal topics less than this apart are one change of topology.
const ChangeGroupMs = 30 * minuteMs

// TopicEvent is a creation or a deletion of an internal topic of an application, as the journal tells it. Lo is the
// last capture where the old state was seen (0: not known), Hi the first where the new one is; ID is the identifier
// of the topic ("" when not known).
type TopicEvent struct {
	Topic   string
	Created bool
	Lo, Hi  int64
	ID      string
}

// Change is a change of topology: topics that appeared and disappeared within 30 minutes. At is the first capture
// that saw it, Lo the last one that did not (0 when not known): the change happened between them.
type Change struct {
	At, Lo      int64
	Appeared    []string
	Disappeared []string
}

// ChangesOf groups the events of one application into changes of topology. A deletion followed by a creation of the same
// topic with the same identifier is not a change: that is what an incomplete reading writes (guide reading-incomplete),
// the topic never went. A creation with an identifier not seen, or none, is one.
func ChangesOf(events []TopicEvent) []Change {
	ev := append([]TopicEvent(nil), events...)
	sort.SliceStable(ev, func(a, b int) bool { return ev[a].Hi < ev[b].Hi })
	drop := make([]bool, len(ev))
	for i, d := range ev {
		if d.Created || d.ID == "" || drop[i] {
			continue
		}
		for j := i + 1; j < len(ev); j++ {
			if c := ev[j]; c.Created && !drop[j] && c.Topic == d.Topic && c.ID == d.ID {
				drop[i], drop[j] = true, true
				break
			}
		}
	}
	var out []Change
	for i, e := range ev {
		if drop[i] {
			continue
		}
		last := len(out) - 1
		if last < 0 || e.Hi-lastHi(ev, drop, i) > ChangeGroupMs {
			out = append(out, Change{At: e.Hi, Lo: e.Lo})
			last = len(out) - 1
		}
		c := &out[last]
		if e.Lo > 0 && (c.Lo == 0 || e.Lo < c.Lo) {
			c.Lo = e.Lo
		}
		if e.Created {
			c.Appeared = append(c.Appeared, e.Topic)
		} else {
			c.Disappeared = append(c.Disappeared, e.Topic)
		}
	}
	return out
}

// lastHi is the date of the kept event before i, 0 when there is none.
func lastHi(ev []TopicEvent, drop []bool, i int) int64 {
	for j := i - 1; j >= 0; j-- {
		if !drop[j] {
			return ev[j].Hi
		}
	}
	return 0
}
