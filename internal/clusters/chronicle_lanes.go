package clusters

// The lanes of the events of a cluster: the whole of a period counted by column, by kind and by level, with no bound.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"koncierge/internal/api"
	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// lanesKinds are the lines of the events, with the types of each (as web/src/lib/events.ts). What the collection says of
// itself is in none: its holes are neither counted nor lined up.
var lanesKinds = []struct {
	name  string
	types []string
}{
	{"brokers", []string{"broker_joined", "broker_left", "broker_restarted", "broker_release_changed", "broker_log_dirs_changed", "broker_config_changed", "quorum_leader_changed", "quorum_voters_changed", "log_dir_offline", "log_dir_online"}},
	{"partitions", []string{"leader_changed", "isr_shrunk", "isr_expanded", "partition_offline", "partition_online", "replicas_changed", "reassignment_started", "reassignment_finished"}},
	{"groups", []string{"group_created", "group_deleted", "group_state_changed", "group_members_changed", "group_rebalanced", "group_clients_changed", "offsets_rewound", "offsets_removed", "offset_beyond_end"}},
	{"topics", []string{"topic_created", "topic_deleted", "topic_config_changed", "partitions_added"}},
	{"acl", []string{"acl_added", "acl_removed"}},
	{"connect", []string{"connector.failed", "connector.recovered", "connector.created", "connector.deleted", "connector.config_changed", "connector.state_changed"}},
	{"schema", []string{"schema.registered", "schema.deleted", "schema.level_changed", "schema.mode_changed"}},
}

// lanesHoleTypes are what the collection says of itself: counted apart (Events.Holes), in no line and not in the total.
var lanesHoleTypes = []string{store.EvCaptureFailed, store.EvCapturePartial, store.EvMetadataLogGap, store.EvCollectionGap}

var lanesLevels = []string{store.SevSevere, store.SevWarn, store.SevInfo, LevelExpected}

// lanesCell is [at, n, expected, warn, severe]: n is everything, what is left of it is for information.
type lanesCell [5]int64

type lanesKind struct {
	Kind   string      `json:"kind"`
	Total  int         `json:"total"`
	Cells  []lanesCell `json:"cells"` // outside the focus
	Inner  []lanesCell `json:"inner,omitempty"`
	unkept bool        // the whole period is before partitions_from
}

// MarshalJSON writes the total of a line that is not kept as null: it is not zero.
func (k lanesKind) MarshalJSON() ([]byte, error) {
	type plain lanesKind
	if !k.unkept {
		return json.Marshal(plain(k))
	}
	return json.Marshal(struct {
		plain
		Total *int `json:"total"`
	}{plain: plain(k)})
}

// lanesSpan is the focus of a reading: a frame cut in columns of its own.
type lanesSpan struct {
	From   int64 `json:"from"`
	To     int64 `json:"to"`
	StepMs int64 `json:"step_ms"`
}

// lanesTold is what stands out of the events outside the focus: one type on one object.
type lanesTold struct {
	Ts      int64  `json:"ts"` // the first of them
	Type    string `json:"type"`
	Level   string `json:"level"`
	Subject string `json:"subject"`
	Count   int    `json:"count"`
}

type lanesGap struct {
	From    int64 `json:"from"`
	To      int64 `json:"to"`
	Ongoing bool  `json:"ongoing"`
	// Since is the true start of a hole still going on that began before the period; absent: it began within it.
	Since int64 `json:"since,omitempty"`
}

const (
	// lanesInner is how many columns the focus is cut in.
	lanesInner    = 160
	lanesMostTold = 6
)

type lanesAnswer struct {
	From   int64      `json:"from"`
	To     int64      `json:"to"`
	StepMs int64      `json:"step_ms"`
	Focus  *lanesSpan `json:"focus,omitempty"`
	// PartitionsFrom: before it the events told for one partition are not kept. 0: all is kept.
	PartitionsFrom int64      `json:"partitions_from,omitempty"`
	Gaps           []lanesGap `json:"gaps"`
	Events         struct {
		Total int `json:"total"`
		// Objects counts the distinct objects the events of Total are about (the partitions of a topic are one object).
		Objects    int            `json:"objects"`
		Severities map[string]int `json:"severities"`
		// Holes counts, by level, the holes of the collection of the period, which are not in Total: the events table lists them.
		Holes map[string]int `json:"holes"`
		Kinds []lanesKind    `json:"kinds"`
		Told  []lanesTold    `json:"told"`
	} `json:"events"`
	Gestures   *lanesGestures     `json:"gestures,omitempty"` // absent: not an operator
	Notes      []store.Annotation `json:"notes"`
	Alerts     []lanesAlert       `json:"alerts"`
	Operations []lanesOperation   `json:"operations"`
	Moment     *lanesMoment       `json:"moment,omitempty"`
	Partial    bool               `json:"partial,omitempty"`
}

