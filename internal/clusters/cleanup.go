package clusters

import (
	"cmp"
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/cleanup"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// offsetsRetentionKey is the broker setting after which Kafka erases by itself the offsets of an empty group.
const offsetsRetentionKey = "offsets.retention.minutes"

func registerCleanup(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/cleanup", api.Reader, h.cleanup)
}

// cleanup serves the topics and the consumer groups that no longer serve (internal/cleanup), from the collection alone.
func (h *handlers) cleanup(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	days, err := api.IntParam(r, "idle_days", cleanup.DefaultIdleDays, 1, 365)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	rep, known, err := c.cleanupReport(r.Context(), h.s.Store(), days)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !known {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	api.WriteJSON(w, http.StatusOK, rep)
}

// cleanupReport finds the candidates of the latest reading. known is false before the first reading of the topology.
// Nothing is asked of the cluster: the positions, the sizes and the last dates are those the collection holds; st gives
// the marks and the replays.
func (c *Cluster) cleanupReport(ctx context.Context, st *store.Store, idleDays int) (cleanup.Report, bool, error) {
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return cleanup.Report{}, false, nil
	}
	in, err := c.cleanupInput(ctx, snap)
	if err != nil {
		return cleanup.Report{}, true, err
	}
	c.storeUses(ctx, st, &in)
	c.aclInput(ctx, &in)
	return cleanup.Find(in, cleanup.Options{IdleDays: idleDays}), true, nil
}

// cleanupInput gathers what cleanup.Find reads. What the collection does not know is left unknown (KeptKnown false,
// Open true), which cleanup never judges.
func (c *Cluster) cleanupInput(ctx context.Context, snap collector.Snapshot) (cleanup.Input, error) {
	topo, off := snap.Topology, snap.Offsets
	// The figures are judged at the time of the reading they come from, the oldest of the two: a collection that stopped,
	// or a cluster that does not answer, must not turn the time that passes into idle topics.
	at := topo.At
	if off != nil && off.At > 0 && (at <= 0 || off.At < at) {
		at = off.At
	}
	if at <= 0 {
		at = c.clk.Now().UnixMilli()
	}
	in := cleanup.Input{Now: time.UnixMilli(at), OffsetsRetentionMinutes: collectedOffsetsRetention(topo), GroupsIncomplete: topo.GroupsIncomplete}
	if at := c.coll.ObservedSince(); at > 0 {
		in.ObservedSince = time.UnixMilli(at)
	}
	in.GapsUnread = c.hist == nil
	if c.hist != nil {
		gaps, ok := c.streamsCollectionGaps(ctx, 0, c.clk.Now().UnixMilli())
		in.GapsUnread = !ok
		for _, g := range gaps {
			in.Gaps = append(in.Gaps, [2]time.Time{time.UnixMilli(g[0]), time.UnixMilli(g[1])})
		}
	}
	// The same reading of the groups as the diagnosis, for who reads each topic.
	v := &view{Live: true, At: topo.At, Topology: topo, Snapshot: snap}
	a := c.coll.Live()
	din := diag.Input{Topology: topo, Lags: withoutIdleRates(a.Lags, topo, a.Manual, true), Ends: a.Ends, ShareUnreadable: a.ShareUnreadable}
	din.ShareNotRead = shareNotRead(v, din.Lags)
	readers, readersKnown := cleanupReaders(din, off)
	families := model.NewFamilies(c.Cfg.Families)

	var writes map[string]lastWrite
	if off != nil {
		if w, err := c.topicWrites(ctx, topo, off); err == nil {
			writes = w
		} else {
			c.log.Warn("cleanup: the last writes could not be read", "cluster", c.Cfg.ID, "err", err)
		}
	}
	sizes := diag.TopicSizes(topo)
	declared := c.declaredTopics()
	created, firstCapture := c.topicsFirstSeen(ctx)
	names := make([]string, len(topo.Topics))
	for i := range topo.Topics {
		names[i] = topo.Topics[i].Name
	}
	topicUses, groupUses, usesUnknown := c.connectorUses(names)
	in.UsesUnknown = usesUnknown
	groupNames := make([]string, len(topo.Groups))
	for i := range topo.Groups {
		groupNames[i] = topo.Groups[i].Name
	}
	for name, uses := range c.checkpointUses(groupNames) {
		groupUses[name] = append(groupUses[name], uses...)
	}
	in.TopicFamily = families.Topic
	in.Topics = make([]cleanup.Topic, 0, len(topo.Topics))
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		t := cleanup.Topic{
			Name:       tp.Name,
			User:       declared.natureOf(tp) == NatureUser,
			Partitions: len(tp.Partitions),
			// A size that is short of a replica, or kept from before a silence, is not told.
			BytesKnown: topo.ReplicaSizes != nil && sizes[tp.Name].State == diag.SizeWhole,
			// A policy not read, or one without delete, is never judged idle or empty.
			Compacted: tp.ConfigUnread || tp.CleanupPolicy == "" || !strings.Contains(tp.CleanupPolicy, "delete"),
			Bytes:     sizes[tp.Name].Bytes,
			Open:      true, // until a write date says otherwise

			Readers:      readers[tp.Name],
			ReadersKnown: readersKnown,
			PolicyUnread: tp.ConfigUnread || tp.CleanupPolicy == "",
			Uses:         topicUses[tp.Name],
			Family:       families.Topic(tp.Name),
		}
		if off != nil {
			if kept := messagesKept(tp, off); kept != nil {
				t.KeptKnown, t.Kept = true, *kept
			}
		}
		if w, ok := writes[tp.Name]; ok {
			// A write date that the collection could not settle is unknown, not "no write seen".
			t.Open, t.Never = w.Open || (w.At == 0 && !w.Never), w.Never
			if w.At > 0 && !w.Open {
				t.LastWrite = time.UnixMilli(w.At)
			}
		}
		// A creation the history recorded, else the topic was there at the first capture (it left no creation event).
		if ms := cmp.Or(created[tp.Name], firstCapture); ms > 0 {
			t.FirstSeen, t.SinceHistory = time.UnixMilli(ms), created[tp.Name] == 0
		}
		in.Topics = append(in.Topics, t)
	}

	in.Groups = make([]cleanup.Group, 0, len(topo.Groups))
	for i := range topo.Groups {
		g := &topo.Groups[i]
		cg := cleanup.Group{Name: g.Name, Members: len(g.Members), Judged: !g.Undescribed, Reads: diag.GroupReads(g, a.Manual), Uses: groupUses[g.Name], Family: families.Group(g.Name)}
		// A group that assigns its partitions itself and whose commits move is read, members or not.
		// A reading that missed a coordinator lists only some of the groups: none is judged.
		if topo.GroupsIncomplete || (len(g.Members) == 0 && diag.GroupReads(g, a.Manual)) {
			cg.Judged = false
		}
		if off != nil {
			for _, parts := range off.Commits[g.Name] {
				cg.Partitions += len(parts)
			}
		}
		if at, ok := c.coll.LastActivity(collector.ActivityGroup, g.Name, collector.ActivityMember); ok {
			cg.LastMember = time.UnixMilli(at)
		}
		if at, ok := c.coll.LastActivity(collector.ActivityGroup, g.Name, collector.ActivityCommit); ok {
			cg.LastCommit = time.UnixMilli(at)
		}
		in.Groups = append(in.Groups, cg)
	}
	return in, nil
}

