package clusters

import (
	"encoding/binary"
	"math/bits"
	"slices"

	"koncierge/internal/registry/decode"
	"koncierge/internal/source"
)

// What a reading says of everything it went through, not only of the messages it kept: the sizes of the messages (as Kafka gave
// them, decompressed), the schemas that their headers name, and the dates of the first and of the last of them. A count for each
// message judged, so that the cost is a few additions: nothing of a message is kept.

const (
	// sizeSubBins is the bins that each power of two of the sketch of sizes is cut in: the median and the 99th percentile are
	// told to about 1/16 of themselves.
	sizeSubBins = 8
	// sizeMaxExp bounds the sketch: a message of 2^40 bytes or more counts in its last bin.
	sizeMaxExp = 40
	sizeBins   = 1 + (sizeMaxExp+1)*sizeSubBins
	// maxSchemaIDs bounds the identifiers of schema that a reading tells apart: the others are counted together.
	maxSchemaIDs = 200
)

// sizeEdges are the upper bounds (excluded) of the slices of the histogram of sizes, in bytes: below 1 KiB, 1 to 2, 2 to 4, 4 to 16,
// 16 to 64, 64 to 256, 256 and more. They are powers of two, so that the sketch gives each slice exactly.
var sizeEdges = []int{1 << 10, 2 << 10, 4 << 10, 16 << 10, 64 << 10, 256 << 10}

// readStats is what a reading counts, message by message.
type readStats struct {
	count int
	total int64
	max   int
	bins  [sizeBins]uint32

	// schemas counts the identifiers named by the header of the value (the bytes as Kafka gave them); none counts the values with
	// no header of the registry (null values included); other the messages whose identifier came after maxSchemaIDs others.
	schemas map[int]int
	// internal says that the topic is an internal topic of Kafka: its records begin with a version, not with the header of the registry.
	internal bool
	none     int
	other    int
	// schemasMasked says that a rule of the masking aims at the value for this caller: nothing is counted of its schemas.
	schemasMasked bool

	first, last int64
	dated       bool
}

func newReadStats(mv *maskView) *readStats {
	return &readStats{schemas: map[int]int{}, schemasMasked: mv != nil && mv.value}
}

// sizeBin is the bin of the sketch of a size.
func sizeBin(size int) int {
	if size <= 0 {
		return 0
	}
	e := bits.Len64(uint64(size)) - 1
	if e > sizeMaxExp {
		return sizeBins - 1
	}
	var sub int
	if e < 3 {
		sub = ((size - 1<<e) << 3) >> e
	} else {
		sub = (size >> (e - 3)) & 7
	}
	return 1 + e*sizeSubBins + sub
}

// binLow is the smallest size of a bin.
func binLow(bin int) int {
	if bin <= 0 {
		return 0
	}
	e, sub := (bin-1)/sizeSubBins, (bin-1)%sizeSubBins
	return 1<<e + (sub<<e)/8
}

// binHigh is the greatest size of a bin: just under the smallest of the next one (the bins below 8 bytes that no size falls
// in have the low of their neighbour), and top for the last.
func binHigh(bin, top int) int {
	lo := binLow(bin)
	for j := bin + 1; j < sizeBins; j++ {
		if next := binLow(j); next > lo {
			return next - 1
		}
	}
	return max(lo, top)
}

// add counts one message judged.
func (s *readStats) add(rec source.Record, size int) {
	s.count++
	s.total += int64(size)
	s.max = max(s.max, size)
	s.bins[sizeBin(size)]++
	if !s.schemasMasked {
		switch id, ok := schemaIDOf(rec.Value); {
		case !ok || s.internal:
			s.none++
		case s.has(id):
			s.schemas[id]++
		default:
			s.other++
		}
	}
	if rec.Timestamp > 0 {
		if !s.dated {
			s.first, s.last, s.dated = rec.Timestamp, rec.Timestamp, true
		} else {
			s.first, s.last = min(s.first, rec.Timestamp), max(s.last, rec.Timestamp)
		}
	}
}

// has says whether the identifier is counted apart: it is, or there is room for it.
func (s *readStats) has(id int) bool {
	if _, ok := s.schemas[id]; ok || len(s.schemas) < maxSchemaIDs {
		return true
	}
	return false
}

// schemaIDOf is the identifier that the header of the wire format of the registry names, as Kafka gave the bytes.
func schemaIDOf(value []byte) (int, bool) {
	if !decode.HasHeader(value) {
		return 0, false
	}
	return int(binary.BigEndian.Uint32(value[1:5])), true
}

