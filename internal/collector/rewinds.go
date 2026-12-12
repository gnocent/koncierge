package collector

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// A commit below the one before, on the same partition, is a rewind of the group: a reset is a commit
// like any other, nothing in it says who wrote it (essai E3 of the v16). Two sources tell it, and
// only one of them tells it once:
//
//   - the stream of __consumer_offsets, when it is live: each commit it reads is compared with the
//     one it holds for the partition (offsetstream.Rewind);
//   - the captures otherwise: the commits of two successive samples of the offsets, a partition that
//     both have.
//
// A partition that one of the samples does not have is no rewind: the group failed to answer
// (GroupErrors), the answer was partial, the position expired or was deleted. Nor is a topic that
// was deleted and created again: Kafka erases the positions of the old one, and what is committed
// to the new one starts again from nothing. The signals are its identifier, which changed between
// two topologies, and an end offset that went down between two samples, which never happens to a
// topic (the identifier alone would miss a topic recreated between two topologies).

// AuditReader is where the collector finds what Koncierge wrote to the cluster: the audit trail. A
// *store.Store is one.
type AuditReader interface {
	AuditsOf(ctx context.Context, target string, limit int, before int64) ([]store.AuditEntry, error)
}

const (
	// rewindGap: the commits of one group that stand less than this apart are one event (the
	// partitions of a reset are written by one request).
	rewindGap = time.Second
	// rewindSettle is how long a rewind waits before it is written: the audit entry of an action is
	// written after its commits, and an event written before it would say "outside" of a reset by Koncierge.
	rewindSettle = 10 * time.Second
	// rewindAuditWindow is how far from the rewind an audit entry may stand to be its author.
	rewindAuditWindow = 2 * time.Minute
	// rewindWriteMax bounds how long the rewinds of a group wait for an action of Koncierge that writes its
	// positions (WritingOffsets): a write that lasts longer than this is not waited for. The audit entry is
	// dated at the end of the action, so an entry may stand that much further after the rewind.
	rewindWriteMax = 10 * time.Minute
	// rewindDeferred: a rewind that the captures see while the stream covers them waits this many
	// topology captures for the stream to tell it, which it does within a second, and is then told by
	// the captures if the stream did not hold the position (the first commit it read of the partition
	// is what it compares with).
	rewindDeferred = 2
	// rewindRemembered is how many captures the partitions told are remembered, so that the other
	// source does not tell them again.
	rewindRemembered = 4
	// auditBudget and auditScanned bound the reading of the audit trail for one rewind: the newest entries.
	auditBudget  = 5 * time.Second
	auditScanned = 200
	// recreatedFor is how long a topic stays known as recreated (ms).
	recreatedFor = int64(10 * 60_000)
)

// rewindSource is a stream that tells the rewinds. A simulated one may not.
type rewindSource interface {
	RewindsSince(seq uint64) []offsetstream.Rewind
}

// rewindTrail is what the collector remembers to tell the rewinds. It has its own lock: the samples
// of the offsets feed it from one cycle, the captures take from it in another.
type rewindTrail struct {
	mu     sync.Mutex
	audits AuditReader
	// ids are the identifiers of the topics at the last topology; recreated are the topics seen
	// recreated, and when (ms).
	ids       map[string]string
	recreated map[string]int64
	// deleted are the topics that were seen deleted or created again (their identifier changed), and when (ms): a
	// fall of the end of the log makes a topic recreated for the rewinds, it does not make it deleted.
	deleted map[string]int64
	// staged are the rewinds that the captures saw, waiting to be told.
	staged []stagedRewind
	// told are the partitions told, by the capture count that told them.
	told map[string]toldRewind
	// n counts the topology captures taken.
	n int
	// writing are the groups whose positions an action of Koncierge is writing, and since when (ms).
	writing map[string]int64
}

type stagedRewind struct {
	group string
	parts []store.RewoundPartition
	// from and at bound the rewind: the commits of the sample before and of the one that saw it (ms).
	from, at int64
	// n is the capture count when it was staged.
	n int
}

// SetAudits gives the audit trail where the rewinds find who wrote the positions that went back.
func (c *Cluster) SetAudits(a AuditReader) {
	c.rw.mu.Lock()
	c.rw.audits = a
	c.rw.mu.Unlock()
}

