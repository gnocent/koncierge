package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/source"
)

// The ingestion turns topologies into validity intervals: each capture is
// compared with the mirror of what is open and only the changes are written,
// in one transaction, with the events they mean. Without any change a
// capture costs the comparison and its capture row.
//
// What a capture closes:
//   - Brokers and topics come from one metadata answer, complete whatever
//     the status: an absent broker, topic or partition is gone, its interval
//     is closed with its event. A topic whose Err is set was not described
//     and keeps its intervals as they are.
//   - An absent group is closed only when Topology.GroupsIncomplete is false.
//     With a coordinator down, a listed group that could not be described
//     keeps its interval too.
//   - Log dirs and replica sizes are measures: those present are written,
//     and in a partial capture an absence means nothing. An empty
//     ReplicaSizes means nothing either: the source has not read them yet.
//   - The quorum is closed when absent from a complete capture only.
//   - A failed capture has no metadata answer and closes nothing.

// Capture statuses, and kinds: a probe was compared and had nothing to
// store, a full capture stored something or is the first of its hour.
const (
	CaptureOK      = "ok"
	CapturePartial = "partial"
	CaptureFailed  = "failed"

	CaptureProbe = "probe"
	CaptureFull  = "full"
)

// deadBand is the relative change that rewrites a size or a disk usage
// (above it, or once logdirMaxAge has passed for the disks).
const (
	deadBand     = 0.05
	logdirMaxAge = hourMs
)

// Capture is one reading of the cluster: its counters are those of the
// state it leaves.
type Capture struct {
	ID              int64  `json:"id"`
	TS              int64  `json:"ts"`
	Kind            string `json:"kind"`
	Status          string `json:"status"`
	DurationMs      int64  `json:"duration_ms"`
	Brokers         int    `json:"brokers"`
	Topics          int    `json:"topics"`
	Partitions      int    `json:"partitions"`
	Replicas        int    `json:"replicas"`
	Offline         int    `json:"offline"`
	UnderReplicated int    `json:"under_replicated"`
	UnderMinISR     int    `json:"under_min_isr"`
	Groups          int    `json:"groups"`
	Error           string `json:"error,omitempty"`
	// Held is nil unless Exact.HoldAbsent left topics open (a pointer: a Capture stays comparable).
	Held *HeldTopics `json:"-"`
}

// HeldTopics are the topics the history knows and a capture lacks, left open because Exact.HoldAbsent asked it: the
// caller judges them and closes the ones it confirms (CloseAbsent). The history keeps, for each, the last capture
// that saw it (cstate.absentSince): the lower bound of the deletion.
type HeldTopics struct {
	Absent []string
}

// Ingest stores one topology, read with the status ok or partial, in one
// transaction. It returns the capture and the events derived from it.
// Topologies must come in date order.
func (h *History) Ingest(ctx context.Context, topo *source.Topology, status string, duration time.Duration) (Capture, []Event, error) {
	return h.ingest(ctx, topo, status, duration, nil)
}

func (h *History) ingest(ctx context.Context, topo *source.Topology, status string, duration time.Duration, ex *Exact) (Capture, []Event, error) {
	done, err := h.writing()
	if err != nil {
		return Capture{}, nil, err
	}
	defer done()
	if status != CaptureOK && status != CapturePartial {
		return Capture{}, nil, fmt.Errorf("ingest: invalid status %q", status)
	}
	if topo.At <= 0 {
		return Capture{}, nil, errors.New("ingest: topology without a date")
	}
	h.imu.Lock()
	defer h.imu.Unlock()
	// Before any write: the id that the history keeps is never replaced, a capture of another cluster is refused.
	cs, err := h.state(ctx)
	if err != nil {
		return Capture{}, nil, err
	}
	if id := topo.ClusterID; id != "" && cs.kafkaID != "" && id != cs.kafkaID {
		return Capture{}, nil, &ClusterChangedError{Expected: cs.kafkaID, Received: id}
	}
	var c Capture
	w, err := h.record(ctx, topo.At, func(w *writer) (err error) {
		w.exact = ex
		c, err = w.ingest(topo, status, duration)
		return err
	})
	if err != nil {
		return Capture{}, nil, err
	}
	h.noteKept(cs.kafkaID) // after the commit: an id written by a transaction that failed is not kept
	if h.lastSeen.Swap(topo.At) == topo.At {
		h.states.clear() // a second reading at the same date replaces the first
	}
	return c, w.events, nil
}

// RecordFailure notes a capture that read nothing: no metadata answer, so
// nothing is closed.
func (h *History) RecordFailure(ctx context.Context, ts int64, cause error) error {
	done, err := h.writing()
	if err != nil {
		return err
	}
	defer done()
	msg := "unknown error"
	if cause != nil {
		msg = cause.Error()
	}
	h.imu.Lock()
	defer h.imu.Unlock()
	_, err = h.record(ctx, ts, func(w *writer) error {
		c := Capture{TS: ts, Kind: CaptureProbe, Status: CaptureFailed, Error: msg}
		// The first capture after a stop of Koncierge may be a failure: the stop is told all the same.
		if err := w.collectionGap(); err != nil {
			return err
		}
		if err := w.capture(&c); err != nil {
			return err
		}
		return w.event(EvCaptureFailed, SevWarn, h.clusterID, w.cs.lastTs, map[string]any{"error": msg})
	})
	return err
}

