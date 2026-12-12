package metalogtest

import (
	"encoding/binary"
	"hash/crc32"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// The builders of this file make what a controller writes to __cluster_metadata:
// the value of a record (the frame, the type and the version, then the fields)
// and the batches around such values. The seven types of internal/metalog are
// covered, in the version 3.9.2 and 4.4.0 both read. A field that the decoder
// does not read is filled in with a plausible value.

func uvar(x uint64) []byte { return binary.AppendUvarint(nil, x) }

func i32(x int32) []byte { return binary.BigEndian.AppendUint32(nil, uint32(x)) }

func i64(x int64) []byte { return binary.BigEndian.AppendUint64(nil, uint64(x)) }

// cstr is a compact string.
func cstr(s string) []byte { return append(uvar(uint64(len(s))+1), s...) }

// cnull is a compact nullable string: nil is null.
func cnull(s *string) []byte {
	if s == nil {
		return uvar(0)
	}
	return cstr(*s)
}

// cI32s is a compact array of int32; nil is the empty array.
func cI32s(x []int32) []byte {
	b := uvar(uint64(len(x)) + 1)
	for _, v := range x {
		b = append(b, i32(v)...)
	}
	return b
}

// frame is a record value: frame version 1, type, version, then the fields.
func frame(typ, ver uint64, fields ...[]byte) []byte {
	b := append(append(uvar(1), uvar(typ)...), uvar(ver)...)
	for _, f := range fields {
		b = append(b, f...)
	}
	return b
}

// tagged is the tagged fields of a flexible record, as pairs (tag, data).
func tagged(pairs ...[]byte) []byte {
	b := uvar(uint64(len(pairs) / 2))
	for i := 0; i < len(pairs); i += 2 {
		b = append(b, pairs[i]...)
		b = append(b, uvar(uint64(len(pairs[i+1])))...)
		b = append(b, pairs[i+1]...)
	}
	return b
}

// TopicRecord is the creation of a topic (type 2).
func TopicRecord(name string, id [16]byte) []byte {
	return frame(2, 0, cstr(name), id[:], tagged())
}

// RemoveTopicRecord is the deletion of a topic (type 9).
func RemoveTopicRecord(id [16]byte) []byte {
	return frame(9, 0, id[:], tagged())
}

// ConfigRecord sets a configuration key of a topic (resource type 2) or of a
// broker (4), or removes it when value is nil (type 4). An empty resource name
// is the default of the cluster.
func ConfigRecord(resourceType int8, resourceName, key string, value *string) []byte {
	return frame(4, 0, []byte{byte(resourceType)}, cstr(resourceName), cstr(key), cnull(value), tagged())
}

// RegisterBrokerRecord is a broker that registers (type 0, version 3).
func RegisterBrokerRecord(id int32) []byte {
	return RegisterBrokerRun(id, 3, [16]byte{}, 1, nil)
}

// RegisterBrokerRun is a registration of a given version (0 to 4) with the
// incarnation, the epoch and the log directories (from version 3, a tagged
// field; none when dirs is empty). It has one endpoint and one feature, a rack.
func RegisterBrokerRun(id int32, version uint64, incarnation [16]byte, epoch int64, dirs [][16]byte) []byte {
	fields := [][]byte{i32(id)}
	if version >= 2 {
		fields = append(fields, []byte{0}) // not migrating
	}
	fields = append(fields, incarnation[:], i64(epoch),
		uvar(2), cstr("PLAINTEXT"), cstr("kc-n"), []byte{0x23, 0x84, 0, 0}, uvar(0), // one endpoint
		uvar(2), cstr("metadata.version"), []byte{0, 1, 0, 20}, uvar(0), // one feature
		cstr("r1")) // rack
	if version >= 1 {
		fields = append(fields, []byte{1, 0}) // fenced, not in controlled shutdown
	} else {
		fields = append(fields, []byte{1})
	}
	var t [][]byte
	if version >= 3 && len(dirs) > 0 {
		a := uvar(uint64(len(dirs)) + 1)
		for _, d := range dirs {
			a = append(a, d[:]...)
		}
		t = append(t, uvar(0), a)
	}
	return frame(0, version, append(fields, tagged(t...))...)
}

// UnregisterBrokerRecord is a broker that leaves for good (type 1).
func UnregisterBrokerRecord(id int32) []byte {
	return frame(1, 0, i32(id), i64(1), tagged())
}

// BrokerRegistrationChangeRecord changes the state of a broker (type 17):
// fenced is 1 to fence it, -1 to unfence it, 0 to say nothing of it.
func BrokerRegistrationChangeRecord(id int32, fenced int8) []byte {
	var t [][]byte
	if fenced != 0 {
		t = append(t, uvar(0), []byte{byte(fenced)})
	}
	return frame(17, 0, i32(id), i64(1), tagged(t...))
}

// BrokerRegistrationChangeRun is a change of registration with the epoch of the
// session it concerns: fenced and shutdown are 1, -1 or 0 (not in the record).
func BrokerRegistrationChangeRun(id int32, epoch int64, fenced, shutdown int8) []byte {
	var t [][]byte
	if fenced != 0 {
		t = append(t, uvar(0), []byte{byte(fenced)})
	}
	if shutdown != 0 {
		t = append(t, uvar(1), []byte{byte(shutdown)})
	}
	return frame(17, 0, i32(id), i64(epoch), tagged(t...))
}

// UnknownRecord is a record of a type or a version that the decoder does not
// know, with no field: the decoder counts it.
func UnknownRecord(typ, version uint64) []byte {
	return frame(typ, version, tagged())
}

// PartitionChange is what a PartitionChangeRecord says. A nil list, and a nil
// Leader, are not in the record: the record does not change them.
type PartitionChange struct {
	Leader   *int32 // -1 for no leader
	ISR      []int32
	Replicas []int32
	Removing []int32
	Adding   []int32
}

// Leader is a *int32 for PartitionChange.
func Leader(id int32) *int32 { return &id }

// PartitionChangeRecord is a change of a partition (type 5, version 1).
func PartitionChangeRecord(topic [16]byte, partition int32, c PartitionChange) []byte {
	var t [][]byte
	if c.ISR != nil {
		t = append(t, uvar(0), cI32s(c.ISR))
	}
	if c.Leader != nil {
		t = append(t, uvar(1), i32(*c.Leader))
	}
	if c.Replicas != nil {
		t = append(t, uvar(2), cI32s(c.Replicas))
	}
	if c.Removing != nil {
		t = append(t, uvar(3), cI32s(c.Removing))
	}
	if c.Adding != nil {
		t = append(t, uvar(4), cI32s(c.Adding))
	}
	return frame(5, 1, i32(partition), topic[:], tagged(t...))
}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// Batch builds the batch a controller would write: the records hold the given
// values from firstOffset on, all dated timeMs, written under the leader epoch
// epoch. At least one value is needed.
func Batch(firstOffset int64, epoch int32, timeMs int64, values ...[]byte) []byte {
	return batch(0, firstOffset, epoch, timeMs, values...)
}

// ControlBatch builds the batch that a leader writes first in its epoch (a control
// batch of one record, the leader change): the readers of the log read past it.
func ControlBatch(firstOffset int64, epoch int32, timeMs int64) []byte {
	return batch(0x20, firstOffset, epoch, timeMs, []byte{0, 0, 0, 0})
}

func batch(attributes int16, firstOffset int64, epoch int32, timeMs int64, values ...[]byte) []byte {
	if len(values) == 0 {
		panic("metalogtest: a batch needs a record")
	}
	var recs []byte
	for i, v := range values {
		body := make([]byte, 0, len(v)+16)
		body = append(body, 0)                          // attributes
		body = binary.AppendVarint(body, 0)             // timestamp delta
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
	rb.Attributes = attributes
	rb.Length = int32(49 + len(recs))
	rb.PartitionLeaderEpoch = epoch
	rb.LastOffsetDelta = int32(len(values) - 1)
	rb.FirstTimestamp = timeMs
	rb.MaxTimestamp = timeMs
	rb.NumRecords = int32(len(values))
	rb.Records = recs
	b := rb.AppendTo(nil)
	binary.BigEndian.PutUint32(b[17:21], crc32.Checksum(b[21:], castagnoli))
	return b
}
