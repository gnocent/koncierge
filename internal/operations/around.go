package operations

import (
	"slices"
	"sort"
)

// RestLimit is the number of lines "not part of it" that are given; the others are only counted.
const RestLimit = 20

// BrokerEvent is a departure, a return, a restart or a change of the log directories of a broker, from the journal.
type BrokerEvent struct {
	Type   string `json:"type"`
	Broker int32  `json:"broker"`
	Ts     int64  `json:"ts"`
	DownMs int64  `json:"down_ms,omitempty"` // of a restart: how long it was away
	Late   bool   `json:"late,omitempty"`    // a return after the window: read only to pair a departure of the window
}

// Gap is a stretch of the window that the collection did not read (collection_gap, capture_failed).
type Gap struct {
	Type string `json:"type"`
	From int64  `json:"from"`
	To   int64  `json:"to"`
}

// Rebalanced sums up the rebalances of the groups: how many groups, how many times, and the first names.
type Rebalanced struct {
	Groups int      `json:"groups"`
	Times  int      `json:"times"`
	Names  []string `json:"names,omitempty"`
}

// AroundInput is what was read for the window of an operation: the counts of the journal by type, and the details of what the
// grouping needs.
type AroundInput struct {
	Brokers      []int32        // the brokers of the perimeter
	Counts       map[string]int // events of the window, by type
	BrokerEvents []BrokerEvent  // the four types of broker, with the broker
	Margin       int64          // ms: the tolerance between the events of one restart (at least 60 s, the pace in force)
	Rebalanced   Rebalanced
	Authors      map[string]Authorship // by type of event
	Jobs         []int64               // the jobs of Koncierge that moved partitions in the window
	Bars         int                   // the stretches of replicas_changed that no job explains (Counts holds those changes only)
	Gaps         []Gap
	Missing      bool // the history could not be read
}

// Line is one thing that happened near the operation. Key is a type of event or one of: restarted, left_not_back, joined_alone,
// log_dirs and the same preceded by "outside_" for the brokers that are not in the perimeter.
type Line struct {
	Key     string   `json:"key"`
	Count   int      `json:"count"`
	Brokers []int32  `json:"brokers,omitempty"`
	Groups  int      `json:"groups,omitempty"`
	Names   []string `json:"names,omitempty"`
	// Who did it, for the changes of a configuration, an ACL, a topic or a group. Via holds the numbers of the entries of the
	// journal of audit (never a name: it is read when the page is served, for who may see it).
	Via     []int64  `json:"via,omitempty"`
	Actors  []string `json:"actors,omitempty"`  // what the events themselves say (details.actor): open to a reader, as in Events
	Outside int      `json:"outside,omitempty"` // made outside Koncierge
	Unknown int      `json:"unknown,omitempty"` // nothing says who
	Bars    int      `json:"bars,omitempty"`    // replicas_changed outside Koncierge: the stretches they make
}

// Authorship is who made the changes of one type in the window.
type Authorship struct {
	Via     []int64
	Actors  []string
	Outside int
	Unknown int
}

// Around is what happened near an operation. It never says that the operation caused it.
type Around struct {
	Grouped  []Line  `json:"grouped,omitempty"`   // with the operation
	Head     []Line  `json:"head,omitempty"`      // not part of it, first
	Rest     []Line  `json:"rest,omitempty"`      // not part of it, after (RestLimit at most)
	Jobs     []int64 `json:"jobs,omitempty"`      // the jobs of Koncierge that moved partitions in the window, by number
	RestMore int     `json:"rest_more,omitempty"` // lines left out
	Gaps     []Gap   `json:"gaps,omitempty"`
	Missing  bool    `json:"missing,omitempty"` // the history of the window was not (all) read
}

