package offsetstream

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

const (
	minuteMs = int64(60_000)
	// A commit dated further ahead than this on the clock of the stream is dated
	// now: a broker with a clock far ahead must not wipe the rate window.
	skewMs = minuteMs
	// A rebalance seen under way and not seen again for this long is forgotten.
	stateGrace = 2 * time.Minute
	// Records are applied by chunks, so that a reader never waits for a whole
	// fetch.
	chunk = 256
	// Distinct versions counted apart in the counters of unknown versions; the
	// others go to the version -1.
	maxVersions = 32
)

// entry is the last commit of a group for a partition.
type entry struct {
	offset int64
	atMs   int64
	// advMs is when a commit last moved the offset forward, 0 when none did since the stream
	// held the partition (or since the advances were forgotten): a commit that repeats the offset
	// moves atMs and not advMs.
	advMs int64
	// jump is the distance in offsets that the last commit moved forward as an advance, and gap the
	// time in ms since the commit before it, both 0 when none did (saturated, 4 bytes each).
	jump, gap uint32
}

type topicOffsets struct {
	parts map[int32]entry
}

// group is what is held for one group. The fields are guarded by state.mu.
type group struct {
	name     string
	topics   map[string]*topicOffsets
	nEntries int

	commitsTotal uint64
	lastCommitMs int64
	// advLast, advPrev and advThird are the last three instants at which a commit moved a held
	// offset forward; advMuteTo is the date up to which a commit is no advance (see clearAdvances).
	advLast, advPrev, advThird, advMuteTo int64
	// advFirst is the first commit of the instant that advLast closes: the instants are cut from it, so
	// that a consumer that commits every half second is a series of instants, not one that never ends.
	advFirst int64
	// jumpSum, gapSum and gapN sum the jump and the gap of the held partitions (gapN: those with a gap),
	// kept up to date by each commit, never by a walk: the window of reprocessing and the cadence.
	jumpSum, gapSum uint64
	gapN            int
	// advSince is the date from which the advances are watched when it is later than the start of
	// the stream: the last time they were forgotten (clearAdvances), 0 for never.
	advSince int64
	minute   int64    // minute of the newest bucket
	buckets  []uint32 // commits by minute, a ring over the window

	m          Membership
	fromStream bool
	seeded     bool
	seedMs     int64
	rebalances []Rebalance // copy on write: shared with the snapshots

	commitsUntracked bool
	membersUntracked bool
	touchedMs        int64

	rebSince time.Time // first sight of the rebalance under way
	rebSeen  time.Time // last sight
}

func (g *group) count(atMs int64, window int) {
	g.commitsTotal++
	if atMs > g.lastCommitMs {
		g.lastCommitMs = atMs
	}
	m := atMs / minuteMs
	w := int64(window)
	if g.buckets == nil {
		g.buckets = make([]uint32, window)
		g.minute = m
	}
	switch {
	case m > g.minute:
		if m-g.minute >= w {
			clear(g.buckets)
		} else {
			for i := g.minute + 1; i <= m; i++ {
				g.buckets[i%w] = 0
			}
		}
		g.minute = m
	case m <= g.minute-w:
		return // older than the window: counted in the total only
	}
	g.buckets[m%w]++
}

// sat4 brings a non-negative number to 4 bytes, saturated.
func sat4(v int64) uint32 {
	if v <= 0 {
		return 0
	}
	if v > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(v)
}

// drop takes the jump and the gap of a partition that leaves out of the sums.
func (g *group) drop(e entry) {
	g.jumpSum -= uint64(e.jump)
	if e.gap > 0 {
		g.gapSum -= uint64(e.gap)
		g.gapN--
	}
}

// take puts the jump and the gap of a partition into the sums.
func (g *group) take(e entry) {
	g.jumpSum += uint64(e.jump)
	if e.gap > 0 {
		g.gapSum += uint64(e.gap)
		g.gapN++
	}
}

// advance notes that a commit moved a position forward: commits less than a second after the first of
// an instant (the partitions of one request) are that instant.
// It says whether the advance counts: a commit written by Koncierge (advMuteTo) is none.
func (g *group) advance(atMs int64) bool {
	if atMs <= g.advMuteTo {
		return false
	}
	if g.advLast > 0 && atMs < g.advFirst+advanceSame {
		g.advLast = max(g.advLast, atMs)
		return true
	}
	g.advThird, g.advPrev, g.advLast, g.advFirst = g.advPrev, g.advLast, atMs, atMs
	return true
}

// forgetAdvances forgets when the positions of the group moved forward, those of the group and those
// of each of its partitions, and says that they are watched from sinceMs.
func (g *group) forgetAdvances(sinceMs int64) {
	g.advLast, g.advPrev, g.advThird, g.advFirst = 0, 0, 0, 0
	g.advSince = sinceMs
	g.jumpSum, g.gapSum, g.gapN = 0, 0, 0
	for _, t := range g.topics {
		for p, e := range t.parts {
			e.advMs, e.jump, e.gap = 0, 0, 0
			t.parts[p] = e
		}
	}
}

