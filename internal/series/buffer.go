package series

import (
	"encoding/binary"
	"fmt"
	"strings"
	"sync"
	"unsafe"
)

// maxFinished bounds, in bytes of blocks, what a buffer keeps for a later write.
const maxFinished = 64 << 20

// Keyed is an encoded block of one key, ready for storage.
type Keyed struct {
	Key   string
	Data  []byte // as produced by Encode
	Start int64  // Unix seconds of the slice
}

// Buffer holds the block in progress of many keys, one slice per key, with
// each block already encoded incrementally (presence bitmap plus appended
// value deltas), so that 100 000 keys of 240 measures cost a few bytes per
// measure rather than a full []int64 each.
//
// Measures must arrive in time order per key: a measure older than the last
// one is ignored, a measure in the same slot replaces it (see AddHighest), and a measure past
// the key's slice closes that slice (its block moves to Finished) and opens
// the next one.
//
// A Buffer is not safe for concurrent use: the collector drives it from one
// goroutine, persisting Dirty blocks every minute and Finished blocks after
// each cycle.
type Buffer struct {
	step      int32
	span      int64
	slots     int32
	bitmapLen int
	entries   map[string]*entry
	finished  []Keyed
	writing   []Keyed // taken with Finished and being written: still readable, see Hold
	// pending is writing then finished by key, for Pending: built by the first reader after a change
	// (readers come together, under a read lock: pendingMu), dropped by whatever changes the lists.
	pending   map[string][]Keyed
	pendingMu sync.Mutex
	// kept is, by key, the blocks that were written and that Keep leaves readable for a while longer (Kept).
	kept map[string][]Keyed
}

// entry is the block in progress of one key: buf holds the presence bitmap
// (bitmapLen bytes) followed by the zigzag varint deltas of the present
// slots, exactly as Encode would lay them out after the header.
type entry struct {
	start   int64
	buf     []byte
	last    int64 // value of slot lastIdx, 0 before the first measure
	prev    int64 // value preceding last, 0 before the second measure
	lastOff int32 // offset in buf of the delta of slot lastIdx
	lastIdx int32 // index of the last present slot, -1 when none
	dirty   bool
}

// NewBuffer returns a buffer of slices of span seconds (3600 for hourly
// detail, 86400 for daily aggregates) with one slot per step seconds. It
// panics unless 0 < step, span is a multiple of step and span/step does not
// exceed MaxSlots.
func NewBuffer(step int32, span int64) *Buffer {
	if step <= 0 || span <= 0 || span%int64(step) != 0 || span/int64(step) > MaxSlots {
		panic(fmt.Sprintf("series: NewBuffer: invalid step %d for span %d", step, span))
	}
	slots := int32(span / int64(step))
	return &Buffer{
		step:      step,
		span:      span,
		slots:     slots,
		bitmapLen: (int(slots) + 7) / 8,
		entries:   make(map[string]*entry),
	}
}

// Add records v for key at Unix second t and reports whether it was kept. It
// returns false when t is older than the key's last slot, or when v is the
// reserved Missing value.
func (b *Buffer) Add(key string, t, v int64) bool {
	if v == Missing {
		return false
	}
	e := b.entries[key]
	switch {
	case e == nil:
		e = &entry{buf: make([]byte, b.bitmapLen, b.bitmapLen+int(b.slots))}
		b.reset(e, SpanStart(t, b.span))
		b.entries[key] = e
	case t < e.start:
		return false
	case t >= e.start+b.span:
		b.close(key, e)
		b.reset(e, SpanStart(t, b.span))
	}
	idx := int32((t - e.start) / int64(b.step))
	switch {
	case idx < e.lastIdx:
		return false
	case idx == e.lastIdx:
		e.buf = binary.AppendVarint(e.buf[:e.lastOff], v-e.prev)
		e.last = v
	default:
		e.buf[idx>>3] |= 1 << (uint(idx) & 7)
		e.lastOff = int32(len(e.buf))
		e.buf = binary.AppendVarint(e.buf, v-e.last)
		e.prev, e.last = e.last, v
		e.lastIdx = idx
	}
	e.dirty = true
	return true
}

