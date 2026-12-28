package clusters

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/connect"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The sorts of the list of the connectors.
const (
	sortHealth      = "health"
	sortFailedTasks = "failed_tasks"
	sortFailures    = "failures"
	sortLag         = "lag"
	sortName        = "name"
)

// classesShown is how many classes the counts of the list name, the others being told together.
const classesShown = 7

// classCount is a class of connector and how many there are, under the filters of the list.
type classCount struct {
	Class string `json:"class"`
	N     int    `json:"n"`
}

// connectTotals counts every connector of every Connect cluster, whatever the list is asked to keep.
type connectTotals struct {
	Connectors   int `json:"connectors"`
	Tasks        int `json:"tasks"`
	TasksRunning int `json:"tasks_running"`
	Paused       int `json:"paused"`
	// Running are those of health RUNNING: a stopped one is neither paused nor running.
	Running int `json:"running"`
	// Unassigned and Restarting are the connectors, neither failed, paused nor stopped, that wait for a worker (itself or a task)
	// or restart; TasksUnassigned and TasksRestarting are the tasks in those states.
	Unassigned      int `json:"unassigned"`
	Restarting      int `json:"restarting"`
	TasksUnassigned int `json:"tasks_unassigned"`
	TasksRestarting int `json:"tasks_restarting"`
	// NoTask are the connectors said running that have no task: nothing carries them.
	NoTask int `json:"no_task"`
	// BehindMs is the worst age over the sinks that are dated, the paused and stopped ones apart.
	BehindMs *int64 `json:"behind_ms,omitempty"`
	Workers  int    `json:"workers"`
	// WorkersFailed are those that carry a task that failed.
	WorkersFailed int `json:"workers_failed"`
	// Lag is that of the sinks whose lag is known, in messages, nil when none is; LagUnread counts the other sinks, and those
	// that run with unread messages of no known age.
	Lag       *int64         `json:"lag,omitempty"`
	LagUnread int            `json:"lag_unread"`
	Worst     *connectWorst  `json:"worst,omitempty"`
	Failed    *connectOldest `json:"failed,omitempty"`
	// counted are the consumer groups whose lag is in Lag already: two sinks may share one.
	counted map[string]countedGroup
}

// countedGroup is the lag of one consumer group and how many of its sinks are neither paused nor stopped.
type countedGroup struct {
	lag     int64
	running int
}

// connectWorst is the sink with the largest lag.
type connectWorst struct {
	Connect  string `json:"connect"`
	Name     string `json:"name"`
	Lag      int64  `json:"lag"`
	BehindMs *int64 `json:"behind_ms,omitempty"`
	group    string
}

// connectOldest says how many connectors failed, and names the one that has for the longest.
type connectOldest struct {
	N            int    `json:"n"`
	Connect      string `json:"connect"`
	Name         string `json:"name"`
	Since        int64  `json:"since,omitempty"`
	SinceAtLeast bool   `json:"since_at_least,omitempty"`
	// CauseText and Task are those of the one named: the words of its trace and its first failed task.
	CauseText string `json:"cause_text,omitempty"`
	Task      *int   `json:"task,omitempty"`
}

// restarting is the state of Connect that the package connect does not name.
const restarting = "RESTARTING"

// addBehind keeps the worst age of the sinks; an age not known changes nothing.
func (t *connectTotals) addBehind(ms *int64) {
	if ms != nil && (t.BehindMs == nil || *ms > *t.BehindMs) {
		t.BehindMs = ms
	}
}

// late says whether a sink of the group is neither paused nor stopped: only then does its age judge.
func (t *connectTotals) late(group string) bool { return t.counted[group].running > 0 }

// addAge takes the age of a counted group; unread messages of no known age are not « on time ».
func (t *connectTotals) addAge(group string, ms *int64) {
	if !t.late(group) {
		return
	}
	t.addBehind(ms)
	if g := t.counted[group]; ms == nil && g.lag > 0 {
		t.LagUnread += g.running
	}
}

