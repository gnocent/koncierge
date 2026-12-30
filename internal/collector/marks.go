package collector

import (
	"cmp"
	"encoding/binary"
	"errors"
	"koncierge/internal/diag"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/source"
)

const (
	// maxMarks bounds what is kept of a partition, about 1.5 KiB. Dropping a
	// mark only widens a bracket, so the old ones go first: at markPrecision,
	// it holds a fortnight.
	maxMarks = 64
	// markPrecision says how wide a bracket may become: a third of its age.
	markPrecision = 3
	// defaultRetention is Kafka's when nothing says otherwise.
	defaultRetention = 7 * 24 * time.Hour
)

// mark says that the end of a partition was end: known no later than first,
// and not beyond it still at last (ms).
type mark struct {
	end, first, last int64
}

// marks is what is remembered of the end of a partition, in order. Reading an
// offset in it dates the message from what was seen, without a rate: a message
// is younger than the last mark before it and older than the next one. So the
// true delay is always within the bounds, a burst after a silence is not
// charged to the silence, and a consumer stopped on a quiet topic keeps aging.
type marks []mark

// observe adds a reading of the end, started at from and over by to. An end
// that goes back is another log: what was known no longer holds.
func (m marks) observe(end, from, to int64) marks {
	n := len(m)
	switch {
	case n == 0:
	case end == m[n-1].end:
		m[n-1].last = max(m[n-1].last, from)
		return m
	case end < m[n-1].end:
		m = m[:0]
	}
	m = append(m, mark{end: end, first: to, last: from})
	if len(m) >= maxMarks {
		m = m.thin(to)
	}
	return m
}

// thin keeps the marks that hold a bracket within markPrecision of its age,
// and the newest ones when that is not enough.
func (m marks) thin(now int64) marks {
	out := m[:1]
	for i := 1; i < len(m)-1; i++ {
		next, prev := m[i+1], out[len(out)-1]
		if (next.first-prev.last)*markPrecision > now-m[i].first {
			out = append(out, m[i])
		}
	}
	out = append(out, m[len(m)-1])
	if len(out) >= maxMarks {
		copy(out, out[1:])
		out = out[:len(out)-1]
	}
	return out
}

// behind bounds how long, at the reading of a commit, the message at offset
// has been in the log. Open says it is older than anything remembered.
func (m marks) behind(offset, read, done int64) (lo, hi int64, open bool) {
	n := len(m)
	if n == 0 || offset >= m[n-1].end {
		return 0, 0, false
	}
	i := sort.Search(n, func(k int) bool { return m[k].end > offset })
	if i == 0 {
		return max(read-m[0].first, 0), 0, true
	}
	return max(read-m[i].first, 0), max(done-m[i-1].last, 0), false
}

// age estimates how long, at the reading of a commit, the message at offset has
// been in the log, its date interpolated between the two marks around it. Older
// than all that is remembered, it is at least the age of the first mark. 0 says
// that nothing is late, or that no mark dates it: a late message is at least 1.
func (m marks) age(offset, read int64) int64 {
	n := len(m)
	if n == 0 || offset >= m[n-1].end {
		return 0
	}
	i := sort.Search(n, func(k int) bool { return m[k].end > offset })
	if i == 0 {
		return max(read-m[0].first, 0)
	}
	prev, next := m[i-1], m[i]
	return max(read-InterpolatedDate(prev.last, prev.end, next.first, next.end, offset), 1)
}

// InterpolatedDate is when the message at offset was written, between a point that says the log ended at prevEnd at
// prevT and the next that says it ended at nextEnd at nextT (the same unit for the dates): the one estimate of the age of a
// message, of the marks of a collection and of the series of the ends alike.
func InterpolatedDate(prevT, prevEnd, nextT, nextEnd, offset int64) int64 {
	return int64(float64(prevT) + float64(offset-prevEnd)*float64(nextT-prevT)/float64(nextEnd-prevEnd))
}

