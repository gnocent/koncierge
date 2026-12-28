// Package metalog reads the metadata log of a KRaft cluster, __cluster_metadata,
// as a Fetch on a controller returns it, and turns the records that date an
// event into Changes: a topic created or removed, a configuration set or
// removed, a broker registered, unregistered, fenced or unfenced, the leader,
// the ISR or the replicas of a partition changed.
//
// The format of the log is Kafka's own, not a public one. This package decodes
// by hand the seven record types above for the versions of Kafka 3.9.2 and
// 4.4.0 (listed at knownTypes). Every other type that Kafka defines is ignored;
// a type Kafka does not define, a version above those known, a record that
// ends before its fields do and a compressed batch are counted, never fatal.
package metalog

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// RecordType is the type of a metadata record, the second number of its frame.
type RecordType uint16

// The seven types read. The numbers are the apiKey of the JSON schemas of
// kafka-metadata (common/metadata/*Record.json), the same in 3.9.2 and 4.4.0.
const (
	TypeRegisterBroker           RecordType = 0
	TypeUnregisterBroker         RecordType = 1
	TypeTopic                    RecordType = 2
	TypeConfig                   RecordType = 4
	TypePartitionChange          RecordType = 5
	TypeRemoveTopic              RecordType = 9
	TypeBrokerRegistrationChange RecordType = 17
)

// The records Kafka defines, with the highest version of each in 3.9.2 or in
// 4.4.0 (the two lists agree except for the versions of RegisterBroker, 3 then
// 4, and BrokerRegistrationChange, 2 then 3, and for ClearElr and
// UnregisterController, which only 4.4.0 has). Read, with `unzip` in the
// images apache/kafka:3.9.2 and 4.4.0, from the "apiKey" and "validVersions" of
// common/metadata/*Record.json in kafka-metadata-<version>.jar; the enumeration
// MetadataRecordType of the same jar names the same types. Numbers 6, 13 and 16
// are in neither. A type of the list that is not one of the seven is ignored,
// whatever its version.
var knownTypes = map[RecordType]uint16{
	0: 4, 1: 0, 2: 0, 3: 2, 4: 0, 5: 2, 7: 0, 8: 0, 9: 0, 10: 0, 11: 0, 12: 0, 14: 0,
	15: 0, 17: 3, 18: 0, 19: 0, 20: 0, 21: 0, 22: 0, 23: 0, 24: 0, 25: 0, 26: 0, 27: 0,
	28: 0, 29: 0,
}

// Unreadable stands for the type or the version of a record whose frame ended
// before it, or whose number is too large to be one.
const Unreadable = math.MaxUint16

// Leader values of a PartitionChange (Kafka's own).
const (
	LeaderUnchanged int32 = -2
	NoLeader        int32 = -1
)

// Change is one record of the log that dates an event. Which fields are set
// depends on Type; the others stay at their zero value.
//
//	TypeTopic                    TopicID, TopicName
//	TypeRemoveTopic              TopicID
//	TypeConfig                   ResourceType, ResourceName, ConfigKey, ConfigValue
//	TypeRegisterBroker           BrokerID; when RunKnown: Incarnation, BrokerEpoch, LogDirs
//	TypeUnregisterBroker         BrokerID, BrokerEpoch (0 when the record stops after the id)
//	TypeBrokerRegistrationChange BrokerID, BrokerEpoch, Fenced, Shutdown
//	TypePartitionChange          TopicID, Partition, Leader, ISR, Replicas, Removing, Adding
type Change struct {
	Offset  int64      // offset of the record in the log
	TimeMs  int64      // when the controller appended it, ms since the epoch
	Type    RecordType // as in the frame
	Version uint16     // as in the frame

	TopicID   [16]byte
	TopicName string
	Partition int32
	BrokerID  int32

	// ConfigValue is nil when the record removes the key, which is not the
	// same as an empty value. ResourceType is Kafka's ConfigResource.Type
	// (2 topic, 4 broker).
	ResourceType int8
	ResourceName string
	ConfigKey    string
	ConfigValue  *string

	// Incarnation, BrokerEpoch and LogDirs are what a registration says of the
	// run of a broker (its incarnation, the epoch of its session, the UUIDs of
	// its log directories, nil when the record has none: before Kafka 3.7 or a
	// metadata.version without them). RunKnown is true when the whole record
	// was read; when its end is unreadable the three stay empty and nothing
	// is counted, BrokerID is still good. BrokerEpoch is also set on
	// TypeBrokerRegistrationChange and TypeUnregisterBroker.
	Incarnation [16]byte
	BrokerEpoch int64
	LogDirs     [][16]byte
	RunKnown    bool

	// Shutdown, on a registration change, is 1 when the record puts the
	// broker in controlled shutdown, -1 when it takes it out, 0 when it says
	// nothing of it.
	Shutdown int8

	// Fenced is 1 when the broker is fenced, -1 when it is unfenced, 0 when
	// the record does not say.
	Fenced int8

	// Leader is the new leader, NoLeader, or LeaderUnchanged when the record
	// does not change it. For the four lists, nil means the record does not
	// change them and a non-nil list, possibly empty, is the new value.
	Leader   int32
	ISR      []int32
	Replicas []int32
	Removing []int32
	Adding   []int32
}

