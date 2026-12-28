package clusters

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// The lines of the consumer groups of a broker: the late ones, then those on time.
const (
	throughLateRows   = 5
	throughFineRows   = 1
	throughFineFamily = 2 // beside lines of families
)

// throughGroup is a consumer group that reads what the scope leads. Read is absent when its commits cannot be read.
type throughGroup struct {
	Name      string     `json:"name"`
	Topics    int        `json:"topics"`
	Partial   bool       `json:"partial,omitempty"`
	Read      []*float64 `json:"read,omitempty"`
	Wanted    []*float64 `json:"wanted,omitempty"`
	BehindMs  int64      `json:"behind_ms,omitempty"`
	Late      bool       `json:"late,omitempty"`
	StoppedAt int64      `json:"stopped_at,omitempty"`
	// Stopped says it whether or not the date of its last advance is known.
	Stopped bool `json:"stopped,omitempty"`
	// LagUnknown: the age of its oldest unread message is not known, so it is not said to be on time.
	LagUnknown bool   `json:"lag_unknown,omitempty"`
	Unread     *int64 `json:"unread,omitempty"`
	// noRead: nothing is said of what is read, anywhere in the answer.
	noRead bool
}

type throughGroupOthers struct {
	N    int `json:"n"`
	Late int `json:"late"`
	// Partial: a group folded here lacks a series, a size or a right, and is left out of both sums.
	Partial bool       `json:"partial,omitempty"`
	Read    []*float64 `json:"read,omitempty"`
	Wanted  []*float64 `json:"wanted,omitempty"`
}

type throughGroups struct {
	Total   int                 `json:"total"`
	Late    int                 `json:"late"`
	Stopped int                 `json:"stopped"`
	Rows    []*throughGroup     `json:"rows,omitempty"`
	Others  *throughGroupOthers `json:"others,omitempty"`
}

// groupRead is what a consumer group read here of its topics: the messages committed, by topic in commits, times the part
// of the topic led here, times the size of a message. partial says that a series or a size is missing; nil when none is
// there.
func groupRead(cols int, topics []*ledTopic, commits map[string][]*float64) (read []*float64, partial bool) {
	var all [][]*float64
	for _, t := range topics {
		cells := commits[t.name]
		if cells == nil || t.size == 0 {
			partial = true
			continue
		}
		here := make([]*float64, cols)
		for i, x := range cells {
			if x != nil {
				v := *x * t.part[i] * t.size
				here[i] = &v
			}
		}
		all = append(all, here)
	}
	if len(all) == 0 {
		return nil, partial
	}
	return sumSeries(cols, all), partial
}

// groupLines counts the groups and, with onTime lines for those on time, gives their lines: the late ones first, the
// oldest delay at the head, then the largest readers.
func groupLines(all []*throughGroup, onTime, cols int, from, to int64) *throughGroups {
	out := &throughGroups{Total: len(all)}
	n := lastHour(from, to, cols)
	rate := map[*throughGroup]float64{}
	for _, g := range all {
		rate[g], _ = meanLast(g.Read, n)
		if g.Late {
			out.Late++
		}
		if g.Stopped {
			out.Stopped++
		}
	}
	if onTime == 0 {
		return out
	}
	slices.SortFunc(all, func(a, b *throughGroup) int {
		switch {
		case a.Late != b.Late && a.Late:
			return -1
		case a.Late != b.Late:
			return 1
		case a.Late:
			return cmp.Or(cmp.Compare(b.BehindMs, a.BehindMs), strings.Compare(a.Name, b.Name))
		}
		return cmp.Or(cmp.Compare(rate[b], rate[a]), strings.Compare(a.Name, b.Name))
	})
	late, fine := 0, 0
	var rest throughGroupOthers
	var read, wanted [][]*float64
	for _, g := range all {
		switch {
		case g.Late && late < throughLateRows:
			late++
		case !g.Late && fine < onTime:
			fine++
		default:
			rest.N++
			if g.Late {
				rest.Late++
			}
			// What is read and what is wanted add up the same groups, column by column.
			r, w := g.Read, g.Wanted
			if !g.noRead {
				r, w = both(cols, g.Read, g.Wanted)
				rest.Partial = rest.Partial || g.Partial || g.Read == nil || g.Wanted == nil || lacks(g.Read, g.Wanted)
			}
			read, wanted = append(read, r), append(wanted, w)
			continue
		}
		out.Rows = append(out.Rows, g)
	}
	if rest.N > 0 {
		if slices.ContainsFunc(read, func(x []*float64) bool { return x != nil }) {
			rest.Read = sumSeries(cols, read)
		}
		if slices.ContainsFunc(wanted, func(x []*float64) bool { return x != nil }) {
			rest.Wanted = sumSeries(cols, wanted)
		}
		out.Others = &rest
	}
	return out
}