// record runs one transaction on the file of the week of ts, after the
// keyframe when it opens a new week. Any error drops the mirror, which may
// be half-updated: it is rebuilt from the database at the next use.
func (h *History) record(ctx context.Context, ts int64, f func(*writer) error) (w *writer, err error) {
	cs, err := h.state(ctx)
	if err != nil {
		return nil, err
	}
	if ts < cs.lastTs {
		return nil, fmt.Errorf("capture at %d is older than the last one (%d)", ts, cs.lastTs)
	}
	d, err := h.week(ctx, WeekOf(ts), true)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			h.cs = nil
		}
	}()
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() // no effect after the commit
	w = &writer{ctx: ctx, tx: tx, cs: cs, ts: ts, clusterID: h.clusterID, first: cs.lastSeenTs == 0, gapOver: h.gapOver.Load(), declared: h.gapDue.Load(), stmts: map[string]*sql.Stmt{}}
	defer w.closeStmts()
	if cs.week == nil || cs.week.Key != d.Key {
		if cs.week != nil {
			if err = w.keyframe(); err != nil {
				return nil, fmt.Errorf("keyframe: %w", err)
			}
		}
		cs.week = d
	}
	if err = f(w); err != nil {
		return nil, err
	}
	if err = w.saveMarkers(); err != nil {
		return nil, err
	}
	if h.beforeCommit != nil { // test seam: a failure after everything was written
		if err = h.beforeCommit(); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if w.declaredSeen {
		h.gapDue.Store(false) // the request is served only by a transaction that landed
	}
	cs.lastTs = ts
	return w, nil
}

// writer holds one ingestion transaction.
type writer struct {
	ctx       context.Context
	tx        *sql.Tx
	cs        *cstate
	ts        int64
	clusterID string
	first     bool  // no earlier reading to compare with: no change events
	gapOver   int64 // ms: a capture later than that after the last one tells a stop of the collection
	stmts     map[string]*sql.Stmt
	events    []Event
	exact     *Exact           // what the stream of __consumer_offsets tells; nil: nothing
	topo      *source.Topology // the capture being written, for the runs of the brokers (nil: not set yet)
	changed   bool             // something other than the capture row was written
	absent    []string         // topics left open for the caller to judge (Exact.HoldAbsent)
	movesKept bool             // the moves were not read (Topology.MovesUnread): the partitions keep those the history knows

	declared     bool // DeclareGap asked, when the transaction began, for the gap of the line: told whatever gapOver says
	declaredSeen bool // the line was a capture or a failure and met the request: it falls once the transaction commits
}

func (w *writer) exec(query string, args ...any) (sql.Result, error) {
	st, ok := w.stmts[query]
	if !ok {
		var err error
		if st, err = w.tx.PrepareContext(w.ctx, query); err != nil {
			return nil, fmt.Errorf("prepare %q: %w", query, err)
		}
		w.stmts[query] = st
	}
	w.changed = true
	return st.ExecContext(w.ctx, args...)
}

