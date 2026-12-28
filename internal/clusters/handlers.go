package clusters

import (
	"cmp"
	"context"
	"koncierge/internal/diag"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/model"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Summary is one cluster as listed by the API.
type Summary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Sim  bool   `json:"sim"`
	// Environment is the environment that the cluster declares (production, backup,
	// preproduction, qualification, integration, development), empty when it declares none.
	Environment string `json:"environment"`
	// Priority is the rank of that environment, 1 (production) to 6 (development), and 7
	// for a cluster that declares none: the lower, the sooner it comes.
	Priority int `json:"priority"`
	// Actions says that the cluster takes changes, and Guardrails the bounds
	// they keep to.
	Actions bool `json:"actions"`
	// ActionsSecurity says that the changes of the security (ACLs, SCRAM accounts,
	// quotas) are open too, on top of Actions.
	ActionsSecurity bool `json:"actions_security,omitempty"`
	// ActionsProduce says that the writing of messages (message.produce) is open too, on top
	// of Actions: closed by default, as the changes of the security are.
	ActionsProduce bool               `json:"actions_produce,omitempty"`
	Guardrails     *config.Guardrails `json:"guardrails,omitempty"`
	// Role is the role of the caller on the cluster: it only lists the clusters
	// where it has one.
	Role auth.Role `json:"role"`
	// Failed says that the cluster could not start; the server log says why.
	Failed bool `json:"failed,omitempty"`
	// Teams are the names of the teams of the configuration: the interface shows
	// their tab and their filters when there are some.
	Teams []string `json:"teams,omitempty"`
	// SchemaRegistry says that the cluster declares a Schema Registry: the interface
	// shows its schemas.
	SchemaRegistry bool `json:"schema_registry,omitempty"`
	// MessagesReaders says that the readers of the cluster see the contents of the messages (reading is on and open to them): the
	// interface asks the masking of a topic only of who may read, so that a reader provokes no refusal. Absent when it is not.
	MessagesReaders bool `json:"messages_readers,omitempty"`
	// Connect says that the cluster declares Kafka Connect clusters: the interface
	// shows its connectors.
	Connect bool `json:"connect,omitempty"`
	// Agents says that the cluster reads the agents of the metrics of its brokers or of its
	// hosts: the interface shows their metrics, and asks for them only then.
	Agents bool `json:"agents,omitempty"`
	// Approval lists the families of actions that the cluster submits to the agreement of a
	// second operator (actions.approval): the panel of an action says "submit for approval"
	// and the interface shows the tab of the requests. Absent when there are none.
	Approval []string `json:"approval,omitempty"`
	// PendingApprovals counts the requests that wait and that the caller can decide (an
	// operator of the cluster, not their author).
	PendingApprovals int `json:"pending_approvals,omitempty"`
	// ApprovalRequests counts the requests under the cluster, whoever wrote them and whatever their state (the
	// ones that were decided too, until they are purged), when it lists no family itself (a replay onto a
	// cluster that lists one is a request of the cluster it reads): the interface shows the tab of the requests
	// for it too, and keeps it once the request is decided. Only for an operator.
	ApprovalRequests int `json:"approval_requests,omitempty"`
	// HistoryFrom is the date of the first capture kept, in ms Unix: the comparisons of the curves ("same hour
	// yesterday"...) know from it that they reach back too far. Absent when there is no capture yet, and when
	// it could not be read: the interface then greys nothing, it does not take the history for empty.
	HistoryFrom int64 `json:"history_from,omitempty"`
	// DiskTarget is the objective of filling of the disks of the cluster, in percent (alerts.disk_target), and
	// DiskPercents the share used of the fullest log directory of each broker in the last reading.
	DiskTarget   int           `json:"disk_target"`
	DiskPercents []DiskPercent `json:"disk_percents,omitempty"`
	// ReadAt is the date (ms) of the last reading of the cluster, the one its screens show: a photo of a live view carries it. Absent before a first reading.
	ReadAt int64 `json:"read_at,omitempty"`
}

// view is a resolved reading: the latest one, or the stored state at a
// date; Live says which.
type view struct {
	Live     bool
	At       int64
	Topology *source.Topology
	Capture  *store.Capture
	Snapshot collector.Snapshot
	// the report of the Kafka Streams pass that the request reads, see streamsRead
	streamsRep    *streamsReport
	streamsPinned bool
}