// both keeps of two series the columns that each of them has; nil without one of them.
func both(cols int, a, b []*float64) (x, y []*float64) {
	if a == nil || b == nil {
		return nil, nil
	}
	x, y = make([]*float64, cols), make([]*float64, cols)
	for i := range cols {
		if a[i] != nil && b[i] != nil {
			x[i], y[i] = a[i], b[i]
		}
	}
	return x, y
}

// lacks says that a column is in one of two series only.
func lacks(a, b []*float64) bool {
	for i := range min(len(a), len(b)) {
		if (a[i] == nil) != (b[i] == nil) {
			return true
		}
	}
	return false
}

// throughGroups sets the consumer groups that read what the scope leads, and what each line of topics is read of. It
// answers false when it has failed the request.
func (h *handlers) throughGroups(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, members []*throughMember, led []*ledTopic, out *throughOut, past bool) bool {
	// The list of the groups reads q, family, topic and team of its request too: only the date goes with it.
	q := url.Values{}
	if at := r.URL.Query().Get("at"); at != "" {
		q.Set("at", at)
	}
	scope := r.URL.Query().Get("scope")
	// Without positions (a past date), a group touches a broker through its members only: one that is stopped, or that
	// assigns itself its partitions, has none, and is found by the topics that the scope led.
	noPositions := !v.Live || v.Snapshot.Offsets == nil
	if scope == diag.ScopeBroker {
		if !noPositions && !slices.ContainsFunc(members, func(m *throughMember) bool { return m.Lost }) {
			q.Set("broker", strconv.Itoa(int(members[0].ID)))
		}
	}
	clone := r.Clone(r.Context())
	clone.URL.RawQuery = q.Encode()
	rows, ok := h.groupRows(w, clone, c, v)
	if !ok {
		return false
	}

	var touch map[int32][]diag.BrokerGroup
	if v.Live && v.Snapshot.Offsets != nil {
		touch = diag.BrokerGroups(v.Topology, v.Snapshot.Offsets, v.Snapshot.Lag)
	} else {
		touch = diag.BrokerGroups(v.Topology, nil, nil)
	}
	here := map[string][]diag.BrokerGroup{}
	lost := false
	for _, m := range members {
		lost = lost || m.Lost
		for _, g := range touch[m.ID] {
			if g.Partitions > 0 {
				here[g.Group] = append(here[g.Group], g)
			}
		}
	}
	byName := map[string]*ledTopic{}
	for _, t := range led {
		byName[t.name] = t
	}

	assigned := map[string]map[string]bool{} // the topics that the members of a group are assigned
	for i := range v.Topology.Groups {
		g := &v.Topology.Groups[i]
		for _, m := range g.Members {
			for topic := range m.Assigned {
				if assigned[g.Name] == nil {
					assigned[g.Name] = map[string]bool{}
				}
				assigned[g.Name][topic] = true
			}
		}
	}

	type reader struct {
		group   *throughGroup
		topics  []*ledTopic
		refused bool
	}
	var readers []reader
	var keys []string
	for i := range rows.items {
		o := &rows.items[i]
		var topics []*ledTopic
		for _, name := range o.Topics {
			if t := byName[name]; t != nil {
				topics = append(topics, t)
			}
		}
		// A broker that is gone leads nothing now: its readers are those of the topics that it led.
		touches := here[o.Name]
		unassigned := noPositions && !slices.ContainsFunc(topics, func(t *ledTopic) bool { return assigned[o.Name][t.name] })
		if len(topics) == 0 || (touches == nil && !lost && !unassigned) {
			continue
		}
		row := boardRowOf(o)
		g := &throughGroup{Name: o.Name, Topics: len(topics), Late: row.late(), Stopped: row.Verdict == diag.VerdictStopped}
		g.LagUnknown = !g.Late && (row.CommitsRefused || row.Behind == nil && (row.Lag == nil || *row.Lag != 0))
		if row.Behind != nil {
			g.BehindMs = row.Behind.Age()
		}
		if g.Stopped {
			g.StoppedAt = o.LastAdvance
		}
		var unread int64
		known := v.Live && len(touches) > 0
		for _, x := range touches {
			unread, known = unread+x.Lag, known && x.LagKnown
		}
		if known {
			g.Unread = &unread
		}
		readers = append(readers, reader{g, topics, o.CommitsRefused})
		for _, t := range topics {
			keys = append(keys, o.Name+"|"+t.name)
		}
	}

	cols, from, to := out.Cols, out.From, out.To
	commits := map[string]map[string][]*float64{} // by group, by topic
	if out.Flow.ReadUnknown == "" && len(keys) > 0 {
		err := h.foldCells(r.Context(), c, collector.KindGroupCommit, keys, from/1000, to/1000, cols, past, nil, func(key string, cells []*float64, _ *float64) {
			i := strings.LastIndexByte(key, '|') // a group may hold "|", a topic cannot
			if commits[key[:i]] == nil {
				commits[key[:i]] = map[string][]*float64{}
			}
			commits[key[:i]][key[i+1:]] = cells
		})
		if err != nil {
			h.s.Fail(w, r, err)
			return false
		}
	}
	var all []*throughGroup
	ofTopic, short := map[string][][]*float64{}, map[string]bool{}
	for _, x := range readers {
		for _, t := range x.topics {
			x.group.Wanted = sumSeries(cols, [][]*float64{x.group.Wanted, t.written})
			if t.size == 0 {
				x.group.Wanted = nil
				break
			}
		}
		if out.Flow.ReadUnknown == "" {
			if !x.refused {
				x.group.Read, x.group.Partial = groupRead(cols, x.topics, commits[x.group.Name])
			}
			for _, t := range x.topics {
				one, missing := groupRead(cols, []*ledTopic{t}, commits[x.group.Name])
				if x.refused || missing {
					short[t.name] = true
				}
				if one != nil && !x.refused {
					ofTopic[t.name] = append(ofTopic[t.name], one)
				}
			}
		}
		x.group.noRead = out.Flow.ReadUnknown != ""
		// A silent broker leaves what is written of a topic short, and so what the group wants.
		x.group.Partial = x.group.Partial || slices.ContainsFunc(x.topics, func(t *ledTopic) bool { return t.lack != nil })
		all = append(all, x.group)
	}

	// lineRead is what the groups read of the topics of a line.
	lineRead := func(topics []*ledTopic) (read []*float64, partial bool) {
		var sums [][]*float64
		for _, t := range topics {
			sums, partial = append(sums, ofTopic[t.name]...), partial || short[t.name]
		}
		if len(sums) == 0 {
			return nil, partial
		}
		return sumSeries(cols, sums), partial
	}
	for _, l := range out.Topics.Rows {
		var partial bool
		l.Read, partial = lineRead(l.members)
		l.Partial = l.Partial || partial
	}
	if o := out.Topics.Others; o != nil {
		var partial bool
		o.Read, partial = lineRead(o.members)
		o.Partial = o.Partial || partial
	}

	onTime := 0
	if scope == diag.ScopeBroker {
		onTime = throughFineRows
		if out.Topics.Families > 0 {
			onTime = throughFineFamily
		}
	}
	out.Groups = groupLines(all, onTime, cols, from, to)
	return true
}