// Reason tells why a record was counted instead of decoded.
type Reason string

const (
	// UnknownType: the type is not one Kafka 3.9.2 or 4.4.0 defines.
	UnknownType Reason = "unknown_type"
	// FutureVersion: one of the seven types, in a version above the known ones.
	FutureVersion Reason = "future_version"
	// Incomplete: the record, or its frame, ends before its fields do.
	Incomplete Reason = "incomplete"
)

// Count is the number of records counted for a reason, a type and a version.
type Count struct {
	Reason  Reason `json:"reason"`
	Type    uint16 `json:"type"`
	Version uint16 `json:"version"`
	N       int64  `json:"n"`
}

// maxCounts bounds the distinct (reason, type, version) kept; the records
// beyond it go to Other. A real log never gets near it.
const maxCounts = 64

// Counts is what Decode left aside, kept across calls by the caller. It is not
// safe for concurrent use.
type Counts struct {
	// Compressed is the number of batches skipped for being compressed. Their
	// records are not decoded.
	Compressed int64   `json:"compressed_batches,omitempty"`
	Records    []Count `json:"records,omitempty"`
	// Other is the number of records counted beyond maxCounts distinct entries.
	Other int64 `json:"other,omitempty"`
}

func (c *Counts) add(r Reason, typ, ver uint64) {
	t, v := clamp16(typ), clamp16(ver)
	for i := range c.Records {
		if e := &c.Records[i]; e.Reason == r && e.Type == t && e.Version == v {
			e.N++
			return
		}
	}
	if len(c.Records) >= maxCounts {
		c.Other++
		return
	}
	c.Records = append(c.Records, Count{Reason: r, Type: t, Version: v, N: 1})
}

func clamp16(x uint64) uint16 {
	if x >= Unreadable {
		return Unreadable
	}
	return uint16(x)
}

// N returns the number of records counted for this reason, type and version.
func (c *Counts) N(r Reason, typ, ver uint16) int64 {
	for _, e := range c.Records {
		if e.Reason == r && e.Type == typ && e.Version == ver {
			return e.N
		}
	}
	return 0
}

// Total returns the number of records counted, whatever the reason.
func (c *Counts) Total() int64 {
	n := c.Other
	for _, e := range c.Records {
		n += e.N
	}
	return n
}

// Result tells how far Decode went.
type Result struct {
	// Next is the offset that follows the last complete batch, where the next
	// Fetch starts; -1 when b holds no complete batch.
	Next int64
	// Epoch is the leader epoch (PartitionLeaderEpoch) of that batch; -1 when
	// b holds no complete batch.
	Epoch int32
}

const (
	batchOverhead = 12 // base offset and length: what is read before the batch
	batchMinLen   = 49 // length of a batch without records
	attrCodec     = 7
	attrControl   = 0x20
)

// ErrBatch is wrapped by the error Decode returns for a batch it cannot read
// at all (a length too short for a batch, a magic other than 2). Nothing
// after it can be trusted: the caller stops and says so.
var ErrBatch = errors.New("metalog: unreadable record batch")

// Decode reads the record batches of b, as a Fetch returns them, and calls fn
// with a Change for each record of the seven types, in order. A batch cut short
// at the end of b (MaxBytes does that) is ignored. Control batches are skipped;
// compressed batches are skipped and counted; records that cannot be decoded
// are counted in counts, which must not be nil. Result tells which offset to
// ask next; on an error, Result still covers the batches before the bad one.
func Decode(b []byte, counts *Counts, fn func(Change)) (Result, error) {
	res := Result{Next: -1, Epoch: -1}
	for len(b) >= batchOverhead {
		length := int32(binary.BigEndian.Uint32(b[8:12]))
		if length < batchMinLen {
			return res, fmt.Errorf("%w: length %d", ErrBatch, length)
		}
		if int64(batchOverhead)+int64(length) > int64(len(b)) {
			return res, nil // cut by MaxBytes
		}
		var rb kmsg.RecordBatch
		if err := rb.UnsafeReadFrom(b[:batchOverhead+int(length)]); err != nil {
			return res, fmt.Errorf("%w: %v", ErrBatch, err)
		}
		if rb.Magic != 2 {
			return res, fmt.Errorf("%w: magic %d", ErrBatch, rb.Magic)
		}
		b = b[batchOverhead+int(length):]
		res.Next = rb.FirstOffset + int64(rb.LastOffsetDelta) + 1
		res.Epoch = rb.PartitionLeaderEpoch
		switch {
		case rb.Attributes&attrControl != 0:
		case rb.Attributes&attrCodec != 0:
			counts.Compressed++
		default:
			decodeRecords(&rb, counts, fn)
		}
	}
	return res, nil
}