// encodeEnds writes what is remembered of the ends in differences, a few bytes
// each: all of it is written again at each write (marksInterval).
func encodeEnds(ends map[string]*topicMarks) []byte {
	b := binary.AppendUvarint(nil, uint64(len(ends)))
	for topic, tm := range ends {
		b = binary.AppendUvarint(b, uint64(len(topic)))
		b = append(b, topic...)
		b = binary.AppendVarint(b, tm.seen)
		b = binary.AppendUvarint(b, uint64(len(tm.parts)))
		for p, m := range tm.parts {
			b = binary.AppendVarint(b, int64(p))
			b = binary.AppendUvarint(b, uint64(len(m)))
			var prev mark
			for _, x := range m {
				b = binary.AppendVarint(b, x.end-prev.end)
				b = binary.AppendVarint(b, x.first-prev.first)
				b = binary.AppendVarint(b, x.first-x.last)
				prev = x
			}
		}
	}
	return b
}

// endsReader reads what encodeEnds wrote; past the end, it is bad and reads zeros.
type endsReader struct {
	b   []byte
	bad bool
}

func (r *endsReader) uvarint() uint64 {
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.b, r.bad = nil, true
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *endsReader) varint() int64 {
	v, n := binary.Varint(r.b)
	if n <= 0 {
		r.b, r.bad = nil, true
		return 0
	}
	r.b = r.b[n:]
	return v
}

var errCorruptEnds = errors.New("corrupt end marks")

// decodeEnds reads what encodeEnds wrote.
func decodeEnds(b []byte) (map[string]*topicMarks, error) {
	r := endsReader{b: b}
	out := map[string]*topicMarks{}
	for topics := r.uvarint(); topics > 0 && !r.bad; topics-- {
		size := r.uvarint()
		if size > uint64(len(r.b)) {
			return nil, errCorruptEnds
		}
		topic := string(r.b[:size])
		r.b = r.b[size:]
		tm := &topicMarks{seen: r.varint(), parts: map[int32]marks{}}
		for parts := r.uvarint(); parts > 0 && !r.bad; parts-- {
			p := int32(r.varint())
			n := r.uvarint()
			m := make(marks, 0, min(n, maxMarks))
			var x mark
			for ; n > 0 && !r.bad; n-- {
				x.end += r.varint()
				x.first += r.varint()
				x.last = x.first - r.varint()
				m = append(m, x)
			}
			tm.parts[p] = m
		}
		out[topic] = tm
	}
	if r.bad || len(r.b) != 0 {
		return nil, errCorruptEnds
	}
	return out, nil
}

// worstBehind bounds the delay of the partition the furthest behind: it is
// beyond the highest low bound and within the highest high one. est is the
// oldest of the estimated ages.
type worstBehind struct {
	lo, hi int64
	est    int64
	open   bool
	known  bool
}

func (w *worstBehind) add(lo, hi int64, open bool) {
	w.known = true
	w.lo, w.hi = max(w.lo, lo), max(w.hi, hi)
	w.open = w.open || open
}

func (w *worstBehind) addAge(est int64) { w.est = max(w.est, est) }

// brokerRetention gives how long a broker keeps messages when a topic says nothing,
// in ms, as Kafka resolves its three keys: log.retention.ms, else the minutes, else
// the hours (which has a default of its own: it must come last). false when it
// sets none of them.
func brokerRetention(cfg map[string]string) (int64, bool) {
	if v, err := strconv.ParseInt(cfg["log.retention.ms"], 10, 64); err == nil {
		return v, true
	}
	if v, err := strconv.ParseInt(cfg["log.retention.minutes"], 10, 64); err == nil {
		return v * time.Minute.Milliseconds(), true
	}
	if v, err := strconv.ParseInt(cfg["log.retention.hours"], 10, 64); err == nil {
		return v * time.Hour.Milliseconds(), true
	}
	return 0, false
}

// retentions reads what deletes the messages of each topic, in ms; a topic that
// deletes nothing is not listed.
func retentions(topo *source.Topology) map[string]int64 {
	def := defaultRetention.Milliseconds()
	for i := range topo.Brokers {
		if v, ok := brokerRetention(topo.Brokers[i].Config); ok {
			def = v
			break
		}
	}
	out := make(map[string]int64, len(topo.Topics))
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if p, ok := tp.Config["cleanup.policy"]; ok && !strings.Contains(p, "delete") {
			continue
		}
		keep := def
		switch v, err := strconv.ParseInt(tp.Config["retention.ms"], 10, 64); {
		case tp.RetentionMs != 0: // what Kafka applies to it, whatever sets it
			keep = tp.RetentionMs
		case err == nil:
			keep = v
		}
		if keep > 0 {
			out[tp.Name] = keep
		}
	}
	return out
}