// collectedOffsetsRetention is the retention of the offsets that the brokers declare in the collection, 0 when none says it.
func collectedOffsetsRetention(topo *source.Topology) int {
	for i := range topo.Brokers {
		if v, err := strconv.ParseInt(strings.TrimSpace(topo.Brokers[i].Config[offsetsRetentionKey]), 10, 64); err == nil && v > 0 {
			return int(v)
		}
	}
	return 0
}

// aclInput adds the ACLs that the collection follows and the deletions of topics that the history recorded; nothing is
// asked of the cluster. When either cannot be told, it says why and no ACL is judged.
func (c *Cluster) aclInput(ctx context.Context, in *cleanup.Input) {
	switch state := c.coll.ACLTracking().State; {
	case state != security.StateOK:
		in.ACLsUnread = string(cmp.Or(state, security.StatePending))
		return
	case c.coll.Health().ReadingIncomplete != nil:
		// A topic that the reading misses is not gone.
		in.ACLsUnread = aclsReadingIncomplete
		return
	}
	// A topic that the account cannot describe is not gone either.
	settings, _ := settingsOf(c.coll.Latest().Topology)
	if all := c.seesAllTopics(security.NewIndex(c.coll.ACLsHeld()), settings); all == nil || !*all {
		in.ACLsUnread = aclsTopicsUnseen
		return
	}
	deleted, ok := c.latestTopicEvents(ctx, store.EvTopicDeleted)
	if !ok {
		in.ACLsUnread = aclsHistoryUnread
		return
	}
	in.Deleted = make(map[string]time.Time, len(deleted))
	for name, ms := range deleted {
		in.Deleted[name] = time.UnixMilli(ms)
	}
	in.ACLs = c.coll.ACLsHeld()
}

// Why the ACLs are not judged, besides the states of their tracking.
const (
	aclsReadingIncomplete = "reading_incomplete"
	aclsHistoryUnread     = "history"
	aclsTopicsUnseen      = "topics_unseen"
)

// read at each call; to measure at scale.
// topicsFirstSeen gives, by topic, when the history recorded its creation (ms; the latest for a topic created again), and
// the date of the first capture of the history, which stands for the topics that were there from the start and left no
// creation event. Both are 0 or empty when the history says nothing: no topic is then said never written.
func (c *Cluster) topicsFirstSeen(ctx context.Context) (map[string]int64, int64) {
	if c.hist == nil {
		return nil, 0
	}
	first, err := c.hist.FirstCapture(ctx)
	if err != nil {
		first = 0
	}
	out, ok := c.latestTopicEvents(ctx, store.EvTopicCreated)
	if !ok {
		return nil, 0
	}
	return out, first
}

// latestTopicEvents gives, by topic, the latest date (ms) of the events of a type in the history; false when it cannot be read.
func (c *Cluster) latestTopicEvents(ctx context.Context, kind string) (map[string]int64, bool) {
	if c.hist == nil {
		return nil, false
	}
	out := map[string]int64{}
	var cur *store.EventCursor
	for {
		page, next, err := c.hist.Events(ctx, 0, c.clk.Now().UnixMilli(), []string{kind}, 1000, cur)
		if err != nil {
			c.log.Warn("cleanup: the events of the topics could not be read", "cluster", c.Cfg.ID, "type", kind, "err", err)
			return nil, false
		}
		for _, ev := range page {
			out[ev.Subject] = max(out[ev.Subject], ev.TsHi)
		}
		if next == nil || len(page) == 0 {
			return out, true
		}
		cur = next
	}
}
