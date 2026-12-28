package clusters

import (
	"context"
	"slices"
	"sort"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/store"
	"koncierge/internal/streams"
)

// What the page of an application serves of the background pass (steps 14 to 18): read from the last report, never
// computed in the request. Every field is null (or absent) when it is not known: a view at a date of the past does not
// take the report of today, and before the first pass is over the screen says "computing" (the `computing` flag).

// streamThreadView is a thread of an instance: the member that carries it and how many partitions it was assigned.
type streamThreadView struct {
	Name       string `json:"name"`
	MemberID   string `json:"member_id"`
	Partitions int    `json:"partitions"`
}

// streamAssignedView is what an instance is assigned of one topic.
type streamAssignedView struct {
	Topic      string  `json:"topic"`
	Partitions []int32 `json:"partitions"`
}

// streamInstanceView is one instance now: a fact (its assigned partitions), no word of tasks or restorations.
type streamInstanceView struct {
	ID         string               `json:"id"`
	Host       string               `json:"host"`
	NoSuffix   bool                 `json:"no_suffix"`
	AtLeast    bool                 `json:"at_least"`
	Partitions int                  `json:"partitions"`
	Threads    []streamThreadView   `json:"threads"`
	Assigned   []streamAssignedView `json:"assigned"`
	// Received: the partitions held now that were not held before the departure; null where the history says nothing.
	Received *streamShareView `json:"received"`
}

// streamShareView counts partitions of the topics read and of repartition.
type streamShareView struct {
	Read int `json:"read"`
	Rep  int `json:"rep"`
}

// streamBeforeView is the count of instances before: Count is 0 only where there is none to say (state unknown or
// stable). DropFrom and DropTo are 0 when the date is not known.
type streamBeforeView struct {
	State    streams.Presence `json:"state"`
	Now      int              `json:"now"`
	Count    int              `json:"count"`
	DropFrom int64            `json:"drop_from"`
	DropTo   int64            `json:"drop_to"`
	// HoleMs: the length of the gap of readings that leaves the drop undated; 0 when none.
	HoleMs int64 `json:"hole_ms"`
	Red    bool  `json:"red"`
	// Why: the cause of an unknown count (short_history, too_many, unreadable, unknown); absent otherwise.
	Why string `json:"why,omitempty"`
}

// streamMembersView is the instances now and the count of before. Known false: the members were refused or unread,
// `items` is then null and never empty.
type streamMembersView struct {
	Known bool `json:"known"`
	// Past: the instances of a past date, said by the history; no habit, no absence, no duration is judged then.
	Past   bool                 `json:"past"`
	Items  []streamInstanceView `json:"items"`
	Before streamBeforeView     `json:"before"`
	// Why says why the instances are unknown when Known is false (describe_denied, coordinator_silent, describe_failed, unknown).
	Why string `json:"why,omitempty"`
	// Carried: what each instance gone carried before the departure; null where the history does not give it.
	Carried []streamLeftView `json:"carried"`
}

// streamLeftView is an instance gone: Host is empty when not known.
type streamLeftView struct {
	ID   string `json:"id"`
	Host string `json:"host"`
	streamShareView
}

// streamChangeView is a change of topology: the topics that appeared or went, dated between two readings (lo, at).
type streamChangeView struct {
	At          int64    `json:"at"`
	Lo          int64    `json:"lo"`
	Appeared    []string `json:"appeared"`
	Disappeared []string `json:"disappeared"`
}

// streamsAppView is what the pass adds to an application, null each time it is not known.
type streamsAppView struct {
	Instances *streamMembersView `json:"instances"`
	// Changes is null when the history could not be read, [] when it was read and shows none.
	Changes []streamChangeView `json:"changes"`
	// Restores are the restorations seen (a line by receiving instance), null when not read; Estimates the time each
	// instance would need at the rate of the last retained one.
	Restores  []streamRestoreView  `json:"restores"`
	Estimates []streamEstimateView `json:"estimates"`
	// State is the state it keeps; null when the pass has not said.
	State *streamStateView `json:"kept_state"`
	// Lives is the life of each internal topic of the application, the abandoned ones included (they are out of the
	// topology, not of this list); null when the pass has not said.
	Lives []streamLifeView `json:"lives"`
	// Checks are the findings on its internal topics; null when none is judged (application not certain, no pass).
	Checks []streamCheckView `json:"checks"`
	// HistoryStart is the date (ms) from which the history of the internal topics is told (the first capture that read the
	// cluster, no older than the 15 days shown); 0 when not known, at a date and before the first pass.
	HistoryStart int64 `json:"history_start"`
	// Presence is the presence of the instances over the 7 days that end at the view, from the intervals of the group in the
	// history; null (with PresenceWhy) when the history cannot say.
	Presence    *streams.PresenceSeries `json:"presence"`
	PresenceWhy string                  `json:"presence_why,omitempty"`
	// Day and Hours are the curves of the application, null at a date and before the first pass.
	Day   *streamsGrid `json:"day"`
	Hours *streamsGrid `json:"hours"`
}