// AddHighest is Add for a series whose slot keeps the highest measure it was given and not the last: a lower
// one of the same slot changes nothing.
func (b *Buffer) AddHighest(key string, t, v int64) bool {
	if e := b.entries[key]; e != nil && e.lastIdx >= 0 && t >= e.start && t < e.start+b.span && int32((t-e.start)/int64(b.step)) == e.lastIdx && v <= e.last {
		return false
	}
	return b.Add(key, t, v)
}

// Step returns the step of the buffer, in seconds.
func (b *Buffer) Step() int32 { return b.step }

// Span returns the length of a slice of the buffer, in seconds.
func (b *Buffer) Span() int64 { return b.span }

// Last returns the most recent measure of key and its timestamp.
func (b *Buffer) Last(key string) (t, v int64, ok bool) {
	e := b.entries[key]
	if e == nil || e.lastIdx < 0 {
		return 0, 0, false
	}
	return e.start + int64(e.lastIdx)*int64(b.step), e.last, true
}

// EachSince calls f for each measure of the block in progress of key dated from or later, oldest first, and says
// where that block starts. ok is false when key has no block in progress. It decodes nothing it does not give: a
// reader of the last minutes of a hundred thousand keys pays a few varints for each.
func (b *Buffer) EachSince(key string, from int64, f func(t, v int64)) (start int64, ok bool) {
	e := b.entries[key]
	if e == nil || e.lastIdx < 0 {
		return 0, false
	}
	deltas := e.buf[b.bitmapLen:]
	var v int64
	for idx := int32(0); idx <= e.lastIdx; idx++ {
		if e.buf[idx>>3]&(1<<(uint(idx)&7)) == 0 {
			continue
		}
		d, n := binary.Varint(deltas)
		deltas = deltas[n:]
		v += d
		if t := e.start + int64(idx)*int64(b.step); t >= from {
			f(t, v)
		}
	}
	return e.start, true
}

// Finished returns the blocks of the slices closed since the previous call
// and forgets them; the caller persists them.
func (b *Buffer) Finished() []Keyed {
	out := b.finished
	b.finished = nil
	b.pending = nil
	return out
}

// Hold keeps readable the blocks that the caller took with Finished and now writes: between the
// two, a block is neither among the finished ones nor in the store. Release ends it, once the
// write is over (before Restore when it failed).
func (b *Buffer) Hold(blocks []Keyed) {
	b.writing = append(b.writing, blocks...)
	b.pending = nil
}

// Release forgets the blocks kept by Hold.
func (b *Buffer) Release() {
	b.writing = nil
	b.pending = nil
}

// Unhold forgets, among the blocks kept by Hold, those of blocks (by key and start) and leaves the others: a
// release that waited for a reader must not drop what a later write holds.
func (b *Buffer) Unhold(blocks []Keyed) {
	type id struct {
		key   string
		start int64
	}
	gone := make(map[id]bool, len(blocks))
	for _, k := range blocks {
		gone[id{k.Key, k.Start}] = true
	}
	kept := b.writing[:0:0]
	for _, k := range b.writing {
		if !gone[id{k.Key, k.Start}] {
			kept = append(kept, k)
		}
	}
	b.writing = kept
	b.pending = nil
}

// Keep leaves readable, by Kept, the blocks that have just been written and released, until Forget lets them go: the
// data is shared with the caller, not copied. For a reader of the last minutes of a key, which the end of a slice
// cuts in two while the new slice holds a few measures only.
func (b *Buffer) Keep(blocks []Keyed) {
	if len(blocks) == 0 {
		return
	}
	if b.kept == nil {
		b.kept = make(map[string][]Keyed, len(blocks))
	}
	for _, k := range blocks {
		b.kept[k.Key] = append(b.kept[k.Key], k)
	}
}