func (w *writer) insert(query string, args ...any) (int64, error) {
	r, err := w.exec(query, args...)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (w *writer) closeStmts() {
	for _, s := range w.stmts {
		s.Close()
	}
}

// collectionGap tells a stop of the collection: this capture comes much later than the last one stored (a
// failed capture counts: the collection was running and read nothing). The event brackets the stop. A gap that
// DeclareGap asked for is told whatever the delay; without a line stored before there is nothing to bracket, and
// the request falls as it is served.
func (w *writer) collectionGap() error {
	last := w.cs.lastTs
	w.declaredSeen = w.declared
	if last <= 0 {
		return nil
	}
	if !w.declared && (w.gapOver <= 0 || w.ts-last <= w.gapOver) {
		return nil
	}
	return w.bounded(EvCollectionGap, SevInfo, w.clusterID, last, map[string]any{"duration_ms": w.ts - last})
}

// saveMarkers keeps what the mirror cannot find in the intervals, and the position of the reader of the log
// of metadata (the capture that tells it keeps it in the same transaction: never a position ahead of what is
// stored; a capture that tells nothing of it, a failure, keeps the one before, in a file that is new too).
func (w *writer) saveMarkers() error {
	if w.exact != nil && w.exact.MetaPos != nil {
		w.cs.metaPos = *w.exact.MetaPos
	}
	if _, err := w.exec(`INSERT OR REPLACE INTO meta(key, value) VALUES ('last_ts', ?), ('last_seen_ts', ?), ('moves_at', ?)`,
		strconv.FormatInt(w.ts, 10), strconv.FormatInt(w.cs.lastSeenTs, 10), strconv.FormatInt(w.cs.movesAt, 10)); err != nil {
		return err
	}
	if w.cs.keptAll {
		if _, err := w.exec(`INSERT OR IGNORE INTO meta(key, value) VALUES ('kept_all', '1')`); err != nil {
			return err
		}
	}
	// Whatever the status of the capture: a week opened by a failure keeps them too. Written when they changed or the week is new.
	if enc := encodeRuns(w.cs.runs); len(w.cs.runs) > 0 && (enc != w.cs.runsSaved || w.cs.runsWeek != w.cs.week.Key) {
		if _, err := w.exec(`INSERT OR REPLACE INTO meta(key, value) VALUES ('broker_runs', ?)`, enc); err != nil {
			return err
		}
		w.cs.runsSaved, w.cs.runsWeek = enc, w.cs.week.Key
	}
	if err := w.saveAbsent(); err != nil {
		return err
	}
	if p := w.cs.metaPos; p.Valid {
		_, err := w.exec(`INSERT OR REPLACE INTO meta(key, value) VALUES ('metalog_offset', ?), ('metalog_epoch', ?)`,
			strconv.FormatInt(p.Offset, 10), strconv.FormatInt(int64(p.Epoch), 10))
		return err
	}
	_, err := w.exec(`DELETE FROM meta WHERE key IN ('metalog_offset', 'metalog_epoch')`)
	return err
}

// saveAbsent keeps in meta, when it changed or the week is new, the date each held topic was last seen.
func (w *writer) saveAbsent() error {
	cs := w.cs
	enc := ""
	if len(cs.absentSince) > 0 {
		b, _ := json.Marshal(cs.absentSince) // a map of string to int64: sorted keys, no error
		enc = string(b)
	}
	if enc == cs.absentSaved && (enc == "" || cs.absentWeek == cs.week.Key) {
		return nil
	}
	var err error
	if enc == "" {
		_, err = w.exec(`DELETE FROM meta WHERE key = 'absent_since'`)
	} else {
		_, err = w.exec(`INSERT OR REPLACE INTO meta(key, value) VALUES ('absent_since', ?)`, enc)
	}
	if err == nil {
		cs.absentSaved, cs.absentWeek = enc, cs.week.Key
	}
	return err
}

func (w *writer) saveClusterID(id string) error {
	_, err := w.exec(`INSERT OR REPLACE INTO meta(key, value) VALUES ('cluster_id', ?)`, id)
	return err
}

func (w *writer) capture(c *Capture) error {
	var err error
	c.ID, err = w.insert(`INSERT INTO capture(ts, kind, status, duration_ms, brokers, topics, partitions, replicas, offline,
		under_replicated, under_min_isr, groups, error) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.TS, c.Kind, c.Status, c.DurationMs, c.Brokers, c.Topics, c.Partitions, c.Replicas, c.Offline,
		c.UnderReplicated, c.UnderMinISR, c.Groups, nullStr(c.Error))
	return err
}

func (w *writer) ingest(topo *source.Topology, status string, duration time.Duration) (Capture, error) {
	cs := w.cs
	// The id is kept at the first contact and never replaced; an empty one says nothing.
	if topo.ClusterID != "" && cs.kafkaID == "" {
		if err := w.saveClusterID(topo.ClusterID); err != nil {
			return Capture{}, err
		}
		cs.kafkaID = topo.ClusterID
	}
	w.movesKept = topo.MovesUnread
	for _, step := range []func() error{
		func() error { return w.collectionGap() },
		func() error { return w.brokerRuns(topo) },
		func() error { return w.brokers(topo) },
		func() error { return w.staleBrokers(topo) },
		func() error { return w.quorum(topo, status) },
		func() error { return w.topics(topo) },
		func() error { return w.catchUp(topo) },
		func() error { return w.groups(topo) },
		func() error { return w.rebalances(w.exactRebalances()) },
		func() error { return w.rewinds() },
		func() error { return w.removals() },
		func() error { return w.beyondEnds() },
		func() error { return w.clientChanges() },
		func() error { return w.metaGaps() },
		func() error { return w.isrFlaps() },
		func() error { return w.topicRoundTrips() },
		func() error { return w.leaderRoundTrips() },
		func() error { return w.logDirEvents(topo) },
		func() error { return w.logDirs(topo) },
		func() error { return w.replicaSizes(topo, status) },
	} {
		if err := step(); err != nil {
			return Capture{}, err
		}
	}
	// A cluster that stays partial says it once, not at every capture.
	partial := status == CapturePartial
	if partial && !cs.partial {
		if err := w.change(EvCapturePartial, SevWarn, w.clusterID, map[string]any{"errors": len(topo.Errors), "first": firstOf(topo.Errors)}); err != nil {
			return Capture{}, err
		}
	}
	cs.partial = partial
	n := cs.counts()
	c := Capture{TS: w.ts, Kind: CaptureProbe, Status: status, DurationMs: duration.Milliseconds(), Brokers: n.Brokers, Topics: n.Topics,
		Partitions: n.Partitions, Replicas: n.Replicas, Offline: n.Offline, UnderReplicated: n.UnderReplicated,
		UnderMinISR: n.UnderMinISR, Groups: n.Groups, Error: strings.Join(topo.Errors, "\n")}
	if w.changed || w.ts/hourMs != cs.lastSeenTs/hourMs {
		c.Kind = CaptureFull
	}
	if err := w.capture(&c); err != nil {
		return Capture{}, err
	}
	if len(w.absent) > 0 {
		c.Held = &HeldTopics{Absent: w.absent}
	}
	cs.lastSeenTs = w.ts
	if topo.Config.At > 0 {
		cs.configAt = topo.Config.At
	}
	if topo.MovesAt > 0 {
		cs.movesAt = topo.MovesAt
	}
	return c, nil
}

func firstOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// --- brokers and quorum ----------------------------------------------------------

func (w *writer) insertBroker(id int32, b *brokerIV) error {
	_, err := w.exec(`INSERT INTO broker_iv(id, host, port, rack, config_json, valid_from) VALUES (?,?,?,?,?,?)`,
		id, b.host, b.port, b.rack, jsonMap(b.config), b.since)
	return err
}

func (w *writer) closeBroker(id int32) error {
	_, err := w.exec(`UPDATE broker_iv SET valid_to = ? WHERE id = ? AND valid_to IS NULL`, w.ts, id)
	return err
}

func (w *writer) brokers(topo *source.Topology) error {
	cs := w.cs
	seen := make(map[int32]bool, len(topo.Brokers))
	before, whole := cs.keptAll, false
	for i := range topo.Brokers {
		b := &topo.Brokers[i]
		seen[b.ID] = true
		config := keptConfig(b)
		whole = whole || len(b.Settings) > 0
		old := cs.brokers[b.ID]
		if old != nil && old.host == b.Host && old.port == b.Port && old.rack == b.Rack && maps.Equal(old.config, config) {
			if len(config) > 0 { // the same configuration, read again or kept by the source
				old.readAt = b.ConfigAt
			}
			continue
		}
		if old != nil {
			if err := w.closeBroker(b.ID); err != nil {
				return err
			}
		}
		v := &brokerIV{since: w.ts, host: b.Host, port: b.Port, rack: b.Rack, config: maps.Clone(config), readAt: b.ConfigAt}
		if err := w.insertBroker(b.ID, v); err != nil {
			return err
		}
		cs.brokers[b.ID] = v
		subject := strconv.Itoa(int(b.ID))
		if old == nil {
			if err := w.change(EvBrokerJoined, SevInfo, subject, map[string]any{"host": b.Host, "port": b.Port, "rack": b.Rack}); err != nil {
				return err
			}
			continue
		}
		// An empty configuration is one not read yet, not one emptied.
		// A key that the source has just begun to keep (recentKeptKeys) is read for the first time at every broker: no change.
		if len(old.config) > 0 && len(config) > 0 && !maps.Equal(old.config, config) {
			diff := withoutAppeared(DiffMaps(old.config, config))
			if !before {
				diff = withoutNewlyKept(diff, b.Config)
			}
			if len(diff) > 0 {
				if err := w.configChange(EvBrokerConfigChanged, subject, old.readAt, diff, nil); err != nil {
					return err
				}
			}
		}
	}
	cs.keptAll = before || whole
	for _, id := range slices.Sorted(maps.Keys(cs.brokers)) {
		if seen[id] {
			continue
		}
		old := cs.brokers[id]
		if err := w.closeBroker(id); err != nil {
			return err
		}
		delete(cs.brokers, id)
		// Gone before it caught up, told by the listing alone: the restart is not measured (one told by this capture stays).
		if st := cs.runs[id]; st != nil && !slices.ContainsFunc(w.events, func(e Event) bool { return e.Type == EvBrokerRestarted && e.ID == st.RestartID }) {
			st.RestartID = 0
		}
		held := w.holdLeft(id)
		if err := w.brokerLeft(id, old, topo.Quorum); err != nil {
			return err
		}
		if held {
			w.noteOwed(id)
		}
	}
	return nil
}

func (w *writer) insertStale(id int32, s source.Stale) error {
	_, err := w.exec(`INSERT INTO broker_stale_iv(broker, since, values_at, valid_from) VALUES (?,?,?,?)`, id, s.Since, s.ValuesAt, w.ts)
	return err
}

// staleBrokers writes the brokers that the collection had set aside when this reading was taken
// (Topology.Stale): a silence that goes on writes nothing, a new one opens a row, one that ended
// (the broker answers again, or its dates changed) closes it. It is a state of the collection,
// not a change of the cluster: no event goes with it (the problem broker_mute is the alert).
func (w *writer) staleBrokers(topo *source.Topology) error {
	cs := w.cs
	for _, id := range slices.Sorted(maps.Keys(cs.stale)) {
		if s, ok := topo.Stale[id]; ok && s == cs.stale[id] {
			continue
		}
		if _, err := w.exec(`UPDATE broker_stale_iv SET valid_to = ? WHERE broker = ? AND valid_to IS NULL`, w.ts, id); err != nil {
			return err
		}
		delete(cs.stale, id)
	}
	for _, id := range slices.Sorted(maps.Keys(topo.Stale)) {
		if _, open := cs.stale[id]; open {
			continue
		}
		s := topo.Stale[id]
		if err := w.insertStale(id, s); err != nil {
			return err
		}
		cs.stale[id] = s
	}
	return nil
}

func (w *writer) insertQuorum(q *quorumIV) error {
	_, err := w.exec(`INSERT INTO quorum_iv(leader, leader_epoch, voters, observers, valid_from) VALUES (?,?,?,?,?)`,
		q.leader, q.epoch, q.voters, q.observers, q.since)
	return err
}

func (w *writer) closeQuorum() error {
	_, err := w.exec(`UPDATE quorum_iv SET valid_to = ? WHERE valid_to IS NULL`, w.ts)
	return err
}

func (w *writer) quorum(topo *source.Topology, status string) error {
	cs := w.cs
	old, q := cs.quorum, topo.Quorum
	if q == nil {
		if old == nil || status == CapturePartial {
			return nil
		}
		cs.quorum = nil
		return w.closeQuorum()
	}
	v := &quorumIV{since: w.ts, leader: q.LeaderID, epoch: q.LeaderEpoch, voters: joinInt32(q.Voters), observers: joinInt32(q.Observers)}
	if old != nil {
		if old.leader == v.leader && old.epoch == v.epoch && old.voters == v.voters && old.observers == v.observers {
			return nil
		}
		if err := w.closeQuorum(); err != nil {
			return err
		}
	}
	if err := w.insertQuorum(v); err != nil {
		return err
	}
	cs.quorum = v
	if old == nil {
		return nil
	}
	if old.voters != v.voters {
		if err := w.change(EvQuorumVotersChanged, SevWarn, w.clusterID, map[string]any{"from": splitInt32(old.voters), "to": splitInt32(v.voters)}); err != nil {
			return err
		}
	}
	if old.leader != v.leader {
		return w.change(EvQuorumLeaderChanged, SevWarn, w.clusterID, map[string]any{"from": old.leader, "to": v.leader, "epoch": v.epoch})
	}
	return nil
}

// --- topics and partitions -------------------------------------------------------

func (w *writer) insertTopic(name string, v *topicIV) error {
	// NULL while the configuration was never read, '' once read empty: after
	// a restart, its first reading is still no change.
	var config any = jsonMap(v.config)
	if v.unread {
		config = nil
	}
	_, err := w.exec(`INSERT INTO topic_iv(name, topic_id, internal, partitions, min_isr, config_json, valid_from) VALUES (?,?,?,?,?,?,?)`,
		name, v.id, boolInt(v.internal), v.partitions, v.minISR, config, v.since)
	return err
}

func (w *writer) closeTopic(name string) error {
	_, err := w.exec(`UPDATE topic_iv SET valid_to = ? WHERE name = ? AND valid_to IS NULL`, w.ts, name)
	return err
}

func (w *writer) insertPartition(topic string, id int32, p *partIV) error {
	_, err := w.exec(`INSERT INTO partition_iv(topic, partition, leader, leader_epoch, replicas, isr, offline, adding, removing, valid_from) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		topic, int64(id), int64(p.leader), int64(p.epoch), joinInt32(p.replicas), joinInt32(p.isr), joinInt32(p.offline), joinInt32(p.adding), joinInt32(p.removing), p.since)
	return err
}

func (w *writer) closePartition(topic string, id int32) error {
	_, err := w.exec(`UPDATE partition_iv SET valid_to = ? WHERE topic = ? AND partition = ? AND valid_to IS NULL`, w.ts, topic, int64(id))
	return err
}

func (w *writer) topics(topo *source.Topology) error {
	cs := w.cs
	known, listed := len(cs.topics), 0
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		old := cs.topics[tp.Name]
		absentAt, wasAbsent := cs.absentSince[tp.Name]
		if old != nil {
			listed++
			delete(cs.absentSince, tp.Name) // back
		}
		if tp.Err != "" {
			continue
		}
		if old != nil && old.id != "" && tp.ID != "" && old.id != tp.ID { // deleted and created between two captures
			since := w.cs.lastSeenTs
			if wasAbsent { // held open while absent: the deletion goes back to the last capture that saw it
				since = absentAt
			}
			if err := w.dropTopic(tp.Name, old, since); err != nil {
				return err
			}
			old = nil
		}
		var err error
		if old == nil {
			err = w.createTopic(tp)
		} else {
			err = w.updateTopic(tp, old)
		}
		if err != nil {
			return err
		}
	}
	if listed == known {
		return nil
	}
	names := make(map[string]bool, len(topo.Topics))
	for i := range topo.Topics {
		names[topo.Topics[i].Name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(cs.topics)) {
		if names[name] {
			continue
		}
		// Held: the topic is closed only when the journal of the controllers dates its deletion; otherwise the caller
		// asks the other brokers and closes it (CloseAbsent), so that a late reading never writes a false deletion.
		// The lower bound of the deletion is the last capture that saw the topic, kept from its first absence.
		since := cs.lastSeenTs
		if at, ok := cs.absentSince[name]; ok {
			since = at
		}
		if w.holdAbsent() {
			if _, dated := w.metaDate(EvTopicDeleted, name, since, nil); !dated {
				if _, ok := cs.absentSince[name]; !ok {
					cs.absentSince[name] = since
				}
				w.absent = append(w.absent, name)
				continue
			}
		}
		if err := w.dropTopic(name, cs.topics[name], since); err != nil {
			return err
		}
	}
	return nil
}

func newPartIV(ts int64, p *source.Partition) *partIV {
	return &partIV{since: ts, leader: p.Leader, epoch: p.LeaderEpoch, replicas: cloneInt32(p.Replicas), isr: cloneInt32(p.ISR), offline: cloneInt32(p.Offline),
		adding: cloneInt32(p.Adding), removing: cloneInt32(p.Removing)}
}

func (w *writer) createTopic(tp *source.Topic) error {
	v := &topicIV{since: w.ts, id: tp.ID, internal: tp.Internal, partitions: int32(len(tp.Partitions)), minISR: tp.MinISR,
		config: maps.Clone(tp.Config), unread: tp.ConfigUnread, readAt: tp.ConfigAt, parts: make(map[int32]*partIV, len(tp.Partitions))}
	if err := w.insertTopic(tp.Name, v); err != nil {
		return err
	}
	for i := range tp.Partitions {
		p := &tp.Partitions[i]
		iv := newPartIV(w.ts, p)
		if err := w.insertPartition(tp.Name, p.ID, iv); err != nil {
			return err
		}
		v.parts[p.ID] = iv
	}
	w.cs.topics[tp.Name] = v
	return w.change(EvTopicCreated, SevInfo, tp.Name, map[string]any{"id": tp.ID, "partitions": len(tp.Partitions)})
}

// dropTopic closes a topic; since is the last capture that read it (ts_lo of the event).
func (w *writer) dropTopic(name string, v *topicIV, since int64) error {
	if err := w.closeTopic(name); err != nil {
		return err
	}
	if _, err := w.exec(`UPDATE partition_iv SET valid_to = ? WHERE topic = ? AND valid_to IS NULL`, w.ts, name); err != nil {
		return err
	}
	delete(w.cs.topics, name)
	delete(w.cs.absentSince, name)
	if w.first {
		return nil
	}
	return w.event(EvTopicDeleted, SevWarn, name, since, map[string]any{"id": v.id, "partitions": len(v.parts)})
}

func (w *writer) holdAbsent() bool { return w.exact != nil && w.exact.HoldAbsent }

func (w *writer) updateTopic(tp *source.Topic, old *topicIV) error {
	listed := 0
	before := len(old.parts)
	for i := range tp.Partitions {
		p := &tp.Partitions[i]
		op := old.parts[p.ID]
		if op == nil {
			iv := newPartIV(w.ts, p)
			if err := w.insertPartition(tp.Name, p.ID, iv); err != nil {
				return err
			}
			old.parts[p.ID] = iv
			continue
		}
		listed++
		if w.movesKept { // not read: no end or start of a move can be concluded from the empty lists
			pc := *p
			pc.Adding, pc.Removing = op.adding, op.removing
			p = &pc
		}
		if op.leader == p.Leader && op.epoch == p.LeaderEpoch && slices.Equal(op.replicas, p.Replicas) &&
			slices.Equal(op.isr, p.ISR) && slices.Equal(op.offline, p.Offline) &&
			slices.Equal(op.adding, p.Adding) && slices.Equal(op.removing, p.Removing) {
			continue
		}
		if err := w.closePartition(tp.Name, p.ID); err != nil {
			return err
		}
		iv := newPartIV(w.ts, p)
		if err := w.insertPartition(tp.Name, p.ID, iv); err != nil {
			return err
		}
		if err := w.partitionEvents(tp.Name, p, op); err != nil {
			return err
		}
		old.parts[p.ID] = iv
	}
	if listed < before && !w.holdAbsent() { // a partition cannot be removed in Kafka: a stale answer, or a future one; held, a late reading does not close them
		ids := make(map[int32]bool, len(tp.Partitions))
		for i := range tp.Partitions {
			ids[tp.Partitions[i].ID] = true
		}
		for _, id := range slices.Sorted(maps.Keys(old.parts)) {
			if !ids[id] {
				if err := w.closePartition(tp.Name, id); err != nil {
					return err
				}
				delete(old.parts, id)
			}
		}
	}
	n := int32(len(old.parts))
	// What did not come stands, and what comes for the first time is no change.
	config, minISR := tp.Config, tp.MinISR
	if tp.ConfigUnread {
		config, minISR = old.config, old.minISR
	}
	firstRead := old.unread && !tp.ConfigUnread
	old.unread = old.unread && tp.ConfigUnread
	readAt := old.readAt  // when the configuration in the mirror was last read
	if !tp.ConfigUnread { // read again, or kept by the source: the date it gives
		old.readAt = tp.ConfigAt
	}
	configChanged := !maps.Equal(old.config, config) || old.minISR != minISR
	if old.partitions == n && !configChanged && old.internal == tp.Internal && old.id == tp.ID {
		if firstRead { // read empty, as stored: only its row says unread still
			_, err := w.exec(`UPDATE topic_iv SET config_json = '' WHERE name = ? AND valid_to IS NULL`, tp.Name)
			return err
		}
		return nil
	}
	if err := w.closeTopic(tp.Name); err != nil {
		return err
	}
	v := *old
	v.since, v.id, v.internal, v.partitions, v.minISR, v.config = w.ts, tp.ID, tp.Internal, n, minISR, maps.Clone(config)
	if err := w.insertTopic(tp.Name, &v); err != nil {
		return err
	}
	w.cs.topics[tp.Name] = &v
	if n > old.partitions {
		if err := w.change(EvPartitionsAdded, SevInfo, tp.Name, map[string]any{"from": old.partitions, "to": n}); err != nil {
			return err
		}
	}
	if configChanged && !firstRead {
		return w.configChange(EvTopicConfigChanged, tp.Name, readAt, DiffMaps(old.config, config), map[string]any{"min_isr": minISR})
	}
	return nil
}

func (w *writer) partitionEvents(topic string, p *source.Partition, old *partIV) error {
	subject := source.PartitionKey(topic, p.ID)
	var err error
	switch {
	case old.leader == p.Leader:
	case p.Leader < 0:
		err = w.change(EvPartitionOffline, SevSevere, subject, map[string]any{"from": old.leader, "isr": orEmpty(p.ISR)})
	case old.leader < 0:
		err = w.change(EvPartitionOnline, SevInfo, subject, map[string]any{"to": p.Leader, "epoch": p.LeaderEpoch})
	default:
		err = w.change(EvLeaderChanged, SevInfo, subject, map[string]any{"from": old.leader, "to": p.Leader, "epoch": p.LeaderEpoch})
	}
	if err != nil {
		return err
	}
	if out := diffInt32(old.isr, p.ISR); len(out) > 0 {
		if err := w.change(EvISRShrunk, SevWarn, subject, map[string]any{"removed": out, "isr": orEmpty(p.ISR)}); err != nil {
			return err
		}
	}
	if in := diffInt32(p.ISR, old.isr); len(in) > 0 {
		if err := w.change(EvISRExpanded, SevInfo, subject, map[string]any{"added": in, "isr": orEmpty(p.ISR)}); err != nil {
			return err
		}
	}
	moving, moved := len(old.adding)+len(old.removing) > 0, len(p.Adding)+len(p.Removing) > 0
	if moved && !moving {
		if err := w.movesChange(EvReassignStarted, subject, map[string]any{"adding": orEmpty(p.Adding), "removing": orEmpty(p.Removing)}); err != nil {
			return err
		}
	}
	if moving && !moved {
		if err := w.movesChange(EvReassignFinished, subject, map[string]any{"replicas": orEmpty(p.Replicas)}); err != nil {
			return err
		}
	}
	if !slices.Equal(old.replicas, p.Replicas) {
		return w.change(EvReplicasChanged, SevInfo, subject, map[string]any{"from": orEmpty(old.replicas), "to": orEmpty(p.Replicas)})
	}
	return nil
}

// --- groups ----------------------------------------------------------------------

func (w *writer) insertGroup(name string, g *groupIV) error {
	_, err := w.exec(`INSERT INTO group_iv(name, state, type, protocol_type, protocol, coordinator, members_json, valid_from) VALUES (?,?,?,?,?,?,?,?)`,
		name, g.state, g.typ, g.protoType, g.proto, g.coordinator, g.members, g.since)
	return err
}

func (w *writer) closeGroup(name string) error {
	_, err := w.exec(`UPDATE group_iv SET valid_to = ? WHERE name = ? AND valid_to IS NULL`, w.ts, name)
	return err
}

// unlistedReadings is how many complete readings without a group close it, when one alone does not say it is gone: its
// partition of __consumer_offsets has just had its leader back, or the caller holds what a reading lacks (Exact.HoldAbsent).
const unlistedReadings = 2

func (w *writer) groups(topo *source.Topology) error {
	cs := w.cs
	known, listed := len(cs.groups), 0
	for i := range topo.Groups {
		g := &topo.Groups[i]
		old := cs.groups[g.Name]
		if old != nil {
			listed++
			delete(cs.unlisted, g.Name) // whatever its state, it is there
			// Listed but not described: its coordinator did not answer.
			if topo.GroupsIncomplete && g.ProtocolType == "" && old.protoType != "" {
				continue
			}
			// In the middle of a rebalance that the stream tells: the group stays as it was until the
			// record of the rebalance (or the grace is over), and nothing is deduced meanwhile.
			if w.exact.inFlight(g) {
				first, in := cs.flight[g.Name]
				if !in {
					first = w.ts
					cs.flight[g.Name] = first
				}
				if w.ts-first < flightGrace.Milliseconds() {
					continue
				}
			}
		}
		delete(cs.flight, g.Name)
		v := &groupIV{since: w.ts, state: g.State, typ: g.Type, protoType: g.ProtocolType, proto: g.Protocol,
			coordinator: g.Coordinator, members: jsonMembers(g.Members)}
		if old != nil {
			if old.state == v.state && old.typ == v.typ && old.protoType == v.protoType && old.proto == v.proto &&
				old.coordinator == v.coordinator && old.members == v.members {
				continue
			}
			if err := w.closeGroup(g.Name); err != nil {
				return err
			}
		}
		if err := w.insertGroup(g.Name, v); err != nil {
			return err
		}
		cs.groups[g.Name] = v
		if old == nil {
			if err := w.change(EvGroupCreated, SevInfo, g.Name, map[string]any{"state": g.State, "type": g.Type}); err != nil {
				return err
			}
			continue
		}
		// The stream of __consumer_offsets, when its rebalance explains the change, says it.
		explained := w.exact.explains(g)
		if old.state != v.state && !explained {
			if err := w.change(EvGroupStateChanged, SevInfo, g.Name, map[string]any{"from": old.state, "to": v.state}); err != nil {
				return err
			}
		}
		// Nobody coming and nobody leaving (the partitions moved between the same members) is kept in
		// the history of the group but is no event: the journal would only say "3 → 3".
		if old.members != v.members && !explained {
			if diff := membersDiff(parseMembers(old.members), g.Members); len(diff["joined"].([]string))+len(diff["left"].([]string)) > 0 {
				if err := w.change(EvGroupMembersChanged, SevInfo, g.Name, diff); err != nil {
					return err
				}
			}
		}
	}
	if listed == known {
		return nil
	}
	names := make(map[string]bool, len(topo.Groups))
	for i := range topo.Groups {
		names[topo.Groups[i].Name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(cs.groups)) {
		if names[name] {
			continue
		}
		gone, held := cs.unlisted[name]
		if !held {
			gone = unlistedGroup{left: 1, since: cs.lastSeenTs}
			if w.holdAbsent() {
				// While a coordinator hands its groups over to another (a preferred leader election is enough), neither lists
				// them and no error says so.
				gone.left = unlistedReadings
			}
		}
		// A partial reading closes nothing: it only says since when the group is not seen.
		if topo.GroupsIncomplete {
			cs.unlisted[name] = gone
			continue
		}
		// Its partition of __consumer_offsets has no leader: nothing says it is gone. Once the leader is back, the group
		// needs two complete readings without it (the listing lags the election) before it is closed.
		if topo.GroupUnread(name) {
			gone.left = unlistedReadings
		} else {
			gone.left--
		}
		if gone.left > 0 {
			cs.unlisted[name] = gone
			continue
		}
		delete(cs.unlisted, name)
		if err := w.closeGroup(name); err != nil {
			return err
		}
		state := cs.groups[name].state
		delete(cs.groups, name)
		delete(cs.flight, name)
		if w.first {
			continue
		}
		if err := w.event(EvGroupDeleted, SevInfo, name, gone.since, map[string]any{"state": state}); err != nil {
			return err
		}
	}
	return nil
}

// membersDiff describes a change of members for the journal.
func membersDiff(old, cur []source.Member) map[string]any {
	ids := func(m []source.Member) map[string]bool {
		out := make(map[string]bool, len(m))
		for i := range m {
			out[m[i].ID] = true
		}
		return out
	}
	was, is := ids(old), ids(cur)
	joined, left := []string{}, []string{}
	for _, id := range slices.Sorted(maps.Keys(is)) {
		if !was[id] {
			joined = append(joined, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(was)) {
		if !is[id] {
			left = append(left, id)
		}
	}
	return map[string]any{"from": len(old), "to": len(cur), "joined": joined, "left": left}
}

// --- metrics ---------------------------------------------------------------------

// beyondDeadBand reports a size that moved by more than deadBand, or that
// appeared or vanished.
func beyondDeadBand(old, cur int64) bool {
	if old == cur {
		return false
	}
	if old <= 0 || cur < 0 {
		return true
	}
	d := cur - old
	if d < 0 {
		d = -d
	}
	return float64(d)/float64(old) > deadBand
}

func (w *writer) insertLogDir(k logdirKey, v *logdirVal) error {
	_, err := w.exec(`INSERT OR REPLACE INTO logdir_metric(ts, broker, dir, total, usable, used) VALUES (?,?,?,?,?,?)`,
		v.ts, k.broker, k.dir, nullNeg(v.total), nullNeg(v.usable), nullNeg(v.used))
	return err
}

func (w *writer) logDirs(topo *source.Topology) error {
	cs := w.cs
	for i := range topo.LogDirs {
		d := &topo.LogDirs[i]
		if d.Err != "" || d.Offline {
			continue // no measure
		}
		used := int64(-1)
		if d.Total >= 0 && d.Usable >= 0 {
			used = d.Total - d.Usable
		}
		k := logdirKey{d.Broker, d.Dir}
		old := cs.logdirs[k]
		if old != nil && w.ts-old.ts < logdirMaxAge && old.total == d.Total && !beyondDeadBand(old.used, used) {
			continue
		}
		v := &logdirVal{ts: w.ts, total: d.Total, usable: d.Usable, used: used}
		if err := w.insertLogDir(k, v); err != nil {
			return err
		}
		cs.logdirs[k] = v
	}
	return nil
}

func (w *writer) insertReplica(k replicaKey, size int64) error {
	_, err := w.exec(`INSERT OR REPLACE INTO replica_size(topic, partition, broker, size, ts) VALUES (?,?,?,?,?)`,
		k.topic, int64(k.partition), int64(k.broker), size, w.ts)
	return err
}

// replicaSizes keeps the current size of each replica: at 300,000 replicas
// that all grow, a row is rewritten only past the dead band. The mirror
// holds the size last written, so that a slow drift ends up written.
func (w *writer) replicaSizes(topo *source.Topology, status string) error {
	if len(topo.ReplicaSizes) == 0 {
		return nil
	}
	cs := w.cs
	known, listed := len(cs.replicas), 0
	for i := range topo.ReplicaSizes {
		r := &topo.ReplicaSizes[i]
		k := replicaKey{r.Topic, r.Partition, r.Broker}
		size, ok := cs.replicas[k]
		if ok {
			listed++
			if !beyondDeadBand(size, r.Size) {
				continue
			}
		}
		if err := w.insertReplica(k, r.Size); err != nil {
			return err
		}
		cs.replicas[k] = r.Size
	}
	if listed >= known || status == CapturePartial {
		return nil
	}
	seen := make(map[replicaKey]bool, len(topo.ReplicaSizes))
	for i := range topo.ReplicaSizes {
		r := &topo.ReplicaSizes[i]
		seen[replicaKey{r.Topic, r.Partition, r.Broker}] = true
	}
	off := offlineBrokers(topo) // a failed directory lists no replica: they keep their last size, they are not gone
	for k := range cs.replicas {
		if seen[k] || off[k.broker] {
			continue
		}
		if _, err := w.exec(`DELETE FROM replica_size WHERE topic = ? AND partition = ? AND broker = ?`, k.topic, int64(k.partition), int64(k.broker)); err != nil {
			return err
		}
		delete(cs.replicas, k)
	}
	return nil
}

// keptConfig is what the history keeps of the configuration of a broker: the keys followed, and every other ordinary
// setting away from the default of Kafka. Nothing of a secret nor of a path of a key store.
func keptConfig(b *source.Broker) map[string]string {
	if len(b.Settings) == 0 {
		return b.Config
	}
	out := maps.Clone(b.Config)
	for _, e := range b.Settings {
		if _, followed := b.Config[e.Key]; followed {
			continue // the value followed stands: a source that keeps its settings from an older reading does not undo it
		}
		if e.Source != source.ConfigDefault && source.Kind(e.Key, e.Sensitive) == source.KindOrdinary {
			if out == nil {
				out = map[string]string{}
			}
			out[e.Key] = e.Value
		}
	}
	return out
}

// withoutNewlyKept drops, at the first capture that keeps every setting, the keys that appear without being followed:
// the broker held them before.
func withoutNewlyKept(diff []map[string]string, followed map[string]string) []map[string]string {
	out := diff[:0:0]
	for _, d := range diff {
		_, had := d["from"]
		if _, ok := followed[d["key"]]; had || ok {
			out = append(out, d)
		}
	}
	return out
}

// recentKeptKeys are the keys that the source began to keep after others: a broker that has always had them shows them for the first
// time, which is no change of its configuration. A key that is not here and appears (a throttle, a retention set) is a change. Each
// version that adds a key to those kept adds it here.
var recentKeptKeys = map[string]bool{
	"listeners": true, "advertised.listeners": true, "listener.security.protocol.map": true, "inter.broker.listener.name": true, // v31
	"auto.leader.rebalance.enable": true, "leader.imbalance.check.interval.seconds": true, // v31, F2a
	"offsets.retention.minutes": true, // v32, B3b
}

// withoutAppeared drops from a difference of configurations the keys of recentKeptKeys that the new one has and the old one had not.
func withoutAppeared(diff []map[string]string) []map[string]string {
	out := diff[:0:0]
	for _, d := range diff {
		if _, had := d["from"]; !had && recentKeptKeys[d["key"]] {
			continue
		}
		out = append(out, d)
	}
	return out
}
