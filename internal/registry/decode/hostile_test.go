package decode_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
)

// The bytes of a message come from any producer. Whatever they say, reading them
// ends, soon and without a crash: with a value or with a reason.

// decodeSoon decodes the bytes and says how long that took.
func decodeSoon(dec *decode.Decoder, msg []byte) (decode.Result, error, time.Duration) {
	start := time.Now()
	res, err := dec.Decode(bg, msg, "")
	return res, err, time.Since(start)
}

func header(id int) []byte { return []byte{0, 0, 0, 0, byte(id)} }

// zigzag writes a long the way Avro does.
func zigzag(b []byte, n int64) []byte { return binary.AppendUvarint(b, uint64(n<<1)^uint64(n>>63)) }

// A count of items in a block that the data cannot hold, of items that take no byte
// at all (null, a record with no field): the reader must not make as many.
func TestAnAvroCountOfItemsThatTakeNoByteIsBounded(t *testing.T) {
	r := fake.New()
	nulls, _ := r.Add("nulls-value", fake.Avro, `{"type":"array","items":"null"}`)
	empty, _ := r.Add("empty-value", fake.Avro, `{"type":"array","items":{"type":"record","name":"E","fields":[]}}`)
	dec, _ := served(t, r, nil)
	for name, id := range map[string]int{"null": nulls, "empty record": empty} {
		// Three million items in a few bytes. The reader of a bound makes none of them.
		msg := zigzag(header(id), 3_000_000)
		msg = append(msg, 0)
		res, err, took := decodeSoon(dec, msg)
		if err == nil {
			t.Errorf("%s: read as %d bytes of JSON", name, len(res.Text))
			continue
		}
		if !strings.Contains(err.Error(), "do not fit schema") || !strings.Contains(err.Error(), "elements") {
			t.Errorf("%s: %v", name, err)
		}
		if took > 2*time.Second {
			t.Errorf("%s: %s", name, took)
		}
	}
}

// The count of the same kind that a hostile producer writes: 2^62 items. Without a
// bound, this does not end: it is run apart from the others so that a regression is
// stopped by the timeout of the tests rather than by the memory of the machine.
func TestAnAvroCountOfTwoToTheSixtyTwoEndsInAReason(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("nulls-value", fake.Avro, `{"type":"array","items":"null"}`)
	nested, _ := r.Add("nested-value", fake.Avro, `{"type":"record","name":"R","fields":[{"name":"a","type":{"type":"array","items":{"type":"array","items":"null"}}}]}`)
	dec, _ := served(t, r, nil)

	msg := append(zigzag(header(id), 1<<62), 0)
	if _, err, took := decodeSoon(dec, msg); err == nil || took > 2*time.Second {
		t.Errorf("2^62 nulls: %v after %s", err, took)
	}
	// An array of arrays: each inner array takes a byte, the inner counts take none.
	msg = zigzag(header(nested), 2)
	msg = append(zigzag(msg, 1<<62), 0)
	msg = append(zigzag(msg, 1<<62), 0)
	if _, err, took := decodeSoon(dec, msg); err == nil || took > 2*time.Second {
		t.Errorf("nested: %v after %s", err, took)
	}
	// The block that says its size (a negative count) is as bounded.
	msg = zigzag(header(id), -(1 << 62))
	msg = zigzag(msg, 4)
	if _, err, took := decodeSoon(dec, msg); err == nil || took > 2*time.Second {
		t.Errorf("sized block: %v after %s", err, took)
	}
}

// A value that is long but fair is read: a few nulls in an array of null, as many
// numbers as the bytes allow.
func TestAnAvroArrayThatFitsItsBytesIsStillRead(t *testing.T) {
	r := fake.New()
	nulls, _ := r.Add("nulls-value", fake.Avro, `{"type":"array","items":"null"}`)
	longs, _ := r.Add("longs-value", fake.Avro, `{"type":"array","items":"long"}`)
	dec, _ := served(t, r, nil)

	msg := append(zigzag(header(nulls), 300), 0)
	res, err, _ := decodeSoon(dec, msg)
	if err != nil || strings.Count(res.Text, "null") != 300 {
		t.Errorf("300 nulls: %v", err)
	}
	msg = zigzag(header(longs), 50_000)
	for i := range 50_000 {
		msg = append(msg, byte(i%64)<<1)
	}
	msg = append(msg, 0)
	res, err, _ = decodeSoon(dec, msg)
	if err != nil || strings.Count(res.Text, "\n") != 50_001 {
		t.Errorf("50 000 longs: %v", err)
	}
}