// clearAdvances forgets the advances of a group and ignores those that the commits dated up to
// atMs + writeGrace would make: the positions of the group were just written by Koncierge (a
// reset, say), which says nothing of whether its consumer runs. A group not held is left alone.
func (st *state) clearAdvances(name string, atMs int64) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if g := st.groups[name]; g != nil {
		g.forgetAdvances(atMs)
		g.advMuteTo = max(g.advMuteTo, atMs+writeGrace.Milliseconds())
	}
}

// dropEntries frees the offsets of the group.
func (st *state) dropEntries(g *group) {
	st.entries -= g.nEntries
	g.nEntries = 0
	g.jumpSum, g.gapSum, g.gapN = 0, 0, 0
	g.topics = nil
}

// state is the memory of the stream. One mutex guards it; the reading loop is
// the only writer, and takes the lock by chunks of records.
type state struct {
	mu     sync.RWMutex
	window int // minutes
	log    *slog.Logger

	groups      map[string]*group
	entries     int
	seq         uint64
	lastSweepMs int64

	records, commits                         uint64
	unknownKeys, unknownCommit, unknownGroup map[int16]uint64
	dropped                                  Dropped
	lastRecordMs                             int64
	lag                                      map[int32]int64
	rewinds                                  []Rewind // the last ones, the oldest first
	rewindSeq                                uint64
	forgets                                  []Forgotten                  // aggregates of the null values, the oldest first
	forgetSeq, forgetsLostTo                 uint64                       // forgetsLostTo: the Seq of the last aggregate that left the list unread
	forgetOpen                               map[string]map[string]uint64 // group, topic: the Seq of the aggregate still open
	forgetOpenN                              int

	startedAt    time.Time
	lastFetch    time.Time
	answered     map[int32]bool // the brokers that answered a fetch
	leaders      []int32
	leadersKnown bool
	positioned   bool
	errMsg       string
	errAt        time.Time
	errCount     uint64
	gaps         uint64
	probeAt      time.Time // the reading started again after the last error
	rate         rate      // the commits written over the last minute (by the date of their records), all groups together
	capped       bool      // the offsets are given up, see settle
	cappedAtMs   int64
	uncappedAtMs int64 // when the last cap ended: the offsets held are right from then on
	lastAboveMs  int64 // the last time the last minute was seen above the ceiling
	denied       bool  // the last error is a refusal
	closed       bool
}

func newState(log *slog.Logger, now time.Time) *state {
	return &state{
		window:        int(rateWindow / time.Minute),
		log:           log,
		groups:        make(map[string]*group),
		unknownKeys:   make(map[int16]uint64),
		unknownCommit: make(map[int16]uint64),
		unknownGroup:  make(map[int16]uint64),
		lag:           make(map[int32]int64),
		startedAt:     now,
	}
}

// rate counts the commits written in each of the last capSeconds seconds, dated by their records.
type rate struct {
	secs [capSeconds]uint32
	sec  int64  // the second of the newest bucket
	sum  uint64 // the commits of the buckets
}

// advance moves the window to the second of nowMs, emptying the seconds that left it. A clock that
// goes back leaves the window where it is.
func (r *rate) advance(nowMs int64) {
	sec := nowMs / 1000
	switch {
	case sec <= r.sec:
		return
	case sec-r.sec >= capSeconds:
		r.secs, r.sum = [capSeconds]uint32{}, 0
	default:
		for i := r.sec + 1; i <= sec; i++ {
			r.sum -= uint64(r.secs[i%capSeconds])
			r.secs[i%capSeconds] = 0
		}
	}
	r.sec = sec
}

// add counts a commit in the second of its record, atMs, on the clock of the broker: the ceiling is
// a rate of commits, not of reading, so a stream that catches up after an outage of the coordinator
// does not see its backlog as a burst. A record dated ahead of the clock of the stream counts now, and
// one dated before the last minute is no longer in the rate.
func (r *rate) add(atMs, nowMs int64) {
	r.advance(nowMs)
	sec := min(atMs, nowMs) / 1000
	if sec <= r.sec-capSeconds {
		return
	}
	r.secs[sec%capSeconds]++
	r.sum++
}

// above tells whether the last minute went over the ceiling.
func (r *rate) above() bool { return r.sum > uint64(maxCommitsPerSecond)*capSeconds }

