package clusters

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"koncierge/internal/api"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// maxParallelPartitions bounds the partitions that a reading of every partition reads at once, and
// so the connections it opens to the cluster.
const maxParallelPartitions = 8

// maxAuditedRanges bounds the partitions whose first and last offsets read the audit trail keeps.
const maxAuditedRanges = 50

// stopUnread is the state of a partition that nothing was read of yet.
const stopUnread = "unread"

// errPartitionSilent says why a partition that went silent before the end of its log is not read.
var errPartitionSilent = errors.New("the partition went silent before the end of its log")

// errNoOffset says why a partition of which the cluster listed no offset is not read.
var errNoOffset = errors.New("the cluster listed no offset for the partition (no leader?)")

// partitionFailure is a partition that a reading of every partition could not read.
type partitionFailure struct {
	Partition int32  `json:"partition"`
	Error     string `json:"error"`
}

// allPage is the answer of a reading of every partition: the MessagePage of the API with the
// partitions in place of the offsets (from, next).
type allPage struct {
	Items []messageOut `json:"items"`
	// Structure is the forms of the messages kept (see structureOf).
	Structure    *structureOut `json:"structure,omitempty"`
	Scanned      int           `json:"scanned"`
	ScannedBytes int           `json:"scanned_bytes"`
	Stopped      string        `json:"stopped"`
	NotJSON      *int          `json:"not_json,omitempty"`
	RawMasked    bool          `json:"raw_masked,omitempty"`
	Columns      []columnOut   `json:"columns,omitempty"`
	ColumnsCut   bool          `json:"columns_cut,omitempty"`
	// ReadAt, ScannedFirst, ScannedLast and Stats are those of the MessagePage, on all the partitions read.
	ReadAt       int64         `json:"read_at,omitempty"`
	ScannedFirst int64         `json:"scanned_first,omitempty"`
	ScannedLast  int64         `json:"scanned_last,omitempty"`
	Stats        *readStatsOut `json:"stats,omitempty"`
	// Last is what a reading of the last N offsets went over (see lastInfo); left out otherwise.
	Last             *lastInfo          `json:"last,omitempty"`
	ReadBy           *readByOut         `json:"read_by,omitempty"`
	PartitionsRead   int                `json:"partitions_read"`
	PartitionsFailed []partitionFailure `json:"partitions_failed"`
	// Incomplete names the partitions that neither gave a message to judge nor had an empty window, and did not fail.
	Incomplete []int32 `json:"incomplete,omitempty"`
	// Cursor is where to go on, to give back as cursor; absent when the reading is over (end or
	// until) and no partition failed.
	Cursor string `json:"cursor,omitempty"`
}

// cursorKey signs the cursors: random, of this process only. A cursor from before a restart is
// refused (400 cursor_invalid) and the reading begins again from its dates.
var cursorKey = func() []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic("no randomness for the key of the cursors: " + err.Error())
	}
	return k
}()

// errCursor is the answer to a cursor that this server did not give for this reading.
func errCursor(why string) error {
	return api.Error(http.StatusBadRequest, "cursor_invalid", "cursor "+why)
}

// allCursor is what the cursor of a reading of every partition holds: the cluster, the topic and the
// window (the date the reading began at, the date it ends at, 0 for none) it was given for, and where
// the partitions that moved go on; the others start from the date. It is signed (see cursorKey), so
// that a caller cannot make it say another window than the one the audit trail records.
type allCursor struct {
	Cluster string `json:"c"`
	Topic   string `json:"t"`
	From    int64  `json:"f"`
	Until   int64  `json:"u,omitempty"`
	// Parts is the subset of partitions read, "5,8-15" (see partitionList); empty for every partition.
	Parts string          `json:"p,omitempty"`
	Next  map[int32]int64 `json:"n,omitempty"`
}

func signCursor(payload []byte) []byte {
	mac := hmac.New(sha256.New, cursorKey)
	mac.Write(payload)
	return mac.Sum(nil)
}

func (c allCursor) encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b) + "." + base64.RawURLEncoding.EncodeToString(signCursor(b))
}