// listOf is a linked list: a record whose next is null or the record again.
const listOf = `{"type":"record","name":"Node","fields":[{"name":"value","type":"int"},{"name":"next","type":["null","Node"]}]}`

// nodes writes a list of n+1 nodes: each is a value (1) and the branch of the union
// (the record again, or null at the end).
func nodes(id, n int) []byte {
	msg := header(id)
	for range n {
		msg = append(msg, 2, 2) // value 1, then the record
	}
	return append(msg, 2, 0) // the last value, then null
}

// A recursive schema, and nesting that the bytes make as deep as they wish. Two
// thousand levels read fine as a text; a megabyte of them overflows the stack,
// which no recover catches.
func TestAvroNestingIsBounded(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("list-value", fake.Avro, listOf)
	dec, _ := served(t, r, nil)

	if res, err, _ := decodeSoon(dec, nodes(id, 10)); err != nil || strings.Count(res.Text, `"value"`) != 11 {
		t.Fatalf("a short list: %v", err)
	}
	_, err, took := decodeSoon(dec, nodes(id, 2_000))
	if err == nil || !strings.Contains(err.Error(), "levels") {
		t.Errorf("2 000 levels: %v", err)
	}
	if took > 2*time.Second {
		t.Errorf("2 000 levels took %s", took)
	}
}

func TestAMegabyteOfAvroNestingEndsInAReason(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("list-value", fake.Avro, listOf)
	dec, _ := served(t, r, nil)
	msg := header(id)
	msg = append(msg, bytes.Repeat([]byte{2}, 1<<20)...)
	msg = append(msg, 0)
	_, err, took := decodeSoon(dec, msg)
	if err == nil || took > 5*time.Second {
		t.Errorf("a megabyte of nesting: %v after %s", err, took)
	}
}

// A level or two more than a person writes is read: an order, its lines, their options.
func TestAvroNestingAPersonWritesIsRead(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("list-value", fake.Avro, listOf)
	dec, _ := served(t, r, nil)
	res, err, _ := decodeSoon(dec, nodes(id, 40))
	if err != nil || strings.Count(res.Text, `"value"`) != 41 {
		t.Errorf("40 levels: %v", err)
	}
}

// protoNodes is a message Node { Node next = 1; } nested n deep, written from the
// inside out in one pass.
func protoNodes(id, n int) []byte {
	inner := make([]int, n+1) // inner[i] is the length of what i levels hold
	for i := 1; i <= n; i++ {
		inner[i] = 1 + len(binary.AppendUvarint(nil, uint64(inner[i-1]))) + inner[i-1]
	}
	msg := append(header(id), 0)
	for i := n; i >= 1; i-- {
		msg = append(msg, 0x0a)
		msg = binary.AppendUvarint(msg, uint64(inner[i-1]))
	}
	return msg
}

// Protobuf and JSON Schema do not have the problem: the libraries stop the nesting
// (10 000 levels for Protobuf and for the text of JSON) and the reason is told.
func TestProtobufAndJSONNestingEndInAReason(t *testing.T) {
	r := fake.New()
	proto, _ := r.Add("node-value", fake.Protobuf, `syntax = "proto3"; message Node { Node next = 1; }`)
	js, _ := r.Add("json-value", fake.JSONSchema, `{"type":"array"}`)
	dec, _ := served(t, r, nil)

	if res, err, _ := decodeSoon(dec, protoNodes(proto, 20)); err != nil || strings.Count(res.Text, `"next"`) != 20 {
		t.Fatalf("a short chain: %v %q", err, res.Text)
	}
	_, err, took := decodeSoon(dec, protoNodes(proto, 200_000))
	if err == nil || took > 5*time.Second {
		t.Errorf("Protobuf, 200 000 levels: %v after %s", err, took)
	}
	deep := append(header(js), bytes.Repeat([]byte("["), 500_000)...)
	deep = append(deep, bytes.Repeat([]byte("]"), 500_000)...)
	if _, err, took := decodeSoon(dec, deep); err == nil || took > 5*time.Second {
		t.Errorf("JSON, 500 000 levels: %v after %s", err, took)
	}
}