// stale gives the brokers that the collection had set aside at the date of the view: those of
// the latest cycles live, those that the capture of a past view noted.
func (v *view) stale() map[int32]source.Stale {
	if v.Live {
		return v.Snapshot.Stale
	}
	return v.Topology.Stale
}

// Register adds the cluster routes to the server.
func Register(s *api.Server, reg *Registry) {
	h := &handlers{s: s, reg: reg}
	reg.msgStore = s.Store()
	s.SetAuditChanges(h.readAuditChanges)
	s.SetAuditSummary(h.readAuditSummary)
	s.Public("GET /metrics", h.metrics)
	s.Handle("GET /api/v1/clusters", api.Reader, h.list)
	s.Handle("GET /api/v1/clusters/{id}/brokers", api.Reader, h.brokers)
	s.Handle("GET /api/v1/clusters/{id}/summary", api.Reader, h.summary)
	s.Handle("GET /api/v1/clusters/{id}/timeline", api.Reader, h.timeline)
	s.Handle("GET /api/v1/clusters/{id}/events", api.Reader, h.events)
	s.Handle("GET /api/v1/clusters/{id}/events/groups", api.Reader, h.eventGroups)
	s.Handle("GET /api/v1/clusters/{id}/diff", api.Reader, h.diff)
	s.Handle("GET /api/v1/clusters/{id}/topics", api.Reader, h.topics)
	s.Handle("GET /api/v1/clusters/{id}/partitioning", api.Reader, h.partitioning)
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}", api.Reader, h.topic)
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/partitions/{partition}/history", api.Reader, h.partitionHistory)
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/partitions/history", api.Reader, h.partitionsHistory)
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/timeline", api.Reader, h.topicTimeline)
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/distribution", api.Reader, h.distribution)
	s.Handle("GET /api/v1/clusters/{id}/groups", api.Reader, h.groups)
	s.Handle("GET /api/v1/clusters/{id}/consumers/topology", api.Reader, h.consumersTopology)
	s.Handle("GET /api/v1/clusters/{id}/consumers/board", api.Reader, h.groupsBoard)
	s.Handle("GET /api/v1/clusters/{id}/groups/{name}", api.Reader, h.group)
	s.Handle("GET /api/v1/clusters/{id}/groups/{name}/topics/{topic}", api.Reader, h.crossing)
	s.Handle("GET /api/v1/clusters/{id}/series", api.Reader, h.series)
	s.Handle("GET /api/v1/clusters/{id}/curve", api.Reader, h.curve)
	s.Handle("GET /api/v1/clusters/{id}/grid", api.Reader, h.grid)
	s.Handle("GET /api/v1/clusters/{id}/activity", api.Reader, h.activity)
	registerHome(s, h)
	registerCleanup(s, h)
	registerBrokerInside(s, h)
	registerBrokerImpact(s, h)
	registerBrokerReplicas(s, h)
	registerBrokerFlow(s, h)
	registerBrokerRuns(s, h)
	registerRemedies(s, h)
	registerFleet(s, h)
	registerAgents(s, h)
	registerSaturation(s, h)
	registerRules(s, h)
	registerCommits(s, h)
	registerAssignment(s, h)
	registerHolders(s, h)
	registerRetention(s, h)
	registerAlerts(s, h)
	registerCompose(s, h)
	registerFlow(s, h)
	registerDashboards(s, h)
	registerUsual(s, h)
	registerProfile(s, h)
	registerHeat(s, h)
	registerOrgHeat(s, h)
	registerMessages(s, h)
	registerMoves(s, h)
	registerMovePairs(s, h)
	registerOperations(s, h)
	registerVersions(s, h)
	registerRestartReady(s, h)
	registerReplays(s, h)
	registerSecurity(s, h)
	registerTeams(s, h)
	registerCatalog(s, h)
	registerCritical(s, h)
	registerNotes(s, h)
	registerChronicle(s, h)
	registerSchemas(s, h)
	registerConnect(s, h)
	registerStreams(s, h)
	registerApprovals(s, h)
	reg.runMoves(s.Store())
	reg.runOperations(s.Store())
	reg.runReplays(s.Store())
	reg.runApprovals(s.Store())
	reg.readAudits(s.Store())
	s.SetClusterLookup(func(id string) bool { _, ok := reg.Get(id); return ok })
	s.Handle("POST /api/v1/clusters/{id}/refresh", api.Reader, h.refresh)
	// The actions write, replay and produce messages: closed while the masking rules are not in force.
	s.Handle("POST /api/v1/clusters/{id}/actions/plan", api.Operator, s.WhenMaskingHolds(h.actionPlan))
	s.Handle("POST /api/v1/clusters/{id}/actions/execute", api.Operator, s.WhenMaskingHolds(h.actionExecute))
}