// streamLifeView is what is known of the life of an internal topic. Status is live, silent, idle, abandoned or
// unknown; a last write that the pass could not date is absent (0), never a date. OpenSince, when present, says "no
// write since" a date (the last write is at least that old) and not the date of the last write.
type streamLifeView struct {
	Topic       string         `json:"topic"`
	Repartition bool           `json:"repartition"`
	Status      streams.Status `json:"status"`
	Appeared    int64          `json:"appeared,omitempty"`
	LastWrite   int64          `json:"last_write,omitempty"`
	OpenSince   int64          `json:"open_since,omitempty"`
}

// streamCheckView is one thing the checks say of an internal topic. Gesture: the geste "3 copies" is ready (a policy
// is a link to the topic). Since and Value are 0 where they do not apply (the day and the growth of a stuck repartition).
type streamCheckView struct {
	Check   string `json:"check"`
	Topic   string `json:"topic"`
	Since   int64  `json:"since,omitempty"`
	Value   int64  `json:"value,omitempty"`
	Gesture bool   `json:"gesture"`
	// Copies is the number of copies the geste proposes, min(3, brokers); 0 where the geste is not ready.
	Copies int `json:"copies,omitempty"`
	// Brokers hold the only copy of a topic of one copy (sorted); absent when the pass does not know.
	Brokers []int32 `json:"brokers,omitempty"`
}

// streamsReportOf is the report of the pass for an application of a live view; nil at a date, before the first pass,
// or for an application the pass did not see.
func (c *Cluster) streamsReportOf(v *view, name string) *streamsAppReport {
	if !v.Live {
		return nil
	}
	if rep := c.streamsRead(v); rep != nil {
		return rep.Apps[name]
	}
	return nil
}

func streamMembersViewOf(m streamsMembersOut) *streamMembersView {
	out := &streamMembersView{Known: m.Known, Before: streamBeforeView{State: m.Before.State, Now: m.Before.Now, Count: m.Before.Count,
		DropFrom: m.Before.DropFrom, DropTo: m.Before.DropTo, HoleMs: m.Before.HoleMs, Red: m.Before.Red, Why: m.Before.Why}}
	if out.Before.State == "" {
		out.Before.State = streams.PresenceUnknown
	}
	if !m.Known {
		out.Why = m.Why
		return out
	}
	out.Items = []streamInstanceView{}
	for _, in := range m.Instances {
		iv := streamInstanceView{ID: in.ID, Host: in.Host, NoSuffix: in.NoSuffix, AtLeast: in.AtLeast, Partitions: in.Partitions(),
			Threads: []streamThreadView{}, Assigned: []streamAssignedView{}}
		byTopic := map[string][]int32{}
		for _, t := range in.Threads {
			n := 0
			for topic, ps := range t.Assigned {
				n += len(ps)
				byTopic[topic] = append(byTopic[topic], ps...)
			}
			iv.Threads = append(iv.Threads, streamThreadView{Name: t.Name, MemberID: t.MemberID, Partitions: n})
		}
		for topic, ps := range byTopic {
			slices.Sort(ps)
			iv.Assigned = append(iv.Assigned, streamAssignedView{Topic: topic, Partitions: ps})
		}
		sort.Slice(iv.Assigned, func(a, b int) bool { return iv.Assigned[a].Topic < iv.Assigned[b].Topic })
		if m.Departure != nil {
			sh := m.Departure.Received[streams.Key(in)]
			iv.Received = &streamShareView{Read: sh.Read, Rep: sh.Rep}
		}
		out.Items = append(out.Items, iv)
	}
	if m.Departure != nil {
		out.Carried = []streamLeftView{}
		for _, c := range m.Departure.Carried {
			out.Carried = append(out.Carried, streamLeftView{ID: c.ID, Host: c.Host, streamShareView: streamShareView{Read: c.Share.Read, Rep: c.Share.Rep}})
		}
	}
	return out
}