// lanesCache keeps an answer a minute.
type lanesCache struct {
	mu sync.Mutex
	m  map[string]lanesKept
}

type lanesKept struct {
	at  int64
	ans *lanesAnswer
}

func (c *lanesCache) kept(key string, now int64, make_ func() (*lanesAnswer, error)) (*lanesAnswer, error) {
	c.mu.Lock()
	k, ok := c.m[key]
	c.mu.Unlock()
	if ok && now-k.at < 60_000 {
		return k.ans, nil
	}
	ans, err := make_()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) > 256 {
		c.m = map[string]lanesKept{}
	}
	c.m[key] = lanesKept{now, ans}
	return ans, nil
}

func (h *handlers) chronicleLanes(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	q := r.URL.Query()
	if q.Get("to") == "" { // "now" to the minute, so that the memory of a minute is of use
		up := (to + 59_999) / 60_000 * 60_000
		if q.Get("from") == "" {
			from += up - to
		}
		to = up
	}
	cols, err := api.IntParam(r, "cols", 240, 60, 240)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	levels := api.ListParam(r, "sev")
	if slices.ContainsFunc(levels, func(l string) bool { return !slices.Contains(lanesLevels, l) }) {
		h.s.Fail(w, r, api.BadRequest("sev is severe, warn, info or expected"))
		return
	}
	focus, err := h.focusParam(r, from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// moment: the date of the frame asked for; -1: a focus is given, no cause is looked for.
	asked := int64(0)
	switch {
	case q.Get("focus_from") != "":
		asked = -1
	case q.Get("moment") != "":
		at, err := h.s.TimeParam(r, "moment")
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		asked = at.UnixMilli()
	}
	f := store.EventFilter{Types: api.ListParam(r, "types"), Subject: q.Get("subject"), Search: q.Get("q")}
	// The journal is read for its operators only, and each of them for itself: what is kept from one may be shown to another.
	who := ""
	rd, see := h.s.ClusterAuditReader(h.s.User(r), c.Cfg.ID)
	if see {
		who = h.s.User(r).Name
	}
	key := fmt.Sprintf("%s|%d|%d|%d|%q|%q|%q|%q|%q", c.Cfg.ID, from, to, cols, who, levels, f.Types, f.Subject, f.Search)
	if focus != nil {
		key += fmt.Sprintf("|%d|%d", focus.From, focus.To)
	}
	key += fmt.Sprintf("|%d", asked)
	ans, err := h.reg.lanesMem.kept(key, h.s.Now().UnixMilli(), func() (*lanesAnswer, error) {
		ans, err := h.lanes(r.Context(), c, from, to, int64(cols), focus, asked, f, levels)
		if err != nil {
			return nil, err
		}
		if see {
			var cut bool
			if ans.Gestures, cut, err = h.lanesGestures(r.Context(), rd, cutParts(from, to, ans.StepMs, ans.Focus), f); err != nil {
				return nil, err
			}
			ans.Partial = ans.Partial || cut
		}
		if err = h.explainMoment(r.Context(), rd, see, ans); err != nil {
			return nil, err
		}
		ans.Notes, err = h.s.Store().Annotations(r.Context(), c.Cfg.ID, from, to-1)
		return ans, err
	})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, ans)
}

// focusParam reads focus_from and focus_to, cut to the period; nil when absent, or when the frame takes more than 40 % of it.
func (h *handlers) focusParam(r *http.Request, from, to int64) (*lanesSpan, error) {
	q := r.URL.Query()
	if q.Get("focus_from") == "" && q.Get("focus_to") == "" {
		return nil, nil
	}
	a, errA := h.s.TimeParam(r, "focus_from")
	b, errB := h.s.TimeParam(r, "focus_to")
	if q.Get("focus_from") == "" || q.Get("focus_to") == "" || errA != nil || errB != nil || !a.Before(b) {
		return nil, api.BadRequest("focus_from and focus_to are two dates, in order")
	}
	lo, hi := max(a.UnixMilli(), from), min(b.UnixMilli(), to)
	if lo < hi && (hi-lo)*5 <= (to-from)*2 {
		return &lanesSpan{From: lo, To: hi}, nil
	}
	return nil, nil
}

