package streams

import "sort"

const (
	hourMs = int64(3600_000)
	// HeldMs is how long a count must hold, unbroken, to be the count "from before".
	HeldMs = 24 * hourMs
	// RecentMs is the age under which a drop is red; beyond, the same sentence is neutral.
	RecentMs = 7 * 24 * hourMs
	// gapMs is the hole between two intervals above which a reading is missing.
	gapMs = int64(10 * 60_000)
)

// Interval is the number of instances an application had between two readings. Unknown is an interval whose
// protocol type is empty, whose description failed or was refused, or whose reading is missing: it is neither a
// habit nor an absence.
type Interval struct {
	From, To int64 // ms
	Count    int
	Unknown  bool
}

// Presence says what the count of instances is now against before.
type Presence string

const (
	// PresenceUnknown: the last reading is unknown (refused, missing) or the history is under 24 h and says nothing.
	PresenceUnknown Presence = "unknown"
	// PresenceStable: no larger count was held 24 h before.
	PresenceStable Presence = "stable"
	// PresenceDropped: the count fell under the one held before.
	PresenceDropped Presence = "dropped"
	// PresenceAbsent: no instance now.
	PresenceAbsent Presence = "absent"
)

// Before is the answer: the count of before, the date of the drop and the colour.
type Before struct {
	State Presence
	Now   int
	// Count is the last count above 0 held 24 h in a row before the drop; 0 when there is none to say.
	Count int
	// DropFrom and DropTo bracket the drop between two readings; both 0 when the date is unknown (a reading is
	// missing or unknown between the run and the lower count).
	DropFrom, DropTo int64
	// SeenSince: instances above the count now were seen again after the drop, which then does not date the present count.
	SeenSince bool
	// HoleMs is the length of the hole between the run before and the lower count when the date is unknown for lack of readings.
	HoleMs int64
	// Red: a drop under 7 days old, or an application without any instance. Older drops say the same sentence, neutral.
	Red bool
	// Why says why State is unknown: WhyShortHistory, WhyTooMany, WhyUnreadable or WhyUnknown; empty otherwise.
	Why string
}

// The causes of an unknown count of before.
const (
	WhyShortHistory = "short_history" // under 24 h of history: nothing to compare with
	WhyTooMany      = "too_many"      // more changes of the group than the history keeps
	WhyUnreadable   = "unreadable"    // the last reading is refused or missing
	WhyUnknown      = "unknown"       // no reading at all
)

// BeforeOf reads the intervals of an application (sorted, oldest first) at now. The count of before is that of the
// last period above the count now that lasted 24 h, never 0 and never forgotten within the intervals given (the 15 days
// of history); an unknown reading is skipped, and a hollow of under 1 h inside a period does not end it.
func BeforeOf(iv []Interval, now int64) Before {
	iv = append([]Interval(nil), iv...)
	sort.Slice(iv, func(a, b int) bool { return iv[a].From < iv[b].From })
	if len(iv) == 0 {
		return Before{State: PresenceUnknown, Why: WhyUnknown}
	}
	if iv[len(iv)-1].Unknown {
		return Before{State: PresenceUnknown, Why: WhyUnreadable}
	}
	cur := iv[len(iv)-1].Count
	b := Before{State: PresenceStable, Now: cur}
	if cur == 0 {
		b.State, b.Red = PresenceAbsent, true
	}
	// The known intervals, oldest first: an unknown one is skipped, neither above the count now nor below it.
	var known []Interval
	for _, x := range iv {
		if !x.Unknown {
			known = append(known, x)
		}
	}
	// Periods above the count now: a hollow (at most the count now, zero included) of under 1 h is merged into it.
	type level struct {
		count    int
		from, to int64
	}
	type period struct {
		from, to int64
		levels   []level
		end      int // index in known of its last interval
	}
	var periods []period
	var p *period
	var hollow int64
	for i, x := range known {
		if x.Count <= cur {
			hollow += x.To - x.From
			continue
		}
		if p != nil && hollow >= hourMs {
			periods = append(periods, *p)
			p = nil
		}
		if p == nil {
			p = &period{from: x.From}
		}
		p.to, p.end = x.To, i
		if n := len(p.levels); n > 0 && p.levels[n-1].count == x.Count && hollow == 0 {
			p.levels[n-1].to = x.To
		} else {
			p.levels = append(p.levels, level{x.Count, x.From, x.To})
		}
		hollow = 0
	}
	if p != nil {
		periods = append(periods, *p)
	}
	// the period before is the last one held 24 h; the count said is the last level held 24 h in it, else the longest
	for k := len(periods) - 1; k >= 0; k-- {
		q := periods[k]
		if q.to-q.from < HeldMs {
			continue
		}
		// the last level held 24 h, else the longest (the latest of equals)
		best, held := q.levels[0], false
		for _, l := range q.levels {
			if d := l.to - l.from; d >= HeldMs {
				best, held = l, true
			} else if !held && d >= best.to-best.from {
				best = l
			}
		}
		b.Count, b.SeenSince = best.count, k < len(periods)-1
		// the drop is the first passage to the count now or under that follows the period
		last, next := known[q.end], known[q.end+1]
		if next.From-last.To <= gapMs {
			b.DropFrom, b.DropTo = last.To, next.From
		} else {
			b.HoleMs = next.From - last.To
		}
		if b.State == PresenceStable {
			b.State = PresenceDropped
		}
		if now-last.To < RecentMs {
			b.Red = true
		}
		return b
	}
	if b.State == PresenceStable {
		// nothing to compare with: said only when the history is long enough to have held a count 24 h
		if span := iv[len(iv)-1].To - iv[0].From; span < HeldMs {
			return Before{State: PresenceUnknown, Now: cur, Why: WhyShortHistory}
		}
	}
	return b
}