type handlers struct {
	s   *api.Server
	reg *Registry
	// runs are the readings of messages in progress that their authors named (see messages_running.go).
	runs runs
	// noteWords keeps the words of the notes, a fact of each whoever asks (notes_board.go).
	noteWords noteWordsMemo
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	me := h.s.User(r)
	items := make([]Summary, 0, len(h.reg.List()))
	// The clusters the caller operates: a request that writes to another one is theirs to decide only if they operate it.
	var operated []string
	for _, c := range h.reg.List() {
		if me.RoleOn(c.Cfg.ID) == auth.RoleOperator {
			operated = append(operated, c.Cfg.ID)
		}
	}
	for _, c := range h.reg.List() {
		role := me.RoleOn(c.Cfg.ID)
		if role == auth.RoleNone {
			continue
		}
		s := Summary{ID: c.Cfg.ID, Name: c.Cfg.Name, Sim: c.Cfg.Sim != "", Environment: c.Cfg.Environment, Priority: config.EnvironmentRank(c.Cfg.Environment), Actions: c.Cfg.Actions.Enabled, ActionsSecurity: c.Cfg.Actions.Enabled && c.Cfg.Actions.Security, ActionsProduce: c.Cfg.Actions.Enabled && c.Cfg.Actions.Produce, Role: role, Failed: c.err != nil, Teams: h.reg.teamsNow().Names(), SchemaRegistry: c.Cfg.SchemaRegistry != nil, MessagesReaders: c.Cfg.MessagesEnabled() && c.Cfg.MessagesOpenToReaders(), Connect: len(c.Cfg.Connect) > 0,
			Agents: c.Cfg.Metrics != nil || c.Cfg.Hosts.ReadsHosts(), DiskTarget: c.DiskTarget(), DiskPercents: c.diskPercents(), ReadAt: c.readAt()}
		if hist := c.History(); hist != nil {
			if ts, err := hist.FirstCapture(r.Context()); err != nil {
				c.log.Warn("clusters: the first capture of the history could not be read", "cluster", c.Cfg.ID, "err", err)
			} else {
				s.HistoryFrom = ts
			}
		}
		if s.Actions {
			g := c.Cfg.Actions.Guardrails
			g.MaxReplayMessages = g.ReplayLimit()
			s.Guardrails = &g
			if len(c.Cfg.Actions.Approval) > 0 {
				s.Approval = slices.Clone(c.Cfg.Actions.Approval)
			}
			if st := h.s.Store(); st != nil && role == auth.RoleOperator {
				if len(s.Approval) == 0 {
					if counts, err := st.ApprovalCounts(r.Context(), c.Cfg.ID); err == nil {
						for _, n := range counts {
							s.ApprovalRequests += n
						}
					}
				}
				if len(s.Approval) > 0 || s.ApprovalRequests > 0 {
					if n, err := st.PendingApprovals(r.Context(), c.Cfg.ID, me.Name, operated...); err == nil {
						s.PendingApprovals = n
					}
				}
			}
		}
		items = append(items, s)
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []Summary `json:"items"`
	}{items})
}

// cluster resolves {id}, failing the request when unknown, when the caller has no
// role on it (the same answer: it does not tell it exists) or when it did not start.
func (h *handlers) cluster(w http.ResponseWriter, r *http.Request) (*Cluster, bool) {
	id := r.PathValue("id")
	c, ok := h.reg.Get(id)
	if !ok || h.s.User(r).RoleOn(id) == auth.RoleNone {
		h.s.Fail(w, r, api.NotFound("unknown cluster"))
		return nil, false
	}
	if c.err != nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "cluster_failed", "cluster failed to start: see the server log"))
		return nil, false
	}
	if c.coll == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "not_started", "cluster not started"))
		return nil, false
	}
	return c, true
}