// lanes counts the events of [from, to) in cols columns at most, under f, and keeps the levels given (none: all). The
// counts by level ignore that choice. With a focus, its columns are its own and none crosses its edges.
func (h *handlers) lanes(ctx context.Context, c *Cluster, from, to, cols int64, focus *lanesSpan, asked int64, f store.EventFilter, levels []string) (*lanesAnswer, error) {
	width := (to - from + cols - 1) / cols
	parts := cutParts(from, to, width, focus)
	episodes, err := h.s.Store().EpisodesBetween(ctx, []string{c.Cfg.ID}, from-lanesBefore, to+raisedWithin)
	if err != nil {
		return nil, err
	}
	expected, err := h.expecting(ctx, c, from, to)
	if err != nil {
		return nil, err
	}
	shift, partial, err := Levels(ctx, c.hist, LevelsInput{From: from, To: to - 1, Filter: f, Episodes: episodes, Hosts: c.Cfg.Hosts, Expected: expected})
	if err != nil {
		return nil, err
	}
	var cut bool
	out := &lanesAnswer{From: from, To: to, StepMs: width, Focus: focus, Partial: partial || len(episodes) >= store.EpisodesBetweenMost}
	if out.PartitionsFrom, err = partitionsFrom(ctx, c.hist); err != nil {
		return nil, err
	}
	out.Events.Severities = map[string]int{store.SevSevere: 0, store.SevWarn: 0, store.SevInfo: 0, LevelExpected: 0}
	out.Events.Holes = map[string]int{}
	out.Events.Kinds = []lanesKind{}
	for _, k := range lanesKinds {
		if (k.name == "connect" && len(c.Cfg.Connect) == 0) || (k.name == "schema" && c.Cfg.SchemaRegistry == nil) {
			continue
		}
		out.Events.Kinds = append(out.Events.Kinds, lanesKind{Kind: k.name, Cells: []lanesCell{}, unkept: k.name == "partitions" && to <= out.PartitionsFrom})
	}
	if out.Operations, cut, err = h.lanesOperations(ctx, c, from, to); err != nil {
		return nil, err
	}
	out.Partial = out.Partial || cut
	if asked >= 0 {
		if out.Moment, cut, err = h.lanesMoment(ctx, c, out, asked, episodes, expected, shift); err != nil {
			return nil, err
		}
		out.Partial = out.Partial || cut
		if m := out.Moment; m != nil && (m.To-m.From)*5 <= (to-from)*2 {
			focus = &lanesSpan{From: m.From, To: m.To}
			out.Focus, parts = focus, cutParts(from, to, width, focus)
		}
	}
	// The counts by column and the objects told read the same events apart: together, the answer lasts as long as the
	// longest of them and not as long as all.
	var outside [][2]int64
	for _, p := range parts {
		if !p.inner {
			outside = append(outside, [2]int64{p.from, p.to - 1})
		}
	}
	var reads sync.WaitGroup
	failed := make([]error, len(parts)+2)
	counted := make([]map[int64]map[string]map[string]int, len(parts))
	offsetOf := func(p lanesPart) int64 { return (p.width - p.from%p.width) % p.width } // the first column starts at the edge of its part
	for i, p := range parts {
		reads.Go(func() { counted[i], failed[i] = c.hist.EventCells(ctx, p.from, p.to-1, f, p.width, offsetOf(p)) })
	}
	reads.Go(func() { out.Events.Told, failed[len(parts)] = told(ctx, c.hist, outside, f, shift, levels) })
	reads.Go(func() {
		out.Events.Objects, failed[len(parts)+1] = objectsTouched(ctx, c.hist, from, to-1, f, shift, levels)
	})
	reads.Wait()
	if err := errors.Join(failed...); err != nil {
		return nil, err
	}
	for n, p := range parts {
		cells := counted[n]
		shift.Apply(cells, p.from, p.to-1, p.width, offsetOf(p))
		starts := make([]int64, 0, len(cells))
		for at := range cells {
			starts = append(starts, at)
		}
		slices.Sort(starts)
		for _, at := range starts {
			for _, typ := range lanesHoleTypes {
				for level, n := range cells[at][typ] {
					out.Events.Holes[level] += n
				}
			}
		}
		for i := range out.Events.Kinds {
			line := &out.Events.Kinds[i]
			types := lanesTypes(line.Kind)
			for _, at := range starts {
				cell := lanesCell{at}
				for _, typ := range types {
					for level, n := range cells[at][typ] {
						out.Events.Severities[level] += n
						if len(levels) > 0 && !slices.Contains(levels, level) {
							continue
						}
						cell[1] += int64(n)
						switch level {
						case LevelExpected:
							cell[2] += int64(n)
						case store.SevWarn:
							cell[3] += int64(n)
						case store.SevSevere:
							cell[4] += int64(n)
						}
					}
				}
				if cell[1] == 0 {
					continue
				}
				if p.inner {
					line.Inner = append(line.Inner, cell)
				} else {
					line.Cells = append(line.Cells, cell)
				}
				line.Total += int(cell[1])
				out.Events.Total += int(cell[1])
			}
		}
	}
	if out.Gaps, cut, err = h.lanesGaps(ctx, c, from, to); err != nil {
		return nil, err
	}
	out.Partial = out.Partial || cut
	if out.Alerts, err = h.lanesAlerts(ctx, c, from, to, episodes); err != nil {
		return nil, err
	}
	return out, nil
}

