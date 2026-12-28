package clusters

import (
	"context"
	"koncierge/internal/config"
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"net/url"
	"slices"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/connect"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The workers of a Connect cluster, from what the reading of Connect says of its connectors and tasks (the worker_id of each, host:port)
// and from the group of the workers that the collection describes. Pure calculations: the route (connect-health) only gathers them.

// workerLoad is what runs on one worker: its tasks by state, and the connectors it holds itself.
type workerLoad struct {
	ID         string         `json:"id"`
	Tasks      map[string]int `json:"tasks"`
	Connectors int            `json:"connectors"`
	// Held names the connectors that have an instance or a task on it (the first maxHeldNames by name), each with its tasks on this worker
	// by state; HeldMore counts the rest. Connectors counts the instances it holds itself.
	Held     []heldConnector `json:"held,omitempty"`
	HeldMore int             `json:"held_more,omitempty"`
	// Leader, Health and Suspect are filled by the route: the leader of the group, what /health said of its address ("" when unasked),
	// and the reason it seems unusable, as observed.
	Leader  bool     `json:"leader,omitempty"`
	Health  string   `json:"health,omitempty"`
	Suspect *suspect `json:"suspect,omitempty"`
}

// maxHeldNames bounds the connectors named for a worker; the rest is counted.
const maxHeldNames = 20

// heldConnector is a connector that a worker holds or runs tasks of, and the tasks of it that run on that worker (by state; none when not known yet).
type heldConnector struct {
	Name  string         `json:"name"`
	Tasks map[string]int `json:"tasks,omitempty"`
	// Instance is true when the worker holds the instance of the connector itself; false when it only runs some of its tasks.
	Instance bool `json:"instance,omitempty"`
}

// workersLoad lists the workers that the connectors and tasks name, sorted by id. A task or a connector with no worker (a task
// unassigned) belongs to none: it is counted by unassignedTasks.
func workersLoad(list []connect.Connector) []workerLoad {
	by := map[string]*workerLoad{}
	at := func(id string) *workerLoad {
		if by[id] == nil {
			by[id] = &workerLoad{ID: id, Tasks: map[string]int{}}
		}
		return by[id]
	}
	for _, cn := range list {
		// A connector is named under every worker that holds its instance or runs one of its tasks.
		held := map[string]*heldConnector{}
		heldOn := func(id string) *heldConnector {
			if held[id] == nil {
				held[id] = &heldConnector{Name: cn.Name}
			}
			return held[id]
		}
		if cn.Worker != "" {
			at(cn.Worker).Connectors++
			heldOn(cn.Worker).Instance = true
		}
		for _, t := range cn.Tasks {
			if t.Worker != "" && t.State != connect.Unassigned {
				at(t.Worker).Tasks[t.State]++
				h := heldOn(t.Worker)
				if h.Tasks == nil {
					h.Tasks = map[string]int{}
				}
				h.Tasks[t.State]++
			}
		}
		for id, h := range held {
			at(id).Held = append(at(id).Held, *h)
		}
	}
	out := make([]workerLoad, 0, len(by))
	for _, w := range by {
		slices.SortFunc(w.Held, func(a, b heldConnector) int { return strings.Compare(a.Name, b.Name) })
		if len(w.Held) > maxHeldNames {
			w.HeldMore, w.Held = len(w.Held)-maxHeldNames, w.Held[:maxHeldNames]
		}
		out = append(out, *w)
	}
	slices.SortFunc(out, func(a, b workerLoad) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// unassignedTasks counts the tasks that no worker runs.
func unassignedTasks(list []connect.Connector) int {
	n := 0
	for _, cn := range list {
		for _, t := range cn.Tasks {
			if t.State == connect.Unassigned {
				n++
			}
		}
	}
	return n
}

// workerGroup is what the group of the workers says, once it is tied to the Connect cluster.
type workerGroup struct {
	// Name is the group; Leader the worker_id of the leader ("" when not known); AssignError the code of an assignment the leader
	// gave with an error (0 for none); DelayMs the wait before the next rebalance, DelayRead false when no assignment says it.
	Name        string `json:"name"`
	Leader      string `json:"leader,omitempty"`
	AssignError int    `json:"assign_error,omitempty"`
	DelayMs     int64  `json:"delay_ms,omitempty"`
	DelayRead   bool   `json:"-"`
	// Errors is the assignment error of each worker that has one (by worker_id), for the reason config_behind.
	Errors map[string]int `json:"-"`
	// Members are the host:port of the members of the group that announce an address: a worker with no task is one of them.
	Members []string `json:"-"`
}

// hostPort gives host:port of an address ("" when it is not one).
func hostPort(addr string) string {
	u, err := url.Parse(addr)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Host
}

// connectGroupOf ties a group of the workers to the Connect cluster whose workers are ids: a group of protocol type connect with a
// member that announces an address whose host and port are one of the ids. Two such groups: none is chosen (ambiguous is true). A
// group that the collection could not describe, or none: nil.
func connectGroupOf(groups []source.Group, ids []string) (g *workerGroup, ambiguous bool) {
	var found []*source.Group
	for i := range groups {
		gr := &groups[i]
		if gr.ProtocolType != protocolTypeConnect || gr.Undescribed {
			continue
		}
		if slices.ContainsFunc(gr.Members, func(m source.Member) bool {
			return m.Worker != nil && slices.Contains(ids, hostPort(m.Worker.URL))
		}) {
			found = append(found, gr)
		}
	}
	if len(found) != 1 {
		return nil, len(found) > 1
	}
	out := &workerGroup{Name: found[0].Name}
	for _, m := range found[0].Members {
		w := m.Worker
		if w != nil {
			if hp := hostPort(w.URL); hp != "" && !slices.Contains(out.Members, hp) {
				out.Members = append(out.Members, hp)
			}
		}
		if w == nil || !w.Assigned {
			continue
		}
		if w.Leader != "" && w.Leader == m.ID {
			out.Leader = hostPort(w.URL)
		}
		if w.AssignError != 0 {
			out.AssignError = int(w.AssignError)
			if out.Errors == nil {
				out.Errors = map[string]int{}
			}
			out.Errors[hostPort(w.URL)] = int(w.AssignError)
		}
		if w.DelayRead {
			out.DelayMs, out.DelayRead = max(out.DelayMs, int64(w.DelayMs)), true
		}
	}
	return out, false
}

// workersOf are the workers of a Connect cluster: those that its connectors and tasks name, and the members of their
// group that run nothing.
func workersOf(groups []source.Group, list []connect.Connector) (loads []workerLoad, g *workerGroup, ambiguous bool) {
	loads = workersLoad(list)
	ids := make([]string, len(loads))
	for i, w := range loads {
		ids[i] = w.ID
	}
	g, ambiguous = connectGroupOf(groups, ids)
	return withMembers(loads, g), g, ambiguous
}

// withMembers adds to the workers the members of the group that run nothing (no connector, no task): they are workers too.
func withMembers(loads []workerLoad, g *workerGroup) []workerLoad {
	if g == nil {
		return loads
	}
	for _, id := range g.Members {
		if !slices.ContainsFunc(loads, func(w workerLoad) bool { return w.ID == id }) {
			loads = append(loads, workerLoad{ID: id, Tasks: map[string]int{}})
		}
	}
	slices.SortFunc(loads, func(a, b workerLoad) int { return strings.Compare(a.ID, b.ID) })
	return loads
}

// connectHealthCluster is what the route says of one Connect cluster: its workers (from the last reading of its connectors, never a
// request to Connect), the tasks that no worker runs, and the group of the workers when the collection describes one.
type connectHealthCluster struct {
	Name      string `json:"name"`
	Reachable bool   `json:"reachable"`
	// State is how the last reading went: reading (none yet), ok, mute (the last failed, an earlier one succeeded: the workers below are
	// the last known) or never_read (every reading failed). At is the date of the last reading that succeeded (0 when none did).
	State      string       `json:"state"`
	At         int64        `json:"at,omitempty"`
	Workers    []workerLoad `json:"workers"`
	Unassigned int          `json:"unassigned_tasks"`
	// Group is nil when none is tied to this cluster; GroupAmbiguous says that two were, so none was chosen.
	Group          *workerGroup `json:"group"`
	GroupAmbiguous bool         `json:"group_ambiguous,omitempty"`
	// Addresses is what /health said of each address asked; Unassigned the tasks no worker runs and since when (AtLeast: seen at the
	// first reading of Koncierge), how long the wait is normal (DelayMs) and whether it is over (Blocked).
	Addresses       []healthAddr `json:"addresses"`
	UnassignedSince int64        `json:"unassigned_since,omitempty"`
	AtLeast         bool         `json:"at_least,omitempty"`
	DelayMs         int64        `json:"delay_ms"`
	Blocked         bool         `json:"blocked"`
	// Rebalances is nil without a group tied; Read is false without the stream of __consumer_offsets ("not read", never "none").
	Rebalances *rebalancesOut `json:"rebalances,omitempty"`
	// Levels are the temporary log levels not rendered yet (from the store, never from Connect).
	Levels []logLevelOut `json:"levels"`
	// LevelsRead is false when the store could not be read: Levels is then empty because it is not known, not because there is none.
	LevelsRead bool `json:"levels_read"`
	// InternalTopics is nil when the topology is not read yet (an unknown, not an absence).
	InternalTopics *internalTopicsOut `json:"internal_topics"`
}

// logLevelOut is a line of ConnectLogsNotRendered as the panel shows it. Wait says why a line that is due is not yet put back
// (closed, moved, mute), empty when nothing holds it.
type logLevelOut struct {
	ID     int64  `json:"id"`
	Logger string `json:"logger"`
	Level  string `json:"level"`
	Before string `json:"before"`
	DueMs  int64  `json:"due_ms"`
	Author string `json:"author,omitempty"`
	State  string `json:"state"`
	Wait   string `json:"wait,omitempty"`
	Error  string `json:"error,omitempty"`
	// Rendered is the number of levels put back (the logger and its descendants), of Total to put back.
	Rendered int `json:"rendered"`
	Total    int `json:"total"`
	// FailureCode says why a line ended failed or abandoned, to be translated (Error is the English text of the cause).
	FailureCode string `json:"failure_code,omitempty"`
}

type healthAddr struct {
	URL   string `json:"url"`
	State string `json:"state"`
	At    int64  `json:"at"`
}

type rebalancesOut struct {
	Read    bool  `json:"read"`
	Last    int64 `json:"last,omitempty"`
	N24h    int   `json:"n_24h"`
	AtLeast bool  `json:"at_least,omitempty"`
}

type connectHealthOut struct {
	Clusters []connectHealthCluster `json:"clusters"`
	// Risks are the risky configurations of the connectors, of every Connect cluster (a group may be shared between two).
	Risks []connect.Risk `json:"risks"`
	// RisksJudged is false when the topology is not read: the risks that need it (silent_loss, tasks_over_partitions, dlq, shared_group...)
	// are not judged, so an empty list is then not "none".
	RisksJudged bool `json:"risks_judged"`
}

func (h *handlers) connectHealth(w http.ResponseWriter, r *http.Request) {
	c, ok := h.connectOf(w, r)
	if !ok {
		return
	}
	var groups []source.Group
	var topo *source.Topology
	if c.coll != nil {
		if topo = c.coll.Latest().Topology; topo != nil {
			groups = topo.Groups
		}
	}
	// Who asked for a level is for an operator: a reader sees the level, not the person.
	operator := h.s.User(r).RoleOn(c.Cfg.ID) == auth.RoleOperator
	out := connectHealthOut{Clusters: []connectHealthCluster{}}
	cfgs := make([]config.Connect, len(c.connects))
	for i, cc := range c.connects {
		cfgs[i] = cc.cfg
	}
	var plan *internalPlan
	if topo != nil {
		plan = newInternalPlan(topo, cfgs)
	}
	for _, cc := range c.connects {
		rd := cc.snapshot()
		it := connectHealthCluster{Name: cc.cfg.Name, Reachable: rd.tried && rd.err == nil, State: readingState(rd), At: rd.okAt, Unassigned: unassignedTasks(rd.list)}
		it.Workers, it.Group, it.GroupAmbiguous = workersOf(groups, rd.list)
		c.fillWorkers(r.Context(), &it, rd)
		it.Levels, it.LevelsRead = h.logLevels(r.Context(), c, &it, operator)
		if plan != nil {
			internal := plan.of(cc.cfg)
			it.InternalTopics = &internal
		}
		out.Clusters = append(out.Clusters, it)
	}
	out.Risks, out.RisksJudged = c.connectRisks()
	api.WriteJSON(w, http.StatusOK, out)
}

// fillWorkers adds to a cluster of the route what the readings kept: /health by address, the suspect workers, the wait of the tasks
// unassigned, the leader and the rebalances of the group. Nothing here asks Connect.
func (c *Cluster) fillWorkers(ctx context.Context, it *connectHealthCluster, rd connectReading) {
	it.Addresses = []healthAddr{}
	for u, h := range rd.health {
		it.Addresses = append(it.Addresses, healthAddr{URL: u, State: h.State, At: h.At})
	}
	slices.SortFunc(it.Addresses, func(a, b healthAddr) int { return strings.Compare(a.URL, b.URL) })
	for i, w := range it.Workers {
		for _, a := range it.Addresses {
			if hostPort(a.URL) == w.ID {
				it.Workers[i].Health = a.State
			}
		}
		if s, ok := rd.suspects[w.ID]; ok && rd.okAt-s.Since >= suspectAfter {
			it.Workers[i].Suspect = &s
		}
		it.Workers[i].Leader = it.Group != nil && it.Group.Leader == w.ID
	}
	it.UnassignedSince, it.AtLeast = rd.unassignedSince, rd.unassignedAtLeast
	it.DelayMs, it.Blocked = defaultDelayMs, unassignedBlocked(rd)
	if it.Group == nil {
		return
	}
	if it.Group.DelayRead {
		it.DelayMs = it.Group.DelayMs
	}
	it.Rebalances = &rebalancesOut{}
	if _, why := c.coll.Leader(it.Group.Name); why == collector.LeaderNoStream || c.hist == nil {
		return
	}
	it.Rebalances.Read = true
	counts, cut, err := c.rebalanceCounts(ctx)
	if err != nil {
		it.Rebalances.Read = false
		return
	}
	it.Rebalances.N24h, it.Rebalances.AtLeast = counts[it.Group.Name], cut
	now := c.clk.Now().UnixMilli()
	if evs, _, err := c.hist.SearchEvents(ctx, now-eagerWindow.Milliseconds(), now, store.EventFilter{Types: []string{store.EvGroupRebalanced}, Subject: it.Group.Name}, 1, nil); err == nil && len(evs) > 0 {
		it.Rebalances.Last = evs[0].TsHi
	}
}

// logAbandonedShown is how long a line abandoned stays in the list: its level may still be there.
const logAbandonedShown = 24 * time.Hour

// logLevels lists the temporary levels of a Connect cluster that are not rendered, and those abandoned in the last day. A line that is
// due and still preparing or running says what holds it: the cluster closed or not open, awaiting its verdict, Connect silent, the
// journal refused, or a write refused or lost. The second result is false when the store could not be read.
func (h *handlers) logLevels(ctx context.Context, c *Cluster, it *connectHealthCluster, operator bool) ([]logLevelOut, bool) {
	out := []logLevelOut{}
	now := c.clk.Now().UnixMilli()
	lines, err := h.s.Store().ConnectLogsNotRendered(ctx, c.Cfg.ID, it.Name, "")
	if err != nil {
		return out, false
	}
	gone, err := h.s.Store().ConnectLogsAbandonedSince(ctx, c.Cfg.ID, it.Name, now-logAbandonedShown.Milliseconds())
	if err != nil {
		return out, false
	}
	lines = append(lines, gone...)
	for _, l := range lines {
		o := logLevelOut{ID: l.ID, Logger: l.Logger, Level: l.Level, Before: l.Before, DueMs: l.DueMs, Author: l.Author, State: l.State, Error: l.Error, FailureCode: failureCode(l)}
		o.Rendered, o.Total = len(renderedSet(l.Rendered)), 1
		if _, kept, err := writeNames(l.Children); err == nil {
			o.Total += len(kept)
		}
		if !operator {
			o.Author = ""
		}
		if (l.State == store.ConnectLogPreparing || l.State == store.ConnectLogRunning) && now >= l.DueMs {
			_, journal := c.logWaits.Load(l.ID)
			switch {
			case c.coll == nil || !c.Cfg.Actions.Enabled:
				o.Wait = waitClosed
			case c.awaiting() || c.changedNow() != nil:
				o.Wait = waitMoved
			case !it.Reachable:
				o.Wait = waitMute
			case journal:
				o.Wait = waitJournal
			case l.Tries > 0 && l.Error != "":
				o.Wait = waitPartial
			}
		}
		out = append(out, o)
	}
	return out, true
}

// readingState says how the last reading of Connect went.
func readingState(rd connectReading) string {
	switch {
	case !rd.tried:
		return "reading"
	case rd.err == nil:
		return "ok"
	case rd.okAt == 0:
		return "never_read"
	}
	return "mute"
}

// failureCode names why a line ended failed or abandoned: time_over (24 h after the due date), cluster_gone (the Connect cluster is no
// longer configured or moved), children_unreadable, closed, moved, mute, journal (what held the last attempt when the time ran out), or
// refused (a write refused or lost). Empty for a line that did not fail.
func failureCode(l store.ConnectLog) string {
	if l.State != store.ConnectLogFailed && l.State != store.ConnectLogAbandoned {
		return ""
	}
	switch {
	case strings.HasPrefix(l.Error, errTimeOver):
		return "time_over"
	case strings.HasPrefix(l.Error, errClusterGone), strings.HasPrefix(l.Error, errAddressesGone):
		return "cluster_gone"
	case strings.HasPrefix(l.Error, errChildrenUnreadable):
		return "children_unreadable"
	}
	for _, w := range []string{waitClosed, waitMoved, waitMute, waitJournal} {
		if strings.HasPrefix(l.Error, w+": ") {
			return w
		}
	}
	return "refused"
}