// settle puts the stream in the state the rate of the commits asks for: over the ceiling during the last
// minute, the offsets are given up (and their memory freed); once the last minute has stayed at or under it for a whole minute, they are followed again. It
// is called with each commit read, and with the clock by Stream.Status, so that a stream that reads
// nothing leaves the cap. The caller holds the lock.
//
// What a cap leaves right, and why: the commits are still counted (the total, the minute buckets and
// the last commit of each group), so the series of 30 s of the commits of a group, which are differences of
// those totals, have no hole at either end of a cap, and the rate of a group is exact. The metadata
// of the groups is still read, so their rebalances are. Only the offsets are given up: they are what the
// stream cannot hold without its cost following the commits, and what a capture reads anyway.
func (st *state) settle(nowMs int64) {
	st.rate.advance(nowMs)
	above := st.rate.above()
	switch {
	case above:
		st.lastAboveMs = nowMs
		if !st.capped {
			st.capped, st.cappedAtMs = true, nowMs
			for _, g := range st.groups {
				st.dropEntries(g)
			}
		}
	case st.capped && nowMs-st.lastAboveMs >= capSeconds*1000:
		// A whole minute with the last minute under the ceiling, so that a rate around the
		// ceiling does not drop and rebuild the offsets again and again. As at the start: nothing
		// is held, and the commits that come build the offsets again.
		st.capped, st.cappedAtMs, st.uncappedAtMs = false, 0, nowMs
	}
}

func (st *state) warn(msg string, args ...any) {
	if st.log != nil {
		st.log.Warn(msg, args...)
	}
}

// bump counts a version in a bounded map; it reports whether it is the first
// time the version is seen.
func bump(m map[int16]uint64, v int16) bool {
	if _, ok := m[v]; !ok && len(m) >= maxVersions {
		v = -1
	}
	m[v]++
	return m[v] == 1
}

// apply reads the records of one partition of the topic. bound is the offset
// the reading may reach (the last stable offset), for the lag.
func (st *state) apply(partition int32, recs []*kgo.Record, bound int64, now time.Time) {
	if len(recs) == 0 {
		return
	}
	nowMs := now.UnixMilli()
	last := recs[len(recs)-1].Offset
	for len(recs) > 0 {
		n := min(chunk, len(recs))
		st.mu.Lock()
		for _, r := range recs[:n] {
			st.applyOne(r, nowMs)
		}
		st.mu.Unlock()
		recs = recs[n:]
	}
	st.mu.Lock()
	st.lag[partition] = max(bound-(last+1), 0)
	st.mu.Unlock()
}

func (st *state) applyOne(r *kgo.Record, nowMs int64) {
	st.records++
	if ms := recordMs(r, nowMs); ms > st.lastRecordMs {
		st.lastRecordMs = ms
	}
	if len(r.Key) < 2 {
		return
	}
	switch kv := int16(binary.BigEndian.Uint16(r.Key)); kv {
	case keyCommitV0, keyCommitV1:
		st.commit(r, nowMs)
	case keyGroupV2:
		st.groupMeta(r, nowMs)
	default:
		if ignoredKey(kv) {
			break
		}
		if bump(st.unknownKeys, kv) {
			st.warn("__consumer_offsets: record key of an unknown version, counted and left", "version", kv)
		}
	}
	if nowMs-st.lastSweepMs >= minuteMs {
		st.sweep(nowMs)
	}
}

// recordMs is the time of the record on the clock of the broker, brought back
// to now when it is missing or too far ahead.
func recordMs(r *kgo.Record, nowMs int64) int64 {
	return clampMs(r.Timestamp.UnixMilli(), nowMs, r.Timestamp.IsZero())
}

func clampMs(ms, nowMs int64, missing bool) int64 {
	if missing || ms <= 0 || ms > nowMs+skewMs {
		return nowMs
	}
	return ms
}

