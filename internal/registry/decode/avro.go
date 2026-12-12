package decode

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"reflect"
	"time"

	"github.com/iskorotkov/avro/v2"

	"koncierge/internal/registry"
)

// parseAvro compiles a schema with the named types of the schemas it refers to.
func (d *Decoder) parseAvro(ctx context.Context, s registry.Schema) (avro.Schema, error) {
	cache := &avro.SchemaCache{}
	if err := d.loadAvroRefs(ctx, cache, s.References, map[ref]bool{}); err != nil {
		return nil, err
	}
	sch, err := avro.ParseWithCache(s.Schema, "", cache)
	if err != nil {
		return nil, &invalid{err}
	}
	return sch, nil
}

// loadAvroRefs parses the schemas that others refer to, the deepest first, so
// that a name is known when it is used. The names stay in the cache.
func (d *Decoder) loadAvroRefs(ctx context.Context, cache *avro.SchemaCache, refs []registry.Reference, seen map[ref]bool) error {
	for _, r := range refs {
		key := ref{Subject: r.Subject, Version: r.Version}
		if seen[key] {
			continue
		}
		if seen[key] = true; len(seen) > maxFiles {
			return &invalid{fmt.Errorf("more than %d referenced schemas", maxFiles)}
		}
		rs, err := d.reg.Version(ctx, qualified(ctx, r.Subject), r.Version)
		if err != nil {
			return err
		}
		if err := d.loadAvroRefs(ctx, cache, rs.References, seen); err != nil {
			return err
		}
		if _, err := avro.ParseWithCache(rs.Schema, "", cache); err != nil {
			return &invalid{fmt.Errorf("reference %s: %w", r.Name, err)}
		}
	}
	return nil
}

// The bytes of a value come from any producer, and the schema from any registry
// writer: the reading of them is bounded, and none of it lets the library decode an
// array or a map (the denial of service of those decoders, GO-2026-5046, 5047 and
// 5048, is fixed in the library since v2.33.0 of its fork, but the bounds stay as a
// second defence: a count that makes a loop spin, a sum of sizes that overflows, a map
// that grows without a bound). What the library reads here is a
// number, a string, bytes or a fixed; the rest goes by this file, bounded:
//   - how deep records, arrays and maps nest, because the reading and the writing of
//     the JSON recurse, and a stack that overflows is fatal: no recover catches it;
//   - how many items arrays and maps hold in all, because an item that takes no byte
//     (null, a record with no field) makes a count of 2^62 a loop with no end. Items
//     that take a byte are bounded by the bytes; the others by a small allowance;
//     and a value never has more than maxItems, since each item costs about 700
//     bytes of memory once it is read and written as JSON, whatever the bytes cost;
//   - the size of a fixed, which a schema says and which the library allocates
//     before it reads a byte: no more than the message holds;
//   - the scale of a decimal, which a schema says and which sets the length of the
//     text of the number.
//
// The size of a string or of bytes is bounded by the bytes of the message (see
// readerFor): the library caps it at a mebibyte, which refused a message that the
// broker took above that (message.max.bytes raised), as one that "does not fit".
const (
	maxDepth = 100
	// itemSlack is how many items more than the bytes a value may hold.
	itemSlack = 1024
	// maxItems is how many items the arrays and the maps of a value hold in all: more
	// than a person reads, about 150 MiB of memory at most for a hostile message.
	maxItems = 200_000
	// maxDecimalScale is the most digits after the point of a decimal: a type of a
	// database holds 38 to 76 digits, and a scale of 10^8 makes a text of 100 MB.
	maxDecimalScale = 1000
)

// avroValue reads one value, and keeps the counts of its bounds.
type avroValue struct {
	r        *avro.Reader
	size     int // the bytes of the message
	depth    int
	items    int64
	maxItems int64
}

// readerFor gives a reader whose strings and bytes may be as long as the message is:
// a length that claims more than the message holds is still refused, and nothing
// is allocated that the message does not already weigh.
func readerFor(n int) *avro.Reader {
	if n <= defaultByteSlice {
		return avro.NewReader(nil, 0)
	}
	return avro.NewReader(nil, 0, avro.WithReaderConfig(avro.Config{MaxByteSliceSize: n}.Freeze()))
}

// defaultByteSlice is the cap of the library on a string or on bytes (MaxByteSliceSize).
const defaultByteSlice = 1 << 20

// readAvro decodes the binary encoding of a value, which must fill data.
func readAvro(schema avro.Schema, data []byte) (string, error) {
	r := readerFor(len(data))
	r.Reset(data)
	v := &avroValue{r: r, size: len(data), maxItems: min(int64(len(data))+itemSlack, maxItems)}
	out := v.read(schema)
	if r.Error != nil {
		return "", r.Error
	}
	// Peek reports the end of the data as io.EOF; anything else is a byte left.
	if r.Peek(); !errors.Is(r.Error, io.EOF) {
		return "", errors.New("there are bytes left after the value")
	}
	raw, err := marshal(out)
	if err != nil {
		return "", err
	}
	return indent(raw)
}

// object is a JSON object that keeps the order of its members.
type object []member

