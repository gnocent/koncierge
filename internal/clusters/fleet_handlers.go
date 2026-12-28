package clusters

import (
	"cmp"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// The home screen of the fleet. It computes nothing and reads no cluster: it serves the memo (fleet.go), filtered,
// searched and sorted here, for the clusters where the caller has a role.

func registerFleet(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/fleet", api.Reader, h.fleet)
	s.Handle("GET /api/v1/fleet/blocks", api.Reader, h.fleetBlocks)
}

// The orders of the list.
const (
	SortSick     = "sick"     // the sickest first (the default)
	SortEnv      = "env"      // by environment, production first
	SortName     = "name"     // by name
	SortActivity = "activity" // by the messages written, the busiest first
)

// EnvNone is the filter value of the clusters that declare no environment.
const EnvNone = "none"

// fleetItem is one cluster of the list.
type fleetItem struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Sim         bool      `json:"sim"`
	Environment string    `json:"environment"`
	Priority    int       `json:"priority"`
	Role        auth.Role `json:"role"`
	State       string    `json:"state"`
	// Partial says that an ok cluster was read in part (the offsets, a part of the topology).
	Partial bool `json:"partial,omitempty"`
	// Counts are the problems by level: only an ok cluster has any, an unreachable one is not "ill", it is not known.
	Counts FleetCounts `json:"counts"`
	// Attention is the points of attention of an ok cluster (Counts.Attention): the high and medium problems and the risks
	// to come, without the low ones; 0 for a cluster that is not read.
	Attention int `json:"attention"`
	// Totals are the counters of the last reading, or of the last capture when the cluster is not read now.
	Totals  source.Counts `json:"totals"`
	Summary FleetSummary  `json:"summary"`
	// SummaryAt is, for a cluster that is not ok, the date of the reading that summary comes from (Unix ms).
	SummaryAt int64 `json:"summary_at,omitempty"`
	// Logical is the topics that are not internal and their partitions, at the date of the summary.
	Logical *FleetLogical `json:"logical,omitempty"`
	// Level is the level of the cluster: the worst of its points, served with it (see clusterLevel).
	Level diag.Level `json:"level"`
	// MemoAt is when the memo was made (Unix ms); FailingSince, when the pass that makes it began to fail without a success
	// since: what the home screen shows is then the state of MemoAt, and says the reading fails.
	MemoAt       int64 `json:"memo_at,omitempty"`
	FailingSince int64 `json:"failing_since,omitempty"`
	// LastContact is the last capture, AttemptAt the last attempt to read the topology and Error why it failed (the
	// states unreachable and never).
	LastContact int64  `json:"last_contact,omitempty"`
	AttemptAt   int64  `json:"attempt_at,omitempty"`
	Error       string `json:"error,omitempty"`
	// Found says why the search kept the cluster: "identity" (its name, id or environment) or "lines" (the objects of
	// some of its problems); empty without a search.
	Found string `json:"found,omitempty"`
	// Levels is the strip of the levels of the problems over the span asked; absent without a history.
	Levels *FleetLevels `json:"levels,omitempty"`
}

// fleetEntry is a cluster of the list with what the order and the search need.
type fleetEntry struct {
	c    *Cluster
	m    *fleetMemo // nil: no memo yet (reading) or the cluster did not start
	item fleetItem
	// hits are the lines of the memo that the search found, by index in memo.Issues (identity: all of them).
	hits []int
}

// FleetEnv is the clusters of an environment, and what ails them, whatever the filters.
type FleetEnv struct {
	Environment string `json:"environment"`
	Clusters    int    `json:"clusters"`
	Severe      int    `json:"severe"`
	Unreadable  int    `json:"unreadable"`
}

// FleetTotals are the clusters of the fleet by state, and the problems by level of the ones that were read. They are
// not a score: there is no sum of the levels.
type FleetTotals struct {
	Clusters int `json:"clusters"`
	// Topics are the topics that are not internal on the clusters that were read, Technical those of them that are technical (FleetLogical).
	Topics    int `json:"topics"`
	Technical int `json:"technical"`
	FleetCounts
	Unreachable int `json:"unreachable"`
	Never       int `json:"never"`
	Reading     int `json:"reading"`
	Failed      int `json:"failed"`
}