func (st *state) commit(r *kgo.Record, nowMs int64) {
	gb, tb, part, ok := commitKey(r.Key)
	if !ok {
		return
	}
	if r.Value == nil { // a tombstone
		st.forget(gb, tb, part, recordMs(r, nowMs))
		return
	}
	if len(r.Value) < 2 {
		return
	}
	atMs := recordMs(r, nowMs)
	recMs := atMs
	vv := int16(binary.BigEndian.Uint16(r.Value))
	known := vv >= 0 && vv <= commitValueMax
	var offset int64
	if known {
		off, ts, ok := commitValue(r.Value)
		if !ok {
			return
		}
		offset = off
		if ts > 0 {
			atMs = clampMs(ts, nowMs, false)
		}
	}
	st.commits++
	st.rate.add(recMs, nowMs)
	st.settle(nowMs)
	if !known && bump(st.unknownCommit, vv) {
		st.warn("__consumer_offsets: commit value of an unknown version, the groups concerned are left to the other sources", "version", vv)
	}
	g := st.groups[string(gb)]
	if g == nil {
		if g = st.create(string(gb), nowMs); g == nil {
			return
		}
	}
	g.touchedMs = nowMs
	g.count(atMs, st.window)
	if !known {
		g.commitsUntracked = true
		st.dropEntries(g)
		return
	}
	if g.commitsUntracked || st.capped {
		return // the commit is counted, the offset is not held
	}
	t := g.topics[string(tb)]
	if t != nil {
		if old, had := t.parts[part]; had {
			adv, jump, gap := old.advMs, old.jump, old.gap
			if offset > old.offset && g.advance(atMs) {
				adv = atMs
				g.drop(old)
				jump, gap = sat4(offset-old.offset), sat4(max(atMs-old.atMs, 1))
				g.take(entry{jump: jump, gap: gap})
			}
			if offset < old.offset && st.positioned {
				st.rewound(Rewind{Group: g.name, Topic: string(tb), Partition: part, Old: old.offset, New: offset, At: time.UnixMilli(atMs)})
			}
			if offset == old.offset && jump != 0 && atMs > g.advMuteTo { // a validation that moves nothing: nothing to read again
				g.drop(old)
				jump = 0
				g.take(entry{jump: jump, gap: gap})
			}
			t.parts[part] = entry{offset, atMs, adv, jump, gap}
			return
		}
	}
	if st.entries >= maxPartitions {
		st.dropped.Partitions++
		return
	}
	if t == nil {
		if g.topics == nil {
			g.topics = make(map[string]*topicOffsets)
		}
		t = &topicOffsets{parts: make(map[int32]entry)}
		g.topics[string(tb)] = t
	}
	t.parts[part] = entry{offset: offset, atMs: atMs}
	st.entries++
	g.nEntries++
}

// create adds a group, unless the limit is reached.
func (st *state) create(name string, nowMs int64) *group {
	if len(st.groups) >= maxGroups {
		st.dropped.Groups++
		return nil
	}
	g := &group{name: name, m: Membership{Generation: -1}, touchedMs: nowMs}
	st.groups[name] = g
	return g
}

// forget removes the offset of a partition (the tombstone of a commit) and counts it in the aggregate of its
// instant, held or not.
func (st *state) forget(gb, tb []byte, part int32, atMs int64) {
	var held bool
	var lastMs int64
	if g := st.groups[string(gb)]; g != nil {
		if t := g.topics[string(tb)]; t != nil {
			if old, had := t.parts[part]; had {
				held, lastMs = true, old.atMs
				g.drop(old)
				delete(t.parts, part)
				st.entries--
				g.nEntries--
				if len(t.parts) == 0 {
					delete(g.topics, string(tb))
				}
			}
		}
	}
	if st.positioned {
		st.forgot(string(gb), string(tb), atMs, held, lastMs, false)
	}
}

// forgot counts a null value in the aggregate of its group, topic and instant, which it opens when the last one
// is more than forgetGap away. The caller holds the lock.
func (st *state) forgot(group, topic string, atMs int64, held bool, lastMs int64, whole bool) {
	if seq, ok := st.forgetOpen[group][topic]; ok {
		i, found := slices.BinarySearchFunc(st.forgets, seq, func(f Forgotten, seq uint64) int { return cmp.Compare(f.Seq, seq) })
		if found && atMs-st.forgets[i].To.UnixMilli() <= forgetGap.Milliseconds() {
			f := &st.forgets[i]
			if atMs > f.To.UnixMilli() {
				f.To = time.UnixMilli(atMs)
			}
			f.Whole = f.Whole || whole
			if !whole {
				f.Partitions++
			}
			if held {
				f.Held++
				if lastMs > f.LastCommit.UnixMilli() {
					f.LastCommit = time.UnixMilli(lastMs)
				}
			}
			return
		}
	}
	st.forgetSeq++
	f := Forgotten{Seq: st.forgetSeq, Group: group, Topic: topic, From: time.UnixMilli(atMs), To: time.UnixMilli(atMs), Whole: whole}
	if !whole {
		f.Partitions = 1
	}
	if held {
		f.Held, f.LastCommit = 1, time.UnixMilli(lastMs)
	}
	if len(st.forgets) >= maxForgets {
		// A tenth is dropped at once, so that the list is not moved at each new aggregate, under the lock.
		n := len(st.forgets) - maxForgets + 1 + maxForgets/10
		st.forgetsLostTo = st.forgets[n-1].Seq
		st.forgets = append(st.forgets[:0:0], st.forgets[n:]...)
	}
	st.forgets = append(st.forgets, f)
	if st.forgetOpen == nil || st.forgetOpenN >= 2*maxForgets { // closed aggregates left in the map: start again
		st.forgetOpen, st.forgetOpenN = make(map[string]map[string]uint64), 0
	}
	if st.forgetOpen[group] == nil {
		st.forgetOpen[group] = map[string]uint64{}
	}
	if _, ok := st.forgetOpen[group][topic]; !ok {
		st.forgetOpenN++
	}
	st.forgetOpen[group][topic] = f.Seq
}