// resolve reads the view asked by the at parameter: absent means the
// latest reading.
func (h *handlers) resolve(w http.ResponseWriter, r *http.Request, c *Cluster) (*view, bool) {
	if r.URL.Query().Get("at") == "" {
		snap := c.coll.Latest()
		if snap.Topology == nil {
			h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
			return nil, false
		}
		return &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}, true
	}
	at, err := h.s.TimeParam(r, "at")
	if err != nil {
		h.s.Fail(w, r, err)
		return nil, false
	}
	topo, cap, err := c.hist.StateAt(r.Context(), at.UnixMilli())
	if err != nil {
		h.s.Fail(w, r, err)
		return nil, false
	}
	if topo == nil {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_data", "no reading of this cluster at that date"))
		return nil, false
	}
	return &view{At: at.UnixMilli(), Topology: topo, Capture: cap}, true
}

func (h *handlers) brokers(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	out := brokersOut{At: v.At, Live: v.Live, Layout: layoutWith(v.Topology, c.Cfg.Hosts, v.stale()), Quorum: v.Topology.Quorum, LogDirs: v.Topology.LogDirs}
	if v.Live {
		out.Volume = c.brokerVolumes(r.Context(), v.Topology, v.Snapshot.Offsets, &v.Snapshot)
		if p := c.usualForList(v); p != nil {
			for i := range out.Volume {
				out.Volume[i].Usual = p.broker(out.Volume[i].ID)
			}
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// brokersOut is the layout with its date, quorum and log dirs.
type brokersOut struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	model.Layout
	Quorum  *source.Quorum  `json:"quorum,omitempty"`
	LogDirs []source.LogDir `json:"log_dirs"`
	// Volume is the bytes per second of each broker, live only (volume.go).
	Volume []brokerVolume `json:"volume,omitempty"`
}

// summaryOut is the cluster summary.
type summaryOut struct {
	At        int64         `json:"at"`
	Live      bool          `json:"live"`
	ClusterID string        `json:"cluster_id"`
	Counts    source.Counts `json:"counts"`
	// Technical counts, among counts.topics, the topics of Kafka, Kafka Streams, Connect and the registry (diag.Technical).
	Technical int `json:"technical"`
	// GroupsStopped counts, among counts.groups, those that nobody reads (diag.KnownStopped); left out when none is.
	GroupsStopped int              `json:"groups_stopped,omitempty"`
	Capture       *store.Capture   `json:"capture,omitempty"`
	Collection    collector.Health `json:"collection"`
	Errors        []string         `json:"errors,omitempty"`
	Quorum        *source.Quorum   `json:"quorum,omitempty"`
	// Features are the finalized features of the cluster by name; null when they could not be
	// read (and for a reading of the past: they are not kept in the history), never an empty
	// list made up.
	Features []featureOut `json:"features"`
}

// featureOut is one finalized feature of the cluster (KIP-584), at a level above 0: a feature
// that is not listed is at level 0.
type featureOut struct {
	Name  string `json:"name"`
	Level int16  `json:"level"`
	// LevelName names the level of metadata.version ("4.4-IV2") when it is known.
	LevelName string `json:"level_name,omitempty"`
}

// featuresOut lists the finalized features by name; nil when they were not read.
func featuresOut(f *kafkaclient.Features) []featureOut {
	if f == nil {
		return nil
	}
	out := make([]featureOut, 0, len(f.Levels))
	for _, name := range slices.Sorted(maps.Keys(f.Levels)) {
		o := featureOut{Name: name, Level: f.Levels[name]}
		if name == kafkaclient.MetadataVersionFeature {
			o.LevelName = f.MetadataVersion
		}
		out = append(out, o)
	}
	return out
}

func (h *handlers) summary(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	api.WriteJSON(w, http.StatusOK, summaryOut{
		GroupsStopped: c.stoppedGroups(v),
		At:            v.At, Live: v.Live, ClusterID: v.Topology.ClusterID, Counts: v.Topology.Counts(), Technical: diag.TechnicalIn(v.Topology.Topics, c.declaredTopics()), Capture: v.Capture,
		Collection: c.coll.Health(), Errors: v.Topology.Errors, Quorum: v.Topology.Quorum, Features: featuresOut(v.Topology.Features),
	})
}

func (h *handlers) timeline(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, ok := h.window(w, r, 7*24*3600*1000)
	if !ok {
		return
	}
	n, err := api.IntParam(r, "buckets", 168, 1, 2000)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	items, err := c.hist.Timeline(r.Context(), from, to, n)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []store.Bucket `json:"items"`
	}{items})
}