func rewindKey(group, topic string, p int32) string {
	return group + "|" + source.PartitionKey(topic, p)
}

// rewindSample compares the commits of a sample with those of the one before and stages the
// partitions that went back, one rewind by group. It also watches the end offsets: a partition whose
// end went down belongs to a topic that was recreated.
func (c *Cluster) rewindSample(prev, cur *source.OffsetsSample) {
	if prev == nil || cur == nil {
		return
	}
	rw := &c.rw
	rw.mu.Lock()
	defer rw.mu.Unlock()
	for topic, parts := range cur.End {
		for p, end := range parts {
			if before, ok := prev.End[topic][p]; ok && end < before {
				rw.noteRecreated(topic, cur.At)
				break
			}
		}
	}
	from, at := cmp.Or(prev.Done, prev.At), cmp.Or(cur.Done, cur.At)
	for group, topics := range cur.Commits {
		if _, failed := cur.GroupErrors[group]; failed {
			continue
		}
		if _, failed := prev.GroupErrors[group]; failed {
			continue
		}
		var parts []store.RewoundPartition
		for topic, ps := range topics {
			for p, v := range ps {
				if old, held := prev.Commits[group][topic][p]; held && v < old {
					parts = append(parts, store.RewoundPartition{Topic: topic, Partition: p, Old: old, New: v})
				}
			}
		}
		if len(parts) > 0 {
			sortParts(parts)
			rw.staged = append(rw.staged, stagedRewind{group: group, parts: parts, from: from, at: at, n: rw.n})
		}
	}
}

// WritingOffsets is told that Koncierge is about to write the positions of a group (a reset, an alignment...):
// until DoneWritingOffsets, the rewinds of that group wait, whatever the time they have been there, since the
// audit entry that says who wrote them comes after the last of the writes. rewindWriteMax bounds the wait.
func (c *Cluster) WritingOffsets(group string) {
	rw := &c.rw
	rw.mu.Lock()
	defer rw.mu.Unlock()
	if rw.writing == nil {
		rw.writing = map[string]int64{}
	}
	if _, ok := rw.writing[group]; !ok {
		rw.writing[group] = c.clk.Now().UnixMilli()
	}
}

// DoneWritingOffsets is told that the action on the positions of groups is over and its audit entry written.
func (c *Cluster) DoneWritingOffsets(groups ...string) {
	rw := &c.rw
	rw.mu.Lock()
	defer rw.mu.Unlock()
	for _, g := range groups {
		delete(rw.writing, g)
	}
}

func (rw *rewindTrail) noteRecreated(topic string, at int64) {
	if rw.recreated == nil {
		rw.recreated = map[string]int64{}
	}
	rw.recreated[topic] = at
}