// forgotWhole notes the null value of a group: it closes into the aggregates still open of the group, or stands
// alone with no topic.
func (st *state) forgotWhole(group string, atMs int64) {
	found := false
	for topic, seq := range st.forgetOpen[group] { // only this group's, and the ones past the gap are closed
		i, ok := slices.BinarySearchFunc(st.forgets, seq, func(f Forgotten, seq uint64) int { return cmp.Compare(f.Seq, seq) })
		switch {
		case ok && atMs-st.forgets[i].To.UnixMilli() <= forgetGap.Milliseconds():
			st.forgets[i].Whole = true
			found = true
		default:
			delete(st.forgetOpen[group], topic)
			st.forgetOpenN--
		}
	}
	if !found {
		st.forgot(group, "", atMs, false, 0, true)
	}
}

// forgetsSince gives the aggregates with a Seq above seq, in that order, and the number of those above seq that left
// the list before they were taken: zero for a caller that took the last of those lost.
func (st *state) forgetsSince(seq uint64) ([]Forgotten, uint64) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	i, _ := slices.BinarySearchFunc(st.forgets, seq, func(f Forgotten, seq uint64) int { return cmp.Compare(f.Seq, seq+1) })
	return slices.Clone(st.forgets[i:]), max(st.forgetsLostTo, seq) - seq
}

func (st *state) groupMeta(r *kgo.Record, nowMs int64) {
	var k kmsg.GroupMetadataKey
	if err := k.ReadFrom(r.Key); err != nil {
		return
	}
	if r.Value == nil { // a tombstone
		if st.positioned {
			st.forgotWhole(k.Group, recordMs(r, nowMs))
		}
		if g := st.groups[k.Group]; g != nil {
			g.m, g.fromStream, g.seeded = Membership{Generation: -1}, false, false
			g.membersUntracked, g.commitsUntracked = false, false
			g.forgetAdvances(nowMs) // a group created again is a new one
			g.rebSince = time.Time{}
			g.touchedMs = nowMs
		}
		return
	}
	if len(r.Value) < 2 {
		return
	}
	if vv := int16(binary.BigEndian.Uint16(r.Value)); vv < 0 || vv > groupValueMax {
		if bump(st.unknownGroup, vv) {
			st.warn("__consumer_offsets: group metadata of an unknown version, the groups concerned are left to the other sources", "version", vv)
		}
		if g := st.groupOf(k.Group, nowMs); g != nil {
			g.membersUntracked = true
			g.m, g.fromStream, g.seeded = Membership{Generation: -1}, false, false
		}
		return
	}
	var v kmsg.GroupMetadataValue
	if err := v.ReadFrom(r.Value); err != nil {
		return
	}
	g := st.groupOf(k.Group, nowMs)
	if g == nil {
		return
	}
	atMs := recordMs(r, nowMs)
	m := Membership{Generation: v.Generation, ProtocolType: v.ProtocolType}
	if v.Protocol != nil {
		m.Protocol = *v.Protocol
	}
	m.Members = make([]Member, 0, len(v.Members))
	for _, vm := range v.Members {
		mm := Member{ID: vm.MemberID, SessionTimeoutMs: vm.SessionTimeoutMillis, RebalanceTimeoutMs: vm.RebalanceTimeoutMillis,
			ClientID: vm.ClientID, ClientHost: strings.TrimPrefix(vm.ClientHost, "/")}
		if vm.InstanceID != nil {
			mm.InstanceID = *vm.InstanceID
		}
		m.Members = append(m.Members, mm)
	}
	if v.Leader != nil {
		m.Leader = *v.Leader
	}
	if v.Version >= 2 && v.CurrentStateTimestamp > 0 {
		if d := atMs - v.CurrentStateTimestamp; d >= 0 && d <= assignMaxMs {
			m.AssignMs, m.AssignKnown = d, true
		}
	}
	st.view(g, m, atMs)
}

// assignMaxMs bounds the time of an assignment that is believed (one hour); beyond it, or below zero, the clocks of the
// coordinator and of the record disagree and the duration is left out.
const assignMaxMs = int64(time.Hour / time.Millisecond)

// groupOf finds a group or makes it.
func (st *state) groupOf(name string, nowMs int64) *group {
	g := st.groups[name]
	if g == nil {
		g = st.create(name, nowMs)
	}
	if g != nil {
		g.touchedMs = nowMs
	}
	return g
}