// forget drops what is kept of a cluster.
func (c *lanesCache) forget(cluster string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.m, func(key string, _ lanesKept) bool { return strings.HasPrefix(key, cluster+"|") })
}

type lanesPart struct {
	from, to, width int64
	inner           bool
}

// cutParts cuts the period at the edges of the focus, and gives the focus the width of its columns.
func cutParts(from, to, width int64, focus *lanesSpan) []lanesPart {
	if focus == nil {
		return []lanesPart{{from: from, to: to, width: width}}
	}
	focus.StepMs = (focus.To - focus.From + lanesInner - 1) / lanesInner
	parts := []lanesPart{{from: from, to: focus.From, width: width}, {from: focus.From, to: focus.To, width: focus.StepMs, inner: true}, {from: focus.To, to: to, width: width}}
	return slices.DeleteFunc(parts, func(p lanesPart) bool { return p.from >= p.to })
}

// lanesTypes are the types of one line of the events, of all of them for "".
func lanesTypes(kind string) (types []string) {
	for _, k := range lanesKinds {
		if kind == "" || k.name == kind {
			types = append(types, k.types...)
		}
	}
	return types
}

// partitionsFrom is the Monday of the oldest week when the journal goes back further: what is told for one partition is
// deleted with its week. 0: nothing is missing.
func partitionsFrom(ctx context.Context, hist *store.History) (int64, error) {
	weeks := hist.Weeks()
	if len(weeks) == 0 {
		return 0, nil
	}
	oldest, ok, err := hist.OldestEvent(ctx, store.EventFilter{})
	if err != nil || !ok || oldest >= weeks[0].FromMs {
		return 0, err
	}
	return weeks[0].FromMs, nil
}

// objectsTouched counts the distinct objects of the events that the filter and the levels keep, over [from, to].
func objectsTouched(ctx context.Context, hist *store.History, from, to int64, f store.EventFilter, shift Shift, levels []string) (int, error) {
	types := lanesTypes("")
	if len(f.Types) > 0 {
		types = slices.DeleteFunc(types, func(t string) bool { return !slices.Contains(f.Types, t) })
	}
	if len(types) == 0 {
		return 0, nil
	}
	f.Types = types
	kindOf := map[string]string{} // a topic and a consumer group of the same name are two objects, a topic and its partitions one
	for _, k := range lanesKinds {
		name := k.name
		if name == "partitions" {
			name = "topics"
		}
		for _, t := range k.types {
			kindOf[t] = name
		}
	}
	seen := map[[2]string]bool{}
	for _, level := range lanesLevels {
		if len(levels) > 0 && !slices.Contains(levels, level) {
			continue
		}
		f.Severities, f.Moved = shift.Filter([]string{level})
		objects := map[[2]string]store.EventObject{}
		if err := hist.CountEventObjects(ctx, from, to, f, objects); err != nil {
			return 0, err
		}
		for key := range objects {
			seen[[2]string{kindOf[key[0]], key[1]}] = true
		}
	}
	return len(seen), nil
}