// entryOf gathers a cluster for the list.
func entryOf(c *Cluster, role auth.Role) fleetEntry {
	m := c.fleetNow()
	it := fleetItem{ID: c.Cfg.ID, Name: c.Cfg.Name, Sim: c.Cfg.Sim != "", Environment: c.Cfg.Environment,
		Priority: config.EnvironmentRank(c.Cfg.Environment), Role: role, State: c.FleetState()}
	it.FailingSince = c.failingSince.Load()
	it.Level = clusterLevel(it.State, nil)
	if m != nil && it.State != StateFailed {
		it.Partial, it.Counts, it.Totals, it.Summary = m.Partial, m.Counts, m.Totals, m.Summary.served()
		it.Attention = m.Counts.Attention()
		it.MemoAt, it.Logical = m.At, m.Logical
		if it.State != StateOK {
			it.SummaryAt = m.SummaryAt
		}
		if it.State == m.State {
			it.Level = m.Level
		}
		it.LastContact, it.AttemptAt, it.Error = m.LastContact, m.AttemptAt, m.Error
		if it.State == StateOK {
			it.Error = ""
		}
	}
	return fleetEntry{c: c, m: m, item: it}
}

// envKey is the value of the environment filter of a cluster.
func envKey(env string) string {
	if env == "" {
		return EnvNone
	}
	return env
}

// sickness is what puts a cluster first in "the sickest first", the larger first: its level (bad, warn, not read, ok),
// then a lost broker, machine or rack, then a cluster that cannot be seen, then the high problems, the medium (a cluster
// never joined counts one), the risks to come and the low ones.
func sickness(e fleetEntry) [7]int {
	it := e.item
	n := [7]int{3: it.Counts.Severe, 4: it.Counts.Warn, 5: it.Counts.Upcoming, 6: it.Counts.Info}
	switch it.Level.State {
	case diag.LevelBad:
		n[0] = 3
	case diag.LevelWarn:
		n[0] = 2
	case diag.LevelMute:
		n[0] = 1
	}
	if it.State == StateOK && e.m != nil && slices.ContainsFunc(e.m.Issues, func(is FleetIssue) bool {
		return is.Kind == diag.KindBrokerLost || is.Kind == diag.KindMachineLost || is.Kind == diag.KindRackLost
	}) {
		n[1] = 1
	}
	switch it.State {
	case StateUnreachable, StateFailed:
		n[2] = 1
	case StateNever:
		n[4]++
	}
	return n
}

// sortFleet orders the list. The ties of the sick order go to the environment, then the name. The order by environment
// keeps the environments together and puts the sickest first inside each, then the name.
func sortFleet(list []fleetEntry, mode string) {
	byName := func(a, b fleetEntry) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.item.Name), strings.ToLower(b.item.Name)), cmp.Compare(a.item.ID, b.item.ID))
	}
	byEnv := func(a, b fleetEntry) int { return cmp.Compare(a.item.Priority, b.item.Priority) }
	bySick := func(a, b fleetEntry) int {
		na, nb := sickness(a), sickness(b)
		return slices.Compare(nb[:], na[:])
	}
	switch mode {
	case SortEnv:
		slices.SortStableFunc(list, func(a, b fleetEntry) int { return cmp.Or(byEnv(a, b), bySick(a, b), byName(a, b)) })
	case SortName:
		slices.SortStableFunc(list, byName)
	case SortActivity:
		written := func(e fleetEntry) float64 {
			switch p := e.item.Summary.Produce; {
			case e.item.State != StateOK:
				return -1
			case p == nil:
				return 0 // read, its rates not measured yet
			default:
				return *p
			}
		}
		slices.SortStableFunc(list, func(a, b fleetEntry) int {
			return cmp.Or(cmp.Compare(written(b), written(a)), byEnv(a, b), byName(a, b))
		})
	default:
		slices.SortStableFunc(list, func(a, b fleetEntry) int { return cmp.Or(bySick(a, b), byEnv(a, b), byName(a, b)) })
	}
}