type member struct {
	key string
	val any
}

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := marshal(m.key)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		v, err := marshal(m.val)
		if err != nil {
			return nil, err
		}
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// marshal writes JSON without escaping the characters that HTML would.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// read reads one value by its schema into what marshal writes the way the
// package comment says. The reader keeps the first error; once it has one, what
// is read is zero and the loops stop.
func (v *avroValue) read(s avro.Schema) any {
	r := v.r
	switch s.Type() {
	case avro.Ref:
		return v.read(s.(*avro.RefSchema).Schema())
	case avro.Null:
		return nil
	case avro.Record:
		if !v.enter() {
			return nil
		}
		defer func() { v.depth-- }()
		fields := s.(*avro.RecordSchema).Fields()
		out := make(object, 0, len(fields))
		for _, f := range fields {
			out = append(out, member{f.Name(), v.read(f.Type())})
		}
		return out
	case avro.Array:
		if !v.enter() {
			return nil
		}
		defer func() { v.depth-- }()
		items := s.(*avro.ArraySchema).Items()
		out := []any{}
		v.eachBlock(func() { out = append(out, v.read(items)) })
		return out
	case avro.Map:
		if !v.enter() {
			return nil
		}
		defer func() { v.depth-- }()
		values := s.(*avro.MapSchema).Values()
		out := object{}
		v.eachBlock(func() {
			key := r.ReadString()
			out = append(out, member{key, v.read(values)})
		})
		return out
	case avro.Union:
		types := s.(*avro.UnionSchema).Types()
		i := r.ReadLong()
		if r.Error != nil {
			return nil
		}
		if i < 0 || i >= int64(len(types)) {
			r.ReportError("Read", "unknown union type")
			return nil
		}
		return v.read(types[i])
	}
	if !v.fits(s) {
		return nil
	}
	return plain(r.ReadNext(s), s)
}

// fits says whether a leaf is one that the library can read without the allocation
// or the work that its schema asks for out of proportion: a fixed longer than the
// message, a decimal of a scale that makes a huge text.
func (v *avroValue) fits(s avro.Schema) bool {
	if fx, ok := s.(*avro.FixedSchema); ok && fx.Size() > v.size {
		v.r.ReportError("Read", fmt.Sprintf("a fixed of %d bytes in a message of %d", fx.Size(), v.size))
		return false
	}
	if lt, ok := s.(avro.LogicalTypeSchema); ok {
		if dec, ok := lt.Logical().(*avro.DecimalLogicalSchema); ok && dec.Scale() > maxDecimalScale {
			v.r.ReportError("Read", fmt.Sprintf("a decimal of scale %d, more than %d", dec.Scale(), maxDecimalScale))
			return false
		}
	}
	return true
}

// enter goes one level down into a record, an array or a map, if the bound allows.
func (v *avroValue) enter() bool {
	if v.depth++; v.depth > maxDepth {
		v.depth--
		v.r.ReportError("Read", fmt.Sprintf("nested deeper than %d levels", maxDepth))
		return false
	}
	return true
}

// eachBlock calls read for each item of the blocks of an array or a map. A corrupt
// count must not make it spin: it stops at the first error, and when the items of
// the value, all arrays and maps together, are more than its bytes can hold or than
// the bound of maxItems. It reads the header of a block itself: the library's
// ReadBlockHeader negates a count that cannot be negated (the lowest int64).
func (v *avroValue) eachBlock(read func()) {
	r := v.r
	for r.Error == nil {
		n := r.ReadLong()
		if r.Error != nil {
			return
		}
		if n < 0 {
			if n == math.MinInt64 {
				r.ReportError("Read", "invalid block count")
				return
			}
			n = -n
			r.ReadLong() // the size in bytes of the block, which nothing here needs
		}
		if n == 0 {
			return
		}
		if n > v.maxItems-v.items {
			if v.maxItems == maxItems {
				r.ReportError("Read", fmt.Sprintf("more than %d elements", v.maxItems))
			} else {
				r.ReportError("Read", fmt.Sprintf("more than %d elements for %d bytes", v.maxItems, v.size))
			}
			return
		}
		for range n {
			if r.Error != nil {
				return
			}
			v.items++
			read()
		}
	}
}

// plain turns what the library reads for a leaf into what JSON says well.
func plain(v any, s avro.Schema) any {
	switch x := v.(type) {
	case float32:
		return finite(float64(x), x)
	case float64:
		return finite(x, x)
	case []byte:
		return base64.StdEncoding.EncodeToString(x)
	case time.Duration:
		return x.String()
	case *big.Rat:
		scale := 0
		if lt, ok := s.(avro.LogicalTypeSchema); ok {
			if dec, ok := lt.Logical().(*avro.DecimalLogicalSchema); ok {
				scale = dec.Scale()
			}
		}
		return x.FloatString(scale)
	}
	// A fixed value comes as an array of bytes.
	if rv := reflect.ValueOf(v); v != nil && rv.Kind() == reflect.Array && rv.Type().Elem().Kind() == reflect.Uint8 {
		b := make([]byte, rv.Len())
		reflect.Copy(reflect.ValueOf(b), rv)
		return base64.StdEncoding.EncodeToString(b)
	}
	return v
}

// finite keeps a number that JSON can write and turns the others to words.
func finite(f float64, v any) any {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	return v
}
