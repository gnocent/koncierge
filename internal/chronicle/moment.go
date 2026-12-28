package chronicle

import (
	"cmp"
	"slices"
)

// Kinds of cause of a moment.
const (
	CauseBrokers    = "brokers"
	CauseDisk       = "disk"
	CausePartitions = "partitions"
	CauseAlert      = "alert"
)

// Happening is an event of the journal as the choice of a moment reads it.
type Happening struct {
	At       int64
	Type     string // broker_left, broker_joined, log_dir_offline, log_dir_online, partition_offline, partition_online
	Level    string // the level shown, not the severity written
	Expected bool   // by an operation: it is no cause
	Broker   int32  // broker and log directory events
	Machine  string
	Rack     string
	Dir      string // log directory events
	Subject  string // partition events
}

// Alert is an alert episode as the choice of a moment reads it.
type Alert struct {
	ID, Root int64 // Root: the episode it follows (0: none)
	Level    string
	From, To int64 // To 0: going on
}

// Cause is what a moment can be about. Causes leaves Episodes empty and Alerts 0, but for CauseAlert: the caller knows
// which alerts each cause opened, and fills both (and may raise Level) before Choose.
type Cause struct {
	Kind     string
	At, End  int64 // End 0: not over
	Level    string
	Brokers  []int32
	Machine  string // the one that all the brokers share, if any
	Rack     string
	Dir      string
	Subjects []string // partitions
	Episodes []int64  // the root episodes
	Alerts   int      // how many alerts follow
}

// Window is a span of time, in ms.
type Window struct{ From, To int64 }

const (
	minute = int64(60_000)
	// together is how close two departures, or two partitions going offline, are told as one.
	together   = 2 * minute
	askedSlack = 15 * minute
	beforeAt   = 35 * minute
	afterEnd   = 32 * minute
	widest     = 150 * minute
	narrowest  = 90 * minute
	// framed is the shortest period that a window is cut out of: below, 90 min would be more than 40 % of it.
	framed = 225 * minute
)

func levelRank(l string) int {
	switch l {
	case "severe":
		return 2
	case "warn":
		return 1
	}
	return 0
}

func worst(a, b string) string {
	if levelRank(b) > levelRank(a) {
		return b
	}
	return a
}

