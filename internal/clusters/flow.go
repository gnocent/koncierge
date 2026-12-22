package clusters

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// registerFlow adds the routes of the flows and of the organizations.
func registerFlow(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/flow", api.Reader, h.flow)
	s.Handle("GET /api/v1/clusters/{id}/families", api.Reader, h.families)
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/groups", api.Reader, h.topicGroups)
	s.Handle("GET /api/v1/search", api.Reader, h.search)
}

// topicGroups lists every group that reads a topic, what is wrong first. The
// flow folds them beyond 30: here none is left out, the page filters them.
func (h *handlers) topicGroups(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if v.Topology.Topic(name) == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At    int64              `json:"at"`
		Live  bool               `json:"live"`
		Items []diag.TopicReader `json:"items"`
	}{v.At, v.Live, diag.TopicReaders(in, name)})
}

func (h *handlers) flow(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	// With vs, the flow is the one of the last finished slice (or of the date asked) and the answer says what differs from vs.
	cmp, v, ok := h.flowCompareViews(w, r, c, v)
	if !ok {
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	p := r.URL.Query()
	q := diag.FlowQuery{Family: p.Get("family"), Topic: p.Get("topic"), Group: p.Get("group"), GroupFamily: p.Get("group_family"), Level: p.Get("level"), View: p.Get("view"), Search: p.Get("q"), Members: p.Get("members") == "1" || p.Get("members") == "true", Trouble: api.BoolParam(r, "trouble", false), Replication: api.BoolParam(r, "replication", false), Broker: p.Get("broker")}
	if q.View != "" && q.View != diag.ViewLogical && q.View != diag.ViewPhysical {
		h.s.Fail(w, r, api.BadRequest("view is logical or physical"))
		return
	}
	if q.Level != "" && q.Level != diag.LevelFamilies && q.Level != diag.LevelTopics {
		h.s.Fail(w, r, api.BadRequest("level is families or topics"))
		return
	}
	if v.Live {
		// The partitions of a topic zoomed share its rate as they measured it over the last two readings; in the
		// past nothing says it, and the topic's rate is shared evenly.
		q.PartRate = v.Snapshot.Rate
	}
	if q.Members {
		// The leader of each group of the flow, to crown its member: live, the stream; at a date, the last rebalance before it.
		lr, err := c.leaders(r.Context(), v)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		q.Leader = func(name string) string {
			g := v.Topology.Group(name)
			if g == nil {
				return ""
			}
			if lo, _ := lr.of(g); lo != nil {
				return lo.Member
			}
			return ""
		}
	}
	// With series=1 the nodes get their curves, over the period of the band (from, to) in cols columns.
	series := p.Get("series") == "1"
	var win seriesWindow
	if series {
		cols, err := api.IntParam(r, "cols", 0, 1, flowSeriesCols)
		if err != nil || p.Get("cols") == "" {
			h.s.Fail(w, r, api.BadRequest("cols is required with series, from 1 to 1000"))
			return
		}
		toMs := v.At
		if p.Get("to") != "" {
			t, err := h.s.TimeParam(r, "to")
			if err != nil {
				h.s.Fail(w, r, err)
				return
			}
			toMs = t.UnixMilli()
		}
		fromMs := toMs - 24*3600*1000
		if p.Get("from") != "" {
			t, err := h.s.TimeParam(r, "from")
			if err != nil {
				h.s.Fail(w, r, err)
				return
			}
			fromMs = t.UnixMilli()
		}
		if fromMs >= toMs {
			h.s.Fail(w, r, api.BadRequest("from must be before to"))
			return
		}
		// Aligned to the 5 minutes of the series, the slot in progress left out: the same answer for the next 5 minutes.
		span := (toMs - fromMs + 299_999) / 300_000 * 300
		to := toMs / 1000 / 300 * 300
		win = seriesWindow{from: to - span, to: to, cols: cols}
		q.Series = true
	}
	f := diag.BuildFlow(in, model.NewFamilies(c.Cfg.Families), q)
	// The producers of what is shown, live only: nothing keeps them.
	if v.Live {
		c.flowTopicColumns(r.Context(), v, &f)
		f.CountProducers(source.ProducerIDs(c.producers.get(r.Context(), c.src, f.ProducerTopics(maxProducerPartitions))))
	}
	flowGroupNatures(&f, v.Topology.Group, c.connectSinkGroups())
	var compare *flowCompareOut
	if cmp != nil {
		if compare, err = cmp.out(r.Context(), c, v, in, f, q); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	// The curves are an addition, and asked for (series=1): one that cannot be read leaves the flow without them, and says so.
	var curves *flowCurves
	curvesErr := false
	if series {
		var err error
		if curves, err = c.flowSeries(r.Context(), f, win); err != nil {
			c.log.Warn("flow: the series of the curves could not be read", "cluster", c.Cfg.ID, "err", err)
			curvesErr = true
		}
	}
	answer := struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		diag.Flow
		// ProducerWindow is how recent a producer's last write must be to count, in s.
		ProducerWindow int64 `json:"producer_window"`
		// Usual is what the topic and group nodes usually do at this hour (usual.go), by node id; live only.
		Usual map[string]any `json:"usual,omitempty"`
		// Upstream is, by group node id, what upstream of the group differs from its usual at this hour (flowgap.go); live only,
		// absent when no group has anything unusual upstream.
		Upstream map[string]Upstream `json:"upstream,omitempty"`
		// Compare is, with vs, what the flow differs from the flow of that date (flow_compare.go).
		Compare *flowCompareOut `json:"compare,omitempty"`
		// SeriesFrom and SeriesStep are the start (Unix seconds) and the width (seconds) of the columns of the curves.
		SeriesFrom int64   `json:"series_from,omitempty"`
		SeriesStep float64 `json:"series_step,omitempty"`
		// ProducedSeries, ReadSeries and LagSeries are the curves of the nodes (flowseries.go), by node id, with series=1.
		ProducedSeries map[string]FlowCurve `json:"produced_series,omitempty"`
		ReadSeries     map[string]FlowCurve `json:"read_series,omitempty"`
		LagSeries      map[string]FlowCurve `json:"lag_series,omitempty"`
		// IntakeSeries is, for a group or a family of groups, what the topics of the pairs that its read curve adds up produce
		// (flowseries.go): the curve to draw against ReadSeries. A node whose request has no room for it says Na capped.
		IntakeSeries map[string]FlowCurve `json:"intake_series,omitempty"`
		// SeriesUnavailable says that the series could not be read: the screen says "curves unavailable".
		SeriesUnavailable bool `json:"series_unavailable,omitempty"`
	}{At: v.At, Live: v.Live, Flow: f, ProducerWindow: int64(source.ProducerWindow.Seconds()), Usual: c.usualOfFlow(v, f), Upstream: c.upstreamGaps(v, in, f, q), Compare: compare, SeriesUnavailable: curvesErr}
	if curves != nil {
		answer.SeriesFrom, answer.SeriesStep = curves.From, curves.Step
		answer.ProducedSeries, answer.ReadSeries, answer.LagSeries, answer.IntakeSeries = curves.Produced, curves.Read, curves.Lag, curves.Intake
	}
	api.WriteJSON(w, http.StatusOK, answer)
}

// flowGroupNatures gives the group nodes of a flow the nature of their group (connect, streams; none for an application).
func flowGroupNatures(f *diag.Flow, group func(string) *source.Group, sinks map[string]bool) {
	for i := range f.Groups {
		n := &f.Groups[i]
		if n.Kind != diag.NodeGroup {
			continue
		}
		if g := group(n.Name); g != nil {
			n.Nature = natureOf(g, sinks)
		}
	}
}

// flowTopicColumns gives the topic nodes of a flow the last write and the mean size of their topic, as the list of the topics
// says them (the same readings, shared with it): none of them is read from the cluster. A series that cannot be read leaves the
// last writes out; the flow still answers.
func (c *Cluster) flowTopicColumns(ctx context.Context, v *view, f *diag.Flow) {
	off := v.Snapshot.Offsets
	if off == nil || !slices.ContainsFunc(f.Topics, func(n diag.FlowNode) bool { return n.Kind == diag.NodeTopic }) {
		return // by families there is no topic node: nothing to read for them
	}
	writes, err := c.topicWrites(ctx, v.Topology, off)
	if err != nil {
		c.log.Warn("flow: the last writes could not be read", "cluster", c.Cfg.ID, "err", err)
		writes = nil
	}
	means := c.topicMeans(v.Topology, off)
	for i := range f.Topics {
		n := &f.Topics[i]
		if n.Kind != diag.NodeTopic {
			continue
		}
		n.LastWrite, n.LastWriteOpen, n.NeverWritten = writeFields(writes[n.Name])
		if m, ok := means[n.Name]; ok {
			n.MeanSize = &m
		}
	}
}

// maxProducerPartitions bounds the partitions whose leaders one flow asks for
// their producers.
const maxProducerPartitions = 1000

// producersKept is how long the producers of a topic are not asked again: a
// flow polled every few seconds must not ask the leaders as often. A topic that
// could not be counted waits as long: a refusal or a broker that does not
// answer would be asked again at every poll.
const producersKept = time.Minute

// producersBudget bounds a request for the producers: a flow waits for it.
const producersBudget = 3 * time.Second

// producerCache keeps the producers of the topics recently shown, by partition: the
// flow counts them by topic, the page of a topic shows them by partition.
type producerCache struct {
	mu     sync.Mutex
	at     map[string]time.Time                           // when asked, answered or not
	ids    map[string]map[int32]source.PartitionProducers // the answers
	asking map[string]bool                                // asked by a flow and not answered yet
	clk    func() time.Time
	asks   int // requests sent, for the tests
}

// get gives the producers of topics by partition, asking the source only for those not
// asked within producersKept nor being asked by another flow; a topic without
// an answer stays out, a partition whose leader did not answer is Unknown. The lock is not held during the request: a slow broker
// holds up the flow that asks, not the others.
func (pc *producerCache) get(ctx context.Context, src source.Source, topics []string) map[string]map[int32]source.PartitionProducers {
	if len(topics) == 0 || src == nil {
		return nil
	}
	pc.mu.Lock()
	now := pc.clk()
	if pc.at == nil {
		pc.at, pc.ids, pc.asking = map[string]time.Time{}, map[string]map[int32]source.PartitionProducers{}, map[string]bool{}
	}
	for t, at := range pc.at {
		if now.Sub(at) >= producersKept {
			delete(pc.at, t)
			delete(pc.ids, t)
		}
	}
	var missing []string
	for _, t := range topics {
		if _, ok := pc.at[t]; !ok && !pc.asking[t] {
			missing = append(missing, t)
			pc.asking[t] = true
		}
	}
	if len(missing) > 0 {
		pc.asks++
	}
	pc.mu.Unlock()
	if len(missing) > 0 {
		// The answer serves every viewer: a flow left early does not lose it.
		ask, cancel := context.WithTimeout(context.WithoutCancel(ctx), producersBudget)
		got, err := src.Producers(ask, missing)
		cancel()
		pc.mu.Lock()
		for _, t := range missing {
			delete(pc.asking, t)
			pc.at[t] = now
			if ids, ok := got[t]; ok && err == nil {
				pc.ids[t] = ids
			}
		}
		pc.mu.Unlock()
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	out := make(map[string]map[int32]source.PartitionProducers, len(topics))
	for _, t := range topics {
		if ids, ok := pc.ids[t]; ok {
			out[t] = ids
		}
	}
	return out
}

func (h *handlers) families(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	only, err := familyFiltersOf(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The families of a team: those of the topics it owns, each counting only them.
	if team, byTeam := teamParam(r); byTeam {
		topo := *in.Topology
		topo.Topics = slices.DeleteFunc(slices.Clone(topo.Topics), func(tp source.Topic) bool { return h.reg.teamsNow().Topic(tp.Name) != team })
		in.Topology = &topo
	}
	items := diag.BuildFamilies(in, model.NewFamilies(c.Cfg.Families))
	if q := strings.ToLower(r.URL.Query().Get("q")); q != "" {
		items = slices.DeleteFunc(items, func(f diag.FamilyView) bool { return !strings.Contains(strings.ToLower(f.Name), q) })
	}
	items = slices.DeleteFunc(items, func(f diag.FamilyView) bool { return !only.keep(&f) })
	if r.URL.Query().Has("sort") {
		err := sortList(items, r, "name", map[string]func(a, b *diag.FamilyView) int{
			"name":       func(a, b *diag.FamilyView) int { return cmp.Compare(a.Name, b.Name) },
			"topics":     func(a, b *diag.FamilyView) int { return cmp.Compare(a.Topics, b.Topics) },
			"partitions": func(a, b *diag.FamilyView) int { return cmp.Compare(a.Partitions, b.Partitions) },
			"bytes":      func(a, b *diag.FamilyView) int { return cmp.Compare(a.Bytes, b.Bytes) },
			"rate":       func(a, b *diag.FamilyView) int { return cmp.Compare(a.Rate, b.Rate) },
			"bytes_rate": func(a, b *diag.FamilyView) int { return cmp.Compare(orZero(a.BytesRate), orZero(b.BytesRate)) },
			"read":       func(a, b *diag.FamilyView) int { return cmp.Compare(a.Read, b.Read) },
			"groups":     func(a, b *diag.FamilyView) int { return cmp.Compare(a.Groups, b.Groups) },
			"lag":        func(a, b *diag.FamilyView) int { return cmp.Compare(a.Lag, b.Lag) },
		}, map[string]func(*diag.FamilyView) bool{"bytes_rate": func(f *diag.FamilyView) bool { return f.BytesRate == nil }})
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	page, err := api.Paginate(r, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		api.Page[diag.FamilyView]
	}{v.At, v.Live, page})
}

// searchHit is one result of the search.
type searchHit struct {
	Cluster string `json:"cluster"`
	Kind    string `json:"kind"` // broker, machine, topic, group
	Value   string `json:"value"`
	Label   string `json:"label"`
	// Version and SchemaID are those of a schema found by its identifier (kind schema; value: the subject).
	Version  int `json:"version,omitempty"`
	SchemaID int `json:"schema_id,omitempty"`
}

// maxHitsPerKind bounds the results of each kind on a cluster.
const maxHitsPerKind = 15

// search finds brokers, machines, topics and groups by a part of their name,
// the names that start with the text first, in the latest reading of each
// cluster or of the one asked.
func (h *handlers) search(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query()
	q := strings.ToLower(strings.TrimSpace(p.Get("q")))
	if q == "" {
		h.s.Fail(w, r, api.BadRequest("q is required"))
		return
	}
	only := p.Get("cluster")
	me := h.s.User(r)
	items := []searchHit{}
	for _, c := range h.reg.List() {
		if (only != "" && c.Cfg.ID != only) || c.coll == nil || me.RoleOn(c.Cfg.ID) == auth.RoleNone {
			continue
		}
		topo := c.coll.Latest().Topology
		if topo == nil {
			continue
		}
		id := c.Cfg.ID
		layout := LayoutOf(topo, c.Cfg.Hosts)
		add := func(kind string, names []string, label func(string) string) {
			// Each name lowered once: the order, the names that start with
			// the search first, then by name, compares a flag and the name.
			type hit struct {
				name   string
				prefix bool
			}
			var found []hit
			for _, n := range names {
				low := strings.ToLower(n)
				if strings.Contains(low, q) {
					found = append(found, hit{n, strings.HasPrefix(low, q)})
				}
			}
			sort.Slice(found, func(i, j int) bool {
				if found[i].prefix != found[j].prefix {
					return found[i].prefix
				}
				return found[i].name < found[j].name
			})
			hits := make([]string, len(found))
			for i, f := range found {
				hits[i] = f.name
			}
			for _, n := range hits[:min(len(hits), maxHitsPerKind)] {
				items = append(items, searchHit{Cluster: id, Kind: kind, Value: n, Label: label(n)})
			}
		}
		plain := func(n string) string { return n }
		brokers := make([]string, 0, len(layout.Brokers))
		machineSet := map[string]bool{}
		var machines []string
		for _, b := range layout.Brokers {
			brokers = append(brokers, strconv.Itoa(int(b.ID)))
			if !machineSet[b.Machine] {
				machineSet[b.Machine] = true
				machines = append(machines, b.Machine)
			}
		}
		add("broker", brokers, plain)
		add("machine", machines, plain)
		add("topic", topo.TopicNames(), plain)
		add("group", topo.GroupNames(), plain)
		if sid := schemaIDAsked(q); sid > 0 {
			subjects, versions := c.subjectsOfLatestID(sid)
			for i := range subjects[:min(len(subjects), maxHitsPerKind)] {
				items = append(items, searchHit{Cluster: id, Kind: "schema", Value: subjects[i], Label: subjects[i], Version: versions[i], SchemaID: sid})
			}
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []searchHit `json:"items"`
	}{items})
}