// streamsAppViewOf reads the report of the last pass for an application of a view.
func (c *Cluster) streamsAppViewOf(ctx context.Context, v *view, app *streams.Application) streamsAppView {
	var out streamsAppView
	now := v.At
	if v.Live {
		now = c.clk.Now().UnixMilli()
	}
	out.Presence, out.PresenceWhy = c.streamsPresenceOf(ctx, app.Name, now)
	rep := c.streamsRead(v)
	if !v.Live {
		if total := c.streamsTotalAt(ctx, v, app); total != nil {
			out.State = &streamStateView{Complete: true, Total: total, Stores: []streamStoreStateView{}}
		}
		out.Instances = c.streamsMembersAt(ctx, v, app.Name)
		return out
	}
	if rep == nil {
		return out
	}
	if r := rep.Apps[app.Name]; r != nil {
		out.Instances = streamMembersViewOf(r.Members)
		out.Day, out.Hours = r.Grids.Day, r.Grids.Hours
		out.State = streamStateViewOf(r.State, r.StateWhy, r.StoreWhy)
		streamsSetCopies(out.State, r.StoreCopies)
		out.Restores, out.Estimates = r.Restores, r.Estimates
		if r.ChangesRead {
			out.Changes = []streamChangeView{}
			for _, ch := range r.Changes {
				out.Changes = append(out.Changes, streamChangeView{At: ch.At, Lo: ch.Lo, Appeared: nonNil(ch.Appeared), Disappeared: nonNil(ch.Disappeared)})
			}
		}
	}
	out.Lives, out.Checks = streamsLivesAndChecks(rep, app)
	out.HistoryStart = rep.HistoryStart
	return out
}

// streamCardInstance is an instance as a card draws it: who and where, nothing of what it carries.
type streamCardInstance struct {
	ID   string `json:"id"`
	Host string `json:"host"`
}

// streamCardInstances is what a card says of the machines: those now (Items null when the members are not known) and the
// count of before, as the page of the application gives it.
type streamCardInstances struct {
	Known  bool                 `json:"known"`
	Items  []streamCardInstance `json:"items"`
	Before streamBeforeView     `json:"before"`
	// Why: as on the page of the application, when Known is false.
	Why string `json:"why,omitempty"`
}

// streamCardOf is what the last pass says of an application for its card in the list: the instances and the count of
// before, the total of its state (null when a size is missing) and its findings. At a date only the total is told (streamsTotalAt); before the pass, nothing.
func (c *Cluster) streamCardOf(ctx context.Context, v *view, app *streams.Application) (*streamCardInstances, *int64, string, []streamCheckView) {
	rep := c.streamsRead(v)
	if !v.Live {
		return nil, nil, "", nil // the total at a date is read once for the whole list (streamsTotalsAt)
	}
	if rep == nil {
		return nil, nil, "", nil
	}
	var inst *streamCardInstances
	var total *int64
	var totalWhy string
	if r := rep.Apps[app.Name]; r != nil {
		m := streamMembersViewOf(r.Members)
		inst = &streamCardInstances{Known: m.Known, Before: m.Before, Why: m.Why}
		if m.Known {
			inst.Items = []streamCardInstance{}
			for _, i := range m.Items {
				inst.Items = append(inst.Items, streamCardInstance{ID: i.ID, Host: i.Host})
			}
		}
		if st := streamStateViewOf(r.State, r.StateWhy, r.StoreWhy); st != nil {
			total, totalWhy = st.Total, st.Why
		}
	}
	_, checks := streamsLivesAndChecks(rep, app)
	return inst, total, totalWhy, checks
}