// add counts a connector, its lag and its failure read.
func (t *connectTotals) add(it connectorItem) {
	t.Connectors++
	t.Tasks += len(it.TaskList)
	t.TasksRunning += it.TaskStates[connect.Running]
	switch it.Health {
	case healthPaused:
		t.Paused++
	case healthRunning:
		t.Running++
	}
	if it.Health == healthOther && it.State == connect.Running && len(it.TaskList) == 0 {
		t.NoTask++
	}
	t.TasksUnassigned += it.TaskStates[connect.Unassigned]
	t.TasksRestarting += it.TaskStates[restarting]
	if it.Health == healthOther && it.State != connect.Stopped {
		switch {
		case it.State == connect.Unassigned || it.TaskStates[connect.Unassigned] > 0:
			t.Unassigned++
		case it.State == restarting || it.TaskStates[restarting] > 0:
			t.Restarting++
		}
	}
	if it.Type == connect.Sink {
		if it.Lag == nil {
			t.LagUnread++
		} else {
			if t.counted == nil {
				t.counted = map[string]countedGroup{}
			}
			g, seen := t.counted[it.Group]
			if !seen || it.Group == "" {
				g.lag = *it.Lag
				if t.Lag == nil {
					t.Lag = new(int64)
				}
				*t.Lag += *it.Lag
				if *it.Lag > 0 && (t.Worst == nil || *it.Lag > t.Worst.Lag) {
					t.Worst = &connectWorst{Connect: it.Connect, Name: it.Name, Lag: *it.Lag, group: it.Group}
				}
			}
			if it.Health != healthPaused && it.State != connect.Stopped {
				g.running++
			}
			t.counted[it.Group] = g
		}
	}
	if it.Health != healthFailed {
		return
	}
	if t.Failed == nil {
		t.Failed = &connectOldest{}
	}
	f := t.Failed
	f.N++
	// A failure with a date stands before one with none.
	if f.N == 1 || it.FailedSince > 0 && (f.Since == 0 || it.FailedSince < f.Since) {
		f.Connect, f.Name, f.Since, f.SinceAtLeast = it.Connect, it.Name, it.FailedSince, it.FailedSinceAtLeast
		f.CauseText, f.Task = it.CauseText, nil
		if i := slices.IndexFunc(it.TaskList, func(k connectItemTask) bool { return k.State == connect.Failed }); i >= 0 {
			id := it.TaskList[i].ID
			f.Task = &id
		}
	}
}

// addWorkers counts the workers of one Connect cluster.
func (t *connectTotals) addWorkers(groups []source.Group, list []connect.Connector) {
	loads, _, _ := workersOf(groups, list)
	t.Workers += len(loads)
	for _, w := range loads {
		if w.Tasks[connect.Failed] > 0 {
			t.WorkersFailed++
		}
	}
}

// connectFilters are what the list keeps of its query.
type connectFilters struct {
	text, only, group, topic string
	typ, class, sortBy       string
	healths                  []string
}

// connectFiltersOf reads the filters of the list; a value that means nothing is a 400.
func connectFiltersOf(r *http.Request) (connectFilters, error) {
	q := r.URL.Query()
	f := connectFilters{text: strings.ToLower(q.Get("q")), only: q.Get("connect"), group: q.Get("group"), topic: q.Get("topic"),
		typ: q.Get("type"), class: q.Get("class"), sortBy: cmp.Or(q.Get("sort"), sortHealth), healths: api.ListParam(r, "state")}
	for _, s := range f.healths {
		if _, known := healthRank[s]; !known {
			return f, api.BadRequest("state is FAILED, PAUSED, RUNNING or OTHER")
		}
	}
	if f.typ != "" && f.typ != connect.Source && f.typ != connect.Sink {
		return f, api.BadRequest("type is source or sink")
	}
	if !slices.Contains([]string{sortHealth, sortFailedTasks, sortFailures, sortLag, sortName}, f.sortBy) {
		return f, api.BadRequest("sort is health, failed_tasks, failures, lag or name")
	}
	return f, nil
}

// topClasses gives the most common classes and, apart, how many connectors are of the others.
func topClasses(by map[string]int) (shown []classCount, other int) {
	shown = []classCount{} // an empty list is [], not null
	for class, n := range by {
		shown = append(shown, classCount{class, n})
	}
	slices.SortFunc(shown, func(a, b classCount) int { return cmp.Or(cmp.Compare(b.N, a.N), strings.Compare(a.Class, b.Class)) })
	if len(shown) > classesShown {
		for _, c := range shown[classesShown:] {
			other += c.N
		}
		shown = shown[:classesShown]
	}
	return shown, other
}