// told picks what stands out of the spans: the severe before the warn, then the most numerous. What an operation expected
// is neither.
func told(ctx context.Context, hist *store.History, spans [][2]int64, f store.EventFilter, shift Shift, levels []string) ([]lanesTold, error) {
	types := lanesTypes("")
	if len(f.Types) > 0 {
		types = slices.DeleteFunc(types, func(t string) bool { return !slices.Contains(f.Types, t) })
	}
	out := []lanesTold{}
	if len(types) == 0 {
		return out, nil
	}
	f.Types = types
	seen := map[[2]string]bool{}
	for _, level := range []string{store.SevSevere, store.SevWarn} {
		if len(out) >= lanesMostTold || (len(levels) > 0 && !slices.Contains(levels, level)) {
			continue
		}
		f.Severities, f.Moved = shift.Filter([]string{level})
		objects := map[[2]string]store.EventObject{}
		for _, s := range spans {
			if err := hist.CountEventObjects(ctx, s[0], s[1], f, objects); err != nil {
				return nil, err
			}
		}
		var found []lanesTold
		for key, o := range objects {
			if !seen[key] {
				seen[key] = true
				found = append(found, lanesTold{Ts: o.First, Type: key[0], Level: level, Subject: key[1], Count: o.Count})
			}
		}
		slices.SortFunc(found, func(a, b lanesTold) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(b.Ts, a.Ts), cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.Type, b.Type))
		})
		out = append(out, found[:min(len(found), lanesMostTold-len(out))]...)
	}
	return out, nil
}

// lanesGaps are the holes of the collection within [from, to), those that touch made one, with the one going on when no
// capture came for more than two rhythms.
func (h *handlers) lanesGaps(ctx context.Context, c *Cluster, from, to int64) ([]lanesGap, bool, error) {
	read, err := readChronicleGaps(ctx, c.hist, from, to)
	if err != nil {
		return nil, false, err
	}
	var gaps []lanesGap
	for _, e := range read.Items {
		lo := e.TsLo
		if lo == 0 {
			lo = e.TsHi
		}
		g := lanesGap{From: max(lo, from), To: min(e.TsHi, to)}
		if lo < from {
			g.Since = lo
		}
		gaps = append(gaps, g)
	}
	if c.coll != nil {
		now := h.s.Now().UnixMilli()
		last := c.lastReadAt(ctx, now)
		if collectionOf(last, chronicleInterval(c.Cfg.Collect, c.coll.Latest().Topology), now).State == "late" {
			g := lanesGap{From: max(last, from), To: min(now, to), Ongoing: true}
			if last < from {
				g.Since = last
			}
			gaps = append(gaps, g)
		}
	}
	gaps = slices.DeleteFunc(gaps, func(g lanesGap) bool { return g.From >= g.To })
	slices.SortFunc(gaps, func(a, b lanesGap) int { return cmp.Compare(a.From, b.From) })
	out := []lanesGap{}
	for _, g := range gaps {
		if n := len(out); n > 0 && g.From <= out[n-1].To {
			out[n-1].To = max(out[n-1].To, g.To)
			out[n-1].Ongoing = out[n-1].Ongoing || g.Ongoing
			if g.Since > 0 && (out[n-1].Since == 0 || g.Since < out[n-1].Since) {
				out[n-1].Since = g.Since
			}
			continue
		}
		out = append(out, g)
	}
	for i := range out {
		if !out[i].Ongoing {
			out[i].Since = 0
		}
	}
	return out, read.Partial, nil
}

// expecting is what the operations of the period expected of the journal.
func (h *handlers) expecting(ctx context.Context, c *Cluster, from, to int64) ([]Expecting, error) {
	ops, err := h.s.Store().Operations(ctx, c.Cfg.ID, from, to)
	if err != nil {
		return nil, err
	}
	var out []Expecting
	for _, op := range ops {
		if op.Started == 0 {
			continue
		}
		units, err := h.s.Store().OperationUnits(ctx, op.ID)
		if err != nil {
			return nil, err
		}
		var scope operations.Scope
		_ = json.Unmarshal(op.Scope, &scope) // no scope, no unit: only the window expects
		var defs []operations.UnitDef
		if in, ok := c.operationInput(ctx); ok {
			defs = operations.Units(in, op.Unit, scope.Brokers)
		}
		end := to
		if op.Ended > 0 {
			end = op.Ended + 60_000
		}
		out = append(out, Expecting{From: op.Started - 60_000, To: end, Is: func(ev store.Event) bool { return operations.ExpectedAt(op, units, defs, ev) }})
	}
	return out, nil
}