// fleetSearch says whether the search keeps a cluster: by its identity (name, id, environment), then by the lines of
// its memo that name the text (the subject of a problem, its objects, the groups in resorption). It fills what the
// entry says of it. A search is without case; empty, it keeps everything.
func fleetSearch(e *fleetEntry, q string) bool {
	if q == "" {
		return true
	}
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	if has(e.item.Name) || has(e.item.ID) || has(e.item.Environment) {
		e.item.Found = "identity"
		return true
	}
	lines := false
	if e.m != nil {
		for i, is := range e.m.Issues {
			if has(is.Subject) || slices.ContainsFunc(is.Items, func(it diag.Item) bool { return has(it.Name) }) {
				e.hits = append(e.hits, i)
			}
		}
		lines = len(e.hits) > 0 || slices.ContainsFunc(e.m.Summary.Resorbing, func(r FleetResorption) bool { return has(r.Group) })
	}
	if lines {
		e.item.Found = "lines"
	}
	return lines
}

func (h *handlers) fleet(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	mode := q.Get("sort")
	switch mode {
	case "":
		mode = SortSick
	case SortSick, SortEnv, SortName, SortActivity:
	default:
		h.s.Fail(w, r, api.BadRequest("sort must be sick, env, name or activity"))
		return
	}
	span := q.Get("span")
	if span == "" {
		span = "24h"
	}
	if _, ok := levelSpans[span]; !ok {
		h.s.Fail(w, r, api.BadRequest("span must be 24h or 7d"))
		return
	}
	var envs []string
	for _, e := range api.ListParam(r, "env") {
		if e != EnvNone && !slices.Contains(config.Environments, e) {
			h.s.Fail(w, r, api.BadRequest("env must be one of "+strings.Join(config.Environments, ", ")+" or none"))
			return
		}
		envs = append(envs, e)
	}
	text := strings.ToLower(strings.TrimSpace(q.Get("q")))

	me := h.s.User(r)
	var all []fleetEntry
	for _, c := range h.reg.List() {
		if role := me.RoleOn(c.Cfg.ID); role != auth.RoleNone {
			all = append(all, entryOf(c, role))
		}
	}
	totals, byEnv := fleetTotals(all)
	list := make([]fleetEntry, 0, len(all))
	for _, e := range all {
		if len(envs) > 0 && !slices.Contains(envs, envKey(e.item.Environment)) {
			continue
		}
		if fleetSearch(&e, text) {
			list = append(list, e)
		}
	}
	sortFleet(list, mode)
	items := make([]fleetItem, len(list))
	for i, e := range list {
		items[i] = e.item
		items[i].Levels = e.c.levels(r.Context(), span)
	}
	limit, err := api.IntParam(r, "limit", maxActions, 1, maxActions)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	lines, total := fleetActions(r.Context(), h.s.Store(), list, limit)
	api.WriteJSON(w, http.StatusOK, struct {
		Items        []fleetItem     `json:"items"`
		Fleet        FleetTotals     `json:"fleet"`
		Environments []FleetEnv      `json:"environments"`
		Actions      fleetActionsOut `json:"actions"`
	}{items, totals, byEnv, fleetActionsOut{lines, total}})
}

// fleetActionsOut is the next actions of the answer: the lines, and how many there were before the cut.
type fleetActionsOut struct {
	Items []FleetAction `json:"items"`
	Total int           `json:"total"`
}

// fleetTotals counts the clusters the caller sees, whatever the filters: the fleet, and each environment that has one
// (the environments in order, then those that are not declared).
func fleetTotals(all []fleetEntry) (FleetTotals, []FleetEnv) {
	t := FleetTotals{Clusters: len(all)}
	envs := map[string]*FleetEnv{}
	for _, e := range all {
		it := e.item
		if it.Logical != nil {
			t.Topics += it.Logical.Topics
			t.Technical += it.Logical.Technical
		}
		t.Severe += it.Counts.Severe
		t.Warn += it.Counts.Warn
		t.Info += it.Counts.Info
		t.Upcoming += it.Counts.Upcoming
		unreadable := false
		switch it.State {
		case StateUnreachable:
			t.Unreachable++
			unreadable = true
		case StateNever:
			t.Never++
			unreadable = true
		case StateReading:
			t.Reading++
		case StateFailed:
			t.Failed++
			unreadable = true
		}
		k := envKey(it.Environment)
		if envs[k] == nil {
			envs[k] = &FleetEnv{Environment: k}
		}
		envs[k].Clusters++
		envs[k].Severe += it.Counts.Severe
		if unreadable {
			envs[k].Unreadable++
		}
	}
	var out []FleetEnv
	for _, name := range append(slices.Clone(config.Environments), EnvNone) {
		if e := envs[name]; e != nil {
			out = append(out, *e)
		}
	}
	return t, out
}