// window reads from/to (ms); to defaults to now, from to now-def.
func (h *handlers) window(w http.ResponseWriter, r *http.Request, defMs int64) (int64, int64, bool) {
	to, err := h.s.TimeParam(r, "to")
	if err != nil {
		h.s.Fail(w, r, err)
		return 0, 0, false
	}
	toMs := to.UnixMilli()
	fromMs := toMs - defMs
	if r.URL.Query().Get("from") != "" {
		from, err := h.s.TimeParam(r, "from")
		if err != nil {
			h.s.Fail(w, r, err)
			return 0, 0, false
		}
		fromMs = from.UnixMilli()
	}
	if fromMs >= toMs {
		h.s.Fail(w, r, api.BadRequest("from must be before to"))
		return 0, 0, false
	}
	return fromMs, toMs, true
}

func eventFilter(r *http.Request) store.EventFilter {
	q := r.URL.Query()
	return store.EventFilter{Types: api.ListParam(r, "types"), Severities: api.ListParam(r, "severities"), Subject: q.Get("subject"), Search: q.Get("q")}
}

// eventGroupsPage is how many captures a page of the summed-up journal holds.
const eventGroupsPage = 200

// eventGroups sums up the journal, one line per capture and type (per second
// and type for the events that carry their own date): the next page is read
// with to=next.
func (h *handlers) eventGroups(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	f, levels := eventFilter(r), api.ListParam(r, "sev")
	if slices.ContainsFunc(levels, func(l string) bool { return !slices.Contains(lanesLevels, l) }) {
		h.s.Fail(w, r, api.BadRequest("sev is severe, warn, info or expected"))
		return
	}
	severities := f.Severities
	if len(levels) > 0 && len(severities) > 0 {
		h.s.Fail(w, r, api.BadRequest("sev and severities are not given together"))
		return
	}
	// The last second of the window is read whole (EventGroups), so are its levels.
	shift, partial, err := h.shiftOf(r.Context(), c, from, to+999, f)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if len(levels) > 0 {
		f.Severities, f.Moved = shift.Filter(levels)
	}
	items, next, err := c.hist.EventGroups(r.Context(), from, to, f, eventGroupsPage)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	rows, err := groupsWithNotified(r.Context(), h.s.Store(), c.Cfg.ID, items, from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	levelGroups(rows, shift, severities, levels)
	api.WriteJSON(w, http.StatusOK, struct {
		Items   []eventGroupOut `json:"items"`
		Next    int64           `json:"next,omitempty"`
		Partial bool            `json:"partial,omitempty"`
	}{rows, next, partial})
}

// shiftOf works out the levels of the events of [from, to] under f, from the alerts and the operations of the cluster.
func (h *handlers) shiftOf(ctx context.Context, c *Cluster, from, to int64, f store.EventFilter) (Shift, bool, error) {
	if h.s.Store() == nil {
		return nil, false, nil
	}
	episodes, err := h.s.Store().EpisodesBetween(ctx, []string{c.Cfg.ID}, from, to+raisedWithin)
	if err != nil {
		return nil, false, err
	}
	expected, err := h.expecting(ctx, c, from, to)
	if err != nil {
		return nil, false, err
	}
	shift, partial, err := Levels(ctx, c.hist, LevelsInput{From: from, To: to, Filter: f, Episodes: episodes, Hosts: c.Cfg.Hosts, Expected: expected})
	return shift, partial || len(episodes) >= store.EpisodesBetweenMost, err
}

// partitionHistory is the chronology of a partition: its leader, its replicas
// and its ISR, as the captures saw them.
func (h *handlers) partitionHistory(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("partition"), 10, 32)
	if err != nil || id < 0 {
		h.s.Fail(w, r, api.BadRequest("partition must be a number"))
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	items, err := c.hist.PartitionHistory(r.Context(), r.PathValue("name"), int32(id), from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []store.PartitionState `json:"items"`
	}{items})
}

