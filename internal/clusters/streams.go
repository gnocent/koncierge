package clusters

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/streams"
)

// streamsInput turns the view of a cluster into what the deduction of the Kafka Streams
// applications works on: the topics and the groups of the topology, the topics each group has
// positions on (the sample of the offsets) or is assigned, and the lags that the pages of the
// groups already hold (lags, nil when they are not known). It asks nothing of Kafka, and
// attributes no producer to an application: the producers that the flow counts are
// identifiers of producers, not names of applications, so the outputs are not seen. A group
// reads the topics it has positions on at a date too, where there is no sample: the lags
// say them.
func streamsInput(topo *source.Topology, sample *source.OffsetsSample, lags []diag.GroupLag) streams.Input {
	in := streams.Input{
		Topics:    make([]streams.Topic, len(topo.Topics)),
		Groups:    make([]streams.Group, len(topo.Groups)),
		LagsKnown: lags != nil,
		Lags:      make([]streams.Lag, len(lags)),
	}
	for i := range topo.Topics {
		t := &topo.Topics[i]
		in.Topics[i] = streams.Topic{Name: t.Name, Partitions: len(t.Partitions), Internal: t.Internal}
	}
	for i := range topo.Groups {
		g := &topo.Groups[i]
		out := streams.Group{Name: g.Name, State: g.State, ProtocolType: g.ProtocolType, Protocol: g.Protocol, Members: len(g.Members)}
		if sample != nil {
			for t := range sample.Commits[g.Name] {
				out.Reads = append(out.Reads, t)
			}
		}
		for _, m := range g.Members {
			for t := range m.Assigned {
				out.Reads = append(out.Reads, t)
			}
		}
		in.Groups[i] = out
	}
	byName := make(map[string]int, len(topo.Groups))
	for i := range in.Groups {
		byName[in.Groups[i].Name] = i
	}
	for _, l := range lags {
		if i, ok := byName[l.Group]; ok {
			in.Groups[i].Reads = append(in.Groups[i].Reads, l.Topic)
		}
	}
	for i := range in.Groups {
		slices.Sort(in.Groups[i].Reads)
		in.Groups[i].Reads = slices.Compact(in.Groups[i].Reads)
	}
	for i, l := range lags {
		in.Lags[i] = streams.Lag{Group: l.Group, Topic: l.Topic, Lag: l.Lag}
	}
	return in
}

// registerStreams adds the routes of the Kafka Streams applications.
func registerStreams(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/streams", api.Reader, h.streamsList)
	s.Handle("GET /api/v1/clusters/{id}/streams/{app}", api.Reader, h.streamsApp)
}

// streamsOf deduces the applications of a view: the topology, the positions and the lags that
// the pages of the groups read, live or at a date, and nothing asked of Kafka.
func (c *Cluster) streamsOf(ctx context.Context, v *view) ([]streams.Application, error) {
	in, err := c.input(ctx, v)
	if err != nil {
		return nil, err
	}
	seen, ok := c.streamsSeenOn(ctx, v)
	if !ok {
		return nil, errors.New("the groups seen in the 15 days before that date cannot be read")
	}
	return streamsFrom(v, in, c.streamsAbandonedOn(v), seen), nil
}

// streamsRead is the report that a request reads, the same from its first reading to its last: a pass published in
// the middle does not mix two reports in an answer.
func (c *Cluster) streamsRead(v *view) *streamsReport {
	if !v.streamsPinned {
		v.streamsRep, v.streamsPinned = c.streamsLast(), true
	}
	return v.streamsRep
}

// streamsAbandonedOn names the internal topics that the last pass judged abandoned, for a live view. A view at a date
// of the past does not take the report of today: nothing is judged there. Nil too while the first pass is not over
// (the screens then say that the calculation is under way, see streamsComputing). After a pass the map is never nil:
// nil says that the abandoned are not judged.
func (c *Cluster) streamsAbandonedOn(v *view) map[string]bool {
	if !v.Live {
		return nil
	}
	rep := c.streamsRead(v)
	if rep == nil {
		return nil
	}
	if rep.Abandoned == nil {
		return map[string]bool{}
	}
	return rep.Abandoned
}

// streamsSeenOn gives the names of the groups seen in the 15 days up to the view: those the last pass saw for a live view,
// those the history holds up to its date for a view of the past (one reading). ok is false when they cannot be read: the
// caller then affirms nothing, no application is deduced with topics attached to the wrong groups.
func (c *Cluster) streamsSeenOn(ctx context.Context, v *view) (seen []string, ok bool) {
	if v.Live {
		if rep := c.streamsRead(v); rep != nil {
			return rep.Seen, true
		}
		return nil, true
	}
	if c.hist == nil {
		return nil, false
	}
	return streamsSeenAt(ctx, c.hist, v.At)
}