// streamsLivesAndChecks gives the lives of the internal topics of an application, sorted by topic, and its findings. A
// topic belongs to the application that the longest name among those of the pass and of the groups seen attaches it to.
func streamsLivesAndChecks(rep *streamsReport, app *streams.Application) ([]streamLifeView, []streamCheckView) {
	names := append([]string(nil), rep.Seen...)
	for n := range rep.Apps {
		names = append(names, n)
	}
	names = append(names, app.Name)
	own := map[string]bool{}
	for _, t := range internalTopics(app) {
		own[t] = true
	}
	var lives []streamLifeView
	if rep.Lives != nil {
		lives = []streamLifeView{}
	}
	appOf := streams.TopicAttacher(names, rep.Seen)
	for t, l := range rep.Lives {
		if !own[t] && !(rep.Abandoned[t] && appOf(t) == app.Name) {
			continue
		}
		lives = append(lives, streamLifeView{Topic: t, Repartition: l.Life.Repartition, Status: l.Status,
			Appeared: l.Life.Appeared, LastWrite: l.Life.LastWrite, OpenSince: l.OpenSince})
	}
	sort.Slice(lives, func(a, b int) bool { return lives[a].Topic < lives[b].Topic })
	var checks []streamCheckView
	if app.Confidence == streams.Certain && rep.Checks != nil {
		checks = []streamCheckView{}
		for _, k := range streamsCheckKinds {
			for _, t := range rep.Checks[k.kind] {
				if own[t.Name] {
					checks = append(checks, streamCheckView{Check: k.check, Topic: t.Name, Since: t.Since, Value: t.Value, Gesture: streamsGestureOf(k.check, rep.Brokers), Copies: streamsCopiesProposed(k.check, rep.Brokers), Brokers: t.Brokers})
				}
			}
		}
	}
	return lives, checks
}

// streamsGestureOf says that the geste "more copies" is ready: for a topic of one copy, on a cluster of two brokers or
// more (with one broker there is nowhere to put a second copy).
func streamsGestureOf(check string, brokers int) bool {
	return check == streams.CheckOneCopy && brokers >= 2
}