// retExtra is what the retention of a topic is besides its time: cleaned by compaction alone, or kept by size too.
type retExtra struct{ compacted, bytes bool }

// retExtras lists the topics that compaction cleans alone (cleanup.policy without delete) and those whose
// retention.bytes in force is positive; the others are not listed.
func retExtras(topo *source.Topology) map[string]retExtra {
	var out map[string]retExtra
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		var e retExtra
		if p, ok := tp.Config["cleanup.policy"]; ok && !strings.Contains(p, "delete") {
			e.compacted = true
		}
		// The limit in force (the setting of the broker included); not read (0), the one set on the topic. -1 is no limit.
		if tp.RetentionBytes != 0 {
			e.bytes = tp.RetentionBytes > 0
		} else if v, err := strconv.ParseInt(tp.Config["retention.bytes"], 10, 64); err == nil && v > 0 {
			e.bytes = true
		}
		if e != (retExtra{}) {
			if out == nil {
				out = map[string]retExtra{}
			}
			out[tp.Name] = e
		}
	}
	return out
}

// feedTopology adds what a capture says to the series of the curves. A topic
// is sized by its replicas, as they are read at their own pace.
func (c *Cluster) feedTopology(t *source.Topology) {
	at := t.At / 1000
	sizes := diag.TopicSizes(t)
	replicas, leaders := map[int32]int64{}, map[int32]int64{}
	for i := range t.Topics {
		for j := range t.Topics[i].Partitions {
			p := &t.Topics[i].Partitions[j]
			for _, r := range p.Replicas {
				replicas[r]++
			}
			leaders[p.Leader]++
		}
	}
	disks := make(map[int32]int64, len(t.Brokers))
	fullest := map[int32]float64{} // the share of the fullest log dir, as the problem disk_full reads it
	complete := true
	seenBroker := map[int32]bool{}
	for i := range t.LogDirs {
		d := &t.LogDirs[i]
		if d.Err != "" { // no reading, not an empty disk
			complete = false
		}
		if seenBroker[d.Broker] {
			continue
		}
		seenBroker[d.Broker] = true
		// A broker with a directory missing has no point: the sum of the others would read as data gone.
		if used, _, whole := t.DiskBytes(d.Broker); whole {
			disks[d.Broker] = used
			if u, total, ok := diag.FullestLogDir(t, d.Broker); ok {
				fullest[d.Broker] = float64(u) / float64(total)
			}
		}
	}
	keep, extra := retentions(t), retExtras(t)
	plan := planPartitions(t, complete, c.Latest().Offsets) // before the lock: it walks every partition
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	c.retention, c.retExtra = keep, extra
	c.manual = manualGroups(t)
	c.feedPartitions(t, plan, at)
	c.forgetPartitions(t)
	if complete { // a size short of a broker would read as messages gone
		for _, topic := range slices.Sorted(maps.Keys(sizes)) {
			if sizes[topic].State == diag.SizeMissing { // a replica with no size: a point would read as messages gone
				continue
			}
			c.aggTopicBytes.Add(topic, at, sizes[topic].Bytes)
		}
	}
	outOfISR := diag.OutOfISRBy(t)
	listed := make(map[int32]bool, len(t.Brokers))
	for i := range t.Brokers {
		id := t.Brokers[i].ID
		listed[id] = true
		key := strconv.Itoa(int(id))
		c.aggBrokerReplicas.Add(key, at, replicas[id])
		c.aggBrokerLeaders.Add(key, at, leaders[id])
		c.aggBrokerOutOfISR.Add(key, at, outOfISR[id])
		if v, ok := disks[id]; ok {
			c.aggBrokerDisk.Add(key, at, v)
		}
		if f, ok := fullest[id]; ok {
			c.aggBrokerDiskRatio.Add(key, at, scaled(f))
		}
	}
	// A broker that is down is no longer listed and holds its replicas outside the ISR, as the map counts them.
	for id, n := range outOfISR {
		if !listed[id] {
			c.aggBrokerOutOfISR.Add(strconv.Itoa(int(id)), at, n)
		}
	}
}