// groupIsStreams says whether a group is a Kafka Streams application, for the page of the group. The groups seen are read
// (at a date of the past, in the history) only for a group that can be one.
func (c *Cluster) groupIsStreams(ctx context.Context, v *view, in diag.Input, g *source.Group) bool {
	return c.streamsAppIn(ctx, v, in, g) != nil
}

// streamsAppIn is the application that a group is (groupIsStreams), nil when it is none.
func (c *Cluster) streamsAppIn(ctx context.Context, v *view, in diag.Input, g *source.Group) *streams.Application {
	return streamsAppWith(v.Topology, g,
		func() ([]string, bool) { return c.streamsSeenOn(ctx, v) },
		func(seen []string) []streams.Application { return streamsFrom(v, in, c.streamsAbandonedOn(v), seen) })
}

func groupIsStreamsWith(topo *source.Topology, g *source.Group, seenOn func() ([]string, bool), deduce func(seen []string) []streams.Application) bool {
	return streamsAppWith(topo, g, seenOn, deduce) != nil
}

// streamsTasks gives the tasks of an application, one for each partition of each of its sub-topologies; 0 when one is not known.
func streamsTasks(a *streams.Application) int {
	if a == nil {
		return 0
	}
	n := 0
	for _, st := range a.Subtopologies {
		if st.Partitions <= 0 {
			return 0
		}
		n += st.Partitions
	}
	return n
}

func streamsAppWith(topo *source.Topology, g *source.Group, seenOn func() ([]string, bool), deduce func(seen []string) []streams.Application) *streams.Application {
	var names []string
	if topo != nil {
		names = make([]string, len(topo.Topics))
		for i := range topo.Topics {
			names[i] = topo.Topics[i].Name
		}
	}
	if !streams.MayBeApp(g.ProtocolType, g.Protocol, g.Name, names) {
		return nil
	}
	seen, ok := seenOn()
	if !ok {
		return nil
	}
	apps := deduce(seen)
	if i := slices.IndexFunc(apps, func(a streams.Application) bool { return a.Name == g.Name }); i >= 0 {
		return &apps[i]
	}
	return nil
}

// groupsSeener is what the history gives of the groups that existed in a period.
type groupsSeener interface {
	GroupsSeen(ctx context.Context, from, to int64) ([]string, error)
}

// streamsSeenAt reads once the groups seen in the 15 days that end at a date (ms).
func streamsSeenAt(ctx context.Context, h groupsSeener, at int64) ([]string, bool) {
	seen, err := h.GroupsSeen(ctx, at-streamsHistoryMs, at)
	return seen, err == nil
}

// streamsPassAt is the date of the background pass that the live view holds (ms): 0 at a date of the past and before the
// first pass, where nothing of a pass is held.
func (c *Cluster) streamsPassAt(v *view) int64 {
	if rep := c.streamsRead(v); v.Live && rep != nil {
		return rep.At
	}
	return 0
}

// streamsComputing says that the first pass is not over: the view is live and nothing is judged yet.
func (c *Cluster) streamsComputing(v *view) bool { return v.Live && c.streamsRead(v) == nil }

// streamsFrom deduces the applications of a view whose input is already read. abandoned are the internal topics left
// by an old topology, out of everything that is deduced; seen are the groups of the 15 days, which attach the topics.
func streamsFrom(v *view, in diag.Input, abandoned map[string]bool, seen []string) []streams.Application {
	var sample *source.OffsetsSample
	if v.Live {
		sample = v.Snapshot.Offsets
	}
	si := streamsInput(v.Topology, sample, in.Lags)
	si.Abandoned = abandoned
	si.SeenGroups = seen
	apps := streams.Deduce(si)
	if abandoned != nil {
		in.Lags = streamsDatable(v.Topology, apps, in.Lags)
	}
	streamsPace(apps, in, abandoned != nil)
	return apps
}