// decodeRecords walks the records of an uncompressed batch.
func decodeRecords(rb *kmsg.RecordBatch, counts *Counts, fn func(Change)) {
	rest := rb.Records
	for i := int32(0); i < rb.NumRecords; i++ {
		l, k := binary.Varint(rest)
		if k <= 0 || l < 0 || l > int64(len(rest)-k) {
			// The framing of the records is lost: the rest of the batch
			// cannot be told apart, so it counts as one.
			counts.add(Incomplete, Unreadable, Unreadable)
			return
		}
		var rec kmsg.Record
		err := rec.UnsafeReadFrom(rest[:k+int(l)])
		rest = rest[k+int(l):]
		if err != nil {
			counts.add(Incomplete, Unreadable, Unreadable)
			continue
		}
		c := Change{
			Offset: rb.FirstOffset + int64(rec.OffsetDelta),
			TimeMs: rb.FirstTimestamp + rec.TimestampDelta64,
		}
		if decodeValue(rec.Value, &c, counts) {
			fn(c)
		}
	}
}

// decodeValue reads the frame of a record (version 1, type, version) and, for
// the seven types, its fields into c. It returns false when there is nothing to
// report, after counting what has to be counted.
// secretName says whether a setting holds a secret, by its name: the log does not say which are sensitive.
func secretName(key string) bool {
	return slices.ContainsFunc([]string{"password", "jaas.config", "secret", "keystore.key", "certificate.chain"},
		func(part string) bool { return strings.Contains(key, part) })
}

func decodeValue(v []byte, c *Change, counts *Counts) bool {
	r := reader{b: v}
	if frame := r.uvar(); r.bad || frame != 1 {
		counts.add(Incomplete, Unreadable, Unreadable)
		return false
	}
	typ := r.uvar()
	if r.bad {
		counts.add(Incomplete, Unreadable, Unreadable)
		return false
	}
	ver := r.uvar()
	if r.bad {
		counts.add(Incomplete, typ, Unreadable)
		return false
	}
	maxVer, known := knownTypes[RecordType(typ)]
	if typ >= Unreadable || !known {
		counts.add(UnknownType, typ, ver)
		return false
	}
	t := RecordType(typ)
	switch t {
	case TypeRegisterBroker, TypeUnregisterBroker, TypeTopic, TypeConfig,
		TypePartitionChange, TypeRemoveTopic, TypeBrokerRegistrationChange:
	default:
		return false // defined by Kafka, not read here
	}
	if ver > uint64(maxVer) {
		counts.add(FutureVersion, typ, ver)
		return false
	}
	c.Type, c.Version, c.Leader = t, uint16(ver), LeaderUnchanged
	switch t {
	case TypeTopic:
		c.TopicName = r.str()
		c.TopicID = r.uuid()
	case TypeRemoveTopic:
		c.TopicID = r.uuid()
	case TypeConfig:
		c.ResourceType = r.i8()
		c.ResourceName = r.str()
		c.ConfigKey = r.str()
		c.ConfigValue = r.nullableStr()
		if c.ConfigValue != nil && secretName(c.ConfigKey) {
			c.ConfigValue = new(string)
		}
	case TypeUnregisterBroker:
		c.BrokerID = r.i32()
		if !r.bad {
			// The epoch of the session it ends, read on a copy: a record that stops after the id keeps it, epoch 0.
			rest := reader{b: r.b}
			if e := rest.i64(); !rest.bad {
				c.BrokerEpoch = e
			}
		}
	case TypeRegisterBroker:
		c.BrokerID = r.i32()
		if !r.bad {
			// The rest is read on a copy: if it is unreadable the record stays
			// a registration of the broker, without its run.
			rest := reader{b: r.b}
			readRun(&rest, c, ver)
			if rest.bad {
				c.Incarnation, c.BrokerEpoch, c.LogDirs, c.RunKnown = [16]byte{}, 0, nil, false
			}
		}
	case TypeBrokerRegistrationChange:
		c.BrokerID = r.i32()
		c.BrokerEpoch = r.i64()
		r.tags(func(tag uint64, d *reader) {
			switch tag {
			case 0:
				c.Fenced = d.i8()
			case 1:
				c.Shutdown = d.i8()
			}
		})
	case TypePartitionChange:
		c.Partition = r.i32()
		c.TopicID = r.uuid()
		r.tags(func(tag uint64, d *reader) {
			switch tag {
			case 0:
				c.ISR = d.nullableI32s()
			case 1:
				c.Leader = d.i32()
			case 2:
				c.Replicas = d.nullableI32s()
			case 3:
				c.Removing = d.nullableI32s()
			case 4:
				c.Adding = d.nullableI32s()
			}
		})
	}
	if r.bad {
		counts.add(Incomplete, typ, ver)
		return false
	}
	return true
}

