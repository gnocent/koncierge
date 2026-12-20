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
	rep, known, err := c.cleanupReport(r.Context(), days)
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
// Nothing is asked of the cluster: the positions, the sizes and the last dates are those the collection holds.
func (c *Cluster) cleanupReport(ctx context.Context, idleDays int) (cleanup.Report, bool, error) {
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return cleanup.Report{}, false, nil
	}
	in, err := c.cleanupInput(ctx, snap)
	if err != nil {
		return cleanup.Report{}, true, err
	}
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
	// The same reading of the groups as the diagnosis, for the topics that nobody reads.
	v := &view{Live: true, At: topo.At, Topology: topo, Snapshot: snap}
	a := c.coll.Live()
	din := diag.Input{Topology: topo, Lags: withoutIdleRates(a.Lags, topo, a.Manual), Ends: a.Ends, ShareUnreadable: a.ShareUnreadable}
	din.ShareNotRead = shareNotRead(v, din.Lags)
	noReader := diag.NoReaderTopics(din)
	if topo.GroupsIncomplete {
		// A group that did not answer may be the one that reads: no topic is said unread.
		noReader = nil
	}

	var writes map[string]lastWrite
	if off != nil {
		if w, err := c.topicWrites(ctx, topo, off); err == nil {
			writes = w
		} else {
			c.log.Warn("cleanup: the last writes could not be read", "cluster", c.Cfg.ID, "err", err)
		}
	}
	stored := map[string]int64{}
	for _, s := range topo.ReplicaSizes {
		stored[s.Topic] += s.Size
	}
	declared := c.declaredTopics()
	created, firstCapture := c.topicsFirstSeen(ctx)
	// A broker that did not give its sizes (kept from before a silence) or a topic with a replica in a failed log directory
	// without size: the sum of the replicas is short, so the size is not told.
	silent := map[int32]bool{}
	for _, b := range topo.LogDirsKept {
		silent[b] = true
	}
	gaps := map[string]bool{}
	for _, n := range topo.SizeGaps {
		gaps[n] = true
	}
	in.Topics = make([]cleanup.Topic, 0, len(topo.Topics))
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		t := cleanup.Topic{
			Name:       tp.Name,
			User:       declared.natureOf(tp) == NatureUser,
			Partitions: len(tp.Partitions),
			BytesKnown: topo.ReplicaSizes != nil && !gaps[tp.Name] && !hasReplicaOn(tp, silent),
			// A policy not read, or one without delete, is never judged idle or empty.
			Compacted: tp.ConfigUnread || tp.CleanupPolicy == "" || !strings.Contains(tp.CleanupPolicy, "delete"),
			Bytes:     stored[tp.Name],
			NoReader:  noReader[tp.Name],
			Open:      true, // until a write date says otherwise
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
			t.FirstSeen = time.UnixMilli(ms)
		}
		in.Topics = append(in.Topics, t)
	}

	in.Groups = make([]cleanup.Group, 0, len(topo.Groups))
	for i := range topo.Groups {
		g := &topo.Groups[i]
		cg := cleanup.Group{Name: g.Name, Members: len(g.Members), Judged: !g.Undescribed}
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

// hasReplicaOn says that a replica of the topic is on one of the brokers.
func hasReplicaOn(tp *source.Topic, brokers map[int32]bool) bool {
	if len(brokers) == 0 {
		return false
	}
	for _, p := range tp.Partitions {
		for _, r := range p.Replicas {
			if brokers[r] {
				return true
			}
		}
	}
	return false
}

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
	out := map[string]int64{}
	var cur *store.EventCursor
	for {
		page, next, err := c.hist.Events(ctx, 0, c.clk.Now().UnixMilli(), []string{store.EvTopicCreated}, 1000, cur)
		if err != nil {
			c.log.Warn("cleanup: the creation of the topics could not be read", "cluster", c.Cfg.ID, "err", err)
			return nil, 0
		}
		for _, ev := range page {
			out[ev.Subject] = max(out[ev.Subject], ev.TsHi)
		}
		if next == nil || len(page) == 0 {
			return out, first
		}
		cur = next
	}
}