// streamsDatable takes the age off the repartitions that may be left behind: those that no member holds, and all of
// them where the consumer group cannot be judged (not Stable, members not read). The lags given are not written.
func streamsDatable(topo *source.Topology, apps []streams.Application, lags []diag.GroupLag) []diag.GroupLag {
	if len(apps) == 0 {
		return lags
	}
	own := make(map[string]bool, len(apps))
	for i := range apps {
		own[apps[i].Name] = true
	}
	held := map[[2]string]bool{}
	for i := range topo.Groups {
		g := &topo.Groups[i]
		if !own[g.Name] || g.State != "Stable" || g.Undescribed || topo.GroupUnread(g.Name) {
			continue
		}
		for _, m := range g.Members {
			for t, ps := range m.Assigned {
				if len(ps) > 0 {
					held[[2]string{g.Name, t}] = true
				}
			}
		}
	}
	left := map[[2]string]bool{}
	for i := range apps {
		for _, r := range apps[i].Repartitions {
			if k := [2]string{apps[i].Name, r.Topic}; !held[k] {
				left[k] = true
			}
		}
	}
	out := slices.Clone(lags)
	for i := range out {
		if left[[2]string{out[i].Group, out[i].Topic}] {
			out[i].Behind = nil
		}
	}
	return out
}

// streamsPace dates the lags of the applications and gives their speeds, from the positions of the diagnosis. Where the
// abandoned topics are not judged (a date of the past, before the first pass), a repartition is not dated: it may be one
// left behind, whose old messages say nothing of the application.
func streamsPace(apps []streams.Application, in diag.Input, abandonedJudged bool) {
	if len(apps) == 0 {
		return
	}
	own := make(map[string]bool, len(apps))
	for i := range apps {
		own[apps[i].Name] = true
	}
	rows := map[[2]string]diag.GroupLag{} // the positions of the applications only, not those of the cluster
	for _, l := range in.Lags {
		if own[l.Group] {
			rows[[2]string{l.Group, l.Topic}] = l
		}
	}
	for i := range apps {
		a := &apps[i]
		late := false // unread messages somewhere whose age is not known
		age := func(topic string, lag int64, known bool) *int64 {
			b := rows[[2]string{a.Name, topic}].Behind
			if b == nil {
				late = late || known && lag > 0
				return nil
			}
			ms := b.Age()
			if a.BehindMs == nil || ms > *a.BehindMs {
				a.BehindMs = &ms
			}
			return &ms
		}
		if abandonedJudged {
			for k := range a.Repartitions {
				r := &a.Repartitions[k]
				r.BehindMs = age(r.Topic, r.Lag, r.LagKnown)
			}
		}
		var read, produced float64
		reads, writes := len(a.Sources) > 0, len(a.Sources) > 0
		for k := range a.Sources {
			s := &a.Sources[k]
			s.BehindMs = age(s.Topic, s.Lag, s.LagKnown)
			if l, ok := rows[[2]string{a.Name, s.Topic}]; ok && !l.RateUnknown {
				s.Read = &l.Rate
				read += l.Rate
			} else {
				reads = false
			}
			if r, ok := in.Rates[s.Topic]; ok && !in.RateUnknown[s.Topic] {
				s.Produced = &r
				produced += r
			} else {
				writes = false
			}
		}
		a.BehindJudged = !late || a.BehindMs != nil && *a.BehindMs >= diag.DelayWarn*1000
		if !a.BehindJudged {
			a.BehindMs = nil // the age of the others would pass for that of the application
		}
		if reads {
			a.Read = &read
		}
		if writes {
			a.Produced = &produced
		}
	}
}

// streamOrphan is a topic left behind, as the list says it. LastWrite is 0 when it is not known.
type streamOrphan struct {
	Topic       string `json:"topic"`
	App         string `json:"app"`
	Repartition bool   `json:"repartition"`
	LastWrite   int64  `json:"last_write"`
	Abandoned   bool   `json:"abandoned"`
	// Partitions and Bytes (one copy) are null when the topology does not say.
	Partitions *int   `json:"partitions"`
	Bytes      *int64 `json:"bytes"`
}

// streamOrphans is what the last pass says of what the applications left behind. Judged false: the reading did not
// allow to say, which is not "none".
type streamOrphans struct {
	Judged bool           `json:"judged"`
	Items  []streamOrphan `json:"items"`
	// Reason is null when judged, else short_history, partial or no_describe; HistoryDays the days read.
	Reason      *string `json:"reason"`
	HistoryDays int     `json:"history_days"`
}