// Forget lets go of the blocks kept by Keep whose slice ended at or before the Unix second before.
func (b *Buffer) Forget(before int64) {
	for key, list := range b.kept {
		n := 0
		for _, k := range list {
			if k.Start+b.span > before {
				list[n] = k
				n++
			}
		}
		clear(list[n:])
		if n == 0 {
			delete(b.kept, key)
		} else {
			b.kept[key] = list[:n]
		}
	}
}

// Kept decodes the blocks kept by Keep for key, oldest first.
func (b *Buffer) Kept(key string) []Block {
	var out []Block
	for _, k := range b.kept[key] {
		blk, err := Decode(k.Data)
		if err != nil {
			panic("series: Buffer: " + err.Error())
		}
		out = append(out, blk)
	}
	return out
}

// Pending decodes the blocks of the slices that are closed and that the caller has not stored yet (see
// Finished and Hold), for the keys asked, oldest first. A reader of the measures of a key sees them in the
// block it gets from Get only once the slice is the buffer's current one: just after a slice closes
// (midnight, for the slices of a day) its block waits here until it is stored.
func (b *Buffer) Pending(keys []string) map[string][]Block {
	if len(keys) == 0 || len(b.finished)+len(b.writing) == 0 {
		return nil
	}
	b.pendingMu.Lock()
	if b.pending == nil {
		b.pending = make(map[string][]Keyed, len(b.writing)+len(b.finished))
		for _, list := range [][]Keyed{b.writing, b.finished} {
			for _, k := range list {
				b.pending[k.Key] = append(b.pending[k.Key], k)
			}
		}
	}
	pending := b.pending
	b.pendingMu.Unlock()
	var out map[string][]Block
	for _, key := range keys {
		if _, again := out[key]; again {
			continue
		}
		for _, k := range pending[key] {
			blk, err := Decode(k.Data)
			if err != nil {
				panic("series: Buffer: " + err.Error())
			}
			if out == nil {
				out = map[string][]Block{}
			}
			out[key] = append(out[key], blk)
		}
	}
	return out
}

// PendingBlock is a block waiting to be stored, with its key.
type PendingBlock struct {
	Key string
	Block
}

// PendingUnder is Pending for the keys that start with prefix, in the order the blocks closed. It
// tests the key before it decodes the block: at a change of hour every key of the cluster closes
// at once, and a reader of one topic does not pay for the others.
func (b *Buffer) PendingUnder(prefix string) []PendingBlock {
	var out []PendingBlock
	b.eachPending(func(k string) bool { return strings.HasPrefix(k, prefix) }, func(k string, blk Block) {
		out = append(out, PendingBlock{k, blk})
	})
	return out
}

// eachPending decodes, oldest first, the blocks being written then the finished ones whose key is wanted.
func (b *Buffer) eachPending(wanted func(key string) bool, f func(key string, blk Block)) {
	for _, list := range [][]Keyed{b.writing, b.finished} {
		for _, k := range list {
			if !wanted(k.Key) {
				continue
			}
			blk, err := Decode(k.Data)
			if err != nil {
				panic("series: Buffer: " + err.Error())
			}
			f(k.Key, blk)
		}
	}
}

// Restore takes back the blocks of a write that failed: a block in progress is
// dirty again, a closed one waits among the finished ones, unless its slice
// closed since with newer data. Past maxFinished bytes the oldest go, so that a
// long storage failure is not a growing memory; it returns how many.
func (b *Buffer) Restore(blocks []Keyed) int {
	type slice struct {
		key   string
		start int64
	}
	closed := make(map[slice]bool, len(b.finished))
	for _, f := range b.finished {
		closed[slice{f.Key, f.Start}] = true
	}
	var back []Keyed
	for _, k := range blocks {
		if e := b.entries[k.Key]; e != nil && e.start == k.Start {
			e.dirty = true
		} else if !closed[slice{k.Key, k.Start}] {
			back = append(back, k)
		}
	}
	b.finished = append(back, b.finished...)
	b.pending = nil
	size, keep := 0, len(b.finished)
	for keep > 0 {
		if size += len(b.finished[keep-1].Data); size > maxFinished {
			break
		}
		keep--
	}
	dropped := keep
	clear(b.finished[:keep]) // the dropped blocks are not held by the backing array
	b.finished = b.finished[keep:]
	return dropped
}