func (h *handlers) events(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	limit, err := api.IntParam(r, "limit", 200, 1, 5000)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	before, err := parseCursor(r.URL.Query().Get("before"))
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	f, levels := eventFilter(r), api.ListParam(r, "sev")
	if slices.ContainsFunc(levels, func(l string) bool { return !slices.Contains(lanesLevels, l) }) {
		h.s.Fail(w, r, api.BadRequest("sev is severe, warn, info or expected"))
		return
	}
	if len(levels) > 0 {
		if len(f.Severities) > 0 {
			h.s.Fail(w, r, api.BadRequest("sev and severities are not given together"))
			return
		}
		shift, _, err := h.shiftOf(r.Context(), c, from, to, f)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		f.Severities, f.Moved = shift.Filter(levels)
	}
	items, next, err := c.hist.SearchEvents(r.Context(), from, to, f, limit, before)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if h.s.User(r).RoleOn(c.Cfg.ID) != auth.RoleOperator {
		items = withoutAuditID(items)
	}
	rows, err := withNotified(r.Context(), h.s.Store(), c.Cfg.ID, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := struct {
		Items []eventOut `json:"items"`
		Next  string     `json:"next,omitempty"`
	}{Items: rows}
	if next != nil {
		out.Next = strconv.FormatInt(next.TS, 10) + ":" + strconv.FormatInt(next.ID, 10)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// parseCursor reads the "<ts_hi>:<id>" page cursor; nil when absent.
func parseCursor(v string) (*store.EventCursor, error) {
	if v == "" {
		return nil, nil
	}
	ts, id, ok := strings.Cut(v, ":")
	if !ok {
		return nil, api.BadRequest("before must be <ts>:<id>")
	}
	cur := &store.EventCursor{}
	var err error
	if cur.TS, err = strconv.ParseInt(ts, 10, 64); err != nil {
		return nil, api.BadRequest("before must be <ts>:<id>")
	}
	if cur.ID, err = strconv.ParseInt(id, 10, 64); err != nil {
		return nil, api.BadRequest("before must be <ts>:<id>")
	}
	return cur, nil
}

// series serves the points of one stored series.
func (h *handlers) series(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind, key := q.Get("kind"), q.Get("key")
	if kind == "" || key == "" {
		h.s.Fail(w, r, api.BadRequest("kind and key are required"))
		return
	}
	step, err := api.IntParam(r, "step", int(collector.StepCoarse), 1, 86400)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	from, to, ok := h.window(w, r, 3*3600*1000)
	if !ok {
		return
	}
	b, err := c.coll.Series(r.Context(), kind, key, int32(step), from/1000, to/1000)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Kind   string         `json:"kind"`
		Key    string         `json:"key"`
		Step   int32          `json:"step"`
		Points []series.Point `json:"points"`
	}{kind, key, b.Step, b.Points(from/1000, to/1000)})
}

// orZero reads a value only known live.
func orZero[T int64 | float64](p *T) T {
	if p == nil {
		return 0
	}
	return *p
}

// sortList orders a list by the sort parameter of the request, the name
// breaking the ties through the stable sort of an already named list; desc
// reverses it. The whole list is sorted here, the page being cut after.
// unknown tells, for a key, the items whose value is not known: they come after the
// others in both directions, not as a 0 (nil for a key that is always known).
func sortList[T any](items []T, r *http.Request, def string, by map[string]func(a, b *T) int, unknown map[string]func(*T) bool) error {
	key := r.URL.Query().Get("sort")
	if key == "" {
		key = def
	}
	less, ok := by[key]
	if !ok {
		return api.BadRequest("unknown sort: " + key)
	}
	desc := api.BoolParam(r, "desc", false)
	isUnknown := unknown[key]
	slices.SortStableFunc(items, func(a, b T) int {
		if isUnknown != nil {
			if ua, ub := isUnknown(&a), isUnknown(&b); ua || ub {
				return cmp.Compare(boolInt(ua), boolInt(ub))
			}
		}
		if desc {
			return less(&b, &a)
		}
		return less(&a, &b)
	})
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func splitKey(k string) (string, int32, bool) {
	i := strings.LastIndexByte(k, '/')
	if i < 0 {
		return "", 0, false
	}
	var p int32
	for _, ch := range k[i+1:] {
		if ch < '0' || ch > '9' {
			return "", 0, false
		}
		p = p*10 + int32(ch-'0')
	}
	return k[:i], p, true
}

func uniq(in []string) []string {
	sort.Strings(in)
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	if out == nil {
		return []string{}
	}
	return out
}

// offsetsAtOf is when the offsets of a live view were read, 0 at a date or before a first reading.
func offsetsAtOf(v *view) int64 {
	if !v.Live || v.Snapshot.Offsets == nil {
		return 0
	}
	return v.Snapshot.Offsets.At
}

// nowIfLive is the clock of the server for a live view, 0 for a view at a date.
func nowIfLive(c *Cluster, v *view) int64 {
	if !v.Live {
		return 0
	}
	return c.clk.Now().UnixMilli()
}
