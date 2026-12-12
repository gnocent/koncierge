package series

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/bits"
)

// Binary format, version 1:
//
//	magic   "KSB"             3 bytes
//	version 1                 1 byte
//	start   varint (zigzag)   Unix seconds of slot 0
//	step    uvarint           seconds per slot, > 0
//	n       uvarint           number of slots, <= MaxSlots
//	bitmap  ceil(n/8) bytes   bit i (LSB first) set when slot i holds a measure
//	values  one varint (zigzag) per set bit, in slot order: the difference
//	        with the previous present value, the first with 0
//
// Differences wrap modulo 2^64, so any int64 but Missing round-trips.
const (
	magic   = "KSB"
	version = 1

	// MaxSlots bounds the slot count of a block (an hour at 15 s is 240, a
	// day at 15 s is 5760). Decode rejects larger counts before allocating.
	MaxSlots = 1 << 16

	headerMin = len(magic) + 1 + 1 + 1 + 1
	headerMax = len(magic) + 1 + binary.MaxVarintLen64 + binary.MaxVarintLen32 + binary.MaxVarintLen32
)

var (
	// ErrCorrupt is wrapped by every Decode error due to malformed data.
	ErrCorrupt = errors.New("series: corrupt block")
	// ErrVersion is wrapped by Decode when the block version is not supported.
	ErrVersion = errors.New("series: unsupported block version")
)

// Encode serialises vals, where vals[i] is the measure at start+i*step or
// Missing. It panics when step is not positive or len(vals) exceeds
// MaxSlots.
func Encode(start int64, step int32, vals []int64) []byte {
	if step <= 0 {
		panic("series: Encode: step must be positive")
	}
	if len(vals) > MaxSlots {
		panic(fmt.Sprintf("series: Encode: %d slots exceed MaxSlots", len(vals)))
	}
	n := len(vals)
	bl := (n + 7) / 8
	size := headerLen(start, step, n) + bl
	var prev int64
	for _, v := range vals {
		if v != Missing {
			size += varintLen(v - prev)
			prev = v
		}
	}
	out := make([]byte, size)
	off := putHeader(out, start, step, n)
	bitmap := out[off : off+bl]
	off += bl
	prev = 0
	for i, v := range vals {
		if v == Missing {
			continue
		}
		bitmap[i>>3] |= 1 << (uint(i) & 7)
		off += binary.PutVarint(out[off:], v-prev)
		prev = v
	}
	return out
}

// Decode parses a block produced by Encode. It never panics: a truncated or
// malformed input yields an error wrapping ErrCorrupt (or ErrVersion).
func Decode(b []byte) (Block, error) { return DecodeInto(b, nil) }

// DecodeInto is Decode with the slots in vals when it has room for them: a
// reader of millions of blocks, each used once, allocates them once.
func DecodeInto(b []byte, vals []int64) (Block, error) {
	if len(b) < headerMin {
		return Block{}, fmt.Errorf("%w: %d bytes, header needs at least %d", ErrCorrupt, len(b), headerMin)
	}
	if string(b[:len(magic)]) != magic {
		return Block{}, fmt.Errorf("%w: bad magic %q", ErrCorrupt, b[:len(magic)])
	}
	if b[len(magic)] != version {
		return Block{}, fmt.Errorf("%w: %d (want %d)", ErrVersion, b[len(magic)], version)
	}
	off := len(magic) + 1
	start, k := binary.Varint(b[off:])
	if k <= 0 {
		return Block{}, fmt.Errorf("%w: bad start", ErrCorrupt)
	}
	off += k
	step, k := binary.Uvarint(b[off:])
	if k <= 0 || step == 0 || step > math.MaxInt32 {
		return Block{}, fmt.Errorf("%w: bad step %d", ErrCorrupt, step)
	}
	off += k
	n, k := binary.Uvarint(b[off:])
	if k <= 0 || n > MaxSlots {
		return Block{}, fmt.Errorf("%w: bad slot count %d", ErrCorrupt, n)
	}
	off += k
	if start > math.MaxInt64-int64(n)*int64(step) {
		return Block{}, fmt.Errorf("%w: start %d out of range", ErrCorrupt, start)
	}
	bl := (int(n) + 7) / 8
	if len(b)-off < bl {
		return Block{}, fmt.Errorf("%w: truncated bitmap", ErrCorrupt)
	}
	bitmap := b[off : off+bl]
	off += bl
	if n%8 != 0 && bitmap[bl-1]>>(n%8) != 0 {
		return Block{}, fmt.Errorf("%w: bitmap padding not zero", ErrCorrupt)
	}
	if vals == nil || uint64(cap(vals)) < n {
		vals = make([]int64, n)
	}
	vals = vals[:n]
	var prev int64
	for i := range vals {
		if bitmap[i>>3]&(1<<(uint(i)&7)) == 0 {
			vals[i] = Missing
			continue
		}
		// Inlined binary.Varint (the loop is the hot path of Decode).
		var u uint64
		var shift uint
		for {
			if off == len(b) {
				return Block{}, fmt.Errorf("%w: truncated value at slot %d", ErrCorrupt, i)
			}
			c := b[off]
			off++
			if c < 0x80 {
				if shift == 63 && c > 1 {
					return Block{}, fmt.Errorf("%w: value overflow at slot %d", ErrCorrupt, i)
				}
				u |= uint64(c) << shift
				break
			}
			u |= uint64(c&0x7f) << shift
			shift += 7
			if shift > 63 {
				return Block{}, fmt.Errorf("%w: value overflow at slot %d", ErrCorrupt, i)
			}
		}
		prev += int64(u>>1) ^ -int64(u&1)
		if prev == Missing {
			return Block{}, fmt.Errorf("%w: reserved value at slot %d", ErrCorrupt, i)
		}
		vals[i] = prev
	}
	if off != len(b) {
		return Block{}, fmt.Errorf("%w: %d trailing bytes", ErrCorrupt, len(b)-off)
	}
	return Block{Start: start, Step: int32(step), Vals: vals}, nil
}

func headerLen(start int64, step int32, n int) int {
	return len(magic) + 1 + varintLen(start) + uvarintLen(uint64(step)) + uvarintLen(uint64(n))
}

// putHeader writes the header into dst, which must hold at least
// headerLen(start, step, n) bytes, and returns the bytes written.
func putHeader(dst []byte, start int64, step int32, n int) int {
	off := copy(dst, magic)
	dst[off] = version
	off++
	off += binary.PutVarint(dst[off:], start)
	off += binary.PutUvarint(dst[off:], uint64(step))
	off += binary.PutUvarint(dst[off:], uint64(n))
	return off
}

// varintLen returns the encoded size of v as a zigzag varint.
func varintLen(v int64) int { return uvarintLen(uint64(v<<1) ^ uint64(v>>63)) }

// uvarintLen returns the encoded size of u as a uvarint.
func uvarintLen(u uint64) int { return (bits.Len64(u|1) + 6) / 7 }