// readRun reads a registration after its broker id: the fields in the order of
// the schema, then the tagged log directories (tag 0, from version 3).
func readRun(r *reader, c *Change, ver uint64) {
	if ver >= 2 {
		r.i8() // IsMigratingZkBroker
	}
	c.Incarnation = r.uuid()
	c.BrokerEpoch = r.i64()
	for n, ok := r.size(); ok && n > 0 && !r.bad; n-- { // endpoints
		r.str()
		r.str()
		r.take(4) // port, security protocol
		r.tags(func(uint64, *reader) {})
	}
	for n, ok := r.size(); ok && n > 0 && !r.bad; n-- { // features
		r.str()
		r.take(4) // min and max version
		r.tags(func(uint64, *reader) {})
	}
	r.nullableStr() // rack
	r.take(1)       // fenced
	if ver >= 1 {
		r.take(1) // in controlled shutdown
	}
	r.tags(func(tag uint64, d *reader) {
		if tag == 0 {
			c.LogDirs = d.uuids()
		}
	})
	c.RunKnown = !r.bad
}

// reader reads the compact encoding of the flexible versions. After the first
// short read bad is set, every later read returns the zero value, and the
// caller checks bad once at the end.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) take(n int) []byte {
	if r.bad || n < 0 || n > len(r.b) {
		r.bad = true
		return nil
	}
	x := r.b[:n]
	r.b = r.b[n:]
	return x
}

func (r *reader) i8() int8 {
	if x := r.take(1); x != nil {
		return int8(x[0])
	}
	return 0
}

func (r *reader) i32() int32 {
	if x := r.take(4); x != nil {
		return int32(binary.BigEndian.Uint32(x))
	}
	return 0
}

func (r *reader) i64() int64 {
	if x := r.take(8); x != nil {
		return int64(binary.BigEndian.Uint64(x))
	}
	return 0
}

// uuids reads a compact array of UUIDs; null or empty gives nil.
func (r *reader) uuids() [][16]byte {
	n, ok := r.size()
	if !ok || r.bad || n == 0 {
		return nil
	}
	if n > len(r.b)/16 {
		r.bad = true
		return nil
	}
	out := make([][16]byte, n)
	for i := range out {
		out[i] = r.uuid()
	}
	return out
}

func (r *reader) uuid() (id [16]byte) {
	copy(id[:], r.take(16))
	return id
}

func (r *reader) uvar() uint64 {
	if r.bad {
		return 0
	}
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.bad = true
		return 0
	}
	r.b = r.b[n:]
	return v
}

// size reads the length of a compact string or array, which is stored plus
// one: 0 is null. ok is false for null.
func (r *reader) size() (n int, ok bool) {
	u := r.uvar()
	if u == 0 || r.bad {
		return 0, false
	}
	if u-1 > uint64(len(r.b)) { // each element takes at least a byte
		r.bad = true
		return 0, false
	}
	return int(u - 1), true
}

// str reads a compact string; a null one reads as empty.
func (r *reader) str() string {
	s := r.nullableStr()
	if s == nil {
		return ""
	}
	return *s
}

func (r *reader) nullableStr() *string {
	n, ok := r.size()
	if !ok {
		return nil
	}
	x := r.take(n)
	if r.bad {
		return nil
	}
	s := string(x)
	return &s
}

// nullableI32s reads a compact array of int32. Null gives nil, an empty array
// a non-nil empty slice.
func (r *reader) nullableI32s() []int32 {
	n, ok := r.size()
	if !ok || r.bad {
		return nil
	}
	if n > len(r.b)/4 {
		r.bad = true
		return nil
	}
	out := make([]int32, n)
	for i := range out {
		out[i] = r.i32()
	}
	return out
}

// tags reads the tagged fields that end a flexible record and calls fn with
// the data of each, as a reader of its own; the tags fn leaves alone are
// skipped by their size. A field that fn cannot read to its end makes r bad.
func (r *reader) tags(fn func(tag uint64, data *reader)) {
	n := r.uvar()
	for i := uint64(0); i < n && !r.bad; i++ {
		tag, size := r.uvar(), r.uvar()
		if size > uint64(len(r.b)) {
			r.bad = true
			return
		}
		d := reader{b: r.take(int(size))}
		fn(tag, &d)
		if d.bad {
			r.bad = true
		}
	}
}