// Causes finds what a moment can be about: the departures of brokers not expected (those close in time on one machine,
// else one rack, together), the log directories gone offline, the partitions gone offline without a broker or a
// directory to explain them; with none of these, the severe alerts that follow no other.
func Causes(events []Happening, alerts []Alert) []Cause {
	events = slices.Clone(events)
	slices.SortStableFunc(events, func(a, b Happening) int { return cmp.Compare(a.At, b.At) })
	// Indexed once, in the order of time: a cluster that loses its partitions writes hundreds of thousands of events.
	type key struct {
		typ    string
		broker int32
		name   string // the directory or the partition
	}
	returns := map[key][]int64{}
	var departures []int64 // of the brokers and the directories not expected
	for _, e := range events {
		switch e.Type {
		case "broker_joined":
			k := key{typ: e.Type, broker: e.Broker}
			returns[k] = append(returns[k], e.At)
		case "log_dir_online":
			k := key{typ: e.Type, broker: e.Broker, name: e.Dir}
			returns[k] = append(returns[k], e.At)
		case "partition_online":
			k := key{typ: e.Type, name: e.Subject}
			returns[k] = append(returns[k], e.At)
		case "broker_left", "log_dir_offline":
			if !e.Expected {
				departures = append(departures, e.At)
			}
		}
	}
	// after is the date of the first return of k, from at on; 0: none.
	after := func(k key, at int64) int64 {
		l := returns[k]
		if i, _ := slices.BinarySearch(l, at); i < len(l) {
			return l[i]
		}
		return 0
	}
	// runs cuts events in the order of time in runs that start within together of their first.
	runs := func(l []Happening) [][]Happening {
		var out [][]Happening
		for _, e := range l {
			if n := len(out); n > 0 && e.At-out[n-1][0].At < together {
				out[n-1] = append(out[n-1], e)
			} else {
				out = append(out, []Happening{e})
			}
		}
		return out
	}
	unexpected := func(typ string) []Happening {
		var out []Happening
		for _, e := range events {
			if e.Type == typ && !e.Expected {
				out = append(out, e)
			}
		}
		return out
	}

	var out []Cause
	// By place first, then by time: what left elsewhere must not cut a rack in two.
	var places []string
	byPlace := map[string][]Happening{}
	for _, e := range unexpected("broker_left") {
		place := "rack " + e.Rack
		if e.Rack == "" {
			place = "machine " + e.Machine
		}
		if byPlace[place] == nil {
			places = append(places, place)
		}
		byPlace[place] = append(byPlace[place], e)
	}
	for _, place := range places {
		for _, g := range runs(byPlace[place]) {
			c := Cause{Kind: CauseBrokers, At: g[0].At, Machine: g[0].Machine, Rack: g[0].Rack}
			returned := true
			for _, e := range g {
				c.Level = worst(c.Level, e.Level)
				if e.Machine != c.Machine {
					c.Machine = ""
				}
				if !slices.Contains(c.Brokers, e.Broker) {
					c.Brokers = append(c.Brokers, e.Broker)
				}
				back := after(key{typ: "broker_joined", broker: e.Broker}, e.At)
				returned = returned && back > 0
				c.End = max(c.End, back)
			}
			if !returned {
				c.End = 0
			}
			slices.Sort(c.Brokers)
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b Cause) int { return cmp.Compare(a.At, b.At) })
	for _, e := range events {
		if e.Type != "log_dir_offline" || e.Expected {
			continue
		}
		out = append(out, Cause{Kind: CauseDisk, At: e.At, Level: e.Level, Brokers: []int32{e.Broker}, Machine: e.Machine, Rack: e.Rack, Dir: e.Dir,
			End: after(key{typ: "log_dir_online", broker: e.Broker, name: e.Dir}, e.At)})
	}
	for _, run := range runs(unexpected("partition_offline")) {
		// Only a departure that is itself a cause explains them: a partition offline is never expected.
		i, _ := slices.BinarySearch(departures, run[0].At-together+1)
		if i < len(departures) && departures[i] < run[0].At+together {
			continue
		}
		c := Cause{Kind: CausePartitions, At: run[0].At}
		returned := true
		for _, e := range run {
			c.Level = worst(c.Level, e.Level)
			c.Subjects = append(c.Subjects, e.Subject)
			back := after(key{typ: "partition_online", name: e.Subject}, e.At)
			returned = returned && back > 0
			c.End = max(c.End, back)
		}
		if !returned {
			c.End = 0
		}
		out = append(out, c)
	}
	if len(out) > 0 {
		return out
	}
	for _, a := range alerts {
		if a.Level != "severe" || a.Root != 0 {
			continue
		}
		c := Cause{Kind: CauseAlert, At: a.From, End: a.To, Level: a.Level, Episodes: []int64{a.ID}}
		for _, f := range alerts {
			if f.Root == a.ID {
				c.Alerts++
			}
		}
		out = append(out, c)
	}
	return out
}

// Choose gives the cause of the moment and its window, within the period shown. asked 0: the worst cause (its level,
// then the alerts that follow, then the newest). Else the cause nearest to asked, less than 15 min away, or no cause and
// the window around asked. False: there is no moment to show. now is the date of the view.
func Choose(causes []Cause, period Window, now, asked int64) (*Cause, Window, bool) {
	worse := func(a, b Cause) int {
		return cmp.Or(cmp.Compare(levelRank(a.Level), levelRank(b.Level)), cmp.Compare(a.Alerts, b.Alerts), cmp.Compare(a.At, b.At))
	}
	var best *Cause
	for i := range causes {
		c := &causes[i]
		if c.At < period.From || c.At > period.To {
			continue
		}
		if asked == 0 {
			if best == nil || worse(*c, *best) > 0 {
				best = c
			}
			continue
		}
		away := max(c.At-asked, asked-c.At)
		if away >= askedSlack {
			continue
		}
		if best == nil || cmp.Or(cmp.Compare(max(best.At-asked, asked-best.At), away), worse(*c, *best)) > 0 {
			best = c
		}
	}
	switch {
	case best != nil:
		return best, momentWindow(best.At, best.End, period, now), true
	case asked != 0:
		return nil, momentWindow(asked, asked, period, now), true
	}
	return nil, Window{}, false
}

// momentWindow goes from 35 min before at to 32 min after end (to now without an end), 150 min at most from its start,
// 40 % of the period at most, never after now, and 90 min at least, taken before. A short period is taken whole.
func momentWindow(at, end int64, period Window, now int64) Window {
	limit := min(period.To, now)
	width := period.To - period.From
	if width < framed {
		return Window{period.From, limit}
	}
	w := Window{From: at - beforeAt, To: limit}
	if end > 0 {
		w.To = min(end+afterEnd, limit)
	}
	w.To = min(w.To, w.From+min(widest, width*2/5))
	w.From = max(min(w.From, w.To-narrowest), period.From)
	// At the start of the period there is nothing to take before.
	w.To = max(w.To, min(w.From+narrowest, limit))
	return w
}