// decodeCursor reads a cursor and checks that this server signed it, for this cluster and this topic.
func decodeCursor(s, cluster, topic string) (allCursor, error) {
	body, sig, ok := strings.Cut(s, ".")
	if !ok {
		return allCursor{}, errCursor("is not one this server gave")
	}
	b, err1 := base64.RawURLEncoding.DecodeString(body)
	mac, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil || !hmac.Equal(mac, signCursor(b)) {
		return allCursor{}, errCursor("is not one this server gave (or it gave it before it restarted)")
	}
	var c allCursor
	if err := json.Unmarshal(b, &c); err != nil || c.From < 0 || c.Until < 0 {
		return allCursor{}, errCursor("is not one this server gave")
	}
	if c.Cluster != cluster || c.Topic != topic {
		return allCursor{}, errCursor("was given for another cluster or topic")
	}
	for _, off := range c.Next {
		if off < 0 {
			return allCursor{}, errCursor("is not one this server gave")
		}
	}
	return c, nil
}

// partRead is what the reading of one partition found, over the rounds of the reading.
type partRead struct {
	id    int32
	items []messageOut
	// next is where to go on after the messages judged, -1 while the start is not resolved.
	next    int64
	scanned int
	// scannedBytes is the size, decompressed, of the messages judged (see pageRead).
	scannedBytes int
	notJSON      int
	// stats counts the messages judged, over the rounds (nil before the first read).
	stats *readStats
	// stopped is why the last read of the partition stopped (see pageRead): limit and bytes are those of
	// the round (the partition can go on), the others end it; stopUnread before any read, "time" for a
	// partition that the budget did not leave the time to read.
	stopped string
	// failure is why the partition cannot be read, with the messages it gave before.
	failure error
	// reached is the date of the last message judged, kept or not, when judged says there was one: the
	// partition is known up to it, and what is dated before it is sure.
	reached int64
	judged  bool
}

// finished says that the partition has nothing more to give in the window.
func (p partRead) finished() bool {
	return p.failure == nil && (p.stopped == "end" || p.stopped == "until")
}

// continues says that a read of the partition can go on from next, once its budget of a round is spent.
func (p partRead) continues() bool {
	return p.failure == nil && (p.stopped == stopUnread || p.stopped == "limit" || p.stopped == "bytes")
}

// bulkSource is what a source gives when it can serve a reading of every partition in few requests: one
// listing of the offsets of the whole topic for each date or end (a source without it is asked a
// partition at a time), and a Reader that keeps its connection from one partition to the next (see
// source.Reader).
type bulkSource interface {
	OffsetsAfter(ctx context.Context, topics []string, ms int64) (map[string]map[int32]int64, error)
	EndOffsets(ctx context.Context, topic string) (map[int32]int64, error)
	OpenReader() source.Reader
}

// window is what a reading of every partition resolves once for all the partitions, by one listing
// each (the start date, the end date, the end of the logs): where each partition starts, the offset of
// the end date, the end of its log. A partition absent from from is told in lost.
type window struct {
	from, until, end map[int32]int64
	lost             map[int32]error
	// open opens a Reader; nil when the source has none.
	open func() source.Reader
}

// resolveAll resolves the window of every partition. A partition that is in the cursor starts where the
// cursor says and needs no listing of the start date.
func resolveAll(ctx context.Context, c *Cluster, topic string, ids []int32, cur allCursor) (window, error) {
	win := window{from: map[int32]int64{}, until: map[int32]int64{}, lost: map[int32]error{}}
	var fresh []int32 // the partitions that start from the date
	for _, id := range ids {
		if _, ok := cur.Next[id]; !ok {
			fresh = append(fresh, id)
		}
	}
	put := func(into map[int32]int64, from map[int32]int64, only []int32) {
		for _, id := range only {
			if off, ok := from[id]; ok && off >= 0 { // -1: an answer that kadm could not complete
				into[id] = off
			}
		}
	}
	if b, ok := c.src.(bulkSource); ok {
		win.open = b.OpenReader
		if len(fresh) > 0 {
			got, err := b.OffsetsAfter(ctx, []string{topic}, cur.From)
			if err != nil {
				return win, err
			}
			put(win.from, got[topic], fresh)
		}
		if cur.Until > 0 {
			got, err := b.OffsetsAfter(ctx, []string{topic}, cur.Until)
			if err != nil {
				return win, err
			}
			put(win.until, got[topic], ids)
		}
		ends, err := b.EndOffsets(ctx, topic)
		if err != nil {
			return win, err
		}
		win.end = map[int32]int64{}
		put(win.end, ends, ids)
	} else {
		// A source that lists by partition (the simulator, whose requests cost nothing).
		for _, id := range ids {
			if _, ok := cur.Next[id]; !ok {
				off, err := c.src.OffsetAfter(ctx, topic, id, cur.From)
				if err != nil {
					win.lost[id] = err
					continue
				}
				win.from[id] = off
			}
			if cur.Until > 0 {
				off, err := c.src.OffsetAfter(ctx, topic, id, cur.Until)
				if err != nil {
					win.lost[id] = err
					continue
				}
				win.until[id] = off
			}
		}
		// Not needed to read, only to leave the empty windows alone: the sample may not have it.
		if sample, err := c.src.Offsets(ctx, []string{topic}, []string{}); err == nil && sample != nil && sample.End[topic] != nil {
			win.end = sample.End[topic]
		}
	}
	return win, nil
}