// view takes the membership the stream just read for a group. A new
// generation is a rebalance; the same generation again is the metadata written
// anew (a static member replaced) and is no rebalance.
func (st *state) view(g *group, m Membership, atMs int64) {
	switch {
	case g.fromStream && m.Generation == g.m.Generation:
		g.m = m
		return
	case g.seeded && !g.fromStream && atMs <= g.seedMs:
		// written before the seed was taken: the seed already shows it
		g.m, g.fromStream, g.seeded = m, true, false
		return
	case m.Generation == 0 && len(m.Members) == 0 && !g.fromStream:
		// the group has just been made, as the coordinator of Kafka 4 writes it:
		// nothing has rebalanced yet
		g.m, g.fromStream, g.seeded = m, true, false
		return
	}
	prev := int32(-1)
	if g.fromStream {
		prev = g.m.Generation
	}
	joined, left := diff(g.m.Members, m.Members)
	rb := Rebalance{
		Group:              g.name,
		At:                 time.UnixMilli(atMs),
		Generation:         m.Generation,
		PreviousGeneration: prev,
		Baseline:           !g.fromStream && !g.seeded,
		Joined:             joined,
		Left:               left,
		Members:            len(m.Members),
		Protocol:           m.Protocol,
		Leader:             m.Leader,
		AssignMs:           m.AssignMs,
		AssignKnown:        m.AssignKnown,
	}
	for _, mm := range m.Members {
		if m.Leader != "" && mm.ID == m.Leader {
			rb.LeaderClientID, rb.LeaderHost = mm.ClientID, mm.ClientHost
		}
	}
	if !g.rebSince.IsZero() && g.rebSince.UnixMilli() <= atMs {
		rb.Duration = time.UnixMilli(atMs).Sub(g.rebSince)
		g.rebSince = time.Time{}
	}
	st.seq++
	rb.Seq = st.seq
	// a new array each time: the readers hold the old one
	all := append(append(make([]Rebalance, 0, len(g.rebalances)+1), g.rebalances...), rb)
	g.rebalances = KeptRebalances(all)
	st.dropped.Rebalances += uint64(len(all) - len(g.rebalances))
	g.m, g.fromStream, g.seeded = m, true, false
}

// KeptRebalances is the end of list, the rebalances of one group from the oldest to the last, that is
// kept as of the date of the last one.
func KeptRebalances(list []Rebalance) []Rebalance {
	if len(list) == 0 {
		return list
	}
	cut := list[len(list)-1].At.Add(-rebalancesSpan)
	n := min(len(list), rebalancesAlways)
	for n < len(list) && !list[len(list)-1-n].At.Before(cut) {
		n++
	}
	return list[len(list)-min(n, maxRebalances):]
}

// diff gives the members that came and the members that went, by identity.
func diff(before, after []Member) (joined, left []Member) {
	had := make(map[string]bool, len(before))
	for _, m := range before {
		had[m.identity()] = true
	}
	has := make(map[string]bool, len(after))
	for _, m := range after {
		has[m.identity()] = true
		if !had[m.identity()] {
			joined = append(joined, m)
		}
	}
	for _, m := range before {
		if !has[m.identity()] {
			left = append(left, m)
		}
	}
	return joined, left
}

// seed gives the membership of a group as another source saw it. It is taken
// only for a group the stream has not described: what the stream read is never
// replaced.
func (st *state) seed(name string, m Membership, observed time.Time, now time.Time) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	g := st.groupOf(name, now.UnixMilli())
	if g == nil || g.fromStream || g.membersUntracked {
		return false
	}
	m.Members = append([]Member(nil), m.Members...)
	g.m, g.seeded, g.seedMs = m, true, observed.UnixMilli()
	return true
}

var rebalancing = map[string]bool{"PreparingRebalance": true, "CompletingRebalance": true}

// observe notes the state a group was seen in by another source (the state
// DescribeGroups gives). The first sight of a rebalance under way dates its
// beginning from below, for the duration of the rebalance.
func (st *state) observe(name, state string, now time.Time) {
	st.mu.Lock()
	defer st.mu.Unlock()
	g := st.groups[name]
	if rebalancing[state] {
		if g == nil {
			if g = st.groupOf(name, now.UnixMilli()); g == nil {
				return
			}
		}
		if g.rebSince.IsZero() {
			g.rebSince = now
		}
		g.rebSeen = now
		return
	}
	if g != nil && !g.rebSince.IsZero() && now.Sub(g.rebSeen) > stateGrace {
		g.rebSince = time.Time{}
	}
}

// sweep drops the groups that hold nothing: no offset, no member, and nothing
// read about them for a whole window.
func (st *state) sweep(nowMs int64) {
	st.lastSweepMs = nowMs
	idle := int64(st.window) * minuteMs
	for name, g := range st.groups {
		if g.nEntries == 0 && len(g.m.Members) == 0 && g.rebSince.IsZero() && nowMs-g.touchedMs > idle {
			delete(st.groups, name)
		}
	}
}

// fetched notes a fetch answered by a broker.
func (st *state) fetched(now time.Time, node int32) {
	st.mu.Lock()
	st.lastFetch = now
	if st.answered == nil {
		st.answered = make(map[int32]bool)
	}
	st.answered[node] = true
	st.checkPositioned()
	st.mu.Unlock()
}