// streamOrphansOn gives the orphans of the last pass for a live view; nil at a date and while the first pass is not over.
func (c *Cluster) streamOrphansOn(v *view) *streamOrphans {
	rep := c.streamsRead(v)
	if !v.Live || rep == nil {
		return nil
	}
	out := &streamOrphans{Judged: rep.Orphans.Judged, Items: make([]streamOrphan, len(rep.Orphans.Items)), HistoryDays: rep.Orphans.HistoryDays}
	if r := rep.Orphans.Reason; r != "" {
		out.Reason = &r
	}
	for i, o := range rep.Orphans.Items {
		out.Items[i] = streamOrphan{Topic: o.Topic, App: o.App, Repartition: o.Repartition, LastWrite: o.LastWrite, Abandoned: o.Abandoned}
		if sz, ok := rep.Orphans.Sizes[o.Topic]; ok {
			n := sz.Partitions
			out.Items[i].Partitions, out.Items[i].Bytes = &n, sz.Bytes
		}
	}
	return out
}

// streamItem is an application in the list: what the lines of the table say, not its topology.
type streamItem struct {
	Name          string             `json:"name"`
	Confidence    streams.Confidence `json:"confidence"`
	Basis         string             `json:"basis"`
	State         string             `json:"state"`
	Members       int                `json:"members"`
	Subtopologies int                `json:"subtopologies"` // at least
	Stores        int                `json:"stores"`
	Sources       []string           `json:"sources"`
	Written       []string           `json:"written"`
	WrittenSeen   bool               `json:"written_seen"`
	Lag           int64              `json:"lag"`
	LagKnown      bool               `json:"lag_known"`
	// LagLeftOut and LagLeftOutTopics as in streams.Application.
	LagLeftOut       int64             `json:"lag_left_out"`
	LagLeftOutTopics int               `json:"lag_left_out_topics"`
	Anomalies        []streams.Anomaly `json:"anomalies"`
	// BehindMs, Read and Produced as in streams.Application.
	BehindMs     *int64   `json:"behind_ms"`
	BehindJudged bool     `json:"behind_judged"`
	Read         *float64 `json:"read"`
	Produced     *float64 `json:"produced"`
	// Steps are the sub-topologies, at least.
	Steps []streamStep `json:"steps"`
	// Day and Hours are the curves of the application, null at a date and before the first pass.
	Day   *streamsGrid `json:"day"`
	Hours *streamsGrid `json:"hours"`
	// What the pass adds for the card, each null when it is not known (a date of the past, no pass yet).
	Instances *streamCardInstances `json:"instances"`
	KeptTotal *int64               `json:"kept_total"`
	// KeptTotalWhy says why KeptTotal is null when a size is unknown (broker_silent, describe_denied, unknown); absent otherwise.
	KeptTotalWhy string            `json:"kept_total_why,omitempty"`
	Checks       []streamCheckView `json:"checks"`
	// Findings is what is wrong with it, bad before warn; empty when nothing is found in what is judged.
	Findings []streamFinding `json:"findings"`
	// LagRising: the pass judged that the lag rises (at least 1000 and double the start of the period); null when it did not judge every step.
	LagRising *bool `json:"lag_rising"`
	// Back is the range of the return of an instance.
	Back *streamBackView `json:"back"`
}

