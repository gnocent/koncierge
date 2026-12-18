package clusters

import (
	"cmp"
	"net/http"
	"slices"
	"sort"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// groupOut is one group in a list.
type groupOut struct {
	Name  string `json:"name"`
	State string `json:"state"`
	// Type is the type of the group in Kafka (classic, consumer, share or streams): "classic" for a broker
	// that does not say it (before ListGroups v5). ProtocolType and Protocol are those of its protocol.
	Type         string   `json:"type,omitempty"`
	ProtocolType string   `json:"protocol_type,omitempty"`
	Protocol     string   `json:"protocol,omitempty"`
	Members      int      `json:"members"`
	Topics       []string `json:"topics"`
	// Lag is known live and at a date, LagMax live only. A share group whose lag the broker did not
	// give has none (it is unknown, not 0): LagUnreadable says why.
	Lag           *int64 `json:"lag,omitempty"`
	LagMax        *int64 `json:"lag_max,omitempty"`
	LagUnreadable string `json:"lag_unreadable,omitempty"`
	// Partitions are those of the topics it reads, Rate what it reads of
	// them in msg/s, Health its worst position.
	Partitions int     `json:"partitions,omitempty"`
	Rate       float64 `json:"rate,omitempty"`
	Health     string  `json:"health,omitempty"`
	// Level is the level of the group (diag.LevelsOf), beside its verdict and its health, which stay.
	Level *diag.Level `json:"level,omitempty"`
	// TopicsByLag are the topics it reads with the most lag, a list only.
	TopicsByLag []topicLag `json:"topics_by_lag,omitempty"`
	// Family is that of its name; Growing says that its lag grows on one of
	// its topics at least. A list only.
	Family  string `json:"family,omitempty"`
	Growing bool   `json:"growing,omitempty"`
	// Team owns it, by its name; left out when it has none.
	Team string `json:"team,omitempty"`
	// Critical says that an operator marked the group "critical" (critical.go); left out otherwise.
	Critical bool `json:"critical,omitempty"`
	// Judgement: for a group that assigns its partitions itself, what its commits say of it.
	diag.Judgement
	// Stalled: on the page of a group only, live, for a group whose commits are judged (not before two
	// advances were seen): the partitions (from the stream) or the topics (from the captures) that it
	// reads, that lag and no longer move, the oldest first, up to a limit; StalledTotal counts them all.
	// A coordinated group reads the partitions assigned to its members.
	Stalled      []diag.Stall `json:"stalled,omitempty"`
	StalledTotal int          `json:"stalled_total,omitempty"`
	// Blocked: on the page of a group only, live, the crossings of the group whose verdict is blocked (the partition it does not move on),
	// one a topic: the page says it at its top and leads to the jump (crossingVerdictOf).
	Blocked []blockedCrossing `json:"blocked,omitempty"`
	// Rebalances: live, for a classic group followed by the collection, what is known of its
	// rebalances over the last hour; left out when unknown.
	Rebalances *diag.RebalanceSummary `json:"rebalances,omitempty"`
	// Verdict: the one word on the state of the group, with its proofs (diag.Verdicts); on the list and the
	// page of a group.
	Verdict *diag.Verdict `json:"verdict,omitempty"`
	// Usual is what the group usually reads, its lag and its speed of reading at this hour of the day (usual.go):
	// live only, left out until the first reading of the series is there and for a group that has none.
	Usual *GroupUsual `json:"usual,omitempty"`
	// CatchUp is when the group catches up: the longest of its topics, with its base; a group that does not carries
	// the hypothesis at its usual speed of reading when that is known (diag.CatchUp). On the list and the page of a group.
	CatchUp *diag.CatchUp `json:"catchup,omitempty"`
	// Class is "act" (to deal with: its health is warn or bad and its lag rises or stays) or "easing" (it drains);
	// left out for a healthy group, one up to date, not judged or whose speed is not measured. On the list and the page.
	Class string `json:"class,omitempty"`
	// Nature is "connect" for the group of a sink of Connect or of its workers, "streams" for a Kafka Streams application;
	// left out for an application. State stays the name Kafka gave, whatever the filter and the counts range it under.
	Nature string `json:"nature,omitempty"`
	// LagContext is what coincides with the rise of the lag of a group to deal with, live (diag.LagContext); left out for the others.
	LagContext *diag.LagContextOut `json:"lag_context,omitempty"`
	// RetentionLeft is when the retention reaches what the group has not read, over all its topics: live only, left out
	// for a group with nothing waiting (diag.RetentionLeft).
	RetentionLeft *diag.RetentionLeftOut `json:"retention_left,omitempty"`
	// CommitsRefused says that the broker refused the commits of the group at the last reading of the offsets (a right missing, a
	// coordinator out of reach: Snapshot GroupErrors): its lag is unknown, not 0, and so is what stands on it. Live, a list only.
	CommitsRefused bool `json:"commits_refused,omitempty"`
	// Coordinator is the broker that answers for the group (0 is an identifier like another); CoordinatorUnreachable says that it is no broker
	// of the reading, or that the collection set it aside: what is shown of the group is the last it gave.
	Coordinator            int32 `json:"coordinator"`
	CoordinatorUnreachable bool  `json:"coordinator_unreachable,omitempty"`
	// CoordinatorRack is the rack of the coordinator, when the reading knows the broker and it declares one.
	CoordinatorRack string `json:"coordinator_rack,omitempty"`
	// Balance is how evenly the load is shared between the members (diag.MemberBalance); left out for none.
	Balance *groupBalanceOut `json:"balance,omitempty"`
	// MembersHere is, when the filter host (or net) is on, how many of its members are on that machine (in that sub-network), and LeaderHere
	// whether its leader (classic protocol) is one of them: what the panel of a machine of the topology says of each of its groups.
	MembersHere *int `json:"members_here,omitempty"`
	LeaderHere  bool `json:"leader_here,omitempty"`
	// Activity is, live and on request (seen=true), what is kept of the activity of the group beyond the series
	// (groupactivity.go).
	Activity *GroupActivity `json:"activity,omitempty"`
	// Reprocess is the window of reprocessing (K-21): what the group would read again after a hard stop, from the jumps of its
	// validations in the stream; ReprocessReason says why it is left out (collector.Reprocess* ), live only, none at a date.
	Reprocess       *collector.Reprocess `json:"reprocess,omitempty"`
	ReprocessReason string               `json:"reprocess_reason,omitempty"`
}

// withCatchUp gives a group its catch-up, and, to one that does not catch up, the hypothesis at its usual speed of
// reading when the pass of the usual values knows it.
func (o *groupOut) withCatchUp(c *diag.CatchUp) {
	o.CatchUp = c
	if o.Usual != nil && o.Usual.ReadP95 != nil && o.Usual.ReadP95.Value != nil {
		c.Habit(*o.Usual.ReadP95.Value, o.Usual.ReadP95.Days)
	}
}

// catchRank orders the groups by their catch-up: those that do not catch up first, then the longest, the shortest,
// those that keep pace, and the groups up to date; a group with no figure (stopped, not measured, none) is left to the
// end by sortList.
func catchRank(c *diag.CatchUp) int {
	switch {
	case c == nil:
		return 4
	case c.State == diag.CatchNever:
		return 0
	case c.State == diag.CatchEta:
		return 1
	case c.State == diag.CatchKeepingPace:
		return 2
	case c.State == diag.CatchUpToDate:
		return 3
	}
	return 4
}

// topicLag is the lag of a group on one of its topics.
type topicLag struct {
	Topic string `json:"topic"`
	Lag   int64  `json:"lag"`
}

// laggingTopics bounds the topics a list gives by group: the tooltip of a
// block names the first ones, then says how many others there are.
const laggingTopics = 5

// mostBehind keeps the topics with the most lag, by name when equal.
func mostBehind(list []topicLag) []topicLag {
	slices.SortFunc(list, func(a, b topicLag) int { return cmp.Or(cmp.Compare(b.Lag, a.Lag), cmp.Compare(a.Topic, b.Topic)) })
	return list[:min(len(list), laggingTopics)]
}

func summarizeGroup(g *source.Group, snap *collector.Snapshot) groupOut {
	o := groupOut{Name: g.Name, State: g.State, Type: groupType(g.Type), ProtocolType: g.ProtocolType, Protocol: g.Protocol, Members: len(g.Members)}
	topics := map[string]bool{}
	for _, m := range g.Members {
		for t := range m.Assigned {
			topics[t] = true
		}
	}
	if sl, ok := shareReading(g, snap); ok {
		o.addShare(sl, topics)
	} else if snap != nil && snap.Offsets != nil && g.Type != "share" {
		var lag, lagMax int64
		for topic, parts := range snap.Offsets.Commits[g.Name] {
			topics[topic] = true
			for p := range parts {
				if l, ok := snap.Lag(g.Name, topic, p); ok {
					lag += l
					if l > lagMax {
						lagMax = l
					}
				}
			}
		}
		o.Lag, o.LagMax = &lag, &lagMax
	}
	for t := range topics {
		o.Topics = append(o.Topics, t)
	}
	sort.Strings(o.Topics)
	return o
}

// groupRowsOut is the groups of a view that the filters of the request keep, with what the list says beside them.
type groupRowsOut struct {
	items          []groupOut
	counts         groupCounts
	offsetsAt      int64
	offsetsPending bool
	refused        int
	leadersCut     bool // at a date, the leaders were read from a cut list of events (see leaderEventsMax)
	in             diag.Input
}

// groupRows reads the groups of a view, one row each, and keeps those that the filters of the request keep (the list of the groups and the
// topology of the consumers share it). On a failure it has answered, and says false.
func (h *handlers) groupRows(w http.ResponseWriter, r *http.Request, c *Cluster, v *view) (groupRowsOut, bool) {
	q := strings.ToLower(r.URL.Query().Get("q"))
	family := r.URL.Query().Get("family")
	topic := r.URL.Query().Get("topic")
	team, byTeam := teamParam(r)
	only, err := groupFiltersOf(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return groupRowsOut{}, false
	}
	where, err := groupWhereOf(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return groupRowsOut{}, false
	}
	families := model.NewFamilies(c.Cfg.Families)
	var snap *collector.Snapshot
	if v.Live {
		snap = &v.Snapshot
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return groupRowsOut{}, false
	}
	critical, err := h.criticalSet(r, c.Cfg.ID, store.CriticalGroup)
	if err != nil {
		h.s.Fail(w, r, err)
		return groupRowsOut{}, false
	}
	onlyCritical := api.BoolParam(r, "critical", false)
	type reading struct {
		lag        int64
		rate       float64
		partitions int
		topics     []topicLag
		growing    bool
		reads      bool // the topic of the filter
	}
	reads := map[string]*reading{}
	for _, l := range in.Lags {
		rd := reads[l.Group]
		if rd == nil {
			rd = &reading{}
			reads[l.Group] = rd
		}
		if l.Unreadable != "" {
			// A lag that was not read adds nothing, and is not a topic that waits for 0.
			rd.reads = rd.reads || l.Topic == topic
			if tp := v.Topology.Topic(l.Topic); tp != nil {
				rd.partitions += len(tp.Partitions)
			}
			continue
		}
		rd.lag += l.Lag
		rd.rate += l.Rate
		rd.growing = rd.growing || l.Growing
		rd.reads = rd.reads || l.Topic == topic
		rd.topics = append(rd.topics, topicLag{l.Topic, l.Lag})
		if tp := v.Topology.Topic(l.Topic); tp != nil {
			rd.partitions += len(tp.Partitions)
		}
	}
	states := diag.GroupStates(in)
	// The list keeps the count by age of retention_close: the corridor of each group would cost too much at the scale of the list.
	verdicts := c.verdicts(v, in)
	counts := newGroupCounts()
	withActivity := v.Live && api.BoolParam(r, "seen", false) // what is kept of the activity of each group, on request (groupactivity.go): not "activity", the filter of the groups that run
	catchups := diag.GroupCatchUps(in)
	var lagRows map[string][]diag.GroupLag // the positions of each group, for the time the retention leaves (live only)
	if v.Live {
		lagRows = map[string][]diag.GroupLag{}
		for _, l := range in.Lags {
			lagRows[l.Group] = append(lagRows[l.Group], l)
		}
	}
	usual := c.usualForList(v)
	sinks := c.connectSinkGroups()
	// The groups whose commits the broker refused, a reading of the offsets that is not there yet, the date of the one that is:
	// the list says them, so that the screen never has to guess them from a lag that is missing.
	var offsetsAt int64
	offsetsPending, refused := false, 0
	var refusedBy map[string]string
	if v.Live {
		if snap.Offsets == nil {
			offsetsPending = true
		} else {
			offsetsAt, refusedBy = snap.Offsets.At, snap.Offsets.GroupErrors
			for i := range v.Topology.Groups {
				if _, bad := refusedBy[v.Topology.Groups[i].Name]; bad {
					refused++
				}
			}
		}
	}
	exposed := where.exposure(v)
	var leaders *leaderResolver
	leadersCut := false
	if where.host != "" || where.net != nil {
		var err error
		if leaders, err = c.leaders(r.Context(), v); err != nil {
			h.s.Fail(w, r, err)
			return groupRowsOut{}, false
		}
		leadersCut = leaders.Truncated
	}
	stale, rate := v.stale(), v.partitionRate()
	var reprocessOf func(string) (*collector.Reprocess, string)
	if v.Live {
		reprocessOf = c.coll.ReprocessReader()
	}
	lv, err := c.levelsOf(r.Context(), v, in, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return groupRowsOut{}, false
	}
	items := make([]groupOut, 0, len(v.Topology.Groups))
	for i := range v.Topology.Groups {
		g := &v.Topology.Groups[i]
		if !where.keeps(g, exposed) {
			continue
		}
		if (q != "" && !strings.Contains(strings.ToLower(g.Name), q)) || (family != "" && families.Group(g.Name) != family) {
			continue
		}
		owner := h.reg.teamsNow().Group(g.Name)
		if (byTeam && owner != team) || (onlyCritical && !critical[g.Name]) {
			continue
		}
		o := summarizeGroup(g, snap)
		o.Coordinator, o.CoordinatorUnreachable = g.Coordinator, diag.CoordinatorUnreachable(v.Topology, stale, g.Coordinator)
		o.Balance = balanceOut(diag.MemberBalance(g, rate))
		if b := v.Topology.Broker(g.Coordinator); b != nil {
			o.CoordinatorRack = b.Rack
		}
		if where.host != "" || where.net != nil {
			here, leaderHere := where.hereOf(g, leaders)
			o.MembersHere, o.LeaderHere = &here, leaderHere
		}
		// A group reads a topic it has positions on, at a date too, or that
		// a member is assigned.
		if topic != "" && (reads[g.Name] == nil || !reads[g.Name].reads) && !slices.Contains(o.Topics, topic) {
			continue
		}
		o.Health, o.Family, o.Team, o.Judgement, o.Critical = states[g.Name], families.Group(g.Name), owner, in.JudgementOf(g), critical[g.Name]
		if rb, ok := in.RebalancesOf(g.Name); ok {
			o.Rebalances = &rb
		}
		verdict := verdicts[g.Name]
		o.Verdict = &verdict
		o.Level = levelOfGroup(lv, g.Name)
		o.Usual = usual.group(g.Name)
		if withActivity {
			o.Activity = c.groupActivity(g.Name)
		}
		if cu := catchups[g.Name]; cu != nil {
			o.withCatchUp(cu)
		}
		o.Class, o.Nature = lagClassOf(o.CatchUp, o.Health), natureOf(g, sinks)
		if reprocessOf != nil {
			o.Reprocess, o.ReprocessReason = reprocessOfGroup(reprocessOf, g)
		}
		if lagRows != nil {
			o.RetentionLeft = diag.RetentionLeft(lagRows[g.Name])
			o.LagContext = lagContextOf(usual, &o)
		}
		if rd := reads[g.Name]; rd != nil {
			// At a date, the topics come from the positions, not the commits;
			// by a set, a group of thousands of topics is not merged quadratically.
			if len(rd.topics) > 0 {
				for _, tl := range rd.topics {
					o.Topics = append(o.Topics, tl.Topic)
				}
				o.Topics = uniq(o.Topics)
			}
			o.Partitions, o.Rate, o.TopicsByLag, o.Growing = rd.partitions, rd.rate, mostBehind(rd.topics), rd.growing
			if o.Lag == nil && o.LagUnreadable == "" {
				o.Lag = &rd.lag
			}
		}
		if _, bad := refusedBy[g.Name]; bad {
			// What the last readings kept of its positions is not a reading of now: nothing that stands on the lag is said.
			o.Lag, o.LagMax, o.CommitsRefused = nil, nil, true
			o.CatchUp, o.Class, o.RetentionLeft, o.LagContext, o.Growing = nil, "", nil, nil, false
		}
		if !only.keep(&o, &counts) {
			continue
		}
		items = append(items, o)
	}
	return groupRowsOut{items: items, counts: counts, offsetsAt: offsetsAt, offsetsPending: offsetsPending, refused: refused, leadersCut: leadersCut, in: in}, true
}

func (h *handlers) groups(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	rows, ok := h.groupRows(w, r, c, v)
	if !ok {
		return
	}
	items, counts, offsetsAt, offsetsPending, refused := rows.items, rows.counts, rows.offsetsAt, rows.offsetsPending, rows.refused
	if err := sortList(items, r, "name", map[string]func(a, b *groupOut) int{
		"partitions": func(a, b *groupOut) int { return cmp.Compare(a.Partitions, b.Partitions) },
		"topics":     func(a, b *groupOut) int { return cmp.Compare(len(a.Topics), len(b.Topics)) },
		"rate":       func(a, b *groupOut) int { return cmp.Compare(a.Rate, b.Rate) },
		"name":       func(a, b *groupOut) int { return cmp.Compare(a.Name, b.Name) },
		"members":    func(a, b *groupOut) int { return cmp.Compare(a.Members, b.Members) },
		"lag":        func(a, b *groupOut) int { return cmp.Compare(orZero(a.Lag), orZero(b.Lag)) },
		"state":      func(a, b *groupOut) int { return cmp.Compare(a.State, b.State) },
		// Those that do not catch up, then the longest to the shortest, those that keep pace, then those up to date.
		"catchup": func(a, b *groupOut) int {
			ra, rb := catchRank(a.CatchUp), catchRank(b.CatchUp)
			if ra == 1 && rb == 1 {
				return cmp.Compare(b.CatchUp.ETA, a.CatchUp.ETA)
			}
			return cmp.Compare(ra, rb)
		},
		"type": func(a, b *groupOut) int { return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Name, b.Name)) },
		// What to deal with first (priorityCmp), the fastest rise first, the nearest end of retention first.
		"priority":  priorityCmp,
		"trend":     trendCmp,
		"retention": retentionCmp,
		// The most to read again first; those whose window is not known go last.
		"reprocess": func(a, b *groupOut) int { return cmp.Compare(reprocessMessages(a), reprocessMessages(b)) },
		// From the worst verdict to the best, then by name.
		"verdict": func(a, b *groupOut) int {
			return cmp.Or(cmp.Compare(diag.VerdictRank(verdictName(a)), diag.VerdictRank(verdictName(b))), cmp.Compare(a.Name, b.Name))
		},
	}, map[string]func(*groupOut) bool{
		"lag":       func(o *groupOut) bool { return o.Lag == nil },
		"catchup":   func(o *groupOut) bool { return catchRank(o.CatchUp) == 4 },
		"trend":     noNetRate,
		"retention": noRetentionFigure,
		"reprocess": func(o *groupOut) bool { return o.Reprocess == nil },
	}); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	page, err := api.Paginate(r, items)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		// Now is the clock of the server, to date a reading by: the browser's is not the server's. OffsetsAt is when the offsets
		// that the lags and the speeds stand on were read (live; left out until a reading is there, OffsetsPending says so);
		// Refused counts the groups whose commits the broker refused.
		Now            int64 `json:"now,omitempty"`
		OffsetsAt      int64 `json:"offsets_at,omitempty"`
		OffsetsPending bool  `json:"offsets_pending,omitempty"`
		Refused        int   `json:"refused,omitempty"`
		// LeadersCut: at a date, the leaders that the filters host and net lean on were read from a cut list of events.
		LeadersCut bool `json:"leaders_cut,omitempty"`
		api.Page[groupOut]
		Counts groupCounts `json:"counts"`
	}{v.At, v.Live, nowIfLive(c, v), offsetsAt, offsetsPending, refused, rows.leadersCut, page, counts})
}

// verdicts gives the verdict of every group of a view: live from the reading as it is now, at a date from what
// the history holds (nothing judges a group stuck or hot there, the commits are not kept: the notes say it).
func (c *Cluster) verdicts(v *view, in diag.Input) map[string]diag.Verdict {
	now := v.At
	if v.Live {
		now = c.clk.Now().UnixMilli()
	}
	return diag.Verdicts(in, now)
}

// reprocessMessages is the window of reprocessing of a group, 0 when it is not known.
func reprocessMessages(o *groupOut) int64 {
	if o.Reprocess == nil {
		return 0
	}
	return o.Reprocess.Messages
}