// forgetPartitions drops the marks of the partitions a topic no longer has: a
// topic deleted and created again with fewer partitions would keep the last
// ends of the old ones in its sum for good. A topic not described says nothing
// of its partitions. A topic whose ID is no longer the one seen is another log
// (deleted and created again, perhaps with an end above the old one): the marks
// of the old one are dropped whole. A topic first seen after a restart has no
// ID to compare with: one created again while Koncierge was stopped keeps its
// old marks, until its end falls.
func (c *Cluster) forgetPartitions(t *source.Topology) {
	listed := map[int32]bool{}
	for i := range t.Topics {
		tp := &t.Topics[i]
		if tp.ID != "" && tp.Err == "" {
			if old, ok := c.topicIDs[tp.Name]; ok && old != tp.ID {
				delete(c.ends, tp.Name)
			}
			c.topicIDs[tp.Name] = tp.ID
		}
		tm := c.ends[tp.Name]
		if tm == nil || tp.Err != "" || len(tp.Partitions) == 0 {
			continue
		}
		clear(listed)
		for j := range tp.Partitions {
			listed[tp.Partitions[j].ID] = true
		}
		for p := range tm.parts {
			if !listed[p] {
				delete(tm.parts, p)
			}
		}
	}
}

// Bracket bounds the date of a message, Unix ms: it was produced no earlier
// than Since and no later than Until, and At estimates when. Open says that
// nothing remembered is older than the message, so Since is unknown and Until is
// all there is.
type Bracket struct {
	Since int64
	Until int64
	At    int64
	Open  bool
}

// sharePosition is the offset a share group stands at on a partition, its lag counted back from the
// end: not ok when the lag is not read or the end is not known. An estimate, as acknowledgements come
// out of order.
func sharePosition(s *source.OffsetsSample, topic string, p int32, sp source.SharePartition) (int64, bool) {
	end, ok := s.End[topic][p]
	return end - sp.Lag, ok && sp.Unreadable == ""
}

// CommitDates dates the message each partition of the topic is about to hand to
// the group, the one at its committed offset (for a share group, see sharePosition), as the last reading saw it: the
// same bracket as the delay of the group, as a date and not an age. A partition
// the group does not commit, or whose end is not remembered, is not listed.
// A group that has caught up is at the date of the reading.
func (c *Cluster) CommitDates(group, topic string) map[int32]Bracket {
	s := c.Latest().Offsets
	if s == nil {
		return nil
	}
	read, done := s.At, cmp.Or(s.Done, s.At)
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	tm := c.ends[topic]
	if tm == nil {
		return nil
	}
	positions := s.Commits[group][topic]
	if sl, ok := s.Share[group]; ok {
		positions = map[int32]int64{}
		for p, sp := range sl.Topics[topic] {
			if pos, ok := sharePosition(s, topic, p, sp); ok {
				positions[p] = pos
			}
		}
	}
	out := map[int32]Bracket{}
	for p, offset := range positions {
		m := tm.parts[p]
		if len(m) == 0 {
			continue
		}
		lo, hi, open := m.behind(offset, read, done)
		until := read - lo
		out[p] = Bracket{Since: min(done-hi, until), Until: until, At: read - m.age(offset, read), Open: open}
	}
	return out
}

// StartDates dates the oldest message each partition of the topic still holds, the one at the start offset of its
// log, as the last reading saw it: the same bracket as the delay of a group, as a date. It is a control of the
// retention, never a verdict: Kafka keeps a message by the clock of its producer, and the marks have only seen
// the ends. A partition whose end is not remembered, or whose log is empty, is not listed; Open says that the
// message is older than anything remembered, so that its age is not known, only a lower bound of it.
func (c *Cluster) StartDates(topic string) map[int32]Bracket {
	s := c.Latest().Offsets
	if s == nil {
		return nil
	}
	read, done := s.At, cmp.Or(s.Done, s.At)
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	tm := c.ends[topic]
	if tm == nil {
		return nil
	}
	out := map[int32]Bracket{}
	for p, start := range s.Start[topic] {
		if m := tm.parts[p]; len(m) > 0 {
			if b, ok := m.startBracket(start, read, done); ok {
				out[p] = b
			}
		}
	}
	return out
}

// startBracket dates the message at offset, the start of a log, from the marks. Not ok when the log is empty
// at the last mark (offset at or past the end): there is no message to date.
func (m marks) startBracket(offset, read, done int64) (Bracket, bool) {
	if len(m) == 0 || offset >= m[len(m)-1].end {
		return Bracket{}, false
	}
	lo, hi, open := m.behind(offset, read, done)
	until := read - lo
	return Bracket{Since: min(done-hi, until), Until: until, At: read - m.age(offset, read), Open: open}, true
}