func (h *handlers) streamsList(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	apps, err := c.streamsOf(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	items := make([]streamItem, len(apps))
	totals := c.streamsTotalsAt(r.Context(), v, apps)
	for i := range apps {
		a := &apps[i]
		items[i] = streamItem{Name: a.Name, Confidence: a.Confidence, Basis: a.Basis, State: a.State, Members: a.Members,
			Subtopologies: len(a.Subtopologies), Stores: len(a.Stores), Sources: make([]string, len(a.Sources)),
			Written: a.Written, WrittenSeen: a.WrittenSeen, Lag: a.Lag, LagKnown: a.LagKnown, LagLeftOut: a.LagLeftOut, LagLeftOutTopics: a.LagLeftOutTopics, Anomalies: a.Anomalies,
			BehindMs: a.BehindMs, BehindJudged: a.BehindJudged, Read: a.Read, Produced: a.Produced}
		for k, s := range a.Sources {
			items[i].Sources[k] = s.Topic
		}
		items[i].Instances, items[i].KeptTotal, items[i].KeptTotalWhy, items[i].Checks = c.streamCardOf(r.Context(), v, a)
		if !v.Live {
			items[i].KeptTotal = totals[a.Name]
			if items[i].KeptTotal == nil && len(a.Stores) > 0 {
				items[i].KeptTotalWhy = WhyUnknown // the history of the sizes does not say why a size or a factor is missing
			}
		}
		var pass *streamsReport
		if v.Live {
			pass = c.streamsRead(v)
		}
		items[i].Steps = streamCardStepsOf(pass, a)
		items[i].Findings = streamFindingsOf(pass, a, items[i].Checks)
		if rep := c.streamsRead(v); v.Live && rep != nil {
			items[i].Back = streamCardBackOf(rep, a)
			items[i].LagRising = streamCardRisingOf(rep, a)
			if r := rep.Apps[a.Name]; r != nil {
				items[i].Day, items[i].Hours = r.Grids.ListDay, r.Grids.ListHours
			}
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At        int64          `json:"at"`
		Live      bool           `json:"live"`
		PassAt    int64          `json:"pass_at"`
		NowMs     int64          `json:"now_ms"`
		Computing bool           `json:"computing"`
		Items     []streamItem   `json:"items"`
		Orphans   *streamOrphans `json:"orphans"`
	}{v.At, v.Live, c.streamsPassAt(v), c.clk.Now().UnixMilli(), c.streamsComputing(v), items, c.streamOrphansOn(v)})
}

func (h *handlers) streamsApp(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	apps, err := c.streamsOf(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	name := r.PathValue("app")
	i := slices.IndexFunc(apps, func(a streams.Application) bool { return a.Name == name })
	if i < 0 {
		h.s.Fail(w, r, api.NotFound("unknown application"))
		return
	}
	// what the pass holds of the application: live only, a date of the past does not take today's report
	var pass *streamsReport
	if v.Live {
		pass = c.streamsRead(v)
	}
	var lags []streamsSubLag
	if pass != nil && pass.Apps[name] != nil {
		lags = pass.Apps[name].Lags
	}
	app := c.streamsAppViewOf(r.Context(), v, &apps[i])
	api.WriteJSON(w, http.StatusOK, struct {
		At     int64 `json:"at"`
		Live   bool  `json:"live"`
		PassAt int64 `json:"pass_at"`
		NowMs  int64 `json:"now_ms"`
		streams.Application
		Lags []streamsSubLag `json:"lags"`
		streamsAppView
		Findings  []streamFinding `json:"findings"`
		Computing bool            `json:"computing"`
	}{v.At, v.Live, c.streamsPassAt(v), c.clk.Now().UnixMilli(), apps[i], lags, app, streamFindingsOf(pass, &apps[i], app.Checks), c.streamsComputing(v)})
}

// streamsAppOf is the Kafka Streams application that a group is, by what the last reading of the offsets lets
// deduce (the assignor, the positions on the internal topics, the names), nil when it is none. It asks nothing
// of Kafka.
func (c *Cluster) streamsAppOf(topo *source.Topology, group string) *streams.Application {
	in := streamsInput(topo, c.coll.Latest().Offsets, nil)
	if rep := c.streamsLast(); rep != nil {
		in.Abandoned = rep.Abandoned
		in.SeenGroups = rep.Seen
	}
	apps := streams.Deduce(in)
	if i := slices.IndexFunc(apps, func(a streams.Application) bool { return a.Name == group }); i >= 0 {
		return &apps[i]
	}
	return nil
}

// internalTopics are the topics that an application keeps for itself, repartitions then changelogs.
func internalTopics(a *streams.Application) []string {
	var out []string
	for _, r := range a.Repartitions {
		out = append(out, r.Topic)
	}
	for _, s := range a.Stores {
		out = append(out, s.Changelog)
	}
	return out
}

// guardStreams puts the warning of a Kafka Streams application on the plan of an action on the offsets of its
// group. A reset or a jump moves the position of the group alone, and the application keeps its state in its
// internal topics (its stores and repartitions): rewinding its sources makes it replay into a state that already
// holds the result, which the official tool (kafka-streams-application-reset) takes care of. It is a blocker,
// `streams_app`, until the request says the warning was read (`streams`), which the journal then holds; on the other
// actions on offsets it only warns.
func guardStreams(c *Cluster, topo *source.Topology, b actionBody, p *prepared) {
	if b.Group == "" || b.Kind == actOffsetsRestore || b.Kind == actOffsetsClean {
		return
	}
	app := c.streamsAppOf(topo, b.Group)
	if app == nil {
		return
	}
	internal := internalTopics(app)
	n := note{Code: "streams_app", Detail: firstFive(internal), Names: namesOf(internal)}
	switch {
	case b.Kind != actOffsetsReset && b.Kind != actOffsetsSkip:
		p.plan.Warnings = append(p.plan.Warnings, n)
	case b.Streams:
		p.plan.Warnings = append(p.plan.Warnings, n)
		if p.extra == nil {
			p.extra = map[string]any{}
		}
		p.extra["streams_acknowledged"] = true
	default:
		p.plan.Blockers = append(p.plan.Blockers, n)
	}
}