// allSpec is what a reading of every partition asks of each: the window and the filters, and the
// budgets that the partitions share.
type allSpec struct {
	topic  string
	untilM int64 // the end of the window in ms, 0 for none
	want   filters
	mv     *maskView
	limit  int
	// shared is the messages that the whole reading may still judge (maxScanned at first), whichever
	// partition reads them.
	shared *atomic.Int64
	win    window
	pool   *readerPool // nil: the partitions are read by Source.Scan, one connection each
	// run is the reading as its author watches it (nil when it has no id).
	run *running
	// keep, when not nil (a reading of last), takes what the partitions keep: the newest under 8 MiB.
	keep *newestKeeper
}

// readerPool lends the Readers of a reading of every partition: one for each partition read at the
// same time, at most maxParallelPartitions, kept from one round to the next.
type readerPool struct {
	open func() source.Reader
	idle chan source.Reader
}

func newReaderPool(open func() source.Reader) *readerPool {
	return &readerPool{open: open, idle: make(chan source.Reader, maxParallelPartitions)}
}

// get gives a Reader that no one else uses. At most maxParallelPartitions are lent at once, so that no
// more than that many are ever opened.
func (p *readerPool) get() source.Reader {
	select {
	case r := <-p.idle:
		return r
	default:
		return p.open()
	}
}

func (p *readerPool) put(r source.Reader) {
	select {
	case p.idle <- r:
	default:
		r.Close()
	}
}

func (p *readerPool) close() {
	for {
		select {
		case r := <-p.idle:
			r.Close()
		default:
			return
		}
	}
}

// readChunk reads the next messages of a partition, at most chunk kept and about ceiling bytes (the
// first is always kept), and adds them to what it has. A partition that cannot be read does not fail the
// reading: it says why in failure.
func (h *handlers) readChunk(ctx context.Context, c *Cluster, pr *partRead, sp *allSpec, rd source.Reader, chunk, ceiling int) {
	var until *untilBound
	if end, ok := sp.win.until[pr.id]; ok {
		until = &untilBound{ms: sp.untilM, resolved: end, offset: end}
	}
	spec := pageSpec{topic: sp.topic, partition: pr.id, from: pr.next, until: until, want: sp.want, mv: sp.mv,
		limit: chunk, raw: rawShownFor(sp.mv, sp.want), cells: true, readCeiling: ceiling, shared: sp.shared, progress: sp.run.part(pr.id)}
	if sp.keep != nil {
		spec.readCeiling, spec.keep = 0, sp.keep
	}
	if rd != nil {
		end := sp.win.end[pr.id]
		spec.scan = func(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
			return rd.ScanTo(ctx, topic, partition, from, end, fn)
		}
	}
	res, err := h.readPage(ctx, c, spec)
	for i := range res.items {
		res.items[i].Partition = pr.id
	}
	pr.items = append(pr.items, res.items...)
	pr.next, pr.stopped = res.next, res.stopped
	pr.scanned += res.scanned
	pr.scannedBytes += res.scannedBytes
	pr.notJSON += res.notJSON
	if pr.stats == nil {
		pr.stats = res.stats
	} else {
		pr.stats.merge(res.stats)
	}
	if res.judged {
		pr.reached, pr.judged = res.reached, true
	}
	switch {
	case err != nil:
		pr.failure = err
	case res.stopped == "disconnected" || res.stopped == "connecting":
		pr.failure = res.cause
	case res.stopped == "idle":
		pr.failure = errPartitionSilent
	}
}