// setLeaders gives the brokers that lead a partition of the topic (none if it
// could not be told).
func (st *state) setLeaders(ids []int32) {
	st.mu.Lock()
	st.leaders, st.leadersKnown = ids, true
	st.checkPositioned()
	st.mu.Unlock()
}

// checkPositioned: once every broker that leads a partition has answered a
// fetch, the position is taken everywhere and stays so. The caller holds the lock.
func (st *state) checkPositioned() {
	if st.positioned || !st.leadersKnown || len(st.answered) == 0 {
		return
	}
	for _, id := range st.leaders {
		if !st.answered[id] {
			return
		}
	}
	st.positioned = true
}

// fail notes the errors of one poll. It reports whether one of them is the
// refusal to read.
func (st *state) fail(errs []kgo.FetchError, now time.Time) (denied bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.errCount++
	for _, e := range errs {
		denied = denied || isDenied(e.Err)
		var loss *kgo.ErrDataLoss
		if errors.As(e.Err, &loss) {
			st.gap()
		}
	}
	e := errs[0]
	st.errMsg = fmt.Sprintf("%s/%d: %v", e.Topic, e.Partition, e.Err)
	st.errAt, st.denied = now, denied
	return denied
}

// gap notes a loss of data that the client reported: it went on at the end of the log, and what was
// written in between is not in the stream. The memberships held may be old: none is the reference
// any more, so that a seed takes its place and the next record is not compared with them. The
// offsets stay (the next commit of each partition replaces them). The caller holds the lock.
func (st *state) gap() {
	st.gaps++
	st.forgetOpen, st.forgetOpenN = nil, 0 // an instant cut by a loss of data is not continued
	for _, g := range st.groups {
		g.fromStream, g.seeded = false, false
		g.rebSince = time.Time{}
	}
}

// probe notes that the reading starts again after an error: it is judged
// healthy again if nothing fails for probeWait while fetches are answered.
func (st *state) probe(now time.Time) {
	st.mu.Lock()
	st.probeAt = now
	st.mu.Unlock()
}

func (st *state) close() {
	st.mu.Lock()
	st.closed = true
	st.mu.Unlock()
}

// underError: the last error has not been cleared by a probe yet.
func (st *state) underError(now time.Time) bool {
	switch {
	case st.errAt.IsZero():
		return false
	case st.probeAt.IsZero() || st.errAt.After(st.probeAt):
		return true // no retry yet, or the retry failed again
	}
	return !(st.lastFetch.After(st.probeAt) && now.Sub(st.probeAt) >= probeWait)
}

// stateAt says what the stream can be trusted for. The caller holds the lock.
func (st *state) stateAt(now time.Time) State {
	switch {
	case st.closed:
		return Closed
	case st.underError(now):
		if st.denied {
			return Denied
		}
		return Failing
	case !st.positioned:
		if now.Sub(st.startedAt) > stallAfter {
			return Failing
		}
		return Starting
	case now.Sub(st.lastFetch) > stallAfter:
		return Failing
	}
	return Live
}

func (st *state) lastRecord() time.Time {
	if st.lastRecordMs == 0 {
		return time.Time{}
	}
	return time.UnixMilli(st.lastRecordMs)
}

// status builds the diagnosis. The caller holds the lock for reading.
func (st *state) status(now time.Time) Status {
	s := Status{
		State: st.stateAt(now), Error: st.errMsg, ErrorAt: st.errAt, Errors: st.errCount, Gaps: st.gaps,
		StartedAt: st.startedAt, LastRecordAt: st.lastRecord(),
		Records: st.records, Commits: st.commits,
		UnknownKeys: copyVersions(st.unknownKeys), UnknownCommitValues: copyVersions(st.unknownCommit),
		UnknownGroupValues: copyVersions(st.unknownGroup),
		Groups:             len(st.groups), Partitions: st.entries, Dropped: st.dropped,
		Capped: st.capped,
	}
	if st.capped {
		s.CappedAt = time.UnixMilli(st.cappedAtMs)
	}
	if st.uncappedAtMs != 0 {
		s.UncappedAt = time.UnixMilli(st.uncappedAtMs)
	}
	for _, l := range st.lag {
		s.Lag += l
	}
	return s
}

