package collector

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The null values that Kafka writes in __consumer_offsets say that a position is gone, never why: an OffsetDelete, a
// deleted topic, the expiry by offsets.retention.minutes and DeleteGroups write the same one. The stream gives them
// aggregated by group, topic and instant (offsetstream.Forgotten); the cause is deduced here, to the first that is
// proved, in this order: the topic is gone, an action of Koncierge stands in the audit trail, the retention proves an
// expiry, the retention proves that it was not one, otherwise nothing is proved.

// forgetSource is a stream that tells the positions erased. A simulated one may not.
type forgetSource interface {
	ForgetsSince(seq uint64) ([]offsetstream.Forgotten, uint64)
}

// offsetsRetentionKey is the retention of the offsets of a group, in minutes (broker configuration).
const offsetsRetentionKey = "offsets.retention.minutes"

// removalWork is what a capture takes of the stream's erased positions, before the audit trail says who did it.
type removalWork struct {
	list []removalDue
	// seq, pending, late are the cursors to give back for good once the capture is stored.
	seq     uint64
	pending []offsetstream.Forgotten
	late    bool
	// acts are the erasing entries of the audit trail, decoded once (by removalsOf).
	acts []erasure
	// retention is offsets.retention.minutes as the brokers say it, zero when not known.
	retention time.Duration
	// proven: the stream was live and lost nothing since it started, nor capped; since is when it started.
	proven bool
	since  time.Time
	// overflow: the stream dropped aggregates that nobody took, the count may be short.
	overflow bool
	topo     *source.Topology
	// emptySince says since when the captures have seen the group without member, at least: the group may have been
	// empty before, never after. Kafka counts the retention of an empty group from the moment it became empty.
	emptySince func(group string) (time.Time, bool)
}

type removalDue struct {
	f    offsetstream.Forgotten
	gone bool // the topic was seen deleted, or created again
	// untracked: the stream does not follow every commit of the group, so that a position it never held may be one
	// that was committed all the same.
	untracked bool
}

func (w removalWork) commit(tr *exactTrail) {
	tr.forgSeq, tr.forgPending, tr.forgLate = w.seq, w.pending, w.late
}

// removalsDue takes the aggregates of erased positions that are settled (the audit entry of an action is written after
// its writes, so an aggregate waits like a rewind does). The caller holds the lock of the rewinds.
func (c *Cluster) removalsDue(topo *source.Topology, settled func(int64) bool, writing func(string) bool) removalWork {
	tr := &c.trail
	w := removalWork{seq: tr.forgSeq, pending: nil, late: tr.forgLate, topo: topo}
	st := c.OffsetStream()
	if st == nil {
		return w
	}
	fs, ok := st.(forgetSource)
	if !ok {
		return w
	}
	got, dropped := fs.ForgetsSince(tr.forgSeq)
	if dropped > 0 {
		w.late = true
	}
	status := st.Status()
	w.proven = status.State == offsetstream.Live && status.Gaps == 0 && status.CappedAt.IsZero() && status.UncappedAt.IsZero() &&
		status.Dropped.Groups == 0 && status.Dropped.Partitions == 0
	w.since = status.StartedAt
	w.retention = offsetsRetention(topo)
	w.emptySince = c.rebal.emptySince
	for _, f := range slices.Concat(tr.forgPending, got) {
		w.seq = max(w.seq, f.Seq)
		switch {
		case f.Topic == "": // the null value of a group that held no position: the group's own event tells it
		case !settled(f.To.UnixMilli()) || writing(f.Group):
			w.pending = append(w.pending, f)
		default:
			gi, held := st.Group(f.Group)
			w.list = append(w.list, removalDue{f: f, gone: c.rw.deletedAt(f.Topic), untracked: held && gi.CommitsUntracked})
		}
	}
	if len(w.list) > 0 {
		w.overflow, w.late = w.late, false
	}
	return w
}

// offsetsRetention is the retention of the offsets that the brokers declare, zero when none says it.
func offsetsRetention(topo *source.Topology) time.Duration {
	for i := range topo.Brokers {
		if v, err := strconv.ParseInt(strings.TrimSpace(topo.Brokers[i].Config[offsetsRetentionKey]), 10, 64); err == nil && v > 0 {
			return time.Duration(v) * time.Minute
		}
	}
	return 0
}

// removalsOf gives the events: one by group, instant and cause. entries are the audit trail read, read says whether it
// was: without it, nothing but a topic that is gone is proved.
func (c *Cluster) removalsOf(w removalWork, entries []store.AuditEntry, read bool) []store.Removal {
	if len(w.list) == 0 {
		return nil
	}
	slices.SortStableFunc(w.list, func(a, b removalDue) int {
		return cmp.Or(strings.Compare(a.f.Group, b.f.Group), a.f.From.Compare(b.f.From), strings.Compare(a.f.Topic, b.f.Topic))
	})
	w.acts = erasures(entries)
	var out []store.Removal
	open := map[string]int{} // the last removal of each group and cause, in out
	last := map[string]int64{}
	for _, d := range w.list {
		cause, id, actor := removalCause(d, w, entries, read)
		key := d.f.Group + "|" + cause
		from, to := d.f.From.UnixMilli(), d.f.To.UnixMilli()
		i, ok := open[key]
		if !ok || from-last[key] > rewindGap.Milliseconds() {
			i = len(out)
			out = append(out, store.Removal{At: from, Group: d.f.Group, Cause: cause, AuditID: id, Actor: actor, AtLeast: w.overflow})
			open[key] = i
		}
		last[key] = max(last[key], to)
		r := &out[i]
		r.Topics = append(r.Topics, store.RemovedTopic{Topic: d.f.Topic, Partitions: d.f.Partitions})
		r.Whole = r.Whole || d.f.Whole
	}
	return out
}

