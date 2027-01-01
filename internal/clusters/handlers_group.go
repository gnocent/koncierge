package clusters

import (
	"cmp"
	"context"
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

// positionOut is a group's position on one partition.
type positionOut struct {
	Topic     string   `json:"topic"`
	Partition int32    `json:"partition"`
	Commit    *int64   `json:"commit,omitempty"`
	End       *int64   `json:"end,omitempty"`
	Lag       *int64   `json:"lag,omitempty"`
	Rate      *float64 `json:"rate,omitempty"`
	// Produced is the rate at which the partition is written (msg/s), live and measured; left out otherwise.
	Produced *float64 `json:"produced,omitempty"`
	Member   string   `json:"member,omitempty"`
	// Behind is the estimated age (ms) of the oldest message not read, 0 when nothing waits; null when it is not dated (and in
	// a view at a date).
	Behind *int64 `json:"behind"`
	// BehindOpen says that Behind is a lower bound: the series of the ends do not reach back to the message and the list has no older age either.
	BehindOpen bool `json:"behind_open,omitempty"`
	// Lost is how many messages of Lag the retention deleted before they were read (diag.LostBefore). On the page of a group
	// and live only; left out without the lag or the start of the log: unknown, not 0.
	Lost *int64 `json:"lost,omitempty"`
	// Leader is the broker that leads the partition (the way from the logical side to the physical one); left out when it has none online.
	Leader *int32 `json:"leader,omitempty"`
	// StartOffset and Members: for a share group, which has no commit, where the broker holds the
	// start of its share (approximate: it stays behind the acknowledgements) and how many of its
	// members hold the partition. Members is 0 when none does, so it is left out only for the others.
	StartOffset *int64 `json:"start_offset,omitempty"`
	Members     *int   `json:"members,omitempty"`
	// lagUnreadable: the broker did not give the lag of this partition of a share group.
	lagUnreadable bool
	// LastAdvance is when a commit last moved the position forward, Unix ms, as the stream of
	// __consumer_offsets saw it: left out without the stream, and for a partition it saw no advance
	// of since it began to watch.
	LastAdvance *int64 `json:"last_advance,omitempty"`
	// StalledSince is, on the crossing of a group and a topic, the date from which the group has not moved this
	// position though it lags (Unix ms, live, from the advances the stream saw): the verdict designates the oldest.
	StalledSince *int64 `json:"stalled_since,omitempty"`
	// BeyondEnd is how many offsets the commit stands past the end of the log, when the reading and the
	// one before both say so (collector.Snapshot.BeyondEnd); left out otherwise, and in a view at a date.
	// Lag is 0 then.
	BeyondEnd int64 `json:"beyond_end,omitempty"`
	// Trend and NetRate, on the crossing asked with from and to: the slope of the lag over that period ("rising", "stable" or
	// "falling") and the net speed (produced less read, msg/s; positive when the lag rises). Left out when a speed is not measured.
	Trend   string   `json:"trend,omitempty"`
	NetRate *float64 `json:"net_rate,omitempty"`
	// RetentionLeftMs is the time the retention of the topic leaves before it deletes the message this position is about to
	// read: the retention less the estimated age of that message (as for the group's retention_left), 0 when it is
	// reached. Live only; left out when the position has nothing waiting, when the topic keeps its messages for ever or by
	// compaction, or when the age of the message is not known yet.
	RetentionLeftMs *int64 `json:"retention_left_ms,omitempty"`
	// RetentionLeftOpen says that the message is older than anything remembered of the ends: its age is a lower bound, so
	// RetentionLeftMs is a most (it can be less), as `open` of the summary's retention_left.
	RetentionLeftOpen bool `json:"retention_left_open,omitempty"`
	// RetentionBytesToo says that the topic also keeps a retention in bytes, which can delete before this one: the time is by
	// time alone (as bytes_too of the summary).
	RetentionBytesToo bool `json:"retention_bytes_too,omitempty"`
	// past marks a position of a view at a date: a speed it lacks was not measured (withPastReads).
	past bool
}

func (h *handlers) group(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	g, lost := c.groupOrLost(r.Context(), v, r.PathValue("name"))
	if g == nil {
		h.s.Fail(w, r, api.NotFound("unknown group"))
		return
	}
	limit, err := api.IntParam(r, "limit", defaultPositions, 1, maxPositions)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	offset, err := api.IntParam(r, "offset", 0, 0, 1<<30)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var snap *collector.Snapshot
	if v.Live {
		snap = &v.Snapshot
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The pairs of this group are calculated before the verdict, which reads their deadline; the others are what the cycle held.
	c.projectRetentionOf(r.Context(), v, in.Lags, func(l *diag.GroupLag) bool { return l.Group == g.Name })
	var pairs []diag.GroupLag
	for _, l := range in.Lags {
		if l.Group == g.Name {
			pairs = append(pairs, l)
		}
	}
	summary := summarizeGroup(g, snap, pairs)
	summary.Team, summary.Judgement = h.reg.teamsNow().Group(g.Name), in.JudgementOf(g)
	if summary.Critical, err = h.isCritical(r, c.Cfg.ID, store.CriticalGroup, g.Name); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if rb, ok := in.RebalancesOf(g.Name); ok {
		summary.Rebalances = &rb
	}
	if v.Live {
		summary.Reprocess, summary.ReprocessReason = reprocessOfGroup(c.coll.ReprocessReader(), g)
	}
	verdict := c.verdicts(v, in)[g.Name]
	// Live only, and for this group alone: the corridor knows the pace of its reading, which the count by age of the proof does not.
	if v.Live && slices.ContainsFunc(verdict.Proofs, func(p diag.Proof) bool { return p.Code == "retention_close" }) {
		if _, next, ok := c.retentionOutlook(r.Context(), v, g.Name); ok {
			verdict = diag.AlignRetention(verdict, next, diag.GroupReads(g, in.Manual), c.clk.Now().UnixMilli())
		}
	}
	summary.Verdict = &verdict
	lv, err := c.levelsOf(r.Context(), v, in, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	summary.Level = levelOfGroup(lv, g.Name)
	summary.Usual = c.usualFor(v).group(g.Name)
	if v.Live && api.BoolParam(r, "seen", false) {
		summary.Activity = c.groupActivity(g.Name)
	}
	if cu := diag.GroupCatchUp(in, g.Name); cu != nil {
		summary.withCatchUp(cu)
	}
	summary.Class, summary.Nature = lagClassOf(summary.CatchUp, diag.GroupStates(in)[g.Name]), natureOf(g, c.connectSinkGroups())
	var rows []diag.GroupLag
	if v.Live {
		for _, l := range in.Lags {
			if l.Group == g.Name {
				rows = append(rows, l)
			}
		}
		summary.RetentionLeft = diag.RetentionLeft(rows)
		summary.Behind = worstBehindOf(rows)
		summary.Lost = lostOf(rows)
		summary.LagContext = lagContextOf(c.usualFor(v), &summary)
		if o := v.Snapshot.Offsets; o == nil || o.GroupErrors[g.Name] == "" {
			summary.addBytes(rows, in.Means)
		}
	}
	all := h.positionsOf(r.Context(), c, v, g, ownerOf(g), "")
	withLeaders(v.Topology, all)
	if v.Live && v.Snapshot.Offsets != nil {
		o := v.Snapshot.Offsets
		withRetentionLeft(all, rows, func(topic string) map[int32]collector.Bracket { return c.commitDatesOf(g.Name, topic) }, o.At)
		withLost(all, o.Start)
	}
	written := v.partitionRate()
	if !v.Live {
		if written, err = h.withPastReads(r.Context(), c, v, g, all, &summary); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if len(g.Members) > 0 { // the age of the page is read by partition: its pill never contradicts it
			l := summary.Level.WithAge(summary.Behind)
			summary.Level = &l
		}
	}
	withProduced(all, written)
	axes := concentrationOf(g, v.Topology, all)
	byTopic := sumByTopic(all)
	if g.Type == "share" && summary.Lag == nil && summary.LagUnreadable == "" {
		// No reading of it, at a date or not yet: the series say the lag of each topic, like the list.
		if by := summary.addSeries(g.Name, in.Lags); len(all) == 0 {
			byTopic = by
		}
	}
	families := model.NewFamilies(c.Cfg.Families)
	for i := range byTopic {
		byTopic[i].Family = families.Topic(byTopic[i].Topic)
		if m, ok := in.Means[byTopic[i].Topic]; ok && v.Live {
			byTopic[i].MeanSize = &m
		}
	}
	if v.Live {
		if a, ok := in.Activity[g.Name]; ok {
			summary.Stalled, summary.StalledTotal = a.Stalled, a.StalledTotal
			summary.Blocked = blockedCrossings(g, all, in)
		}
		if advances := c.coll.PartitionAdvances(g.Name); advances != nil {
			for i := range all {
				if at, ok := advances[source.PartitionRef{Topic: all[i].Topic, Partition: all[i].Partition}]; ok {
					all[i].LastAdvance = &at
				}
			}
		}
	}
	if v.Live {
		g = withToGiveUp(g, c.coll.ToGiveUp(g.Name))
	}
	// Whether the group is a Kafka Streams application, by the deduction of the route of the applications: the
	// page asks for its topology only then, and no longer asks about every group to be told 404.
	app := c.streamsAppIn(r.Context(), v, in, g)
	streamsApp := app != nil
	var need *diag.GroupMembersNeed
	if v.Live {
		need = in.MembersNeedOf(g, streamsTasks(app))
	}
	// The session timeout that each member declared, when the stream of __consumer_offsets gives it (live, classic groups).
	var sessions map[string]int32
	if v.Live {
		sessions = c.coll.SessionTimeouts(g.Name)
	}
	roles, err := c.rolesOf(r.Context(), v, g)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	balance := diag.MemberBalance(g, written)
	diag.AddMemberLags(&balance, g, readOf(all))
	suite := groupSuite{Brokers: groupBrokersOf(v.Topology, all)}
	if v.Live {
		suite.StaticGone, suite.StaticReason = c.staticGoneOf(g, all, func() int64 {
			if summary.Reprocess == nil {
				return 0
			}
			return summary.Reprocess.EveryMs
		})
		suite.Eager = c.eagerOrNone(r.Context(), g)
		suite.Clients = c.clientsOf(g.Name)
	}
	var readAt int64
	if !v.Live {
		readAt = v.Topology.At
	}
	// Readings bound its delay live only: the bounds come from what the
	// collection remembers of the ends.
	api.WriteJSON(w, http.StatusOK, struct {
		At      int64         `json:"at"`
		Live    bool          `json:"live"`
		Summary groupOut      `json:"summary"`
		Group   *source.Group `json:"group"`
		// Lagging gives, by member id, the date (ms) of the first capture that saw the member behind the epoch of its group or
		// holding what is no longer in its target; live only, left out when no member is. It stays out of Group, which is the
		// shared topology.
		Lagging        map[string]int64  `json:"lagging,omitempty"`
		Positions      []positionOut     `json:"positions"`
		PositionsTotal int               `json:"positions_total"`
		Topics         []topicPositions  `json:"topics"`
		Readings       []diag.GroupTopic `json:"readings"`
		StreamsApp     bool              `json:"streams_app,omitempty"`
		// MembersNeed is how many members the group needs to read what is written, bounded by the members that can work; live only.
		MembersNeed     *diag.GroupMembersNeed `json:"members_need,omitempty"`
		SessionTimeouts map[string]int32       `json:"session_timeouts,omitempty"`
		// Roles are the coordinator (a broker) and the leader (a member); Balance how evenly the load is shared between the members;
		// Timeouts the delays that each member declared, live, classic protocol.
		Roles   rolesOut     `json:"roles"`
		Balance diag.Balance `json:"balance"`
		// Axes is where the lag of the group sits, by machine, rack, subnet, broker and topic, on all the positions (not the page).
		Axes     *diag.Concentration       `json:"axes,omitempty"`
		Timeouts map[string]memberTimeouts `json:"timeouts,omitempty"`
		// OffsetsAt is when the offsets the figures stand on were read (live): the hour a catch-up ends at counts from it.
		OffsetsAt int64 `json:"offsets_at,omitempty"`
		// CoordLost is set when the group is not listed because its coordinator is not reached: the page holds what is known of it.
		CoordLost *coordLostOut `json:"coord_lost,omitempty"`
		// ReadAt is the date of the capture a past view stands on (the date asked says only that it is not older); EveryMs is how often
		// the cluster is read, live or not: the screen of a rebalance tells from them whether a reading after its end is still to come.
		ReadAt  int64 `json:"read_at,omitempty"`
		EveryMs int64 `json:"every_ms,omitempty"`
		groupSuite
	}{v.At, v.Live, summary, g, laggingOf(v, in, g.Name), pageOfPositions(all, strings.ToLower(r.URL.Query().Get("q")), limit, offset),
		len(all), byTopic, diag.GroupTopics(in, g.Name), streamsApp, need, sessions, roles, balance, axes, c.timeoutsOf(v, g.Name), offsetsAtOf(v), lost, readAt, c.seenEvery(), suite})
}

// readOf gives what the positions of a group say of a partition; nothing for one without a position.
func readOf(positions []positionOut) func(topic string, p int32) diag.PartitionRead {
	by := make(map[string]diag.PartitionRead, len(positions))
	for _, po := range positions {
		by[source.PartitionKey(po.Topic, po.Partition)] = diag.PartitionRead{Read: po.Rate, Lag: po.Lag, BehindMs: po.Behind}
	}
	return func(topic string, p int32) diag.PartitionRead { return by[source.PartitionKey(topic, p)] }
}

// withLost says for each position with a lag how many of its messages are gone, when the start of its log was read.
func withLost(positions []positionOut, starts map[string]map[int32]int64) {
	for i := range positions {
		po := &positions[i]
		start, ok := starts[po.Topic][po.Partition]
		if !ok || po.Lag == nil || po.Commit == nil || po.End == nil {
			continue
		}
		n := diag.LostBefore(start, *po.Commit, *po.End)
		po.Lost = &n
	}
}

// lostOf sums the messages lost over the pairs of a group; nil when there is none or one of them is not known.
func lostOf(rows []diag.GroupLag) *int64 {
	var sum int64
	for _, l := range rows {
		if !l.LostKnown {
			return nil
		}
		sum += l.LostMessages
	}
	if len(rows) == 0 {
		return nil
	}
	return &sum
}

// withToGiveUp gives g with, for each member behind whose last stable assignment the collection saw, what it must still give
// up; g is the shared topology and is not changed (a copy when there is something to say).
func withToGiveUp(g *source.Group, giveUp map[string]map[string][]int32) *source.Group {
	if len(giveUp) == 0 {
		return g
	}
	out := *g
	out.Members = slices.Clone(g.Members)
	for i := range out.Members {
		if list, ok := giveUp[out.Members[i].ID]; ok {
			out.Members[i].ToGiveUp = &list
		}
	}
	return &out
}

// laggingOf gives the members of a group that are behind, with their dates; nil in a view at a date.
func laggingOf(v *view, in diag.Input, group string) map[string]int64 {
	if !v.Live {
		return nil
	}
	return in.Rebalancing[group].Lagging
}

// coordLostOut is what is known of a group that is not listed because its coordinator is not reached: since when (Unix ms),
// why (diag.CoordNoLeader or diag.CoordAside) and the broker that coordinated it at the last reading that listed it.
type coordLostOut struct {
	Since  int64  `json:"since"`
	Cause  string `json:"cause"`
	Broker *int32 `json:"broker,omitempty"`
}

// A group of MirrorMaker or Connect may hold a position on tens of thousands of
// partitions: the answer carries one page of them, the most behind.
const (
	defaultPositions = 2000
	maxPositions     = 5000
)

// topicPositions sums the positions of a group on one topic: how many, their
// lag, and what the group reads of them in msg/s when any is known.
type topicPositions struct {
	Topic string `json:"topic"`
	// Family is that of the topic, as the rules of the cluster name it.
	Family     string   `json:"family"`
	Partitions int      `json:"partitions"`
	Lag        int64    `json:"lag"`
	Rate       *float64 `json:"rate,omitempty"`
	// MeanSize is the mean size of a message of the topic, live only: for the bytes beside the rates of its partitions.
	MeanSize *int64 `json:"mean_size,omitempty"`
	// LagUnreadable: the lag of a partition of a share group on this topic was not read, so Lag
	// is that of the others.
	LagUnreadable bool `json:"lag_unreadable,omitempty"`
	// Behind is the age (ms) of the oldest message of a share group on the topic, in a view with no
	// reading of its partitions (addSeries); left out when not kept.
	Behind *int64 `json:"behind,omitempty"`
}

// sumByTopic sums positions, sorted by topic as positionsOf gives them, one
// line per topic: the whole group, whatever the page of positions.
func sumByTopic(positions []positionOut) []topicPositions {
	out := []topicPositions{}
	for _, po := range positions {
		if n := len(out); n == 0 || out[n-1].Topic != po.Topic {
			out = append(out, topicPositions{Topic: po.Topic})
		}
		sum := &out[len(out)-1]
		sum.Partitions++
		sum.LagUnreadable = sum.LagUnreadable || po.lagUnreadable
		if po.Lag != nil {
			sum.Lag += *po.Lag
		}
		if po.Rate != nil {
			rate := *po.Rate
			if sum.Rate != nil {
				rate += *sum.Rate
			}
			sum.Rate = &rate
		}
	}
	return out
}

// pageOfPositions selects the limit positions the most behind from offset, among
// those of the topics whose name holds q (lower case), by lag, then topic, then
// partition; those without a lag come last. The page keeps the order of
// positionsOf, by topic then partition.
func pageOfPositions(all []positionOut, q string, limit, offset int) []positionOut {
	var rows []positionOut
	if q == "" {
		rows = slices.Clone(all)
	} else {
		for _, po := range all {
			if strings.Contains(strings.ToLower(po.Topic), q) {
				rows = append(rows, po)
			}
		}
	}
	lag := func(po positionOut) int64 {
		if po.Lag == nil {
			return -1
		}
		return *po.Lag
	}
	slices.SortFunc(rows, func(a, b positionOut) int {
		return cmp.Or(cmp.Compare(lag(b), lag(a)), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	if offset >= len(rows) {
		return nil
	}
	rows = rows[offset:min(len(rows), offset+limit)]
	slices.SortFunc(rows, func(a, b positionOut) int {
		return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	return rows
}

// ownerOf maps each partition a member of the group holds to that member.
func ownerOf(g *source.Group) map[string]string {
	owner := map[string]string{}
	for _, m := range g.Members {
		for topic, parts := range m.Assigned {
			for _, p := range parts {
				owner[source.PartitionKey(topic, p)] = m.ID
			}
		}
	}
	return owner
}

// positionsOf reads where a group stands, on one topic when only names it:
// live from the latest reading, at a date from the stored series. A partition
// without a commit is left out.
func (h *handlers) positionsOf(ctx context.Context, c *Cluster, v *view, g *source.Group, owner map[string]string, only string) []positionOut {
	var positions []positionOut
	if g.Type == "share" {
		positions = sharePositions(v, g, only)
	} else if v.Live && v.Snapshot.Offsets != nil {
		snap := &v.Snapshot
		for topic, parts := range snap.Offsets.Commits[g.Name] {
			if only != "" && topic != only {
				continue
			}
			for p, commit := range parts {
				po := positionOut{Topic: topic, Partition: p, Member: owner[source.PartitionKey(topic, p)]}
				cv := commit
				po.Commit = &cv
				if e, ok := snap.Offsets.End[topic][p]; ok {
					ev := e
					po.End = &ev
					if l, ok := snap.Lag(g.Name, topic, p); ok {
						po.Lag = &l
					}
				}
				if rt, ok := snap.ConsumeRate(g.Name, topic, p); ok {
					po.Rate = &rt
				}
				if n, ok := snap.BeyondEnd(g.Name, topic, p); ok {
					po.BeyondEnd = n
				}
				positions = append(positions, po)
			}
		}
	} else if !v.Live {
		// Past: the stored positions on every topic the group read, members
		// or not.
		topics := []string{only}
		if only == "" {
			topics = h.topicsOfGroup(ctx, c, g.Name, v.At, owner)
		}
		// The commits of every partition at once, then the ends of those it
		// has a commit on.
		var commitKeys []string
		for _, topic := range topics {
			if tp := v.Topology.Topic(topic); tp != nil {
				for _, p := range tp.Partitions {
					commitKeys = append(commitKeys, source.CommitKey(g.Name, topic, p.ID))
				}
			}
		}
		commits := h.pastValues(ctx, c, collector.KindCommit, commitKeys, v.At)
		var endKeys []string
		for _, topic := range topics {
			if tp := v.Topology.Topic(topic); tp != nil {
				for _, p := range tp.Partitions {
					if _, ok := commits[source.CommitKey(g.Name, topic, p.ID)]; ok {
						endKeys = append(endKeys, source.PartitionKey(topic, p.ID))
					}
				}
			}
		}
		ends := h.pastValues(ctx, c, collector.KindEnd, endKeys, v.At)
		for _, topic := range topics {
			tp := v.Topology.Topic(topic)
			if tp == nil {
				continue
			}
			for _, p := range tp.Partitions {
				cv, ok := commits[source.CommitKey(g.Name, topic, p.ID)]
				if !ok {
					continue
				}
				key := source.PartitionKey(topic, p.ID)
				po := positionOut{Topic: topic, Partition: p.ID, Member: owner[key], Commit: &cv}
				if ev, ok := ends[key]; ok {
					po.End = &ev
					if ev >= cv {
						l := ev - cv
						po.Lag = &l
					}
				}
				positions = append(positions, po)
			}
		}
	}
	sort.Slice(positions, func(i, j int) bool {
		if positions[i].Topic != positions[j].Topic {
			return positions[i].Topic < positions[j].Topic
		}
		return positions[i].Partition < positions[j].Partition
	})
	return positions
}

// holderOut is a member of a group with the partitions it holds of a topic.
type holderOut struct {
	ID         string  `json:"id"`
	ClientID   string  `json:"client_id"`
	ClientHost string  `json:"client_host"`
	Partitions []int32 `json:"partitions"`
}

// crossing is the reading of one topic by one group: what is produced into it
// and what the group reads of it, where the group stands on each partition
// against the end of the log, and which members hold its partitions.
func (h *handlers) crossing(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	g := v.Topology.Group(r.PathValue("name"))
	if g == nil {
		h.s.Fail(w, r, api.NotFound("unknown group"))
		return
	}
	tp := v.Topology.Topic(r.PathValue("topic"))
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	in, err := c.input(r.Context(), v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	owner := ownerOf(g)
	held := map[int32]positionOut{}
	for _, po := range h.positionsOf(r.Context(), c, v, g, owner, tp.Name) {
		held[po.Partition] = po
	}
	// Every partition, with or without a commit, against the end of its log.
	live := v.Live && v.Snapshot.Offsets != nil
	var ends map[string]int64
	if !live {
		var missing []string
		for _, p := range tp.Partitions {
			if _, ok := held[p.ID]; !ok {
				missing = append(missing, source.PartitionKey(tp.Name, p.ID))
			}
		}
		ends = h.pastValues(r.Context(), c, collector.KindEnd, missing, v.At)
	}
	positions := make([]positionOut, 0, len(tp.Partitions))
	for _, p := range tp.Partitions {
		po, ok := held[p.ID]
		if !ok {
			key := source.PartitionKey(tp.Name, p.ID)
			po = positionOut{Topic: tp.Name, Partition: p.ID, Member: owner[key]}
			if live {
				if e, ok := v.Snapshot.Offsets.End[tp.Name][p.ID]; ok {
					po.End = &e
				}
			} else if e, ok := ends[key]; ok {
				po.End = &e
			}
		}
		positions = append(positions, po)
	}
	if live {
		var rows []diag.GroupLag
		for _, l := range in.Lags {
			if l.Group == g.Name {
				rows = append(rows, l)
			}
		}
		o := v.Snapshot.Offsets
		withRetentionLeft(positions, rows, func(topic string) map[int32]collector.Bracket { return c.commitDatesOf(g.Name, topic) }, o.At)
	}
	win, ok := h.crossingTrend(w, r, c, v, g, tp, in, positions)
	if !ok {
		return
	}
	holders := []holderOut{}
	for _, m := range g.Members {
		if parts := m.Assigned[tp.Name]; len(parts) > 0 {
			sorted := slices.Sorted(slices.Values(parts))
			holders = append(holders, holderOut{ID: m.ID, ClientID: m.ClientID, ClientHost: m.ClientHost, Partitions: sorted})
		}
	}
	var produced *float64
	if rate, ok := in.Rates[tp.Name]; ok {
		produced = &rate
	}
	var reading *diag.GroupTopic
	for _, gt := range diag.GroupTopics(in, g.Name) {
		if gt.Topic == tp.Name {
			reading = &gt
			break
		}
	}
	// The verdict: which partition does not move, or what was checked and set aside. Live only, from what the collection holds.
	var verdict *crossingVerdict
	if v.Live {
		act, known := in.Activity[g.Name]
		reb, rebKnown := in.RebalancesOf(g.Name)
		verdict = crossingVerdictOf(tp.Name, positions, act, known, diag.GroupReads(g, in.Manual), reb, rebKnown, g.Members...)
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At        int64            `json:"at"`
		Live      bool             `json:"live"`
		Group     string           `json:"group"`
		State     string           `json:"state"`
		Members   int              `json:"members"`
		Topic     string           `json:"topic"`
		Produced  *float64         `json:"produced,omitempty"`
		Reading   *diag.GroupTopic `json:"reading,omitempty"`
		Positions []positionOut    `json:"positions"`
		Holders   []holderOut      `json:"holders"`
		Verdict   *crossingVerdict `json:"verdict,omitempty"`
		// Team and Subjects are what the trail under the verdict says: who is told, and the subjects of the registry tied to the topic.
		Team     *crossingTeam `json:"team,omitempty"`
		Subjects []string      `json:"subjects"`
		// TrendWindow is what the trend of the positions rests on, when from and to were asked.
		TrendWindow *trendWindow `json:"trend_window,omitempty"`
		diag.Judgement
	}{v.At, v.Live, g.Name, g.State, len(g.Members), tp.Name, produced, reading, positions, holders, verdict, h.reg.crossingTeam(g.Name, tp.Name), c.subjectsOfTopic(tp.Name), win, in.JudgementOf(g)})
}

// topicsOfGroup lists the topics a group read around a date: those its
// members were assigned, those of its stored aggregates of that day, and
// those of the latest reading (the aggregates in progress are not stored yet).
func (h *handlers) topicsOfGroup(ctx context.Context, c *Cluster, group string, atMs int64, owner map[string]string) []string {
	var out []string
	for k := range owner {
		if topic, _, ok := splitKey(k); ok {
			out = append(out, topic)
		}
	}
	if keys, err := c.hist.SeriesKeys(ctx, collector.KindGroupLag, atMs/1000-86400, atMs/1000, collector.StepAgg); err == nil {
		for _, k := range keys {
			// A group ID may hold "|", a topic name cannot: the last one splits.
			if i := strings.LastIndexByte(k, '|'); i >= 0 && k[:i] == group {
				out = append(out, k[i+1:])
			}
		}
	}
	// A group that has just begun has no stored series yet: the buffers of the commits say its topics. Never
	// the last reading of the offsets, which is of what answers now (a partial one, or another cluster).
	out = append(out, c.coll.BufferedCommitTopics(group, collector.StepCoarse)...)
	if atMs/1000 >= h.reg.clk.Now().Add(-c.Cfg.Retention.Fine).Unix() {
		out = append(out, c.coll.BufferedCommitTopics(group, collector.StepFine)...)
	}
	return uniq(out)
}

// withLeaders tells, on each position, the broker that leads its partition.
func withLeaders(t *source.Topology, positions []positionOut) {
	type key struct {
		topic string
		p     int32
	}
	led := map[key]int32{}
	for _, po := range positions {
		if _, done := led[key{po.Topic, -1}]; done {
			continue
		}
		led[key{po.Topic, -1}] = -1
		if tp := t.Topic(po.Topic); tp != nil {
			for _, p := range tp.Partitions {
				if p.Leader >= 0 {
					led[key{po.Topic, p.ID}] = p.Leader
				}
			}
		}
	}
	for i := range positions {
		if l, ok := led[key{positions[i].Topic, positions[i].Partition}]; ok {
			positions[i].Leader = &l
		}
	}
}

// reprocessOfGroup gives the window of reprocessing of a group: none when it has no member (it reads nothing, whatever it
// validated before).
func reprocessOfGroup(read func(string) (*collector.Reprocess, string), g *source.Group) (*collector.Reprocess, string) {
	w, why := read(g.Name)
	if w != nil && len(g.Members) == 0 {
		return nil, collector.ReprocessIdle
	}
	return w, why
}

// groupOrLost looks a group up as the page of the group does: in the topology of the view, or, live, among the groups whose
// coordinator is not reached any more (not listed, so described as unknown, with the date and cause of the loss).
func (c *Cluster) groupOrLost(ctx context.Context, v *view, name string) (*source.Group, *coordLostOut) {
	if g := v.Topology.Group(name); g != nil || !v.Live {
		return g, nil
	}
	in, err := c.input(ctx, v)
	if err != nil {
		return nil, nil
	}
	var g *source.Group
	var lost *coordLostOut
	for _, l := range in.CoordLost {
		if l.Group == name {
			g = &source.Group{Name: l.Group, State: "Unknown", Coordinator: l.Broker, Undescribed: true}
			lost = &coordLostOut{Since: l.Since, Cause: l.Cause}
			if l.Broker >= 0 {
				b := l.Broker
				lost.Broker = &b
			}
		}
	}
	return g, lost
}

// lagOfRows is the lag of a group: the sum of the lag of its topics, as the diagnosis holds them (the flow and the alerts read
// the same), where an end that did not answer keeps its last one.
func lagMaxOfRows(rows []diag.GroupLag) int64 {
	var top int64
	for _, r := range rows {
		top = max(top, r.LagMax)
	}
	return top
}

func lagOfRows(rows []diag.GroupLag) int64 {
	var sum int64
	for _, r := range rows {
		sum += r.Lag
	}
	return sum
}

// worstBehindOf is the delay of the group on its worst topic, as the group_behind series merges it: nil when none is dated.
func worstBehindOf(rows []diag.GroupLag) *diag.Behind {
	var w *diag.Behind
	for _, r := range rows {
		if r.Behind == nil {
			continue
		}
		if w == nil {
			w = &diag.Behind{}
		}
		w.Lo, w.Hi, w.Est = max(w.Lo, r.Behind.Lo), max(w.Hi, r.Behind.Hi), max(w.Est, r.Behind.Est)
		w.Open = w.Open || r.Behind.Open
	}
	return w
}

// withRetentionLeft gives each dated position the age of the message it is about to read (dates, at the reading read, Unix
// ms) and, to one with messages waiting, the time its topic's retention leaves before it deletes that message: retention
// less that age; an open bracket makes the age a lower bound, flagged. rows say the retention of each topic; a topic without
// one (kept for ever, or compacted alone) gives no such time, and a position whose message is not dated yet gives nothing.
func withRetentionLeft(positions []positionOut, rows []diag.GroupLag, dates func(topic string) map[int32]collector.Bracket, read int64) {
	retention, bytesToo := map[string]int64{}, map[string]bool{}
	for _, r := range rows {
		if r.Retention > 0 {
			retention[r.Topic], bytesToo[r.Topic] = r.Retention, r.BytesToo
		}
	}
	byTopic := map[string]map[int32]collector.Bracket{}
	for i := range positions {
		po := &positions[i]
		if po.Lag == nil {
			continue
		}
		d, seen := byTopic[po.Topic]
		if !seen {
			d = dates(po.Topic)
			byTopic[po.Topic] = d
		}
		b, ok := d[po.Partition]
		if !ok {
			continue
		}
		age := max(read-b.At, 0)
		if *po.Lag == 0 {
			age = 0
			po.Behind = &age
			continue
		}
		// Dated in the last reading: an age of 0, which is not the unknown one of a position without a date.
		po.Behind, po.BehindOpen = &age, b.Open
		ret, ok := retention[po.Topic]
		if !ok {
			continue
		}
		left := max(ret-age, 0)
		po.RetentionLeftMs, po.RetentionLeftOpen, po.RetentionBytesToo = &left, b.Open, bytesToo[po.Topic]
	}
}