// merge adds what another reading counted (a partition's) to this one.
func (s *readStats) merge(o *readStats) {
	if o == nil || o.count == 0 && !o.dated {
		return
	}
	s.count += o.count
	s.total += o.total
	s.max = max(s.max, o.max)
	for i, n := range o.bins {
		s.bins[i] += n
	}
	for id, n := range o.schemas {
		if s.has(id) {
			s.schemas[id] += n
		} else {
			s.other += n
		}
	}
	s.none += o.none
	s.other += o.other
	if o.dated {
		if !s.dated {
			s.first, s.last, s.dated = o.first, o.last, true
		} else {
			s.first, s.last = min(s.first, o.first), max(s.last, o.last)
		}
	}
}

// quantile is the size under which a share q of the messages stand, to the bin it falls in (its middle), never above the greatest.
func (s *readStats) quantile(q float64) int {
	if s.count == 0 {
		return 0
	}
	want := uint64(float64(s.count)*q + 0.999999)
	want = max(want, 1)
	var seen uint64
	for i, n := range s.bins {
		seen += uint64(n)
		if seen >= want {
			lo, hi := binLow(i), binHigh(i, s.max)
			return min(s.max, (lo+hi)/2)
		}
	}
	return s.max
}

// sizeStatsOut is the sizes of what a reading went through. Count, Total, Max, Mean and Buckets are exact; Median and P99 are
// told to the bin of a sketch (about 6 %): the screen writes them "≈".
type sizeStatsOut struct {
	Count  int   `json:"count"`
	Total  int64 `json:"total"`
	Max    int   `json:"max"`
	Mean   int   `json:"mean"`
	Median int   `json:"median"`
	P99    int   `json:"p99"`
	// Buckets are the messages of each slice of sizeEdges, one more than the edges.
	Buckets []int `json:"buckets"`
	// Edges are the bounds of the slices, in bytes.
	Edges []int `json:"edges"`
}

// schemaCount is how many messages name an identifier of schema.
type schemaCount struct {
	ID    int `json:"id"`
	Count int `json:"count"`
}

// schemaCountsOut is the schemas that the headers of the messages went over: the identifiers (the most frequent first), the
// messages with none, the ones with an identifier that came after the first maxSchemaIDs. Left out when the masking aims at the value.
type schemaCountsOut struct {
	IDs   []schemaCount `json:"ids"`
	None  int           `json:"none"`
	Other int           `json:"other,omitempty"`
}

// readStatsOut is the account of a reading: the page carries it next to the messages it keeps.
type readStatsOut struct {
	Sizes sizeStatsOut `json:"sizes"`
	// Schemas is left out when a rule of the masking aims at the value (see SchemasMasked).
	Schemas *schemaCountsOut `json:"schemas,omitempty"`
	// SchemasMasked says why there is no count of the schemas.
	SchemasMasked bool `json:"schemas_masked,omitempty"`
}

// out is the account of the reading, nil when it judged nothing.
func (s *readStats) out() *readStatsOut {
	if s == nil || s.count == 0 {
		return nil
	}
	buckets := make([]int, len(sizeEdges)+1)
	for i, n := range s.bins {
		low := binLow(i)
		at := 0
		for at < len(sizeEdges) && low >= sizeEdges[at] {
			at++
		}
		buckets[at] += int(n)
	}
	out := &readStatsOut{Sizes: sizeStatsOut{
		Count: s.count, Total: s.total, Max: s.max, Mean: int(s.total / int64(s.count)),
		Median: s.quantile(0.5), P99: s.quantile(0.99), Buckets: buckets, Edges: slices.Clone(sizeEdges),
	}, SchemasMasked: s.schemasMasked}
	if !s.schemasMasked {
		ids := make([]schemaCount, 0, len(s.schemas))
		for id, n := range s.schemas {
			ids = append(ids, schemaCount{id, n})
		}
		slices.SortFunc(ids, func(a, b schemaCount) int {
			if a.Count != b.Count {
				return b.Count - a.Count
			}
			return a.ID - b.ID
		})
		out.Schemas = &schemaCountsOut{IDs: ids, None: s.none, Other: s.other}
	}
	return out
}

// dates gives the date of the oldest and of the newest message that the reading judged (0 when none had one).
func (s *readStats) dates() (first, last int64) {
	if s == nil || !s.dated {
		return 0, 0
	}
	return s.first, s.last
}