// readRound reads a chunk of each of the partitions need names, at most maxParallelPartitions at a
// time. A partition that the end of the budget of time finds not begun is stopped on time.
func (h *handlers) readRound(ctx context.Context, c *Cluster, reads []partRead, need []int, sp *allSpec, chunk, ceiling int) {
	var wg sync.WaitGroup
	var taken atomic.Int64
	for range min(maxParallelPartitions, len(need)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				k := int(taken.Add(1)) - 1
				if k >= len(need) {
					return
				}
				pr := &reads[need[k]]
				if ctx.Err() != nil {
					pr.stopped = "time"
					if stoppedByAuthor(ctx) {
						pr.stopped = "stopped"
					}
					continue
				}
				var rd source.Reader
				if sp.pool != nil {
					rd = sp.pool.get()
				}
				h.readChunk(ctx, c, pr, sp, rd, chunk, ceiling)
				if pc := sp.run.part(pr.id); pc != nil && (pr.finished() || pr.failure != nil) {
					pc.done.Store(true)
				}
				switch {
				case rd == nil:
				case pr.failure != nil:
					rd.Close() // what it was left in is not known
				default:
					sp.pool.put(rd)
				}
			}
		}()
	}
	wg.Wait()
}

// earlier says whether a is before b: by date, then partition, then offset.
func earlier(a, b messageOut) bool {
	if a.Timestamp != b.Timestamp {
		return a.Timestamp < b.Timestamp
	}
	if a.Partition != b.Partition {
		return a.Partition < b.Partition
	}
	return a.Offset < b.Offset
}

// merged is what a merge of the partitions gives.
type merged struct {
	items   []messageOut
	stopped string
	// positions is where each partition goes on: after the messages the merge took, so that a page that
	// follows from them has none twice and none missing.
	positions map[int32]int64
	// waiting says that the merge could not go on for want of messages that a partition may still give:
	// it ends when none can be read, and exhausted lists the partitions that gave all they had read.
	waiting   bool
	exhausted []int
}

// mergeReads merges what the partitions read into one page, by date, partition and offset: the
// limit first messages, at most maxBytes of them as Kafka gave them (the first one always). The
// merge stops where it could no longer tell the next message: before the one that a partition that
// has given all it read could precede, a partition that is not finished (stopped says why); it goes
// past it only for what is dated before what that partition reached, which is sure. A partition that
// failed does not hold it back; it is told apart in the answer.
func mergeReads(reads []partRead, limit, maxBytes int) (items []messageOut, stopped string, positions map[int32]int64) {
	m := merge(reads, limit, maxBytes)
	return m.items, m.stopped, m.positions
}

// blockReason keeps the reason that tells most: the time, which is the budget of the whole reading.
func blockReason(kept, reason string) string {
	if kept == "" || reason == "time" {
		return reason
	}
	return kept
}

func merge(reads []partRead, limit, maxBytes int) merged {
	taken := make([]int, len(reads))
	var m merged
	m.items = []messageOut{}
	size := 0
	// over says why a reading with nothing left to give ends: the bound until, or the end of the logs.
	over := "end"
	for _, p := range reads {
		if p.finished() && p.stopped == "until" {
			over = "until"
		}
	}
	for {
		head := -1
		more := false
		for i, p := range reads {
			if taken[i] < len(p.items) {
				more = true
				if head < 0 || earlier(p.items[taken[i]], reads[head].items[taken[head]]) {
					head = i
				}
			}
		}
		// anyBlocked is the reason of a partition that has given all it read and may hold more; headBlocked
		// that of one that could hold a message before the head.
		anyBlocked, headBlocked := "", ""
		for i, p := range reads {
			if taken[i] < len(p.items) || p.failure != nil || p.finished() {
				continue
			}
			anyBlocked = blockReason(anyBlocked, p.stopped)
			if head >= 0 && p.judged && reads[head].items[taken[head]].Timestamp < p.reached {
				continue // dated before what the partition reached: it holds nothing before it
			}
			headBlocked = blockReason(headBlocked, p.stopped)
		}
		switch {
		case len(m.items) == limit && (more || anyBlocked != ""):
			m.stopped = "limit"
		case headBlocked != "":
			m.stopped, m.waiting = headBlocked, true
		case !more:
			m.stopped = over
		case len(m.items) > 0 && size+reads[head].items[taken[head]].read > maxBytes:
			m.stopped = "bytes"
		default:
			it := reads[head].items[taken[head]]
			m.items = append(m.items, it)
			size += it.read
			taken[head]++
			continue
		}
		break
	}
	m.positions = map[int32]int64{}
	for i, p := range reads {
		switch {
		case taken[i] < len(p.items):
			m.positions[p.id] = p.items[taken[i]].Offset
		case p.next >= 0:
			m.positions[p.id] = p.next
		}
		if taken[i] == len(p.items) && p.failure == nil && !p.finished() {
			m.exhausted = append(m.exhausted, i)
		}
	}
	return m
}