// Sweep forgets the keys whose block in progress is not dirty and began before the Unix second before: a key
// that stays silent past a slice is not kept for ever (a cluster that loses its partitions would keep their
// entries). A key that comes back starts from a new entry. Blocks already closed (finished, writing) are
// independent of the entries and stay. It returns how many keys went.
func (b *Buffer) Sweep(before int64) int {
	n := 0
	for k, e := range b.entries {
		if !e.dirty && e.start < before {
			delete(b.entries, k)
			n++
		}
	}
	return n
}

// Dirty returns the blocks in progress modified since the previous call,
// encoded at their current state, and marks them clean. The order is
// unspecified.
func (b *Buffer) Dirty() []Keyed {
	n := 0
	for _, e := range b.entries {
		if e.dirty {
			n++
		}
	}
	out := make([]Keyed, 0, n)
	for k, e := range b.entries {
		if e.dirty {
			out = append(out, Keyed{Key: k, Data: b.encode(e), Start: e.start})
			e.dirty = false
		}
	}
	return out
}

// Get decodes the block in progress of key.
func (b *Buffer) Get(key string) (Block, bool) {
	e := b.entries[key]
	if e == nil {
		return Block{}, false
	}
	blk, err := Decode(b.encode(e))
	if err != nil {
		panic("series: Buffer: " + err.Error())
	}
	return blk, true
}

// Keys returns the buffered keys in unspecified order.
func (b *Buffer) Keys() []string {
	keys := make([]string, 0, len(b.entries))
	for k := range b.entries {
		keys = append(keys, k)
	}
	return keys
}

// Len returns the number of buffered keys.
func (b *Buffer) Len() int { return len(b.entries) }

// Bytes returns the approximate memory held by the buffer: entries, their
// encoded data, keys and map slots; finished blocks not yet collected.
func (b *Buffer) Bytes() int {
	const mapSlot = 40 // string key, pointer value and control byte at ~7/8 load
	n := len(b.entries) * (int(unsafe.Sizeof(entry{})) + mapSlot)
	for k, e := range b.entries {
		n += len(k) + cap(e.buf)
	}
	for _, f := range b.finished {
		n += len(f.Key) + cap(f.Data) + int(unsafe.Sizeof(f))
	}
	for key, list := range b.kept {
		n += mapSlot + len(key)
		for _, k := range list {
			n += len(k.Key) + cap(k.Data) + int(unsafe.Sizeof(k))
		}
	}
	return n
}

// close moves the block in progress of e to the finished list.
func (b *Buffer) close(key string, e *entry) {
	if e.lastIdx < 0 {
		return
	}
	b.finished = append(b.finished, Keyed{Key: key, Data: b.encode(e), Start: e.start})
	b.pending = nil
}

// encode returns the block in progress of e in the Encode format, sized to
// the last present slot.
func (b *Buffer) encode(e *entry) []byte {
	n := int(e.lastIdx) + 1
	bl := (n + 7) / 8
	deltas := e.buf[b.bitmapLen:]
	out := make([]byte, headerLen(e.start, b.step, n)+bl+len(deltas))
	off := putHeader(out, e.start, b.step, n)
	off += copy(out[off:], e.buf[:bl])
	copy(out[off:], deltas)
	return out
}

// reset opens a new slice of e at start, keeping buf's allocation.
func (b *Buffer) reset(e *entry, start int64) {
	e.buf = e.buf[:b.bitmapLen]
	clear(e.buf)
	e.start = start
	e.last, e.prev = 0, 0
	e.lastOff, e.lastIdx = 0, -1
	e.dirty = false
}