// allocated says how many bytes decoding the message allocated, all in all.
func allocated(dec *decode.Decoder, msg []byte) (uint64, error, time.Duration) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err, took := decodeSoon(dec, msg)
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc, err, took
}

// The three denial of service of hamba/avro (GO-2026-5046, 5047 and 5048, fixed in
// the fork iskorotkov/avro v2.33.0 that this code uses) are in its decoders of arrays and maps: a block count read with no
// check of the reader, a sum of sizes that overflows, a map that grows without a
// bound. The reading here goes by its own loop (see eachBlock), and uses the library
// only for the numbers, the strings and the bytes of a leaf: these messages are the
// ones that would make the library's decoders spin, overflow or allocate, and they
// must end in a reason, fast, with a small allocation.
func TestHostileAvroBlocksOfArraysAndMapsEndInAReason(t *testing.T) {
	r := fake.New()
	longs, _ := r.Add("longs-value", fake.Avro, `{"type":"array","items":"long"}`)
	nulls, _ := r.Add("nulls-value", fake.Avro, `{"type":"array","items":"null"}`)
	byKey, _ := r.Add("map-value", fake.Avro, `{"type":"map","values":"long"}`)
	byKeyNull, _ := r.Add("mapnull-value", fake.Avro, `{"type":"map","values":"null"}`)
	dec, _ := served(t, r, nil)

	cases := map[string][]byte{
		// 5046: a count of 2^63-1 followed by the end of the data (zigzag of MaxInt64).
		"array, MaxInt64 items then EOF": zigzag(header(longs), math.MaxInt64),
		"map, MaxInt64 items then EOF":   zigzag(header(byKey), math.MaxInt64),
		// The same, with the items that take nothing.
		"array of null, MaxInt64 items": append(zigzag(header(nulls), math.MaxInt64), 0),
		// 5047: the count that cannot be negated, with and without its size.
		"array, MinInt64 count": zigzag(header(longs), math.MinInt64),
		"map, MinInt64 count":   zigzag(zigzag(header(byKey), math.MinInt64), 10),
		// 5047: a sized block (negative count) whose size is negative or huge.
		"array, sized block of negative size": zigzag(zigzag(header(longs), -3), -1),
		"array, sized block of MaxInt64 size": zigzag(zigzag(header(longs), -3), math.MaxInt64),
		// 5047: sums of counts that overflow: two blocks of MaxInt64 items.
		"array of null, two blocks that overflow": append(zigzag(zigzag(header(nulls), math.MaxInt64), math.MaxInt64), 0),
		"map of null, two blocks that overflow":   append(zigzag(zigzag(header(byKeyNull), math.MaxInt64), math.MaxInt64), 0),
		// 5048: a map of a huge count, in one block or in many small blocks of keys
		// that take a byte each.
		"map, 2^40 entries in a block": append(zigzag(header(byKeyNull), 1<<40), 0),
	}
	// Many blocks of 1000 empty keys: the bytes pay for the entries, a byte each, and
	// yet each costs hundreds of bytes of memory once it is read and written.
	chunked := header(byKeyNull)
	for range 3_000 {
		chunked = zigzag(chunked, 1000)
		chunked = append(chunked, make([]byte, 1000)...)
	}
	cases["map, 3 million entries in 3 000 blocks"] = append(chunked, 0)

	for name, msg := range cases {
		n, err, took := allocated(dec, msg)
		if took > 5*time.Second {
			t.Errorf("%s: %s", name, took)
		}
		if n > 64<<20 {
			t.Errorf("%s: %d MiB allocated for %d bytes", name, n>>20, len(msg))
		}
		if err == nil {
			t.Errorf("%s: read", name)
		}
		if err != nil {
			t.Logf("%s: %v (%d KiB, %s)", name, err, n>>10, took)
		} else {
			t.Logf("%s: read (%d MiB, %s)", name, n>>20, took)
		}
	}
}

