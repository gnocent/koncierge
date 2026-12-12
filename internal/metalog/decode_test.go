package metalog

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// ---------------------------------------------------------------- the oracle

// oracleType maps the names kafka-dump-log prints to the seven types read.
var oracleType = map[string]RecordType{
	"REGISTER_BROKER_RECORD":            TypeRegisterBroker,
	"UNREGISTER_BROKER_RECORD":          TypeUnregisterBroker,
	"TOPIC_RECORD":                      TypeTopic,
	"CONFIG_RECORD":                     TypeConfig,
	"PARTITION_CHANGE_RECORD":           TypePartitionChange,
	"REMOVE_TOPIC_RECORD":               TypeRemoveTopic,
	"BROKER_REGISTRATION_CHANGE_RECORD": TypeBrokerRegistrationChange,
}

// oracleData is the "data" of a payload, for the fields of the seven types. A
// pointer tells an absent field from a zero one; value stays raw to tell null
// from "".
type oracleData struct {
	Name             *string         `json:"name"`
	TopicID          string          `json:"topicId"`
	PartitionID      int32           `json:"partitionId"`
	BrokerID         int32           `json:"brokerId"`
	ResourceType     int8            `json:"resourceType"`
	ResourceName     string          `json:"resourceName"`
	Value            json.RawMessage `json:"value"`
	Fenced           any             `json:"fenced"` // numbers in BrokerRegistrationChange, bools in RegisterBroker
	IncarnationID    string          `json:"incarnationId"`
	BrokerEpoch      int64           `json:"brokerEpoch"`
	LogDirs          []string        `json:"logDirs"`
	InShutdown       any             `json:"inControlledShutdown"` // numbers in BrokerRegistrationChange
	Leader           *int32          `json:"leader"`
	ISR              *[]int32        `json:"isr"`
	Replicas         *[]int32        `json:"replicas"`
	RemovingReplicas *[]int32        `json:"removingReplicas"`
	AddingReplicas   *[]int32        `json:"addingReplicas"`
}

type oracleRecord struct {
	Offset  int64
	TimeMs  int64
	Name    string
	Version uint16
	Data    oracleData
}

type oracle struct {
	Records   []oracleRecord
	LastBatch int64 // lastOffset of the last batch line
	Epoch     int32 // partitionLeaderEpoch of that batch
}

var (
	reBatch  = regexp.MustCompile(`^baseOffset: \d+ lastOffset: (\d+) .*partitionLeaderEpoch: (-?\d+) `)
	reRecord = regexp.MustCompile(`^\| offset: (\d+) CreateTime: (\d+) .* payload: (\{.*\})$`)
)