// sortConnectors orders the list: by health (what is wrong first), by the number of failed tasks, of failures in 7 days, by lag
// (the largest first, a connector with none known last), or by name.
func sortConnectors(items []connectorItem, by string) {
	byName := func(a, b connectorItem) int {
		return cmp.Or(strings.Compare(a.Connect, b.Connect), strings.Compare(a.Name, b.Name))
	}
	slices.SortStableFunc(items, func(a, b connectorItem) int {
		switch by {
		case sortName:
			return byName(a, b)
		case sortFailedTasks:
			return cmp.Or(cmp.Compare(b.TaskStates[connect.Failed], a.TaskStates[connect.Failed]), cmp.Compare(healthRank[a.Health], healthRank[b.Health]), byName(a, b))
		case sortFailures:
			return cmp.Or(cmp.Compare(b.Failures7d, a.Failures7d), cmp.Compare(healthRank[a.Health], healthRank[b.Health]), byName(a, b))
		case sortLag:
			la, lb := int64(-1), int64(-1)
			if a.Lag != nil {
				la = *a.Lag
			}
			if b.Lag != nil {
				lb = *b.Lag
			}
			return cmp.Or(cmp.Compare(lb, la), cmp.Compare(healthRank[a.Health], healthRank[b.Health]), byName(a, b))
		}
		return cmp.Or(cmp.Compare(healthRank[a.Health], healthRank[b.Health]), byName(a, b))
	})
}

// failures7d counts the failures of each connector of a Connect cluster over the 7 days before now, from the journal.
func (c *Cluster) failures7d(ctx context.Context, connectName string) map[string]int {
	now := c.clk.Now().UnixMilli()
	by, err := c.hist.CountEventsBySubject(ctx, now-7*24*3600*1000, now, []string{store.EvConnectorFailed}, connectName+"/")
	if err != nil {
		return nil
	}
	return by
}

// failedMarks gives, by connector, what the journal keeps of the last reading of a Connect cluster; nil when not read.
func (c *Cluster) failedMarks(ctx context.Context, connectName string) map[string]store.ConnectState {
	rows, _, _, err := c.hist.ConnectStates(ctx, connectName)
	if err != nil {
		return nil
	}
	by := make(map[string]store.ConnectState, len(rows))
	for _, row := range rows {
		by[row.Name] = row
	}
	return by
}

// sayFailedSince dates what is failed now, task by task, and the connector from the oldest, out of the mark kept of it
// (the zero row dates nothing). A unit that was failed at the first reading has no date of failure: it is failed at least
// since then.
func (it *connectorItem) sayFailedSince(row store.ConnectState, cn connect.Connector) {
	if !cn.Failed() { // nothing to date: the mark is not decoded
		return
	}
	p, err := connecthistory.Decode(row)
	if err != nil {
		return
	}
	// "At least since the first reading" holds for what was failed then and still was at the last one.
	first, last := p.First.FailedUnits(), p.After.FailedUnits()
	for _, u := range connecthistory.AfterOf(cn).FailedUnits() {
		at, atLeast := p.FailedAt[u], p.FailedGap[u]
		if at == 0 {
			if !slices.Contains(first, u) || !slices.Contains(last, u) {
				continue
			}
			at, atLeast = p.FirstMs, true
		}
		if it.FailedSince == 0 || at < it.FailedSince {
			it.FailedSince, it.FailedSinceAtLeast = at, atLeast
		}
		for i := range it.TaskList {
			if it.TaskList[i].ID == u {
				it.TaskList[i].FailedSince, it.TaskList[i].FailedSinceAtLeast = at, atLeast
			}
		}
	}
}

// lagOf gives the lag of the group of a sink as the list of the groups gives it; nil when the cluster has not read it.
func sinkLagOf(it connectorItem, snap *collector.Snapshot, rows []diag.GroupLag) *int64 {
	if it.Group == "" || snap == nil || snap.Topology == nil {
		return nil
	}
	g := snap.Topology.Group(it.Group)
	if g == nil {
		return nil
	}
	if snap.Offsets != nil {
		if _, unread := snap.Offsets.GroupErrors[g.Name]; unread {
			return nil
		}
	}
	return summarizeGroup(g, snap, rows).Lag
}