// keepFound is what a reading of every partition that its author stopped gives: everything the partitions found,
// merged by date, partition and offset, up to the page that a reading holds, where the merge would give only
// what is sure. Each partition goes on after the messages kept.
func keepFound(reads []partRead) merged {
	m := merged{items: []messageOut{}, stopped: "stopped", positions: map[int32]int64{}}
	for _, p := range reads {
		m.items = append(m.items, p.items...)
	}
	slices.SortFunc(m.items, func(a, b messageOut) int {
		switch {
		case earlier(a, b):
			return -1
		case earlier(b, a):
			return 1
		}
		return 0
	})
	size := 0
	for i, it := range m.items {
		if i == maxMessages || (i > 0 && size+it.read > maxReadBytes) {
			m.items = m.items[:i]
			break
		}
		size += it.read
	}
	last := map[int32]int64{} // the first offset of each partition that was not kept
	kept := map[int32]int{}
	for _, it := range m.items {
		kept[it.Partition]++
	}
	for _, p := range reads {
		if kept[p.id] < len(p.items) {
			last[p.id] = p.items[kept[p.id]].Offset
		} else if p.next >= 0 {
			last[p.id] = p.next
		}
	}
	m.positions = last
	return m
}

// readAll reads the partitions by rounds, as far as the merge needs: it merges what is read, and while
// the merge waits for the messages of partitions that may hold more, it reads the next ones of those,
// a few at a time, and merges again. It ends when the merge has limit messages or 8 MiB, when every
// partition is read to its end, or when a budget (the messages judged, the time) leaves nothing more
// to read: what the merge gives is then what is sure.
//
// What it holds is bounded, whatever the number of partitions: a partition is read again only once all
// that it gave is taken by the merge, and a round reads at most 4*limit messages less those held (one at
// least for each partition read) and 2*8 MiB less those held (one message at least, the first is
// always kept). A partition holds therefore the messages that the merge took (limit in all, 8 MiB) and
// at most what its last round gave: at most 5*limit messages and 16 MiB in all, and one message of each
// partition that has one, at most the size that Kafka allows (1 MiB by default), not the limit of every
// partition. The messages judged are bounded by maxScanned for the whole reading, not for each
// partition.
func (h *handlers) readAll(ctx context.Context, c *Cluster, reads []partRead, sp *allSpec) merged {
	for {
		m := merge(reads, sp.limit, maxReadBytes)
		var need []int
		if m.waiting {
			for _, i := range m.exhausted {
				if reads[i].continues() {
					need = append(need, i)
				}
			}
		}
		if len(need) == 0 {
			return m
		}
		held, heldBytes := 0, 0
		for _, p := range reads {
			held += len(p.items)
			for _, it := range p.items {
				heldBytes += it.read
			}
		}
		chunk := roundChunk(sp.limit, held, len(need))
		ceiling := max(1, (2*maxReadBytes-heldBytes)/len(need))
		h.readRound(ctx, c, reads, need, sp, chunk, ceiling)
	}
}

// roundChunk is how many messages a round reads of each of n partitions, when held are already held.
func roundChunk(limit, held, n int) int {
	return min(limit, max(1, (4*limit-held)/n))
}