// A fixed of the size a schema says, a string or bytes of the length a message says:
// nothing allocates for more than the message holds.
func TestHostileAvroSizesAreBoundedByTheMessage(t *testing.T) {
	r := fake.New()
	fixed, _ := r.Add("fixed-value", fake.Avro, `{"type":"fixed","name":"F","size":268435456}`)
	// A decimal of a scale that a schema says: 10^8 digits is a text of 100 MB, and
	// minutes of division.
	scale, _ := r.Add("scale-value", fake.Avro, `{"type":"bytes","logicalType":"decimal","precision":100000000,"scale":100000000}`)
	str, _ := r.Add("string-value", fake.Avro, `{"type":"string"}`)
	dec, _ := served(t, r, nil)
	cases := map[string][]byte{
		"fixed of 256 MiB, 0 bytes":   header(fixed),
		"string of 2^40 bytes":        zigzag(header(str), 1<<40),
		"string of 1 MiB, no byte":    zigzag(header(str), 1<<20),
		"string of MaxInt64 bytes":    zigzag(header(str), math.MaxInt64),
		"string of a negative length": zigzag(header(str), -5),
		"decimal of scale 10^8":       append(header(scale), 2, 1),
	}
	for name, msg := range cases {
		n, err, took := allocated(dec, msg)
		if err == nil {
			t.Errorf("%s: read", name)
		}
		if n > 64<<20 || took > 5*time.Second {
			t.Errorf("%s: %d MiB allocated, %s", name, n>>20, took)
		}
		t.Logf("%s: %v (%d KiB, %s)", name, err, n>>10, took)
	}
}

// What the bounds leave alone: a map and an array as long as the data allows, up to
// the bound of the items, a decimal of a scale that a database has.
func TestAvroValuesWithinTheBoundsAreStillRead(t *testing.T) {
	r := fake.New()
	longs, _ := r.Add("longs-value", fake.Avro, `{"type":"array","items":"long"}`)
	byKey, _ := r.Add("map-value", fake.Avro, `{"type":"map","values":"long"}`)
	fixed, _ := r.Add("fixed-value", fake.Avro, `{"type":"fixed","name":"F","size":16}`)
	money, _ := r.Add("money-value", fake.Avro, `{"type":"bytes","logicalType":"decimal","precision":38,"scale":10}`)
	dec, _ := served(t, r, nil)

	// 150 000 numbers, in blocks of 1000 that say their size (a negative count).
	msg := header(longs)
	for range 150 {
		msg = zigzag(msg, -1000)
		msg = zigzag(msg, 1000)
		msg = append(msg, make([]byte, 1000)...)
	}
	msg = append(msg, 0)
	if res, err, _ := decodeSoon(dec, msg); err != nil || strings.Count(res.Text, "\n") != 150_001 {
		t.Errorf("150 000 numbers in sized blocks: %v", err)
	}
	// A map of 1000 entries.
	msg = zigzag(header(byKey), 1000)
	for i := range 1000 {
		msg = zigzag(msg, 3) // a key of 3 bytes...
		msg = append(msg, 'k', byte('a'+i/26/26%26), byte('a'+i/26%26))
		msg = append(msg, 0) // ... then its value, 0
	}
	msg = append(msg, 0)
	if _, err, _ := decodeSoon(dec, msg); err != nil {
		t.Errorf("a map of 1000 entries: %v", err)
	}
	// A fixed that fits its message, and a decimal.
	if res, err, _ := decodeSoon(dec, append(header(fixed), make([]byte, 16)...)); err != nil || !strings.Contains(res.Text, "AAAAAAAAAAAAAAAAAAAAAA==") {
		t.Errorf("a fixed of 16 bytes: %v %q", err, res.Text)
	}
	if res, err, _ := decodeSoon(dec, append(header(money), 4, 0x07, 0x5b)); err != nil || !strings.Contains(res.Text, "0.0000001883") {
		t.Errorf("a decimal: %v %q", err, res.Text)
	}
}