// streamsCopiesProposed is the number of copies the geste "more copies" proposes: 3, or the brokers when there are
// fewer (two at least, as the geste is ready); 0 where it is not.
func streamsCopiesProposed(check string, brokers int) int {
	if !streamsGestureOf(check, brokers) {
		return 0
	}
	return min(3, brokers)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// streamStoreStateView is the size of a store: Bytes is null when a partition of its changelog has no known size.
type streamStoreStateView struct {
	Name        string `json:"name"`
	Changelog   string `json:"changelog"`
	Bytes       *int64 `json:"bytes"`
	Approx      bool   `json:"approx"`
	Subtopology int    `json:"subtopology"`
	// Why says why Bytes is null (broker_silent, describe_denied, unknown).
	Why string `json:"why,omitempty"`
	// Copies is the number of copies of the changelog, null when not known.
	Copies *int `json:"copies"`
}

// streamInstanceStateView is what an instance carries: Floor its sure stores on its partitions, Ceil that plus the
// approximate stores of the same partition number.
type streamInstanceStateView struct {
	ID    string `json:"id"`
	Host  string `json:"host"`
	Floor int64  `json:"floor"`
	Ceil  int64  `json:"ceil"`
}

// streamStateView is the state of an application. Total and ByInstance are null when a size is missing (never a
// partial sum shown as the whole); ByInstance is null too when no store is sure (AllApprox): no share, no duration.
type streamStateView struct {
	Complete  bool   `json:"complete"`
	AllApprox bool   `json:"all_approx"`
	Total     *int64 `json:"total"`
	// Why says why Total is null (the strongest cause among the stores: broker_silent, describe_denied, unknown).
	Why string `json:"why,omitempty"`
	// CopiesMin and CopiesMax: the replication factor of the changelogs counted (the smallest and the largest of those
	// known to the pass); 0 when none is known.
	CopiesMin  int                       `json:"copies_min"`
	CopiesMax  int                       `json:"copies_max"`
	Stores     []streamStoreStateView    `json:"stores"`
	ByInstance []streamInstanceStateView `json:"by_instance"`
}

// streamsSetCopies gives each store of the view the number of copies of its changelog.
func streamsSetCopies(v *streamStateView, copies map[string]int) {
	if v == nil {
		return
	}
	for i := range v.Stores {
		if n, ok := copies[v.Stores[i].Changelog]; ok {
			v.Stores[i].Copies = &n
		}
	}
}

func streamStateViewOf(st *streams.State, why string, storeWhy map[string]string) *streamStateView {
	if st == nil {
		return nil
	}
	out := &streamStateView{Complete: st.Complete, AllApprox: st.AllApprox, CopiesMin: st.CopiesMin, CopiesMax: st.CopiesMax, Stores: []streamStoreStateView{}}
	if st.Complete {
		out.Total = &st.Total
	} else {
		out.Why = why
		if out.Why == "" {
			out.Why = WhyUnknown
		}
	}
	for _, s := range st.Stores {
		sv := streamStoreStateView{Name: s.Name, Changelog: s.Changelog, Approx: s.Approx, Subtopology: s.Subtopology}
		if s.Complete {
			b := s.Bytes
			sv.Bytes = &b
		} else if sv.Why = storeWhy[s.Changelog]; sv.Why == "" {
			sv.Why = WhyUnknown
		}
		out.Stores = append(out.Stores, sv)
	}
	if st.Complete && !st.AllApprox && len(st.ByInstance) > 0 {
		out.ByInstance = []streamInstanceStateView{}
		for _, is := range st.ByInstance {
			out.ByInstance = append(out.ByInstance, streamInstanceStateView{ID: is.ID, Host: is.Host, Floor: is.Floor, Ceil: is.Ceil})
		}
	}
	return out
}

// streamRestoreView is a restoration seen: the instance that received partitions, from when to when (To 0: still
// open), the bytes of the sure stores it received and why it is retained or not (verdict).
type streamRestoreView struct {
	Receiver   string `json:"receiver"`
	From       int64  `json:"from"`
	To         int64  `json:"to,omitempty"`
	Bytes      int64  `json:"bytes"`
	Partitions int    `json:"partitions"`
	Verdict    string `json:"verdict"`
}

// streamEstimateView is the time an instance would need (ID empty: the application, when no share per instance is
// told). Known false: Reason says why, and no number is given (never 0). Rate is bytes a second, MinMs and MaxMs the
// span (Range: they differ because stores are approximate), Others the rates of the other retained restorations,
// Excluded the restorations not retained by verdict.
type streamEstimateView struct {
	ID       string         `json:"id"`
	Host     string         `json:"host"`
	Known    bool           `json:"known"`
	Reason   string         `json:"reason,omitempty"`
	Rate     float64        `json:"rate,omitempty"`
	MinMs    int64          `json:"min_ms,omitempty"`
	MaxMs    int64          `json:"max_ms,omitempty"`
	Range    bool           `json:"range"`
	Others   []float64      `json:"others"`
	Excluded map[string]int `json:"excluded"`
}

// streamsRestoreViewsFrom turns the restorations of the store and the state into what the page serves.
func streamsRestoreViewsFrom(lines []store.StreamsRestore, st streams.State) ([]streamRestoreView, []streamEstimateView) {
	views := make([]streamRestoreView, 0, len(lines))
	rs := make([]streams.Restore, 0, len(lines))
	for _, l := range lines {
		views = append(views, streamRestoreView{Receiver: l.Receiver, From: l.FromMs, To: l.ToMs, Bytes: l.Bytes, Partitions: l.Partitions, Verdict: l.Verdict})
		rs = append(rs, streams.Restore{Receiver: l.Receiver, From: l.FromMs, To: l.ToMs, Bytes: l.Bytes, Partitions: l.Partitions, Verdict: l.Verdict})
	}
	est := func(id, host string, floor, ceil int64) streamEstimateView {
		e := streams.EstimateOf(rs, floor, ceil, st.AllApprox, st.Complete)
		v := streamEstimateView{ID: id, Host: host, Known: e.Known, Reason: e.Reason, Others: nonNilF(e.Others), Excluded: e.Excluded}
		if e.Known {
			v.Rate, v.MinMs, v.MaxMs, v.Range = e.Rate, e.MinMs, e.MaxMs, e.Range
		}
		return v
	}
	var out []streamEstimateView
	for _, is := range st.ByInstance {
		out = append(out, est(is.ID, is.Host, is.Floor, is.Ceil))
	}
	if len(out) == 0 {
		e := est("", "", 0, 0)
		switch {
		case len(st.Stores) == 0 && !st.AllApprox:
			e = streamEstimateView{Reason: streams.NoDurationStateless, Others: []float64{}, Excluded: e.Excluded}
		case !st.AllApprox && st.Complete:
			e = streamEstimateView{Reason: streams.NoDurationNoInstance, Others: []float64{}, Excluded: e.Excluded}
		}
		out = append(out, e)
	}
	return views, out
}

func nonNilF(f []float64) []float64 {
	if f == nil {
		return []float64{}
	}
	return f
}

// streamsRestoreViewsOf reads the restorations of an application in the store; a store that cannot be read says nothing.
func (c *Cluster) streamsRestoreViewsOf(ctx context.Context, app string, st streams.State) ([]streamRestoreView, []streamEstimateView) {
	if c.streamsStore == nil {
		return nil, nil
	}
	lines, err := c.streamsStore.StreamsRestores(ctx, c.Cfg.ID, app)
	if err != nil {
		return nil, nil
	}
	return streamsRestoreViewsFrom(lines, st)
}

// streamsTotalAt is the state an application kept at a date of the past (arbitration 4): the sum, over its changelogs,
// of the size the collector kept (the sum of the replicas) divided by the factor of the topic at that date. Nothing else
// is told there (no share, no duration, no abandonment: they are not judged at a date). Nil when a changelog has no
// size or no factor at that date: a partial sum is never shown as the whole.
func (c *Cluster) streamsTotalAt(ctx context.Context, v *view, app *streams.Application) *int64 {
	return c.streamsTotalsAt(ctx, v, []streams.Application{*app})[app.Name]
}

// streamsTotalsAt is streamsTotalAt for all the applications of a list: the factors are read once from the topology and the
// sizes of all the changelogs in one batch (one read, not one per store). An application without a total is not in the map.
func (c *Cluster) streamsTotalsAt(ctx context.Context, v *view, apps []streams.Application) map[string]*int64 {
	out := map[string]*int64{}
	if v.Live || c.coll == nil || v.Topology == nil {
		return out
	}
	factor := map[string]int{}
	for i := range v.Topology.Topics {
		t := &v.Topology.Topics[i]
		for _, p := range t.Partitions {
			if n := len(p.Replicas); n > 0 && (factor[t.Name] == 0 || n < factor[t.Name]) {
				factor[t.Name] = n
			}
		}
	}
	var keys []string
	for i := range apps {
		for _, s := range apps[i].Stores {
			keys = append(keys, s.Changelog)
		}
	}
	if len(keys) == 0 {
		return out
	}
	at := v.At / 1000
	blocks, err := c.coll.SeriesOf(ctx, collector.KindTopicBytes, keys, collector.StepAgg, at-3600, at)
	if err != nil {
		return out
	}
	for i := range apps {
		if len(apps[i].Stores) == 0 {
			continue
		}
		var total int64
		ok := true
		for _, s := range apps[i].Stores {
			f := factor[s.Changelog]
			last := lastWithin(blocks[s.Changelog], at-3600, at)
			if f == 0 || last == series.Missing {
				ok = false
				break
			}
			total += last / int64(f)
		}
		if ok {
			t := total
			out[apps[i].Name] = &t
		}
	}
	return out
}

// lastWithin is the last measure of a block whose slot falls in [from, to] (seconds): SeriesOf gives whole blocks and the
// buffer, so a point after the date of a past view is the size of today, not the one asked for.
func lastWithin(b series.Block, from, to int64) int64 {
	last := series.Missing
	for i, x := range b.Vals {
		if t := b.Start + int64(i)*int64(b.Step); x != series.Missing && t >= from && t <= to {
			last = x
		}
	}
	return last
}

// streamsMembersAt says the instances of an application at the date of a past view, from the history of its group; nil
// where the history holds no described group at that date.
func (c *Cluster) streamsMembersAt(ctx context.Context, v *view, name string) *streamMembersView {
	if c.hist == nil {
		return nil
	}
	spans, truncated, err := c.hist.GroupMembersOver(ctx, name, v.At, v.At)
	if err != nil || truncated {
		return nil
	}
	for _, s := range spans {
		if s.ProtocolType == "" {
			continue
		}
		out := streamMembersViewOf(streamsMembersOut{Known: true, Instances: streams.Instances(streamsMembersOf(s.Members))})
		out.Past = true
		return out
	}
	return nil
}