// startReads gives the state of each partition before the first round: where it starts, and the ones
// whose window is empty already, which are not read (a partition of which the cluster listed no offset
// is told lost). A start at or after the end of the log is an empty window; so is a start at the
// offset that the end date resolved to.
func startReads(ids []int32, cur allCursor, win window) []partRead {
	reads := make([]partRead, len(ids))
	for i, id := range ids {
		pr := partRead{id: id, next: -1, stopped: stopUnread}
		reads[i] = pr
		from, ok := cur.Next[id]
		if !ok {
			from, ok = win.from[id]
		}
		if err, lost := win.lost[id]; lost {
			pr.failure = err
		} else if !ok {
			pr.failure = errNoOffset
		} else if _, ok := win.end[id]; !ok && win.open != nil {
			pr.failure = errNoOffset
		}
		if pr.failure != nil {
			if errors.Is(pr.failure, context.DeadlineExceeded) {
				pr.failure, pr.stopped = nil, "time"
			}
			reads[i] = pr
			continue
		}
		pr.next = from
		end, haveEnd := win.end[id]
		switch u, bounded := win.until[id]; {
		case haveEnd && from >= end:
			pr.stopped = "end"
		case haveEnd && bounded && from >= u:
			pr.stopped = "until"
		}
		reads[i] = pr
	}
	return reads
}

// readRange is the first and the last offset that a reading gave of a partition.
type readRange struct {
	Partition int32 `json:"partition"`
	First     int64 `json:"first"`
	Last      int64 `json:"last"`
}

// rangesOf gives where a page read each partition that it has messages of, in the order of the
// partitions, and how many partitions there are.
func rangesOf(items []messageOut) (ranges []readRange, total int) {
	ranges = []readRange{}
	by := map[int32]*readRange{}
	for _, m := range items {
		r := by[m.Partition]
		if r == nil {
			by[m.Partition] = &readRange{m.Partition, m.Offset, m.Offset}
			continue
		}
		r.First, r.Last = min(r.First, m.Offset), max(r.Last, m.Offset)
	}
	for _, r := range by {
		ranges = append(ranges, *r)
	}
	slices.SortFunc(ranges, func(a, b readRange) int { return int(a.Partition) - int(b.Partition) })
	return ranges[:min(len(ranges), maxAuditedRanges)], len(ranges)
}