func readOracle(t *testing.T, path string) oracle {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var o oracle
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := reBatch.FindStringSubmatch(line); m != nil {
			o.LastBatch, _ = strconv.ParseInt(m[1], 10, 64)
			e, _ := strconv.ParseInt(m[2], 10, 32)
			o.Epoch = int32(e)
			continue
		}
		m := reRecord.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		var p struct {
			Type    string          `json:"type"`
			Version uint16          `json:"version"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal([]byte(m[3]), &p); err != nil {
			t.Fatalf("%s: payload %q: %v", path, m[3], err)
		}
		r := oracleRecord{Name: p.Type, Version: p.Version}
		r.Offset, _ = strconv.ParseInt(m[1], 10, 64)
		r.TimeMs, _ = strconv.ParseInt(m[2], 10, 64)
		if err := json.Unmarshal(p.Data, &r.Data); err != nil {
			t.Fatalf("%s: data %s: %v", path, p.Data, err)
		}
		o.Records = append(o.Records, r)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return o
}

func oracleUUID(t *testing.T, s string) (id [16]byte) {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != 16 {
		t.Fatalf("topic id %q: %v", s, err)
	}
	copy(id[:], b)
	return id
}

// expected builds, from the oracle, the Change the decoder has to give.
func (o oracleRecord) expected(t *testing.T, typ RecordType) Change {
	d := o.Data
	c := Change{Offset: o.Offset, TimeMs: o.TimeMs, Type: typ, Version: o.Version, Leader: LeaderUnchanged}
	switch typ {
	case TypeTopic:
		c.TopicName, c.TopicID = *d.Name, oracleUUID(t, d.TopicID)
	case TypeRemoveTopic:
		c.TopicID = oracleUUID(t, d.TopicID)
	case TypeConfig:
		c.ResourceType, c.ResourceName, c.ConfigKey = d.ResourceType, d.ResourceName, *d.Name
		if string(d.Value) != "null" {
			var s string
			if err := json.Unmarshal(d.Value, &s); err != nil {
				t.Fatalf("config value %s: %v", d.Value, err)
			}
			c.ConfigValue = &s
		}
	case TypeUnregisterBroker:
		c.BrokerID = d.BrokerID
	case TypeRegisterBroker:
		c.BrokerID, c.RunKnown, c.BrokerEpoch = d.BrokerID, true, d.BrokerEpoch
		c.Incarnation = oracleUUID(t, d.IncarnationID)
		for _, l := range d.LogDirs {
			c.LogDirs = append(c.LogDirs, oracleUUID(t, l))
		}
	case TypeBrokerRegistrationChange:
		c.BrokerID, c.BrokerEpoch = d.BrokerID, d.BrokerEpoch
		if f, ok := d.Fenced.(float64); ok {
			c.Fenced = int8(f)
		}
		if f, ok := d.InShutdown.(float64); ok {
			c.Shutdown = int8(f)
		}
	case TypePartitionChange:
		c.TopicID, c.Partition = oracleUUID(t, d.TopicID), d.PartitionID
		if d.Leader != nil {
			c.Leader = *d.Leader
		}
		for _, f := range []struct {
			from *[]int32
			to   *[]int32
		}{{d.ISR, &c.ISR}, {d.Replicas, &c.Replicas}, {d.RemovingReplicas, &c.Removing}, {d.AddingReplicas, &c.Adding}} {
			if f.from != nil {
				*f.to = append([]int32{}, *f.from...)
			}
		}
	}
	return c
}

// TestOracle decodes every capture of the bench (internal/metalog/testdata,
// made by recette/meta_capture_test.go) and compares it, record by record, with
// what kafka-dump-log read in the same bytes.
func TestOracle(t *testing.T) {
	files, _ := filepath.Glob("testdata/*/*.batches")
	if len(files) < 20 {
		t.Fatalf("only %d captures in testdata", len(files))
	}
	var seen = map[RecordType]int{}
	versions := map[string]bool{}
	for _, f := range files {
		name := strings.TrimSuffix(f, ".batches")
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(f)
			if err != nil || len(raw) == 0 {
				t.Fatalf("batches: %v (%d bytes)", err, len(raw))
			}
			or := readOracle(t, name+".txt")
			var counts Counts
			var got []Change
			res, err := Decode(raw, &counts, func(c Change) { got = append(got, c) })
			if err != nil {
				t.Fatal(err)
			}
			if counts.Compressed != 0 || counts.Total() != 0 {
				t.Errorf("counts on a real capture: %+v", counts)
			}
			if res.Next != or.LastBatch+1 || res.Epoch != or.Epoch {
				t.Errorf("Result = %+v, oracle says next %d epoch %d", res, or.LastBatch+1, or.Epoch)
			}
			var want []Change
			for _, r := range or.Records {
				if typ, ok := oracleType[r.Name]; ok {
					want = append(want, r.expected(t, typ))
					seen[typ]++
					versions[r.Name+"/"+strconv.Itoa(int(r.Version))] = true
				}
			}
			if len(got) != len(want) {
				t.Fatalf("%d changes, oracle has %d of the seven types", len(got), len(want))
			}
			for i := range want {
				if !reflect.DeepEqual(got[i], want[i]) {
					t.Errorf("offset %d:\n got  %+v\n want %+v", want[i].Offset, got[i], want[i])
				}
			}
		})
	}
	// The captures have no UnregisterBroker (a broker that leaves for good):
	// TestSynthetic covers it.
	for _, typ := range []RecordType{TypeRegisterBroker, TypeTopic, TypeConfig, TypePartitionChange, TypeRemoveTopic, TypeBrokerRegistrationChange} {
		if seen[typ] == 0 {
			t.Errorf("no record of type %d in the captures", typ)
		}
	}
	for _, v := range []string{
		"PARTITION_CHANGE_RECORD/1", "PARTITION_CHANGE_RECORD/2", "REGISTER_BROKER_RECORD/3", "REGISTER_BROKER_RECORD/4",
		"BROKER_REGISTRATION_CHANGE_RECORD/0", "BROKER_REGISTRATION_CHANGE_RECORD/3",
	} {
		if !versions[v] {
			t.Errorf("version %s not in the captures", v)
		}
	}
}

// ---------------------------------------------------------------- built batches

func uvar(x uint64) []byte { return binary.AppendUvarint(nil, x) }

// frame is a record value: frame version 1, type, version, then the payload.
func frame(typ, ver uint64, payload ...[]byte) []byte {
	b := append(append(uvar(1), uvar(typ)...), uvar(ver)...)
	for _, p := range payload {
		b = append(b, p...)
	}
	return b
}

func i32(x int32) []byte { return binary.BigEndian.AppendUint32(nil, uint32(x)) }

func i64(x int64) []byte { return binary.BigEndian.AppendUint64(nil, uint64(x)) }

func cstr(s string) []byte { return append(uvar(uint64(len(s))+1), s...) }

// cI32s is a compact array of int32.
func cI32s(x ...int32) []byte {
	b := uvar(uint64(len(x)) + 1)
	for _, v := range x {
		b = append(b, i32(v)...)
	}
	return b
}

// tagged is the tagged fields of a flexible record: pairs of (tag, data).
func tagged(fields ...[]byte) []byte {
	b := uvar(uint64(len(fields) / 2))
	for i := 0; i < len(fields); i += 2 {
		b = append(b, fields[i]...)
		b = append(b, uvar(uint64(len(fields[i+1])))...)
		b = append(b, fields[i+1]...)
	}
	return b
}

// batch builds a batch the way a controller writes it, without the CRC, which
// the decoder does not check.
func batch(firstOffset int64, epoch int32, attrs int16, firstTS int64, values ...[]byte) []byte {
	var recs []byte
	for i, v := range values {
		var body []byte
		body = append(body, 0)                          // attributes
		body = binary.AppendVarint(body, int64(i)*10)   // timestamp delta
		body = binary.AppendVarint(body, int64(i))      // offset delta
		body = binary.AppendVarint(body, -1)            // null key
		body = binary.AppendVarint(body, int64(len(v))) // value
		body = append(body, v...)
		body = binary.AppendVarint(body, 0) // no headers
		recs = binary.AppendVarint(recs, int64(len(body)))
		recs = append(recs, body...)
	}
	rb := kmsg.NewRecordBatch()
	rb.FirstOffset = firstOffset
	rb.Magic = 2
	rb.Length = int32(49 + len(recs))
	rb.PartitionLeaderEpoch = epoch
	rb.Attributes = attrs
	rb.LastOffsetDelta = int32(max(len(values), 1) - 1)
	rb.FirstTimestamp = firstTS
	rb.MaxTimestamp = firstTS
	rb.NumRecords = int32(len(values))
	rb.Records = recs
	return rb.AppendTo(nil)
}

func decode(t *testing.T, b []byte) (Result, []Change, *Counts) {
	t.Helper()
	var counts Counts
	var got []Change
	res, err := Decode(b, &counts, func(c Change) { got = append(got, c) })
	if err != nil {
		t.Fatal(err)
	}
	return res, got, &counts
}

// ---------------------------------------------------------------- tests

func TestTruncatedTrailingBatch(t *testing.T) {
	topic := frame(2, 0, cstr("t"), make([]byte, 16), uvar(0))
	one := batch(7, 3, 0, 1000, topic)
	two := batch(8, 4, 0, 2000, topic)
	for _, cut := range []int{1, 11, 12, 30, len(two) - 1} {
		res, got, counts := decode(t, append(append([]byte{}, one...), two[:len(two)-cut]...))
		if res.Next != 8 || res.Epoch != 3 || len(got) != 1 || counts.Total() != 0 {
			t.Errorf("cut %d: %+v, %d changes, %+v", cut, res, len(got), counts)
		}
	}
	// A real capture, cut anywhere in its last batch, gives the same as the
	// capture without it.
	raw, err := os.ReadFile("testdata/4.4.0/topic_create.batches")
	if err != nil {
		t.Fatal(err)
	}
	full, _, _ := decode(t, raw)
	var starts []int
	for p := 0; p+12 <= len(raw); p += 12 + int(binary.BigEndian.Uint32(raw[p+8:p+12])) {
		starts = append(starts, p)
	}
	lastStart := starts[len(starts)-1]
	before, _, _ := decode(t, raw[:lastStart])
	cut, _, counts := decode(t, raw[:len(raw)-5])
	if cut != before || cut.Next >= full.Next || counts.Total() != 0 {
		t.Errorf("cut real capture: %+v, before the last batch %+v, full %+v, %+v", cut, before, full, counts)
	}
	if res, got, _ := decode(t, nil); res.Next != -1 || res.Epoch != -1 || got != nil {
		t.Errorf("empty input: %+v", res)
	}
}

func TestBadBatch(t *testing.T) {
	var counts Counts
	good := batch(0, 1, 0, 0, frame(20, 0, uvar(0)))
	bad := append(append([]byte{}, good...), make([]byte, 12)...) // length 0
	res, err := Decode(bad, &counts, func(Change) {})
	if err == nil || !strings.Contains(err.Error(), "unreadable record batch") || res.Next != 1 {
		t.Errorf("zero length: %+v, %v", res, err)
	}
	magic := batch(0, 1, 0, 0, frame(20, 0, uvar(0)))
	magic[16] = 1 // magic byte
	if _, err := Decode(magic, &counts, func(Change) {}); err == nil {
		t.Error("magic 1: no error")
	}
}

func TestCountedNotFatal(t *testing.T) {
	topic := frame(2, 0, cstr("t"), make([]byte, 16), uvar(0))
	b := batch(100, 5, 0, 5000,
		frame(5, 99, []byte("whatever a v99 holds")),                // future version
		frame(250, 0, uvar(0)),                                      // unknown type
		frame(2, 0, cstr("a-much-longer-name-than-follows")[:6]),    // cut in the name
		frame(5, 1, i32(0), make([]byte, 8)),                        // cut in the topic id
		frame(17, 3, i32(1), make([]byte, 8), tagged(uvar(0), nil)), // tag 0 without its byte
		uvar(1),                      // a frame without type
		append(uvar(1), uvar(5)...),  // a frame without version
		append(uvar(2), uvar(2)...),  // frame version 2
		frame(20, 0, uvar(0)),        // NoOp: ignored
		frame(3, 2, []byte{1, 2, 3}), // PartitionRecord: ignored, even if odd
		frame(28, 0),                 // ClearElr (4.4 only): ignored
		topic,                        // fine
		frame(65536+2, 0),            // a type that would wrap to 2
	)
	res, got, counts := decode(t, b)
	if res.Next != 113 || res.Epoch != 5 {
		t.Errorf("Result = %+v", res)
	}
	if len(got) != 1 || got[0].TopicName != "t" || got[0].Offset != 111 || got[0].TimeMs != 5000+110 {
		t.Errorf("changes = %+v", got)
	}
	for _, c := range []struct {
		r        Reason
		typ, ver uint16
		n        int64
	}{
		{FutureVersion, 5, 99, 1},
		{UnknownType, 250, 0, 1},
		{UnknownType, Unreadable, 0, 1},
		{Incomplete, 2, 0, 1},
		{Incomplete, 5, 1, 1},
		{Incomplete, 17, 3, 1},
		{Incomplete, Unreadable, Unreadable, 2}, // no type, frame version 2
		{Incomplete, 5, Unreadable, 1},
	} {
		if n := counts.N(c.r, c.typ, c.ver); n != c.n {
			t.Errorf("N(%s, %d, %d) = %d, want %d (%+v)", c.r, c.typ, c.ver, n, c.n, counts.Records)
		}
	}
	if counts.Total() != 9 || counts.Compressed != 0 {
		t.Errorf("Total = %d, Compressed = %d", counts.Total(), counts.Compressed)
	}
}

func TestBrokenRecordFraming(t *testing.T) {
	topic := frame(2, 0, cstr("t"), make([]byte, 16), uvar(0))
	b := batch(0, 1, 0, 0, topic, topic)
	// Cut the batch in its second record but keep its declared length right.
	rb := kmsg.NewRecordBatch()
	if err := rb.ReadFrom(b); err != nil {
		t.Fatal(err)
	}
	rb.Records = rb.Records[:len(rb.Records)-6]
	rb.Length = int32(49 + len(rb.Records))
	res, got, counts := decode(t, rb.AppendTo(nil))
	if res.Next != 2 || len(got) != 1 || counts.N(Incomplete, Unreadable, Unreadable) != 1 || counts.Total() != 1 {
		t.Errorf("%+v, %d changes, %+v", res, len(got), counts)
	}
	// NumRecords says two, only one is there.
	rb.Records = rb.Records[:0]
	rb.Length = 49
	rb.NumRecords = 2
	if _, _, counts := decode(t, rb.AppendTo(nil)); counts.Total() != 1 {
		t.Errorf("missing records: %+v", counts)
	}
}

func TestCompressedAndControlBatches(t *testing.T) {
	topic := frame(2, 0, cstr("t"), make([]byte, 16), uvar(0))
	var b []byte
	b = append(b, batch(0, 1, 4, 0, []byte("zstd, say"))...) // codec 4
	b = append(b, batch(1, 1, 0x20, 0, []byte{0, 0, 0, 1})...)
	b = append(b, batch(2, 2, 0, 0, topic)...)
	b = append(b, batch(3, 2, 1, 0, []byte("gzip, say"))...)
	res, got, counts := decode(t, b)
	if res.Next != 4 || res.Epoch != 2 || len(got) != 1 || got[0].Offset != 2 {
		t.Errorf("%+v, %+v", res, got)
	}
	if counts.Compressed != 2 || counts.Total() != 0 {
		t.Errorf("counts = %+v", counts)
	}
}

// TestSynthetic covers what the captures do not carry: a broker that leaves, a
// broker in controlled shutdown, a leader that goes, an empty list, an empty
// configuration value, and tags the decoder does not read.
func TestSynthetic(t *testing.T) {
	empty := ""
	id := [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	b := batch(10, 1, 0, 100,
		frame(1, 0, i32(7), []byte{0, 0, 0, 0, 0, 0, 0, 9}, uvar(0)), // epoch 9
		frame(17, 1, i32(8), make([]byte, 8), tagged(uvar(0), []byte{0xff}, uvar(1), []byte{1}, uvar(9), []byte{9, 9})),
		frame(5, 2, i32(3), id[:], tagged(
			uvar(0), cI32s(), // empty ISR
			uvar(1), i32(-1), // no leader
			uvar(4), cI32s(5),
			uvar(5), []byte{1}, // leader recovery state: skipped
			uvar(6), cI32s(1, 2), // ELR: skipped
			uvar(8), append(uvar(2), make([]byte, 16)...), // directories: skipped
			uvar(2), uvar(0), // replicas: null, so unchanged
		)),
		frame(4, 0, []byte{2}, cstr("t"), cstr("min.insync.replicas"), cstr(""), uvar(0)),
		frame(4, 0, []byte{4}, cstr(""), cstr("log.retention.ms"), uvar(0), uvar(0)),
		frame(0, 4, i32(4), []byte("the rest of a broker registration is not read")),
		frame(9, 0, id[:], uvar(0)),
	)
	res, got, counts := decode(t, b)
	if res.Next != 17 || counts.Total() != 0 || len(got) != 7 {
		t.Fatalf("%+v, %d changes, %+v", res, len(got), counts)
	}
	want := []Change{
		{Offset: 10, TimeMs: 100, Type: TypeUnregisterBroker, BrokerID: 7, BrokerEpoch: 9, Leader: LeaderUnchanged},
		{Offset: 11, TimeMs: 110, Type: TypeBrokerRegistrationChange, Version: 1, BrokerID: 8, Fenced: -1, Shutdown: 1, Leader: LeaderUnchanged},
		{Offset: 12, TimeMs: 120, Type: TypePartitionChange, Version: 2, TopicID: id, Partition: 3, Leader: NoLeader, ISR: []int32{}, Adding: []int32{5}},
		{Offset: 13, TimeMs: 130, Type: TypeConfig, ResourceType: 2, ResourceName: "t", ConfigKey: "min.insync.replicas", ConfigValue: &empty, Leader: LeaderUnchanged},
		{Offset: 14, TimeMs: 140, Type: TypeConfig, ResourceType: 4, ConfigKey: "log.retention.ms", Leader: LeaderUnchanged},
		{Offset: 15, TimeMs: 150, Type: TypeRegisterBroker, Version: 4, BrokerID: 4, Leader: LeaderUnchanged}, // its end is unreadable: RunKnown false, nothing counted
		{Offset: 16, TimeMs: 160, Type: TypeRemoveTopic, TopicID: id, Leader: LeaderUnchanged},
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("change %d:\n got  %+v\n want %+v", i, got[i], want[i])
		}
	}
	if got[3].ConfigValue == nil || got[4].ConfigValue != nil {
		t.Error("empty and null configuration values are mixed up")
	}
}

func TestCountsBounded(t *testing.T) {
	var c Counts
	for i := 0; i < maxCounts+10; i++ {
		c.add(UnknownType, uint64(100+i), 0)
	}
	c.add(UnknownType, 100, 0)
	if len(c.Records) != maxCounts || c.Other != 10 || c.Total() != maxCounts+11 || c.N(UnknownType, 100, 0) != 2 {
		t.Errorf("%d entries, other %d, total %d", len(c.Records), c.Other, c.Total())
	}
	out, err := json.Marshal(c)
	if err != nil || !bytes.Contains(out, []byte(`"reason":"unknown_type"`)) {
		t.Errorf("json: %s %v", out, err)
	}
}

// TestRunFields reads the run of a broker from built records: every version of
// the registration, with and without log directories, and a registration whose
// end is unreadable.
func TestRunFields(t *testing.T) {
	inc := [16]byte{1, 2, 3}
	d1, d2 := [16]byte{9}, [16]byte{8}
	var b []byte
	b = append(b, batch(20, 1, 0, 0,
		frame(0, 3, i32(4), []byte{0}, inc[:], i64(77), uvar(1), uvar(1), uvar(0), []byte{1, 0}, tagged(uvar(0), append(uvar(3), append(d1[:], d2[:]...)...))),
		frame(0, 4, i32(5), []byte{0}, inc[:], i64(78), uvar(2), cstr("PLAINTEXT"), cstr("h"), []byte{0x23, 0x84, 0, 0}, uvar(0), uvar(1), cstr("r"), []byte{1, 0}, tagged()),
		frame(0, 1, i32(6), inc[:], i64(79), uvar(1), uvar(1), uvar(0), []byte{1, 0}, tagged()),
		frame(0, 3, i32(7), []byte{0}, inc[:], i64(80), uvar(1), uvar(1)), // cut in the features
		frame(17, 0, i32(4), i64(77), tagged(uvar(0), []byte{1}, uvar(1), []byte{1})),
		frame(17, 0, i32(4), i64(77), tagged(uvar(1), []byte{0xff})),
	)...)
	res, got, counts := decode(t, b)
	if counts.Total() != 0 || len(got) != 6 {
		t.Fatalf("%+v, %d changes, %+v", res, len(got), counts)
	}
	if c := got[0]; !c.RunKnown || c.BrokerID != 4 || c.Incarnation != inc || c.BrokerEpoch != 77 || len(c.LogDirs) != 2 || c.LogDirs[0] != d1 || c.LogDirs[1] != d2 {
		t.Errorf("v3: %+v", c)
	}
	if c := got[1]; !c.RunKnown || c.BrokerEpoch != 78 || c.LogDirs != nil {
		t.Errorf("v4 without directories: %+v", c)
	}
	if c := got[2]; !c.RunKnown || c.BrokerEpoch != 79 || c.LogDirs != nil {
		t.Errorf("v1: %+v", c)
	}
	if c := got[3]; c.RunKnown || c.BrokerID != 7 || c.BrokerEpoch != 0 || c.Incarnation != [16]byte{} {
		t.Errorf("unreadable end: %+v", c)
	}
	if c := got[4]; c.BrokerEpoch != 77 || c.Fenced != 1 || c.Shutdown != 1 {
		t.Errorf("change: %+v", c)
	}
	if c := got[5]; c.Shutdown != -1 || c.Fenced != 0 {
		t.Errorf("change out of shutdown: %+v", c)
	}
}

// TestUnregisterEpoch: the epoch of the session an UnregisterBroker ends is decoded; a record that stops after the id
// (nothing to read for the epoch) keeps the id, epoch 0, and is not counted as incomplete.
func TestUnregisterEpoch(t *testing.T) {
	b := batch(0, 1, 0, 100,
		frame(1, 0, i32(7), []byte{0, 0, 0, 0, 0, 0, 1, 2}, uvar(0)),
		frame(1, 0, i32(8)),
	)
	_, got, counts := decode(t, b)
	if counts.Total() != 0 || len(got) != 2 {
		t.Fatalf("%d changes, %+v", len(got), counts)
	}
	if got[0].BrokerID != 7 || got[0].BrokerEpoch != 258 || got[1].BrokerID != 8 || got[1].BrokerEpoch != 0 {
		t.Errorf("%+v / %+v", got[0], got[1])
	}
}