// removalCause deduces why an aggregate of positions was erased; for a koncierge cause it also gives the entry.
func removalCause(d removalDue, w removalWork, entries []store.AuditEntry, read bool) (cause string, id int64, actor string) {
	f := d.f
	if d.gone { // a topic that Koncierge never saw is not said deleted: nothing proves it
		return store.RemovedTopicDeleted, 0, ""
	}
	if !read {
		return store.RemovedUnknown, 0, ""
	}
	if e, ok := removalAction(f, w.acts); ok {
		return store.RemovedKoncierge, e.ID, e.Actor
	}
	if len(w.topo.Topics) > 0 && w.topo.Topic(f.Topic) == nil {
		return store.RemovedUnknown, 0, "" // gone, but Koncierge never saw it go: nothing says who or why
	}
	if w.retention <= 0 {
		return store.RemovedUnknown, 0, ""
	}
	at := f.To
	if g := w.topo.Group(f.Group); g == nil || g.State == stateEmpty {
		// An empty group expires from the moment it became empty, whatever the age of its commits: only the date it
		// became empty proves it, and a date that the captures give is the latest it can be. A group that is no longer
		// listed (Kafka deletes an empty group when its positions are all gone) keeps the date it had when last seen
		// empty; without it, an administrator may as well have deleted it.
		if w.emptySince != nil {
			if since, ok := w.emptySince(f.Group); ok && at.Sub(since) >= w.retention && !assignedNow(w.topo, f.Group, f.Topic) {
				return store.RemovedExpired, 0, ""
			}
		}
		return store.RemovedUnknown, 0, ""
	}
	held := f.Held > 0
	if held && at.Sub(f.LastCommit) < w.retention {
		return store.RemovedOutside, 0, "" // a position committed since less than the retention cannot have expired
	}
	// Every position erased is as old as the retention: those held by their last commit, the others by a stream
	// that has been live, without a loss, for that long.
	oldEnough := held || f.Partitions == 0
	if f.Held < f.Partitions {
		oldEnough = w.proven && !d.untracked && !w.since.IsZero() && at.Sub(w.since) >= w.retention
	}
	if oldEnough && !assignedNow(w.topo, f.Group, f.Topic) {
		return store.RemovedExpired, 0, ""
	}
	return store.RemovedUnknown, 0, ""
}

// assignedNow says whether a member of the group has the topic assigned: Kafka does not expire what a member is reading.
func assignedNow(topo *source.Topology, group, topic string) bool {
	g := topo.Group(group)
	if g == nil {
		return false
	}
	for _, m := range g.Members {
		if len(m.Assigned[topic]) > 0 {
			return true
		}
	}
	return false
}

// erasure is an entry of the audit trail that erases positions, decoded once for all the aggregates of a capture.
type erasure struct {
	e      store.AuditEntry
	places map[[2]string]bool // group, topic
}

// erasures decodes the entries that erase positions (the newest first, as they come).
func erasures(entries []store.AuditEntry) []erasure {
	var out []erasure
	for _, e := range entries {
		if !erasing(e.Action) {
			continue
		}
		var d struct {
			Changes []struct {
				Group string `json:"group"`
				Topic string `json:"topic"`
			} `json:"changes"`
		}
		if json.Unmarshal(e.Details, &d) != nil {
			continue
		}
		x := erasure{e: e, places: make(map[[2]string]bool, len(d.Changes))}
		for _, ch := range d.Changes {
			x.places[[2]string{ch.Group, ch.Topic}] = true
		}
		out = append(out, x)
	}
	return out
}

// removalAction finds the action of Koncierge that erased the positions of the group on the topic: a deletion of
// offsets, a cleaning or a deletion of the group, done or failed part of the way, near the aggregate.
func removalAction(f offsetstream.Forgotten, acts []erasure) (store.AuditEntry, bool) {
	lo := f.From.UnixMilli() - rewindAuditWindow.Milliseconds()
	hi := f.To.UnixMilli() + (rewindAuditWindow + rewindWriteMax).Milliseconds()
	for _, a := range acts { // the newest first
		if a.e.Ts < lo {
			break
		}
		if a.e.Ts <= hi && a.places[[2]string{f.Group, f.Topic}] {
			return a.e, true
		}
	}
	return store.AuditEntry{}, false
}

func erasing(action string) bool {
	action = strings.TrimPrefix(action, "action.failed.")
	action = strings.TrimPrefix(action, "action.")
	return action == "offsets.delete" || action == "offsets.clean" || action == "group.delete"
}