// messagesAll reads every partition of a topic between two dates, from the date from (or from where
// the cursor of the page before goes on), and gives the messages merged by date, partition and
// offset, under the bounds of the reading of a partition: the limit, the 8 MiB, and, for the whole
// reading, 200,000 messages judged and 5 s, which the partitions share (see readAll). The offsets
// that the window needs are listed once for all the partitions, and the partitions are read on a few
// connections kept from one to the next. A partition that
// cannot be read is told in partitions_failed and does not fail the reading, unless none can be (a
// 502). Offsets mean nothing across partitions: offset, until_offset and around are a 400.
// The partitions are read by readPage, so the masking, the RAW view and the filters are those of the
// reading of one. One entry of the audit trail, as for one partition, with the offsets read.
func (h *handlers) messagesAll(w http.ResponseWriter, r *http.Request, c *Cluster, topic string, subset []partitionRange) {
	q := r.URL.Query()
	if q.Has("bare") {
		h.s.Fail(w, r, api.BadRequest("bare needs a partition: the reading without the contents is the one of the jump over a message of a partition"))
		return
	}
	for _, name := range []string{"offset", "until_offset"} {
		if q.Get(name) != "" {
			h.s.Fail(w, r, api.BadRequest(name+" needs a partition: an offset means a message on one partition only"))
			return
		}
	}
	for _, name := range []string{"around", "before", "after"} {
		if q.Has(name) {
			h.s.Fail(w, r, api.BadRequest(name+" needs a partition: an offset means a message on one partition only"))
			return
		}
	}
	limit, err := api.IntParam(r, "limit", defaultMessages, 1, maxMessages)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	last, hasLast, err := lastParam(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var fromMS, untilMS int64
	if q.Get("from") != "" {
		from, err := h.s.TimeOrSpanParam(r, "from")
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		fromMS = from.UnixMilli()
	}
	if q.Get("until") != "" {
		until, err := h.s.TimeOrSpanParam(r, "until")
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		untilMS = until.UnixMilli()
	}
	cur := allCursor{Cluster: c.Cfg.ID, Topic: topic, From: fromMS, Until: untilMS}
	switch {
	case hasLast:
		for _, name := range []string{"from", "until", "cursor"} {
			if q.Has(name) {
				h.s.Fail(w, r, api.BadRequest("last is a start and an end: it goes with no "+name))
				return
			}
		}
	case q.Get("cursor") != "":
		if cur, err = decodeCursor(q.Get("cursor"), c.Cfg.ID, topic); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		// The window of the cursor stands: what the request says of it must be the same.
		if (q.Get("from") != "" && fromMS != cur.From) || untilMS != cur.Until {
			h.s.Fail(w, r, errCursor("was given for another window: from and until are those of the first page"))
			return
		}
	case q.Get("from") != "":
	default:
		h.s.Fail(w, r, api.BadRequest("from is required without a partition: every partition is read from a date"))
		return
	}
	if !hasLast && q.Get("until") != "" && untilMS <= cur.From {
		h.s.Fail(w, r, api.BadRequest("until must be after from"))
		return
	}
	want, err := readFilters(q)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	gone := h.reg.MaskingWatch() // before the masking of the reading (see remember)
	if h.refuseForcedValue(w, r, want, h.maskView(r, topic), topic) {
		return
	}
	topo := c.coll.Latest().Topology
	if topo == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	tp := topo.Topic(topic)
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	if len(tp.Partitions) == 0 && tp.Err != "" {
		// No partition is known: an empty page would say that the window was read to its end.
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "cluster_unreachable", "the topic could not be described: "+tp.Err))
		return
	}
	ids := make([]int32, len(tp.Partitions))
	for i := range tp.Partitions {
		ids[i] = tp.Partitions[i].ID
	}
	slices.Sort(ids)
	parts := ""
	if subset != nil {
		var ok bool
		if ids, ok = idsInRanges(subset, ids); !ok {
			h.s.Fail(w, r, api.NotFound("unknown partition"))
			return
		}
		parts = partitionList(ids)
	}
	if q.Get("cursor") != "" && cur.Parts != parts {
		h.s.Fail(w, r, errCursor("was given for other partitions: partition is that of the first page"))
		return
	}
	cur.Parts = parts
	if hasLast && len(ids) > maxLastPartitions {
		h.s.Fail(w, r, api.Error(http.StatusBadRequest, "too_many_partitions", "the last offsets are read on "+strconv.Itoa(maxLastPartitions)+" partitions at most, "+strconv.Itoa(len(ids))+" were asked: choose fewer"))
		return
	}

	mv := h.maskView(r, topic)
	ctx, cancel := context.WithTimeout(r.Context(), scanBudget)
	defer cancel()
	ctx, run, end, ok := h.watch(w, r, c, topic, ctx)
	if !ok {
		return
	}
	defer end()
	var win window
	var info *lastInfo
	if hasLast {
		win, info, err = lastAllWindow(ctx, c, topic, ids, last)
	} else {
		win, err = resolveAll(ctx, c, topic, ids, cur)
	}
	if err != nil {
		if stoppedByAuthor(ctx) { // stopped before it began: nothing found
			api.WriteJSON(w, http.StatusOK, allPage{Items: []messageOut{}, Stopped: "stopped", PartitionsFailed: []partitionFailure{}, Incomplete: ids})
			return
		}
		if r.Context().Err() == nil {
			h.s.Fail(w, r, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error()))
		}
		return
	}
	if hasLast {
		limit = maxMessages // the window is what N offsets hold: it is read whole, and cut to the N most recent below
	}
	sp := &allSpec{topic: topic, untilM: cur.Until, want: want, mv: mv, limit: limit, shared: &atomic.Int64{}, win: win, run: run}
	sp.shared.Store(maxScanned)
	if hasLast {
		sp.keep = newNewestKeeper(maxReadBytes, earlier)
	}
	if win.open != nil {
		sp.pool = newReaderPool(win.open)
		defer sp.pool.close()
	}
	reads := startReads(ids, cur, win)
	if run != nil {
		for _, pr := range reads {
			todo := int64(-1)
			if e, ok := win.end[pr.id]; ok && pr.next >= 0 {
				if u, bounded := win.until[pr.id]; bounded {
					e = min(e, u)
				}
				todo = max(0, e-pr.next)
			}
			run.part(pr.id).todo.Store(todo)
			if pr.finished() || pr.failure != nil {
				run.part(pr.id).done.Store(true)
			}
		}
	}
	m := h.readAll(ctx, c, reads, sp)
	if stoppedByAuthor(ctx) {
		m = keepFound(reads)
	}
	if hasLast {
		// What the partitions kept is held by the keeper: the newest of the window under 8 MiB, which a page
		// that stops on its bytes would give the oldest of.
		var dropped int
		m.items, dropped = sp.keep.found()
		m.stopped = cutByCeiling(m.stopped, dropped)
	}
	if r.Context().Err() != nil {
		return // the client left
	}

	failed := []partitionFailure{}
	scanned, scannedBytes, notJSON := 0, 0, 0
	stats := newReadStats(mv)
	stats.internal = offsetstream.InternalTopic(topic)
	read := 0
	var incomplete []int32
	for _, p := range reads {
		stats.merge(p.stats)
		scanned, scannedBytes, notJSON = scanned+p.scanned, scannedBytes+p.scannedBytes, notJSON+p.notJSON
		if p.failure != nil {
			failed = append(failed, partitionFailure{p.id, p.failure.Error()})
		} else if p.finished() || p.scanned > 0 {
			read++
		} else {
			incomplete = append(incomplete, p.id)
		}
	}
	if len(ids) > 0 && len(failed) == len(ids) {
		// Nothing could be read, the cluster included: the answer of a reading of one partition.
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "cluster_unreachable", failed[0].Error))
		return
	}
	items, stopped := m.items, m.stopped
	if hasLast {
		// The newest N: the window holds N offsets, or one per partition when there are more partitions than N.
		items = items[max(0, len(items)-last):]
		for _, p := range reads {
			if p.stopped == "time" || p.stopped == "stopped" || p.stopped == stopUnread {
				info.Unread++
			}
		}
	}

	details := h.readDetails(q, cur.From, nil, want, mv)
	details["partitions"], details["cursor"] = cmp.Or(parts, "all"), q.Get("cursor") != ""
	if hasLast {
		details["last"], details["last_offsets"] = last, info.Offsets
	}
	if untilMS > 0 {
		details["until"] = q.Get("until")
	}
	details["read"], details["scanned"], details["stopped"] = len(items), scanned, stopped
	details["partitions_read"], details["partitions_failed"] = read, failed
	details["offsets"], details["offsets_partitions"] = rangesOf(items)
	var nj *int // told only with a filter on the fields, where 0 is an answer
	if want.countsNotJSON() {
		details["not_json"] = notJSON
		nj = &notJSON
	}
	h.s.Audit(r, "messages.read", c.Cfg.ID+"/"+topic+"/all", details)

	cols, cut := columnsOf(items)
	structure := structureOf(items)
	h.remember(r, c, topic, gone, structure, len(items))
	page := allPage{Items: items, Structure: structure, Scanned: scanned, ScannedBytes: scannedBytes, Stopped: stopped, NotJSON: nj, RawMasked: !rawShown(mv),
		Columns: cols, ColumnsCut: cut, PartitionsRead: read, PartitionsFailed: failed, Incomplete: incomplete}
	page.Last = info
	page.ReadAt, page.Stats = h.s.Now().UnixMilli(), stats.out()
	page.ScannedFirst, page.ScannedLast = stats.dates()
	page.ReadBy = readBy(r, c, topic, items)
	if !hasLast && (len(failed) > 0 || (stopped != "end" && stopped != "until")) {
		// A partition that goes on from where the date puts it needs no place in the cursor: the cursor
		// stays small for a topic of a thousand partitions.
		next := m.positions
		for id, off := range next {
			if _, had := cur.Next[id]; !had && win.from[id] == off {
				delete(next, id)
			}
		}
		page.Cursor = allCursor{Cluster: cur.Cluster, Topic: cur.Topic, From: cur.From, Until: cur.Until, Parts: cur.Parts, Next: next}.encode()
	}
	api.WriteJSON(w, http.StatusOK, page)
}
