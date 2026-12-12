package collector

import (
	"cmp"
	"context"
	"hash/maphash"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/metalog"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// MetaLogHealth is the state of the reading of the log of the metadata (__cluster_metadata), as the state of the
// collection tells it. Left out where the cluster declares no controllers.
type MetaLogHealth struct {
	// State is starting, live, denied (the controller refuses the account: Right says which right it lacks),
	// failing (another error, or a connection that cannot be built) or closed. While it is neither live nor
	// starting, the events keep the dates of the captures, as without the log.
	State string `json:"state"`
	// Right is the right that is missing (ClusterAction or Describe) when the state is denied.
	Right string `json:"right,omitempty"`
	// Error is the last error of the reading, ErrorAt its date (ms): they stay once the reader is live again.
	Error   string `json:"error,omitempty"`
	ErrorAt int64  `json:"error_at,omitempty"`
	// StartedAt is when the reading began (ms): what was written before is not in it.
	StartedAt int64 `json:"started_at"`
	// Offset is the offset the reader stands at (every record below it was read or was there before the start), and
	// HighWatermark the one the controller last gave; -1 while they are not known.
	Offset        int64 `json:"offset"`
	HighWatermark int64 `json:"high_watermark"`
	// CaughtUpAt is the last time (ms) the reader had read up to the high watermark, 0 before it did.
	CaughtUpAt int64 `json:"caught_up_at,omitempty"`
	// Gaps counts the stretches of the log that were gone when the reader asked for them.
	Gaps uint64 `json:"gaps,omitempty"`
	// LastGapAt is when the latest of them ended, that is when the reader resumed (ms), 0 before the first.
	LastGapAt int64 `json:"last_gap_at,omitempty"`
	// Overflows counts the captures whose events kept their bounds, with no date, because the records of their
	// window did not fit in the buffer (200,000 entries): a rebalance of a whole large cluster at once. It is not a gap
	// of the log.
	Overflows uint64 `json:"overflows,omitempty"`
	// The records the decoder set aside (a type or a version it does not know, an incomplete record), by type and
	// version, and the batches it skipped for being compressed: a format that Kafka changed.
	metalog.Counts
}

// Unreadable says that the log cannot be read and that Koncierge goes on with the captures: the controller refuses the
// account, or fails. A reader that has not answered yet is not.
func (h *MetaLogHealth) Unreadable() bool {
	return h != nil && (h.State == metalog.Denied.String() || h.State == metalog.Failing.String())
}

// metaLogHealth words the status of a reader.
func metaLogHealth(s metalog.Status) *MetaLogHealth {
	h := &MetaLogHealth{State: s.State.String(), Right: s.Right, Error: s.Error, StartedAt: s.StartedAt.UnixMilli(),
		Offset: s.Next, HighWatermark: s.HW, Gaps: s.Gaps, Counts: s.Counts}
	if !s.ErrorAt.IsZero() {
		h.ErrorAt = s.ErrorAt.UnixMilli()
	}
	if !s.LastGap.To.IsZero() {
		h.LastGapAt = s.LastGap.To.UnixMilli()
	}
	if !s.CaughtUpAt.IsZero() {
		h.CaughtUpAt = s.CaughtUpAt.UnixMilli()
	}
	return h
}

// StartMetaLog opens the reading of the log of the metadata, when the cluster declares its controllers, and closes it
// with ctx. Run calls it before the first capture; it is exported for the tests that drive the cycles by hand. A
// connection that cannot be built does not stop the collection: it is a reader that fails, and says why.
//
// When the last capture of the history kept a position of the reader, the log is read again from it (see
// metaResume) and StartMetaLog waits, metaResumeWait at most, for the reader to have read to the end: the first
// capture then takes the records of the stop, and dates the events of the stop with them. Without a position the
// reading starts at the end of the log, as before. It holds topoMu all along: no capture is made before the wait ends.
func (c *Cluster) StartMetaLog(ctx context.Context) {
	if c.cfg.Controller == nil {
		return
	}
	// The lock is held to the end of the wait: a capture made before it (a refresh a user asks for) would bound the
	// events of the stop without a word, or clear the position that is not used yet. A refresh waits for it, ten
	// seconds at most (metaResumeWait); nothing that holds topoMu waits for what a caller of this holds.
	c.topoMu.Lock()
	defer c.topoMu.Unlock()
	resume := c.metaResume(ctx)
	c.metaTrail = metaTrail{}
	if resume == nil && c.hist != nil {
		// A stop with no position kept: what the log held meanwhile is not read, the count of the restarts is a floor.
		if last, err := c.hist.LastCapture(ctx); err == nil && last != nil {
			c.metaTrail.loss = &[2]int64{last.TS, max(c.clk.Now().UnixMilli(), last.TS+1)}
		}
	}
	if resume != nil { // the log is read from what the last capture consumed: it covers the window of the next one
		c.metaTrail = metaTrail{live: true, ids: topicIDs(resume.State), prev: resume.State}
	}
	c.startMetaLogFrom(ctx, resume)
	if resume != nil {
		c.awaitReplay(ctx)
	}
}

// metaResumeWait is how long StartMetaLog waits for the reader to read the log again to its end.
var metaResumeWait = 10 * time.Second

// metaResume is the position that the last capture kept, nil without one (or when the history cannot say).
func (c *Cluster) metaResume(ctx context.Context) *store.MetaResume {
	if c.hist == nil {
		return nil
	}
	r, err := c.hist.MetaResume(ctx)
	if err != nil {
		c.log.Warn("the position of the log of the metadata cannot be read, the reading starts at its end", "err", err)
		return nil
	}
	if r == nil {
		// A first start has no capture before it and nothing to say; else the last capture removed the position (the
		// reader was not live then, the records that waited were too many, or a list of them was cut).
		if last, err := c.hist.LastCapture(ctx); err == nil && last != nil {
			c.log.Info("the last capture kept no position of the log of the metadata, so it is read from its end: the events of the stop of Koncierge keep the bounds of the captures around it")
		}
	}
	return r
}

// awaitReplay waits for the reader to have read the log of the stop: it is live and has stood at the high watermark
// once. A reader that is refused or fails, a context that ends or the delay end the wait: the first capture is then
// made, and the events of the stop keep the bounds of the captures around it.
func (c *Cluster) awaitReplay(ctx context.Context) {
	c.mu.RLock()
	rd := c.metaLog
	c.mu.RUnlock()
	if rd == nil {
		return
	}
	deadline := time.Now().Add(metaResumeWait)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		switch st := rd.Status(); {
		case st.State == metalog.Live && !st.CaughtUpAt.IsZero():
			return
		case st.State == metalog.Denied || st.State == metalog.Failing || st.State == metalog.Closed:
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.log.Warn("the log of the metadata is not read to its end yet, the first capture is made without waiting for it", "wait", metaResumeWait)
}

// startMetaLog opens the reader, with what the collector remembers of the log already started over by the caller.
func (c *Cluster) startMetaLog(ctx context.Context) { c.startMetaLogFrom(ctx, nil) }

// startMetaLogFrom is startMetaLog, reading from the position of resume when there is one.
func (c *Cluster) startMetaLogFrom(ctx context.Context, resume *store.MetaResume) {
	o := c.metaOpts
	buf := newMetaBuffer()
	o.Clock, o.Sink = c.clk, func(changes []metalog.Change) { c.metaSink(buf, changes) }
	if resume != nil {
		o.From, o.FromAt = &metalog.Position{Offset: resume.Pos.Offset, Epoch: resume.Pos.Epoch}, time.UnixMilli(resume.At)
	}
	var rd *metalog.Reader
	opts, err := kafkaclient.Options(c.cfg.ControllerCluster())
	if err == nil {
		rd, err = metalog.Start(ctx, opts, o)
	}
	var failed *MetaLogHealth
	if err != nil {
		c.log.Warn("the log of the metadata did not start, the captures are used", "err", err)
		now := c.clk.Now().UnixMilli()
		failed = &MetaLogHealth{State: metalog.Failing.String(), Error: err.Error(), ErrorAt: now, StartedAt: now, Offset: -1, HighWatermark: -1}
	}
	c.mu.Lock()
	c.metaLog, c.metaFailed, c.metaBuf, c.metaCtx = rd, failed, buf, ctx
	c.mu.Unlock()
}

// stopMetaLog closes the reader the collector opened.
func (c *Cluster) stopMetaLog() {
	c.mu.Lock()
	rd := c.metaLog
	c.metaLog, c.metaFailed, c.metaBuf = nil, nil, nil
	c.mu.Unlock()
	if rd != nil {
		rd.Close()
	}
}

// MetaLogHealth is the state of the reading of the log of the metadata, nil when the cluster declares no controllers.
func (c *Cluster) MetaLogHealth() *MetaLogHealth {
	c.mu.RLock()
	rd, failed, buf := c.metaLog, c.metaFailed, c.metaBuf
	c.mu.RUnlock()
	if rd != nil {
		h := metaLogHealth(rd.Status())
		if buf != nil {
			h.Overflows = buf.Overflows()
		}
		return h
	}
	return failed
}

// ---------------------------------------------------------------- the dates of the events

// The log of the metadata dates the events that a capture deduces; the capture keeps their content. What the
// reader hands over goes to a buffer (metaBuffer); a capture takes the records up to its own date, and dates
// with them (metaDates) the events whose value they tell, if the log covered its window.

// configAsker is the part of a source that reads Kafka which has a configuration read again at the next
// capture (source.Kafka); another source reads them at every capture.
type configAsker interface {
	AskConfig(topic string)
	AskBrokerConfigs()
}

// The bounds of the buffer: it holds what a capture can still use, not the log. A rebalance of a whole cluster
// writes a record or more for each of its 100,000 partitions between two captures.
const (
	// metaMaxEntries is the most entries the buffer holds in all. An entry is a record in one list: a record that
	// tells an ISR and a leader is in two.
	metaMaxEntries = 200_000
	// metaKeepRun is how many records of ISR, and of leader, the buffer keeps for a partition: the flaps of a
	// replica and the round trips of a leader are told from the run of the records.
	metaKeepRun = 16
	// metaKeepRuns is how many records of the run of a broker the buffer keeps: registrations, requests for a controlled
	// shutdown and isolements, none folded into another.
	metaKeepRuns = 16
	// metaKeepValues is how many records of other values the buffer keeps for the other subjects: a change that went
	// through more of them than these is not one transition, and is not dated.
	metaKeepValues = 4
)

// metaRec is a record of the log in a list of the buffer, with the instant it came to the collector.
type metaRec struct {
	*metalog.Change
	// seen is when the record came (ms, the clock of the collector): a capture takes the records that came up to its
	// own date, whatever the clock of the controller says (TimeMs is only the date the event is given).
	seen int64
}

// metaList is what the buffer holds for one subject: the records that can date an event about it, in the order of
// the log, the newest last.
type metaList struct {
	// recs are the records no capture has taken yet (the window of the next one).
	recs []metaRec
	// ctx is the last record that a capture taken before has had: the value the subject had before recs, which the
	// capture before may not have read yet (the broker that answers applies the log a moment late). It is what the
	// buffer holds of the past, and counts as an entry. Nil for a subject with no record since the reader began.
	ctx *metaRec
	// cut says that older records were let go for the bound: the list begins in the middle of the story.
	cut bool
	// ctxLost says that the context of the subject was let go for the bound (or with a window that was lost): the value
	// before recs is not known, and no date is given for it.
	ctxLost bool
}

// all gives the records of a list, none for a subject without one.
func (l *metaList) all() []metaRec {
	if l == nil {
		return nil
	}
	return l.recs
}

// entries is what the list weighs in the bound: its records and its context.
func (l *metaList) entries() int {
	n := len(l.recs)
	if l.ctx != nil {
		n++
	}
	return n
}

type cfgKey struct {
	resource  int8
	name, key string
}

type partKey struct {
	topic     string
	partition int32
}

// The kinds of list, to tell the subjects whose context was let go.
const (
	kindCreated = iota
	kindRemoved
	kindConfig
	kindBroker
	kindRun
	kindISR
	kindLeader
	kindReplicas
	kindReassign
)

// forgot names a subject of a list for the set of the subjects whose context was let go.
type forgot struct {
	kind int
	key  any
}

// metaMaps are the lists of the records, each by the subject it dates. Only the records that a capture can use
// are in them (an entry is useful when At or trips reads it). A list holds the records of its subject that tell a
// value other than the one before (a record that tells the same value again says nothing and is not kept, except
// for an ISR and a leader, where each record is a step of a flap or a round trip), at most metaKeepValues of them,
// or metaKeepRun for an ISR and a leader, since a flap or a round trip is told from the run.
type metaMaps struct {
	created, removed map[string]*metaList // by id of the topic (kafkaclient.TopicIDString)
	configs          map[cfgKey]*metaList
	brokers          map[int32]*metaList
	runs             map[int32]*metaList // the runs of the brokers (never folded: see metaKeepRuns)
	isr, leaders     map[partKey]*metaList
	replicas         map[partKey]*metaList
	reassign         map[partKey]*metaList
}

func newMetaMaps() metaMaps {
	return metaMaps{created: map[string]*metaList{}, removed: map[string]*metaList{}, configs: map[cfgKey]*metaList{},
		brokers: map[int32]*metaList{}, runs: map[int32]*metaList{}, isr: map[partKey]*metaList{}, leaders: map[partKey]*metaList{},
		replicas: map[partKey]*metaList{}, reassign: map[partKey]*metaList{}}
}

// metaBuffer holds the records that no capture has taken yet, and the last one each subject had when one did (its
// context), within the bounds above. Past metaMaxEntries a record that would need a new entry is let go once the
// contexts that are not needed are (a subject that loses its context is not dated the next time: see forgotten) and
// the window it belongs to is lost: the capture that takes it is not covered (its events keep their bounds, with no
// date, flap or round trip), and the overflow is counted.
type metaBuffer struct {
	mu sync.Mutex
	metaMaps
	n int // entries held, contexts included
	// max and keep are the bounds (zero: the constants above); the tests set smaller ones.
	max, keep int
	// lost says that a record was let go: lostFrom and lostTo are the instants (ms) the first and the last of them
	// came.
	lost             bool
	lostFrom, lostTo int64
	// took is the span (ms) of the window that the last take found lost: the capture writes it as a gap.
	tookFrom, tookTo int64
	overflows        uint64 // the captures that went without dates for want of room
	// forgotten are the subjects whose context may be gone: it was let go for room, or a record of theirs was. A
	// subject with no list and not in it has had no record since the reader began: its value is that of the capture
	// before. It empties as the captures take records of its subjects. It holds hashes of the subjects, not the
	// subjects (a clash would only forget one more), since an overflow can forget as many as it lets records go.
	forgotten map[uint64]struct{}
	seed      maphash.Seed
	// swept says that the buffer has no context left to let go for room (until the next take).
	swept bool
}

func newMetaBuffer() *metaBuffer {
	return &metaBuffer{metaMaps: newMetaMaps(), forgotten: map[uint64]struct{}{}, seed: maphash.MakeSeed()}
}

func (b *metaBuffer) limit() int {
	if b.max > 0 {
		return b.max
	}
	return metaMaxEntries
}

func (b *metaBuffer) run() int {
	if b.keep > 0 {
		return b.keep
	}
	return metaKeepRun
}

// frontier is the offset a restart can read the log from without missing what no capture has taken: the lowest of
// delivered (the offset below which the reader handed every record over) and the offsets of the records that wait
// in the buffer, the next capture's. It is false when the buffer cannot say: a record was let go for room and its
// window is not taken yet, or a list begins in the middle of its story (it let its oldest records go): a read again
// from a later offset would show a story that begins later than it did, and date it as a whole.
func (b *metaBuffer) frontier(delivered int64) (int64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lost {
		return 0, false
	}
	off, whole := delivered, true
	off, whole = oldestOffset(b.created, off, whole)
	off, whole = oldestOffset(b.removed, off, whole)
	off, whole = oldestOffset(b.configs, off, whole)
	off, whole = oldestOffset(b.brokers, off, whole)
	off, whole = oldestOffset(b.runs, off, whole)
	off, whole = oldestOffset(b.isr, off, whole)
	off, whole = oldestOffset(b.leaders, off, whole)
	off, whole = oldestOffset(b.replicas, off, whole)
	off, whole = oldestOffset(b.reassign, off, whole)
	return off, whole
}

// oldestOffset lowers off to the offset of the oldest record that the lists of m hold, and says false when a list
// does not begin its story: it is cut, or its context was let go. It is for the records a capture took.
func (m *metaMaps) oldestOffset(off int64) (int64, bool) {
	whole := true
	for _, f := range []func(int64, bool) (int64, bool){
		func(o int64, w bool) (int64, bool) { return oldestTaken(m.created, o, w) },
		func(o int64, w bool) (int64, bool) { return oldestTaken(m.removed, o, w) },
		func(o int64, w bool) (int64, bool) { return oldestTaken(m.configs, o, w) },
		func(o int64, w bool) (int64, bool) { return oldestTaken(m.brokers, o, w) },
		func(o int64, w bool) (int64, bool) { return oldestTaken(m.isr, o, w) },
		func(o int64, w bool) (int64, bool) { return oldestTaken(m.leaders, o, w) },
		func(o int64, w bool) (int64, bool) { return oldestTaken(m.replicas, o, w) },
		func(o int64, w bool) (int64, bool) { return oldestTaken(m.reassign, o, w) },
	} {
		off, whole = f(off, whole)
	}
	return off, whole
}

func oldestTaken[K comparable](m map[K]*metaList, off int64, whole bool) (int64, bool) {
	for _, l := range m {
		if len(l.recs) == 0 {
			continue
		}
		off = min(off, l.recs[0].Offset)
		whole = whole && !l.cut && !l.ctxLost
	}
	return off, whole
}

// oldestOffset lowers off to the offset of the oldest record that a list of m waits with, and says false when a
// list is cut.
func oldestOffset[K comparable](m map[K]*metaList, off int64, whole bool) (int64, bool) {
	for _, l := range m {
		if len(l.recs) == 0 {
			continue
		}
		off = min(off, l.recs[0].Offset)
		whole = whole && !l.cut
	}
	return off, whole
}

// Overflows is the number of captures that went without dates because the buffer was full.
func (b *metaBuffer) Overflows() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.overflows
}

// forget notes that the context of a subject may be gone, forgets that it is when a capture has a record of it
// (remember), and says whether it may be (forgets).
func (b *metaBuffer) forget(kind int, key any)   { b.forgotten[b.hash(kind, key)] = struct{}{} }
func (b *metaBuffer) remember(kind int, key any) { delete(b.forgotten, b.hash(kind, key)) }
func (b *metaBuffer) forgets(kind int, key any) bool {
	_, gone := b.forgotten[b.hash(kind, key)]
	return gone
}
func (b *metaBuffer) hash(kind int, key any) uint64 {
	return maphash.Comparable(b.seed, forgot{kind, key})
}

// room says whether an entry can be added. A buffer that is full lets the contexts go first: those of subjects that
// have no record waiting, then the others, which leaves their next window with no date.
func (b *metaBuffer) room() bool {
	if b.n >= b.limit() && !b.swept {
		n := b.n
		b.shed(b.limit() - max(b.limit()/10, 1))
		b.swept = b.n == n // nothing was left to free
	}
	return b.n < b.limit()
}

// shed lets contexts go until the buffer holds target entries or no context is left.
func (b *metaBuffer) shed(target int) {
	for pass := 0; pass < 2; pass++ {
		shedMap(b, kindCreated, b.created, pass, target)
		shedMap(b, kindRemoved, b.removed, pass, target)
		shedMap(b, kindConfig, b.configs, pass, target)
		shedMap(b, kindBroker, b.brokers, pass, target)
		shedMap(b, kindRun, b.runs, pass, target)
		shedMap(b, kindISR, b.isr, pass, target)
		shedMap(b, kindLeader, b.leaders, pass, target)
		shedMap(b, kindReplicas, b.replicas, pass, target)
		shedMap(b, kindReassign, b.reassign, pass, target)
	}
}

// shedMap lets go the contexts of a map: pass 0 those of the lists that have no record (the list goes), pass 1 those of
// the others. It stops at target entries.
func shedMap[K comparable](b *metaBuffer, kind int, m map[K]*metaList, pass, target int) {
	for k, l := range m {
		if b.n <= target {
			return
		}
		switch {
		case l.ctx == nil:
		case len(l.recs) == 0 && pass == 0:
			delete(m, k)
			b.forget(kind, k)
			b.n--
		case len(l.recs) > 0 && pass == 1:
			l.ctx, l.ctxLost = nil, true
			b.n--
		}
	}
}

// metaPut adds a record to the list of a subject. A record that tells the same value as the newest the list holds
// (same), the context included, is not kept. A list that is full lets its oldest go and says it is cut. A subject
// with no list needs an entry: when there is no room for it the record is let go, and the subject forgotten.
func metaPut[K comparable](b *metaBuffer, m map[K]*metaList, kind int, k K, ch *metalog.Change, keep int, seen int64, same func(a, b *metalog.Change) bool) {
	rec := metaRec{Change: ch, seen: seen}
	l := m[k]
	if l != nil {
		last := l.ctx
		if n := len(l.recs); n > 0 {
			last = &l.recs[n-1]
		}
		if last != nil && same(last.Change, ch) {
			return
		}
		if len(l.recs) >= keep {
			copy(l.recs, l.recs[1:])
			l.recs[len(l.recs)-1], l.cut = rec, true
			return
		}
	}
	if !b.room() {
		if !b.lost {
			b.lost, b.lostFrom = true, seen
		}
		b.lostTo = max(b.lostTo, seen)
		b.forget(kind, k)
		return
	}
	if l = m[k]; l == nil { // room() may have let the list go: it held a context only
		l = &metaList{ctxLost: b.forgets(kind, k)}
		m[k] = l
	}
	l.recs = append(l.recs, rec)
	b.n++
}

// The values of the lists: two records that tell the same one are not both kept.
func sameTopic(a, b *metalog.Change) bool   { return a.TopicName == b.TopicName }
func sameRemoval(a, b *metalog.Change) bool { return true }
func sameConfig(a, b *metalog.Change) bool {
	return (a.ConfigValue == nil && b.ConfigValue == nil) || (a.ConfigValue != nil && b.ConfigValue != nil && *a.ConfigValue == *b.ConfigValue)
}

// sameBroker: left (fenced or unregistered) is one value; registered and unfenced are two, since a broker that has
// just registered is fenced and is listed by Metadata at its unfencing.
func sameBroker(a, b *metalog.Change) bool { return brokerClass(a) == brokerClass(b) }

// The classes of the records of a broker.
const (
	brokerLeft       = iota // fenced or unregistered
	brokerRegistered        // registered (and fenced, until it is unfenced)
	brokerUnfenced
)

func brokerClass(ch *metalog.Change) int {
	switch {
	case ch.Type == metalog.TypeUnregisterBroker || ch.Fenced == 1:
		return brokerLeft
	case ch.Type == metalog.TypeRegisterBroker:
		return brokerRegistered
	}
	return brokerUnfenced
}

func sameReplicas(a, b *metalog.Change) bool { return slices.Equal(a.Replicas, b.Replicas) }

func sameReassign(a, b *metalog.Change) bool {
	same := func(x, y []int32) bool { return (x == nil) == (y == nil) && sameSet(x, y) }
	return same(a.Adding, b.Adding) && same(a.Removing, b.Removing) && (a.Replicas == nil) == (b.Replicas == nil) && slices.Equal(a.Replicas, b.Replicas)
}

// sameRun is for the lists that keep the newest records: none is ever the same, they are all kept.
func sameRun(a, b *metalog.Change) bool { return false }

// add keeps the records that can date an event, each in the lists it serves. The configuration of the whole cluster
// (no name) dates none, since the capture reads the configuration of each topic and of each broker; nor does a
// resource that is neither a topic nor a broker; a registration change that does not fence or unfence says nothing
// to At; a partition change that sets no ISR, leader, replicas, adding or removing is of no use either. seen is
// when the records came.
func (b *metaBuffer) add(changes []metalog.Change, seen int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range changes {
		ch := &changes[i]
		switch ch.Type {
		case metalog.TypeTopic:
			metaPut(b, b.created, kindCreated, kafkaclient.TopicIDString(ch.TopicID), own(ch), metaKeepValues, seen, sameTopic)
		case metalog.TypeRemoveTopic:
			metaPut(b, b.removed, kindRemoved, kafkaclient.TopicIDString(ch.TopicID), own(ch), metaKeepValues, seen, sameRemoval)
		case metalog.TypeConfig:
			if ch.ResourceName != "" && (ch.ResourceType == resTopic || ch.ResourceType == resBroker) {
				metaPut(b, b.configs, kindConfig, cfgKey{ch.ResourceType, ch.ResourceName, ch.ConfigKey}, own(ch), metaKeepValues, seen, sameConfig)
			}
		case metalog.TypeRegisterBroker, metalog.TypeUnregisterBroker:
			c := own(ch) // one copy for the two lists
			metaPut(b, b.brokers, kindBroker, ch.BrokerID, c, metaKeepValues, seen, sameBroker)
			metaPut(b, b.runs, kindRun, ch.BrokerID, c, metaKeepRuns, seen, sameRun)
		case metalog.TypeBrokerRegistrationChange:
			c := own(ch)
			if ch.Fenced != 0 {
				metaPut(b, b.brokers, kindBroker, ch.BrokerID, c, metaKeepValues, seen, sameBroker)
			}
			if ch.Fenced != 0 || ch.Shutdown == 1 {
				metaPut(b, b.runs, kindRun, ch.BrokerID, c, metaKeepRuns, seen, sameRun)
			}
		case metalog.TypePartitionChange:
			k := partKey{kafkaclient.TopicIDString(ch.TopicID), ch.Partition}
			var c *metalog.Change // one copy for the lists the record is in
			share := func() *metalog.Change {
				if c == nil {
					c = own(ch)
				}
				return c
			}
			if ch.ISR != nil {
				metaPut(b, b.isr, kindISR, k, share(), b.run(), seen, sameRun)
			}
			if ch.Leader != metalog.LeaderUnchanged {
				metaPut(b, b.leaders, kindLeader, k, share(), b.run(), seen, sameRun)
			}
			if ch.Replicas != nil {
				metaPut(b, b.replicas, kindReplicas, k, share(), metaKeepValues, seen, sameReplicas)
			}
			if ch.Adding != nil || ch.Removing != nil {
				metaPut(b, b.reassign, kindReassign, k, share(), metaKeepValues, seen, sameReassign)
			}
		}
	}
}

// own copies a record out of the batch the reader handed over, which it would hold alive.
func own(ch *metalog.Change) *metalog.Change {
	c := *ch
	return &c
}

// The resource types of a ConfigRecord (Kafka's ConfigResource.Type).
const (
	resTopic  int8 = 2
	resBroker int8 = 4
)

// split gives the records of each list that came up to takeTo, and leaves the others (rest). What leaves the buffer
// is what came up to leaveTo (at most takeTo): the last of it becomes the context of the list, the subject being
// known again.
func split[K comparable](b *metaBuffer, kind int, from map[K]*metaList, takeTo, leaveTo int64) (taken, rest map[K]*metaList) {
	taken, rest = map[K]*metaList{}, map[K]*metaList{}
	for k, l := range from {
		upto, gone := 0, 0
		for _, r := range l.recs {
			if r.seen <= takeTo {
				upto++
			}
			if r.seen <= leaveTo {
				gone++
			}
		}
		if upto == 0 {
			rest[k] = l
			continue
		}
		taken[k] = &metaList{recs: slices.Clone(l.recs[:upto]), ctx: l.ctx, cut: l.cut, ctxLost: l.ctxLost}
		left := &metaList{ctx: l.ctx, recs: slices.Clone(l.recs[gone:])}
		if gone > 0 {
			// What a list let go was older than what it kept: the part before the date is the one that is cut.
			last := l.recs[gone-1]
			left.ctx = &last
			b.remember(kind, k)
		} else {
			left.cut, left.ctxLost = l.cut, l.ctxLost
		}
		rest[k] = left
		b.n -= l.entries() - left.entries()
	}
	return taken, rest
}

// take gives a capture the records that came up to hi (ms), the date of its topology, as the lists a metaDates reads.
// The others are for the ones after it. A configuration record that came since began (ms), the instant the capture
// began to read, is given to it and stays too: the capture may have read the configuration before the log recorded it
// (the source reads it again for the capture that follows). lost says that the window of the capture lost records for
// want of room: it is given nothing, the records of the window are let go all the same, and so are the contexts, which a
// record let go may have left out of date.
func (b *metaBuffer) take(hi, began int64) (m metaMaps, lost bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	leaveConfig := hi
	if began > 0 && began <= hi {
		leaveConfig = began - 1
	}
	m.created, b.created = split(b, kindCreated, b.created, hi, hi)
	m.removed, b.removed = split(b, kindRemoved, b.removed, hi, hi)
	m.configs, b.configs = split(b, kindConfig, b.configs, hi, leaveConfig)
	m.brokers, b.brokers = split(b, kindBroker, b.brokers, hi, hi)
	m.runs, b.runs = split(b, kindRun, b.runs, hi, hi)
	m.isr, b.isr = split(b, kindISR, b.isr, hi, hi)
	m.leaders, b.leaders = split(b, kindLeader, b.leaders, hi, hi)
	m.replicas, b.replicas = split(b, kindReplicas, b.replicas, hi, hi)
	m.reassign, b.reassign = split(b, kindReassign, b.reassign, hi, hi)
	b.swept = false
	// A window is lost from the first record let go on; those after hi are the next window's.
	if b.lost && b.lostFrom <= hi {
		lost = true
		b.tookFrom, b.tookTo = b.lostFrom, min(b.lostTo, hi)
		b.overflows++
		if b.lostTo > hi {
			b.lostFrom = hi + 1
		} else {
			b.lost, b.lostFrom, b.lostTo = false, 0, 0
		}
		b.shed(0)
	}
	if lost {
		return newMetaMaps(), true
	}
	return m, false
}

// metaSink receives the records the reader reads, from its goroutine. It has the source read the configuration
// again where the log recorded one, so that the capture that follows can date the change: a source that keeps
// the configurations for minutes would not see it before.
func (c *Cluster) metaSink(buf *metaBuffer, changes []metalog.Change) {
	if a, ok := c.src.(configAsker); ok {
		brokers := false
		for i := range changes {
			ch := &changes[i]
			if ch.Type != metalog.TypeConfig || ch.ResourceName == "" {
				continue
			}
			switch ch.ResourceType {
			case resTopic:
				a.AskConfig(ch.ResourceName)
			case resBroker:
				brokers = true
			}
		}
		if brokers {
			a.AskBrokerConfigs()
		}
	}
	buf.add(changes, c.clk.Now().UnixMilli())
}

// metaTrail is what the collector remembers of the log between two captures. It is owned by CollectTopology.
type metaTrail struct {
	// live and gaps are those of the reader at the last capture stored: the log covers a capture when the
	// reader was live at the one before too and nothing was lost since.
	live bool
	gaps uint64
	// ids are the topics of the last capture stored, by name: the log tells a topic that is gone by its id.
	ids map[string]string
	// prev is the topology of that capture: what a flap, a topic created and deleted or a leader gone and
	// back are told against. It is the topology the collector holds anyway, one capture behind.
	prev *source.Topology
	// loss is the span (ms, from to) of the log that no capture stored holds: a capture whose storing failed took its
	// records, a restart had no position to read again from. The next capture writes it as a gap; nil when none.
	loss *[2]int64
}

// noteLoss extends the span lost to the date of a capture whose storing failed: its records are gone, the count of the
// restarts of the window is a floor.
func (t *metaTrail) noteLoss(at int64) {
	from := at - 1
	switch {
	case t.loss != nil:
		from = t.loss[0]
	case t.prev != nil:
		from = min(t.prev.At, from)
	}
	t.loss = &[2]int64{from, at}
}

// metaOut is what the log gives a capture: the dates of the events it deduces, and the events only the log sees.
type metaOut struct {
	dates *metaDates // nil when the window is not covered
	// gaps is the last gap of the log when it grew since the capture before, whatever the window.
	gaps        []store.MetaGap
	flaps       []store.ISRFlap
	topicTrips  []store.TopicRoundTrip
	leaderTrips []store.LeaderRoundTrip
	// pos is where the reader stands for this capture, kept with it: the restart reads the log again from there.
	pos *store.MetaPos
	// brokers are the facts of the runs of the brokers of the window, whether or not the log covered it; brokersCovered
	// says whether it did.
	brokers        map[int32]store.BrokerFacts
	brokersCovered bool
}

// apply gives the Exact of a capture what the log holds.
func (o *metaOut) apply(ex *store.Exact) {
	ex.MetaPos = o.pos
	ex.Brokers, ex.BrokersCovered = o.brokers, o.brokersCovered
	if o.dates != nil {
		ex.Meta = o.dates
	}
	ex.MetaGaps, ex.ISRFlaps, ex.TopicRoundTrips, ex.LeaderRoundTrips = o.gaps, o.flaps, o.topicTrips, o.leaderTrips
}

// metaFor gives what the log holds for this capture, and what to do once the capture is stored. It is nil only for a
// cluster that declares no controllers. The records that came up to the date of the capture are taken in any case:
// they can date no later capture. A gap of the log is given whether or not the window is covered (a gap makes it
// uncovered), once: the capture that stores it remembers the count of gaps it has told. A capture that is not stored
// (see CollectTopology) leaves the next one uncovered: the records it took are gone. The position of the reader is
// given too, whatever the log holds: the capture that stores it keeps it (store.Exact.MetaPos).
func (c *Cluster) metaFor(topo *source.Topology) (*metaOut, func()) {
	c.mu.RLock()
	rd, buf := c.metaLog, c.metaBuf
	c.mu.RUnlock()
	if rr, ok := source.RunnerOf(c.src); ok && rd == nil {
		// A source that tells the runs itself (no log of metadata to read): what it says of the capture's window.
		since := topo.At
		if tr := &c.metaTrail; tr.prev != nil {
			since = tr.prev.At
		}
		out := &metaOut{pos: &store.MetaPos{}, brokersCovered: true, brokers: brokerFacts(rr.BrokerRuns(since, topo.At))}
		return out, func() { c.metaTrail.prev = topo }
	}
	if rd == nil || buf == nil {
		if c.cfg.Controller == nil {
			return nil, func() {}
		}
		return &metaOut{pos: &store.MetaPos{}}, func() {} // no reader: no position to resume from
	}
	hi := topo.At
	tr := &c.metaTrail
	covers := func(st metalog.Status) bool {
		return st.State == metalog.Live && tr.live && st.Gaps == tr.gaps && st.CaughtUpAt.UnixMilli() >= hi
	}
	st := rd.Status()
	if st.State == metalog.Live && tr.live && st.Gaps == tr.gaps && !covers(st) {
		st = c.awaitMeta(rd, hi)
	}
	recs, lost := buf.take(hi, c.topoBegan)
	prev := tr.prev
	cutRuns := false
	for _, l := range recs.runs {
		cutRuns = cutRuns || l.cut || l.ctxLost
	}
	loss := tr.loss
	done := func() {
		tr.live, tr.gaps, tr.ids, tr.prev, tr.loss = st.State == metalog.Live, st.Gaps, topicIDs(topo), topo, nil
	}
	out := &metaOut{pos: &store.MetaPos{}}
	// What the capture has taken is what no restart needs to read again, but for its context: the position is the
	// lowest of what the reader had handed over before the take (st), what still waits in the buffer and the oldest
	// record this capture took. That one may be a value that the topology did not show yet; a restart that reads
	// only the records after it would take a record that tells it again for the date of the change.
	if st.State == metalog.Live && st.Delivered.Offset >= 0 && !lost {
		if off, ok := buf.frontier(st.Delivered.Offset); ok {
			if off, ok = recs.oldestOffset(off); ok {
				out.pos = &store.MetaPos{Offset: off, Epoch: st.Delivered.Epoch, Valid: true}
			}
		}
	}
	if st.Gaps > tr.gaps { // only the last one is known: Gaps counts the others in the health
		g := st.LastGap
		out.gaps = []store.MetaGap{{FromMs: g.From.UnixMilli(), ToMs: g.To.UnixMilli(), FromOffset: g.FromOffset, ToOffset: g.ToOffset}}
	}
	// Records let go for want of room, or a run list cut at its bound, are a loss like a gap of the reader: the count of
	// the restarts is then a floor. No offsets are known (-1).
	if lost && out.gaps == nil {
		out.gaps = []store.MetaGap{{FromMs: buf.tookFrom, ToMs: max(buf.tookTo, buf.tookFrom+1), FromOffset: -1, ToOffset: -1}}
	} else if cutRuns && out.gaps == nil {
		from := hi - 1
		if prev != nil {
			from = min(prev.At, from)
		}
		out.gaps = []store.MetaGap{{FromMs: from, ToMs: hi, FromOffset: -1, ToOffset: -1}}
	}
	if loss != nil && out.gaps == nil {
		out.gaps = []store.MetaGap{{FromMs: loss[0], ToMs: max(loss[1], hi), FromOffset: -1, ToOffset: -1}}
	}
	if !lost {
		out.brokers = brokerFacts(runsOf(recs.runs))
		out.brokersCovered = covers(st) && prev != nil
	}
	if covers(st) && !lost && prev != nil {
		out.dates = newMetaDates(recs, topo, tr.ids)
		out.dates.prev = prev
		out.flaps, out.topicTrips, out.leaderTrips = out.dates.trips(prev)
	}
	return out, done
}

// awaitMeta waits for a reader that is live to have read to the high watermark after hi (ms): the controller
// writes a record every half second, and the reader says it is up to date when it has the answer. It waits one
// wait of a fetch at most (MaxWait, with a margin for the answer to come), then gives the status as it is.
func (c *Cluster) awaitMeta(rd *metalog.Reader, hi int64) metalog.Status {
	wait := c.metaOpts.MaxWait
	if wait <= 0 {
		wait = time.Second
	}
	deadline := time.Now().Add(wait + 100*time.Millisecond)
	for {
		st := rd.Status()
		if st.State != metalog.Live || st.CaughtUpAt.UnixMilli() >= hi || !time.Now().Before(deadline) {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func topicIDs(topo *source.Topology) map[string]string {
	ids := make(map[string]string, len(topo.Topics))
	for i := range topo.Topics {
		if tp := &topo.Topics[i]; tp.ID != "" {
			ids[tp.Name] = tp.ID
		}
	}
	return ids
}

// metaDates dates, with the records of the log taken by a capture, the events that capture deduces
// (store.MetaDates). An event is dated only when the log tells one transition of its subject: the records of the
// window that concern it show the value of the capture before, then the value of this one, the last transition
// being the one that is dated: where the new value began. A value in between right before it (a leader that went
// through a third broker, an ISR that lost a replica before it gained another), a context (the last record the
// captures before had) that already tells the new value (the transition was before the window), a list that lost
// records or a context: the event keeps the bounds of the capture, never a wrong date. The records are those the buffer
// kept (see its bounds).
type metaDates struct {
	topo *source.Topology
	// prev is the topology of the capture before, whose values are the old ones; nil only where a test builds the dates
	// without it, and every record that is not the new value is then an old one.
	prev *source.Topology
	// gone are the topics of the capture before, by name, for the topics that are not in this one.
	gone map[string]string
	metaMaps
}

func newMetaDates(recs metaMaps, topo *source.Topology, gone map[string]string) *metaDates {
	return &metaDates{topo: topo, gone: gone, metaMaps: recs}
}

var _ store.MetaDates = (*metaDates)(nil)

// At is store.MetaDates. The window is the records the buffer gave the capture, which came up to its date: lo and hi
// (dates of the controller's clock, that of the capture's) do not cut it, the store refuses a date out of them.
func (m *metaDates) At(typ, subject string, lo, hi int64, keys []string) (int64, bool) {
	never := func(*metalog.Change) bool { return false }
	switch typ {
	case store.EvTopicCreated:
		tp := m.topo.Topic(subject)
		if tp == nil || tp.ID == "" {
			return 0, false
		}
		return m.date(m.created[tp.ID], never, func(ch *metalog.Change) bool { return ch.TopicName == subject }, nil)
	case store.EvTopicDeleted:
		id := m.gone[subject]
		if id == "" || m.topo.Topic(subject) != nil {
			return 0, false
		}
		return m.date(m.removed[id], never, func(*metalog.Change) bool { return true }, nil)
	case store.EvTopicConfigChanged:
		tp := m.topo.Topic(subject)
		if tp == nil || tp.ConfigUnread {
			return 0, false
		}
		var was map[string]string
		if m.prev != nil {
			old := m.prev.Topic(subject)
			if old == nil || old.ConfigUnread {
				return 0, false
			}
			was = old.Config
		}
		return m.configDate(resTopic, subject, keys, was, tp.Config)
	case store.EvBrokerConfigChanged:
		id, err := strconv.Atoi(subject)
		b := m.topo.Broker(int32(id))
		if err != nil || b == nil {
			return 0, false
		}
		var was map[string]string
		if m.prev != nil {
			old := m.prev.Broker(int32(id))
			if old == nil {
				return 0, false
			}
			was = old.Config
		}
		return m.configDate(resBroker, subject, keys, was, b.Config)
	case store.EvBrokerJoined, store.EvBrokerLeft:
		id, err := strconv.Atoi(subject)
		if err != nil || (m.topo.Broker(int32(id)) != nil) != (typ == store.EvBrokerJoined) {
			return 0, false
		}
		// Joined: registered, or unfenced, after being left; left: fenced or unregistered, after being registered or unfenced.
		joined := func(ch *metalog.Change) bool { return brokerClass(ch) != brokerLeft }
		left := func(ch *metalog.Change) bool { return brokerClass(ch) == brokerLeft }
		old, now := joined, left
		if typ == store.EvBrokerJoined {
			old, now = left, joined
		}
		return m.date(m.brokers[int32(id)], old, now, sameBroker)
	}
	tp, p := m.partition(subject)
	if p == nil {
		return 0, false
	}
	var was *source.Partition
	if m.prev != nil {
		if was = m.prevPartition(tp, p); was == nil {
			return 0, false
		}
	}
	// oldBy builds the test of the old value from the partition of the capture before; nil without it (see prev).
	oldBy := func(tells func(ch *metalog.Change, p *source.Partition) bool) func(*metalog.Change) bool {
		if was == nil {
			return nil
		}
		return func(ch *metalog.Change) bool { return tells(ch, was) }
	}
	newBy := func(tells func(ch *metalog.Change, p *source.Partition) bool) func(*metalog.Change) bool {
		return func(ch *metalog.Change) bool { return tells(ch, p) }
	}
	k := partKey{tp.ID, p.ID}
	switch typ {
	case store.EvLeaderChanged, store.EvPartitionOnline, store.EvPartitionOffline:
		tells := func(ch *metalog.Change, p *source.Partition) bool {
			return ch.Leader == p.Leader || (ch.Leader < 0 && p.Leader < 0)
		}
		return m.date(m.leaders[k], oldBy(tells), newBy(tells), nil)
	case store.EvISRShrunk, store.EvISRExpanded:
		tells := func(ch *metalog.Change, p *source.Partition) bool { return sameSet(ch.ISR, p.ISR) }
		return m.date(m.isr[k], oldBy(tells), newBy(tells), nil)
	case store.EvReplicasChanged:
		tells := func(ch *metalog.Change, p *source.Partition) bool { return slices.Equal(ch.Replicas, p.Replicas) }
		return m.date(m.replicas[k], oldBy(tells), newBy(tells), nil)
	case store.EvReassignStarted, store.EvReassignFinished:
		tells := func(ch *metalog.Change, p *source.Partition) bool {
			return (ch.Adding == nil || sameSet(ch.Adding, p.Adding)) && (ch.Removing == nil || sameSet(ch.Removing, p.Removing)) &&
				(ch.Replicas == nil || slices.Equal(ch.Replicas, p.Replicas))
		}
		return m.date(m.reassign[k], oldBy(tells), newBy(tells), nil)
	}
	return 0, false
}

// date is the date where a subject took the value of this capture (now), told by the records of the window: the start
// of the last run of the records that tell it, valid only if what comes right before that run is the value of the
// capture before (old). A third value right before, a last record that tells another value, a context that already
// tells the new one (the run began before the window), or a run that reaches the start of a list that lost records, or
// of a window with no context that is known, are not dated. Going and coming between exactly the old and the new value
// earlier in the window does not make the date wrong. A list with no old test (nil: there is no capture before) takes
// every record that is not the new value for the old one. same is given where several records of the new value are
// told one value (a registration, then an unfencing are two): the date is then the start of the last of those.
func (m *metaDates) date(l *metaList, old, now func(*metalog.Change) bool, same func(a, b *metalog.Change) bool) (int64, bool) {
	if l == nil || len(l.recs) == 0 {
		return 0, false
	}
	if old == nil {
		old = func(ch *metalog.Change) bool { return !now(ch) }
	}
	const (
		third = iota
		wasOld
		isNew
	)
	class := func(ch *metalog.Change) int {
		switch o, n := old(ch), now(ch); {
		case o && !n:
			return wasOld
		case n && !o:
			return isNew
		}
		return third
	}
	recs := l.recs
	end := len(recs) - 1
	if class(recs[end].Change) != isNew {
		return 0, false
	}
	// s begins the unbroken records of the new value, run the last one of them that is a value of its own.
	s := end
	for s > 0 && class(recs[s-1].Change) == isNew {
		s--
	}
	run := end
	for run > s && (same == nil || same(recs[run-1].Change, recs[run].Change)) {
		run--
	}
	if same == nil {
		run = s
	}
	if s > 0 {
		if class(recs[s-1].Change) != wasOld {
			return 0, false
		}
		return recs[run].TimeMs, true
	}
	// The records begin the window: what comes before is the context, or the capture before.
	if l.cut || l.ctxLost {
		return 0, false
	}
	if c := l.ctx; c != nil {
		switch class(c.Change) {
		case wasOld:
		case isNew:
			// The run goes on from the context, unless the window starts it again.
			if same == nil || (run == 0 && same(c.Change, recs[0].Change)) {
				return 0, false
			}
		default:
			return 0, false
		}
	}
	return recs[run].TimeMs, true
}

// configDate dates a change of configuration: every key that changed has one transition in the window, from the value
// the capture before read (was, nil without it) to the one this capture read (now), and all of them on the same date,
// the one of a command that writes its keys together. Else the change is not dated: it was made in several steps.
func (m *metaDates) configDate(resource int8, name string, keys []string, was, now map[string]string) (int64, bool) {
	if len(keys) == 0 {
		return 0, false
	}
	var at int64
	for i, key := range keys {
		v, set := now[key]
		// The capture of a broker reads the value in force, not the one set: a key removed takes the static value of the
		// broker, which the log does not tell, so the removal tells whatever the capture read.
		isNew := func(ch *metalog.Change) bool {
			if ch.ConfigValue == nil {
				return resource == resBroker || !set
			}
			return set && *ch.ConfigValue == v
		}
		var isOld func(*metalog.Change) bool
		if m.prev != nil {
			pv, pset := was[key]
			isOld = func(ch *metalog.Change) bool {
				if ch.ConfigValue == nil {
					return !pset
				}
				return pset && *ch.ConfigValue == pv
			}
		}
		found, ok := m.date(m.configs[cfgKey{resource, name, key}], isOld, isNew, nil)
		if !ok || (i > 0 && found != at) {
			return 0, false
		}
		at = found
	}
	return at, true
}

// prevPartition is the partition of the capture before that a partition of this one continues, nil when that topic had
// another id or no such partition.
func (m *metaDates) prevPartition(tp *source.Topic, p *source.Partition) *source.Partition {
	old := m.prev.Topic(tp.Name)
	if old == nil || old.ID != tp.ID {
		return nil
	}
	return partitionOf(old, p.ID)
}

// partition finds the topic and the partition a subject names (topic/partition).
func (m *metaDates) partition(subject string) (*source.Topic, *source.Partition) {
	i := strings.LastIndexByte(subject, '/')
	if i < 0 {
		return nil, nil
	}
	n, err := strconv.Atoi(subject[i+1:])
	tp := m.topo.Topic(subject[:i])
	if err != nil || tp == nil || tp.ID == "" {
		return nil, nil
	}
	if n >= 0 && n < len(tp.Partitions) && tp.Partitions[n].ID == int32(n) {
		return tp, &tp.Partitions[n]
	}
	for j := range tp.Partitions {
		if tp.Partitions[j].ID == int32(n) {
			return tp, &tp.Partitions[j]
		}
	}
	return tp, nil
}

// sameSet says that two lists of replicas hold the same ones, whatever their order.
func sameSet(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- what only the log sees

// trips gives what the records of the window tell that the two captures around it do not: a replica that left
// the ISR of a partition and came back, a topic created then deleted, a leader gone to another broker and back.
// prev is the topology of the capture before. Each is told only when the two captures show no trace of it, so
// that the capture never says it too: a net change is the capture's, dated by At. Nothing is told without prev.
func (m *metaDates) trips(prev *source.Topology) (flaps []store.ISRFlap, topics []store.TopicRoundTrip, leaders []store.LeaderRoundTrip) {
	if prev == nil {
		return nil, nil, nil
	}
	now, before := topicsByID(m.topo), topicsByID(prev)
	for _, id := range slices.Sorted(maps.Keys(m.created)) {
		if _, held := now[id]; held || before[id] != nil || id == "" {
			continue
		}
		// A creation that an earlier capture took (the context) or whose list is not whole was before the window.
		if c := m.created[id]; len(c.recs) == 0 || c.ctx != nil || c.ctxLost || c.cut {
			continue
		}
		made := m.created[id].recs[0]
		// The removal after the creation: the topic lived in between.
		if rm := m.removed[id].all(); len(rm) > 0 && rm[0].Offset > made.Offset {
			topics = append(topics, store.TopicRoundTrip{Name: made.TopicName, ID: id, CreatedMs: made.TimeMs, DeletedMs: rm[0].TimeMs})
		}
	}
	seen := make(map[partKey]bool, len(m.isr)+len(m.leaders))
	for _, mm := range []map[partKey]*metaList{m.isr, m.leaders} {
		for k := range mm {
			seen[k] = true
		}
	}
	keys := slices.SortedFunc(maps.Keys(seen), func(a, b partKey) int {
		return cmp.Or(strings.Compare(a.topic, b.topic), cmp.Compare(a.partition, b.partition))
	})
	for _, k := range keys {
		cur, old := now[k.topic], before[k.topic]
		if cur == nil || old == nil {
			continue
		}
		pn, po := partitionOf(cur, k.partition), partitionOf(old, k.partition)
		if pn == nil || po == nil {
			continue
		}
		if run := m.isr[k]; run != nil {
			for _, b := range po.ISR {
				if slices.Contains(pn.ISR, b) { // no net change of this replica
					flaps = append(flaps, isrFlaps(cur.Name, k.partition, b, run)...)
				}
			}
		}
		if run := m.leaders[k]; run != nil && po.Leader >= 0 && po.Leader == pn.Leader {
			leaders = append(leaders, leaderTrips(cur.Name, k.partition, po.Leader, run)...)
		}
	}
	return flaps, topics, leaders
}

// isrFlaps follows a replica that is in the ISR before the window and at its end through the records that
// carry an ISR: each time it is left out and then back in is a flap, whose ISR is the one that left it out. A
// departure with no return in the window is not one. A replica that the context (the last record an earlier
// capture had) shows out was out before the window, and a run that is cut, or whose context is lost, begins in the
// middle of the story: a replica that is out at its first record may have left before it, so its return is no flap
// (a flap is missed, never invented).
func isrFlaps(topic string, partition, broker int32, run *metaList) (out []store.ISRFlap) {
	var left *metalog.Change
	anchor := run.cut || run.ctxLost // the first record says where the story stands
	unsure := anchor                 // out since a record that the run no longer has
	if !anchor && run.ctx != nil {
		unsure = !slices.Contains(run.ctx.ISR, broker)
	}
	for i, ch := range run.recs {
		in := slices.Contains(ch.ISR, broker)
		switch {
		case i == 0 && anchor:
			unsure = !in
		case unsure && in:
			unsure = false
		case unsure:
		case left == nil && !in:
			left = ch.Change
		case left != nil && in:
			out = append(out, store.ISRFlap{Topic: topic, Partition: partition, Broker: broker, ISR: left.ISR, OutMs: left.TimeMs, BackMs: ch.TimeMs})
			left = nil
		}
	}
	return out
}

// leaderTrips follows the leader of a partition that is the same before the window and at its end, through
// the records that change it: from home to another broker (>= 0) and straight back is a round trip. A leader
// that is none in between (offline, then online: other events), or that goes through a second broker before it
// comes back, is not one: the trip is dropped until the leader is home again. A run that is cut begins in the
// middle of the story, where the leader is not known to be home: it is home again at the first record that
// says so. So does a context (the last record an earlier capture had) that shows another leader.
func leaderTrips(topic string, partition, home int32, run *metaList) (out []store.LeaderRoundTrip) {
	const (
		atHome = iota
		away
		lost // a trip that cannot be told
	)
	state, via, left := atHome, int32(0), int64(0)
	if run.cut || run.ctxLost || (run.ctx != nil && run.ctx.Leader != home) {
		state = lost
	}
	for _, ch := range run.recs {
		l := ch.Leader
		switch {
		case l == metalog.LeaderUnchanged:
		case l == home:
			if state == away {
				out = append(out, store.LeaderRoundTrip{Topic: topic, Partition: partition, Before: home, Via: via, LeftMs: left, BackMs: ch.TimeMs})
			}
			state = atHome
		case state == atHome && l >= 0:
			state, via, left = away, l, ch.TimeMs
		case state != away || l != via: // no leader, or a second broker
			state = lost
		}
	}
	return out
}

// topicsByID indexes the topics of a topology by id, the topics without one left out.
func topicsByID(topo *source.Topology) map[string]*source.Topic {
	out := make(map[string]*source.Topic, len(topo.Topics))
	for i := range topo.Topics {
		if tp := &topo.Topics[i]; tp.ID != "" {
			out[tp.ID] = tp
		}
	}
	return out
}

// partitionOf finds a partition of a topic by its id.
func partitionOf(tp *source.Topic, id int32) *source.Partition {
	if id >= 0 && int(id) < len(tp.Partitions) && tp.Partitions[id].ID == id {
		return &tp.Partitions[id]
	}
	for i := range tp.Partitions {
		if tp.Partitions[i].ID == id {
			return &tp.Partitions[i]
		}
	}
	return nil
}