// BuildAround sorts what happened in the window (arbitrage 2 of the plan of F2b). A restart counts once: by its broker_restarted,
// or else by a broker_left followed by a broker_joined of the same broker.
func BuildAround(in AroundInput) Around {
	var out Around
	inScope := func(b int32) bool { return slices.Contains(in.Brokers, b) }
	type restart struct {
		broker int32
		ts     int64
	}
	var restarts []restart
	var restartEv, lefts, joins, dirs []BrokerEvent
	for _, e := range in.BrokerEvents {
		switch e.Type {
		case "broker_restarted":
			restartEv = append(restartEv, e)
			restarts = append(restarts, restart{e.Broker, e.Ts})
		case "broker_left":
			lefts = append(lefts, e)
		case "broker_joined":
			joins = append(joins, e)
		case "broker_log_dirs_changed":
			dirs = append(dirs, e)
		}
	}
	absorbed := func(e BrokerEvent) bool {
		for _, r := range restartEv {
			if r.Broker == e.Broker && e.Ts >= r.Ts-r.DownMs-in.Margin && e.Ts <= r.Ts+in.Margin {
				return true
			}
		}
		return false
	}
	byTime := func(s []BrokerEvent) { sort.SliceStable(s, func(i, j int) bool { return s[i].Ts < s[j].Ts }) }
	byTime(lefts)
	byTime(joins)
	used := make([]bool, len(joins))
	for i, j := range joins {
		if absorbed(j) {
			used[i] = true
		}
	}
	var notBack, alone []int32
	for _, l := range lefts {
		if absorbed(l) {
			continue
		}
		paired := false
		for i, j := range joins {
			if !used[i] && j.Broker == l.Broker && j.Ts >= l.Ts {
				used[i], paired = true, true
				restarts = append(restarts, restart{l.Broker, j.Ts})
				break
			}
		}
		if !paired {
			notBack = append(notBack, l.Broker)
		}
	}
	for i, j := range joins {
		if !used[i] && !j.Late {
			alone = append(alone, j.Broker)
		}
	}
	split := func(brokers []int32) (in1, out1 []int32) {
		for _, b := range brokers {
			if inScope(b) {
				in1 = append(in1, b)
			} else {
				out1 = append(out1, b)
			}
		}
		return
	}
	var rIn, rOut, dIn, dOut []int32
	for _, r := range restarts {
		if inScope(r.broker) {
			rIn = append(rIn, r.broker)
		} else {
			rOut = append(rOut, r.broker)
		}
	}
	for _, d := range dirs {
		dIn, dOut = appendIf(inScope(d.Broker), d.Broker, dIn, dOut)
	}
	nbIn, nbOut := split(notBack)
	alIn, alOut := split(alone)
	add := func(dst *[]Line, key string, brokers []int32) {
		if len(brokers) > 0 {
			slices.Sort(brokers)
			*dst = append(*dst, Line{Key: key, Count: len(brokers), Brokers: slices.Compact(slices.Clone(brokers))})
		}
	}
	add(&out.Grouped, "restarted", rIn)
	add(&out.Grouped, "left_not_back", nbIn)
	add(&out.Grouped, "joined_alone", alIn)
	add(&out.Grouped, "log_dirs", dIn)
	for _, t := range groupedOrder {
		if n := in.Counts[t]; n > 0 {
			out.Grouped = append(out.Grouped, Line{Key: t, Count: n})
		}
	}
	for _, t := range headOrder {
		if n := in.Counts[t]; n > 0 {
			out.Head = append(out.Head, Line{Key: t, Count: n})
		}
	}
	var rest []Line
	add(&rest, "outside_restarted", rOut)
	add(&rest, "outside_left_not_back", nbOut)
	add(&rest, "outside_joined_alone", alOut)
	add(&rest, "outside_log_dirs", dOut)
	for _, t := range restOrder {
		switch {
		case t == "group_rebalanced" && in.Rebalanced.Times > 0:
			rest = append(rest, Line{Key: t, Count: in.Rebalanced.Times, Groups: in.Rebalanced.Groups, Names: in.Rebalanced.Names})
		case t != "group_rebalanced" && in.Counts[t] > 0:
			a := in.Authors[t]
			rest = append(rest, Line{Key: t, Count: in.Counts[t], Via: a.Via, Actors: a.Actors, Outside: a.Outside, Unknown: a.Unknown})
			if t == "replicas_changed" {
				rest[len(rest)-1].Bars = in.Bars
			}
		}
	}
	if len(rest) > RestLimit {
		out.RestMore = len(rest) - RestLimit
		rest = rest[:RestLimit]
	}
	out.Rest = rest
	out.Jobs = in.Jobs
	out.Gaps = in.Gaps
	out.Missing = in.Missing // the gaps of the collection are in Gaps; Missing is a history not read
	return out
}

func appendIf(cond bool, b int32, a, other []int32) ([]int32, []int32) {
	if cond {
		return append(a, b), other
	}
	return a, append(other, b)
}