func sortParts(parts []store.RewoundPartition) {
	slices.SortFunc(parts, func(a, b store.RewoundPartition) int {
		return cmp.Or(strings.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
}

// toldRewind remembers a partition told: by which capture count, and whether the stream told it.
type toldRewind struct {
	n      int
	stream bool
}

// rewindsFor gives the rewinds that this capture writes, and the function that takes them for good
// once the capture is stored. The stream's come first: a partition that the captures told is not told
// again by the stream, nor the other way round (a second rewind of a partition that the stream told
// is the stream's to tell, it holds the offsets).
func (c *Cluster) rewindsFor(topo *source.Topology) ([]store.Rewind, func()) {
	rewinds, _, done := c.rewindsAndRemovals(topo)
	return rewinds, done
}

// rewindsAndRemovals is rewindsFor with the positions erased in the stream (see removed.go). The audit trail is read
// once for both, and only when one of them has something to attribute.
func (c *Cluster) rewindsAndRemovals(topo *source.Topology) ([]store.Rewind, []store.Removal, func()) {
	out, due, audits, done := c.rewindsDue(topo)
	// The audit trail is read without the lock: the samples of the offsets, which stage the rewinds, would wait for it.
	var entries []store.AuditEntry
	read := false
	if audits != nil && (len(out) > 0 || len(due.list) > 0) {
		entries, read = c.auditEntries(audits)
	}
	for i := range out {
		c.rewindAuthor(&out[i], entries)
	}
	return out, c.removalsOf(due, entries, read), done
}

// auditEntries reads the newest entries of the audit trail of the cluster, once for a capture.
func (c *Cluster) auditEntries(audits AuditReader) ([]store.AuditEntry, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), auditBudget)
	defer cancel()
	entries, err := audits.AuditsOf(ctx, c.cfg.ID+"/", auditScanned, 0)
	if err != nil {
		c.log.Warn("the audit trail was not read for the rewinds and the erased positions", "err", err)
		return nil, false
	}
	return entries, true
}

// rewindsDue is rewindsFor before the authors are told: the rewinds to write, the audit trail to ask for them, and
// the function that takes them for good.
func (c *Cluster) rewindsDue(topo *source.Topology) ([]store.Rewind, removalWork, AuditReader, func()) {
	rw := &c.rw
	rw.mu.Lock()
	defer rw.mu.Unlock()
	n := rw.n + 1
	// A topic whose identifier changed since the last topology was deleted and created again.
	ids := make(map[string]string, len(topo.Topics))
	for _, t := range topo.Topics {
		ids[t.Name] = t.ID
		if old, ok := rw.ids[t.Name]; ok && t.ID != "" && old != "" && old != t.ID {
			rw.noteRecreated(t.Name, topo.At)
			rw.noteDeleted(t.Name, topo.At)
		}
	}
	if len(ids) > 0 { // a topic that was known and is not listed any more is gone: its positions go with it
		for name := range rw.ids {
			if _, ok := ids[name]; !ok {
				rw.noteRecreated(name, topo.At)
				rw.noteDeleted(name, topo.At)
			}
		}
	}
	rw.ids = ids
	for topic, at := range rw.deleted {
		if topo.At-at > recreatedFor {
			delete(rw.deleted, topic)
		}
	}
	for topic, at := range rw.recreated {
		if topo.At-at > recreatedFor {
			delete(rw.recreated, topic)
		}
	}
	for key, t := range rw.told {
		if n-t.n > rewindRemembered {
			delete(rw.told, key)
		}
	}
	told := map[string]toldRewind{}
	settled := func(at int64) bool { return at <= topo.At-rewindSettle.Milliseconds() }
	// An action of Koncierge that writes the positions of the group has not written its audit entry yet.
	clockMs := c.clk.Now().UnixMilli()
	writing := func(group string) bool {
		since, ok := rw.writing[group]
		return ok && clockMs-since < rewindWriteMax.Milliseconds()
	}

	// What the stream read, when it is live: what it read before is not all that was written.
	tr := &c.trail
	seq, keep := tr.rewSeq, []offsetstream.Rewind(nil)
	covered := false
	var due []offsetstream.Rewind
	if st := c.OffsetStream(); st != nil {
		if rs, ok := st.(rewindSource); ok {
			status := st.Status()
			live := status.State == offsetstream.Live
			covered = live && tr.live && status.Gaps == tr.gaps
			for _, r := range slices.Concat(tr.rewPending, rs.RewindsSince(tr.rewSeq)) {
				seq = max(seq, r.Seq)
				key := rewindKey(r.Group, r.Topic, r.Partition)
				switch {
				case !live: // the captures tell
				case !settled(r.At.UnixMilli()) || writing(r.Group):
					keep = append(keep, r)
				case rw.recreatedAt(r.Topic):
				case rw.told[key].n > 0 && !rw.told[key].stream: // the captures told it
				default:
					due = append(due, r)
					told[key] = toldRewind{n, true}
				}
			}
		}
	}
	out := clusterRewinds(due)

	// What the captures saw. While the stream covers them it comes first: one that it did not tell
	// within the delay is one it did not hold.
	var staged []stagedRewind
	taken := len(rw.staged) // those staged after this are another cycle's, which the capture does not tell
	for _, s := range rw.staged {
		if (covered && n-s.n < rewindDeferred) || !settled(s.at) || writing(s.group) {
			staged = append(staged, s)
			continue
		}
		var parts []store.RewoundPartition
		for _, p := range s.parts {
			key := rewindKey(s.group, p.Topic, p.Partition)
			_, before := rw.told[key]
			_, now := told[key]
			if !rw.recreatedAt(p.Topic) && !before && !now {
				parts = append(parts, p)
				told[key] = toldRewind{n, false}
			}
		}
		if len(parts) > 0 {
			out = append(out, store.Rewind{At: s.at, FromMs: s.from, Group: s.group, Partitions: parts})
		}
	}
	rem := c.removalsDue(topo, settled, writing)
	return out, rem, rw.audits, func() {
		rw.mu.Lock()
		defer rw.mu.Unlock()
		rem.commit(&c.trail)
		// What was taken is gone and what was kept stays, with what was staged since.
		rw.n, rw.staged = n, append(staged, rw.staged[min(taken, len(rw.staged)):]...)
		if rw.told == nil {
			rw.told = map[string]toldRewind{}
		}
		maps.Copy(rw.told, told)
		tr.rewSeq, tr.rewPending = seq, keep
	}
}

func (rw *rewindTrail) noteDeleted(topic string, at int64) {
	if rw.deleted == nil {
		rw.deleted = map[string]int64{}
	}
	rw.deleted[topic] = at
}

// deletedAt says that the topic was seen deleted, or created again, a short while ago.
func (rw *rewindTrail) deletedAt(topic string) bool {
	_, ok := rw.deleted[topic]
	return ok
}

func (rw *rewindTrail) recreatedAt(topic string) bool {
	_, ok := rw.recreated[topic]
	return ok
}

// clusterRewinds makes one rewind of each group and of each instant of the commits read, which come
// in the order they were read: the partitions of a reset are one request.
func clusterRewinds(list []offsetstream.Rewind) []store.Rewind {
	var out []store.Rewind
	open := map[string]int{} // the last rewind of each group, in out
	last := map[string]int64{}
	for _, r := range list {
		at := r.At.UnixMilli()
		i, ok := open[r.Group]
		if !ok || at-last[r.Group] > rewindGap.Milliseconds() {
			i = len(out)
			out = append(out, store.Rewind{At: at, Group: r.Group})
			open[r.Group] = i
		}
		last[r.Group] = at
		out[i].Partitions = append(out[i].Partitions, store.RewoundPartition{Topic: r.Topic, Partition: r.Partition, Old: r.Old, New: r.New})
	}
	for i := range out {
		sortParts(out[i].Partitions)
	}
	return out
}

// rewindAuthor says who wrote the positions of a rewind: Koncierge when an action on the offsets
// stands in the audit trail near the rewind and holds, for each partition that went back, the offset
// it went to (the changes of the entry, old and new offset by partition); otherwise someone else.
func (c *Cluster) rewindAuthor(r *store.Rewind, entries []store.AuditEntry) {
	r.By = store.RewoundOutside
	if len(entries) == 0 || len(r.Partitions) == 0 {
		return
	}
	from := cmp.Or(r.FromMs, r.At)
	lo, hi := from-rewindAuditWindow.Milliseconds(), r.At+(rewindAuditWindow+rewindWriteMax).Milliseconds()
	type part struct {
		topic     string
		partition int32
	}
	need := make(map[part]int64, len(r.Partitions))
	for _, p := range r.Partitions {
		need[part{p.Topic, p.Partition}] = p.New
	}
	found := map[part]bool{}
	var id int64
	var actor string
	for _, e := range entries { // the newest first
		if e.Ts < lo {
			break
		}
		if e.Ts > hi || !(strings.HasPrefix(e.Action, "action.offsets.") || strings.HasPrefix(e.Action, "action.failed.offsets.")) {
			continue
		}
		var d struct {
			Changes []struct {
				Group     string `json:"group"`
				Topic     string `json:"topic"`
				Partition int32  `json:"partition"`
				New       int64  `json:"new"`
			} `json:"changes"`
		}
		if json.Unmarshal(e.Details, &d) != nil {
			continue
		}
		for _, ch := range d.Changes {
			k := part{ch.Topic, ch.Partition}
			if want, ok := need[k]; ok && ch.Group == r.Group && ch.New == want && !found[k] {
				found[k] = true
				if id == 0 {
					id, actor = e.ID, e.Actor
				}
			}
		}
		if len(found) == len(need) {
			break
		}
	}
	if len(found) == len(need) {
		r.By, r.AuditID, r.Actor = store.RewoundByKoncierge, id, actor
	}
}