func copyVersions(m map[int16]uint64) map[int16]uint64 {
	out := make(map[int16]uint64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// info builds the view of a group on the minute of now; perMinute is the room
// for its rate (as long as the window). The caller holds the lock for reading.
func (st *state) info(g *group, nowMs int64, perMinute []uint32) GroupInfo {
	gi := GroupInfo{
		Name: g.name, Membership: g.m, FromStream: g.fromStream, Seeded: g.seeded,
		Rebalances:   g.rebalances,
		CommitsTotal: g.commitsTotal, PerMinute: perMinute, Partitions: g.nEntries,
		CommitsUntracked: g.commitsUntracked, MembersUntracked: g.membersUntracked,
	}
	if g.lastCommitMs > 0 {
		gi.LastCommit = time.UnixMilli(g.lastCommitMs)
	}
	if g.advLast > 0 {
		gi.LastAdvance = time.UnixMilli(g.advLast)
	}
	if g.advPrev > 0 {
		gi.PrevAdvance = time.UnixMilli(g.advPrev)
	}
	if g.advThird > 0 {
		gi.ThirdAdvance = time.UnixMilli(g.advThird)
	}
	if g.advSince > 0 {
		gi.AdvancesSince = time.UnixMilli(g.advSince)
	}
	if g.buckets != nil {
		w := int64(st.window)
		now := nowMs / minuteMs
		for i := range perMinute {
			m := now - (w - 1) + int64(i)
			if m <= g.minute && m > g.minute-w {
				perMinute[i] = g.buckets[m%w]
			}
		}
	}
	return gi
}

func (st *state) group(name string, now time.Time) (GroupInfo, bool) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	g := st.groups[name]
	if g == nil {
		return GroupInfo{}, false
	}
	return st.info(g, now.UnixMilli(), make([]uint32, st.window)), true
}

// perMinuteAll gives the commits by minute of every group that has any in the window.
func (st *state) perMinuteAll(now time.Time) map[string][]uint32 {
	st.mu.RLock()
	defer st.mu.RUnlock()
	out := make(map[string][]uint32, len(st.groups))
	for name, g := range st.groups {
		if g.buckets == nil || g.commitsTotal == 0 {
			continue
		}
		out[name] = st.info(g, now.UnixMilli(), make([]uint32, st.window)).PerMinute
	}
	return out
}

// commitsOf copies the offsets of a group, in no order. ok is false when the group
// is not known, its commits are untracked or the stream is capped.
func (st *state) commitsOf(name string) (out []PartitionCommit, ok bool) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	g := st.groups[name]
	if g == nil || g.commitsUntracked || st.capped {
		return nil, false
	}
	out = make([]PartitionCommit, 0, g.nEntries)
	for topic, t := range g.topics {
		for p, e := range t.parts {
			out = append(out, PartitionCommit{Topic: topic, Partition: p, Offset: e.offset, At: time.UnixMilli(e.atMs)})
		}
	}
	return out, true
}

// reprocessOf gives the sum of the jumps of the held partitions of a group (offsets) and the mean time between
// two of their commits (ms), 0 when no partition has a gap; same ok as commitsOf.
func (st *state) reprocessOf(name string) (jumps uint64, everyMs int64, ok bool) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	g := st.groups[name]
	if g == nil || g.commitsUntracked || st.capped {
		return 0, 0, false
	}
	if g.gapN > 0 {
		everyMs = int64(g.gapSum / uint64(g.gapN))
	}
	return g.jumpSum, everyMs, true
}

// advancesOf copies, for each partition of a group that a commit moved forward, the date of the last
// move, in no order; same ok as commitsOf.
func (st *state) advancesOf(name string) (out []PartitionAdvance, ok bool) {
	st.mu.RLock()
	defer st.mu.RUnlock()
	g := st.groups[name]
	if g == nil || g.commitsUntracked || st.capped {
		return nil, false
	}
	for topic, t := range g.topics {
		for p, e := range t.parts {
			if e.advMs > 0 {
				out = append(out, PartitionAdvance{Topic: topic, Partition: p, At: time.UnixMilli(e.advMs)})
			}
		}
	}
	return out, true
}

// rebalancesSince gives the rebalances of every group with a Seq above seq, in
// that order.
func (st *state) rebalancesSince(seq uint64) []Rebalance {
	st.mu.RLock()
	defer st.mu.RUnlock()
	var out []Rebalance
	for _, g := range st.groups {
		for i := len(g.rebalances) - 1; i >= 0 && g.rebalances[i].Seq > seq; i-- {
			out = append(out, g.rebalances[i])
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// rewound keeps a commit that put a position back, for the caller to take. The caller holds the lock.
func (st *state) rewound(r Rewind) {
	st.rewindSeq++
	r.Seq = st.rewindSeq
	if len(st.rewinds) >= maxRewinds {
		st.rewinds = slices.Delete(st.rewinds, 0, len(st.rewinds)-maxRewinds+1)
	}
	st.rewinds = append(st.rewinds, r)
}

// rewindsSince gives the rewinds with a Seq above seq, in that order.
func (st *state) rewindsSince(seq uint64) []Rewind {
	st.mu.RLock()
	defer st.mu.RUnlock()
	i, _ := slices.BinarySearchFunc(st.rewinds, seq, func(r Rewind, seq uint64) int { return cmp.Compare(r.Seq, seq+1) })
	return slices.Clone(st.rewinds[i:])
}
