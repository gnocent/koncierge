package offsetstream

import (
	"encoding/binary"
	"encoding/json"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// Key versions of __consumer_offsets: 0 and 1 are the commit of an offset
// (same layout), 2 the metadata of a classic group. They are the ids of
// CoordinatorRecordType, which Kafka 4 extends with the records of the groups
// that do not commit offsets through the classic protocol (see ignoredKey).
const (
	keyCommitV0 = 0
	keyCommitV1 = 1
	keyGroupV2  = 2
)

// ignoredKey says whether a key version is a record that Kafka writes in __consumer_offsets and
// that tells nothing of an offset or of a classic group: the state of the groups of the consumer
// protocol (KIP-848), of the share groups and of the streams groups, whose members, assignments
// and topology are read from the brokers by the group APIs. They are the ids of the
// CoordinatorRecordType of the group coordinator of Kafka 4.4.0 (read in its jar): 3 to 8
// (consumer group metadata, partition metadata, member metadata, target assignment metadata and
// member, current member assignment), 10 to 15 (share group member metadata, metadata, target
// assignment metadata and member, current member assignment, state partition metadata), 16
// (consumer group regular expression), 17 and 19 to 23 (streams group metadata, member metadata,
// target assignment metadata and member, current member assignment, topology). The ids 9 and 18
// are not in it (types that Kafka removed before its release), and a higher id is a type that a
// later Kafka added: they stay counted as unknown, which says that Kafka wrote something new.
func ignoredKey(v int16) bool {
	switch {
	case v >= 3 && v <= 8, v >= 10 && v <= 17, v >= 19 && v <= 23:
		return true
	}
	return false
}

// Value versions this package reads. The format of the topic is not public: a
// higher version is a value this package does not know how to read.
const (
	commitValueMax = 4
	groupValueMax  = 4
)

// commitKey splits the key of a commit (versions 0 and 1) into the group, the
// topic and the partition, without copying: group and topic point into b.
func commitKey(b []byte) (group, topic []byte, partition int32, ok bool) {
	if len(b) < 2 {
		return nil, nil, 0, false
	}
	p := b[2:]
	if group, p, ok = shortBytes(p); !ok {
		return nil, nil, 0, false
	}
	if topic, p, ok = shortBytes(p); !ok {
		return nil, nil, 0, false
	}
	if len(p) < 4 {
		return nil, nil, 0, false
	}
	return group, topic, int32(binary.BigEndian.Uint32(p)), true
}

// shortBytes reads a string of the classic encoding (int16 length) as bytes.
// A null string is refused: a commit key always has its group and its topic.
func shortBytes(p []byte) (s, rest []byte, ok bool) {
	if len(p) < 2 {
		return nil, nil, false
	}
	n := int(int16(binary.BigEndian.Uint16(p)))
	if n < 0 || len(p) < 2+n {
		return nil, nil, false
	}
	return p[2 : 2+n], p[2+n:], true
}

// commitValue reads the offset and the time of a commit out of its value, for
// the versions 0 to 4, without allocating. kmsg decodes the same bytes (the test
// compares the two on every version) but copies the metadata of the commit into
// a string, which Kafka Streams fills at each commit: 54 ns and an allocation
// against 4 ns and none (BenchmarkCommitValueBy*). A time of zero or below means
// the value does not carry one.
func commitValue(v []byte) (offset, commitMs int64, ok bool) {
	if len(v) < 2 {
		return 0, 0, false
	}
	version := int16(binary.BigEndian.Uint16(v))
	p := v[2:]
	if len(p) < 8 {
		return 0, 0, false
	}
	offset = int64(binary.BigEndian.Uint64(p))
	p = p[8:]
	if version >= 3 { // leader epoch
		if len(p) < 4 {
			return 0, 0, false
		}
		p = p[4:]
	}
	if version >= 4 { // metadata, compact nullable string
		n, k := binary.Uvarint(p)
		if k <= 0 {
			return 0, 0, false
		}
		p = p[k:]
		if n > 0 {
			if uint64(len(p)) < n-1 {
				return 0, 0, false
			}
			p = p[n-1:]
		}
	} else { // metadata, nullable string
		if len(p) < 2 {
			return 0, 0, false
		}
		n := int(int16(binary.BigEndian.Uint16(p)))
		p = p[2:]
		if n > 0 {
			if len(p) < n {
				return 0, 0, false
			}
			p = p[n:]
		}
	}
	if len(p) < 8 {
		return 0, 0, false
	}
	return offset, int64(binary.BigEndian.Uint64(p)), true
}

// TransactionTopic is the other internal topic whose records have a format of their own.
const TransactionTopic = "__transaction_state"

// InternalTopic says whether the records of a topic are read by DecodeKey and DecodeValue.
func InternalTopic(topic string) bool { return topic == Topic || topic == TransactionTopic }

// knownKeys names the records of __consumer_offsets that Kafka 4 writes besides the commit and the classic group (see ignoredKey):
// they are named, not decoded.
var knownKeys = map[int16]string{
	3: "consumer_group_metadata", 4: "consumer_group_partition_metadata", 5: "consumer_group_member_metadata",
	6: "consumer_group_target_assignment_metadata", 7: "consumer_group_target_assignment_member", 8: "consumer_group_current_member_assignment",
	10: "share_group_member_metadata", 11: "share_group_metadata", 12: "share_group_target_assignment_metadata",
	13: "share_group_target_assignment_member", 14: "share_group_current_member_assignment", 15: "share_group_state_partition_metadata",
	16: "consumer_group_regular_expression", 17: "streams_group_metadata", 19: "streams_group_member_metadata",
	20: "streams_group_target_assignment_metadata", 21: "streams_group_target_assignment_member",
	22: "streams_group_current_member_assignment", 23: "streams_group_topology",
}

// kindOf says which record a key of the topic is: its kind, its version, and whether this package decodes it. ok is false for a key
// that is cut, or whose version nobody here knows.
func kindOf(topic string, key []byte) (kind string, version int16, decoded, ok bool) {
	if len(key) < 2 {
		return "", 0, false, false
	}
	version = int16(binary.BigEndian.Uint16(key))
	if topic == TransactionTopic {
		if version == 0 {
			return "transaction_metadata", version, true, true
		}
		return "", version, false, false
	}
	switch version {
	case keyCommitV0, keyCommitV1:
		return "offset_commit", version, true, true
	case keyGroupV2:
		return "group_metadata", version, true, true
	}
	if name, known := knownKeys[version]; known {
		return name, version, false, true
	}
	return "", version, false, false
}

func jsonText(v any) (string, bool) {
	b, err := json.Marshal(v)
	return string(b), err == nil
}

// undecoded is the text of a record that Kafka writes and that this package names without reading it.
func undecoded(kind string, version int16) (string, bool) {
	return jsonText(map[string]any{"type": kind, "version": version, "decoded": false})
}

// DecodeKey reads the key of a record of an internal topic as JSON. A record of a kind that is known and not decoded is named
// (ok); an unknown kind or a key that is cut gives ok false, with a text that says what could be told (the version).
func DecodeKey(topic string, key []byte) (text string, ok bool) {
	kind, version, decoded, known := kindOf(topic, key)
	if !known {
		if len(key) < 2 {
			return "", false
		}
		text, _ = jsonText(map[string]any{"type": "unknown", "version": version})
		return text, false
	}
	if !decoded {
		return undecoded(kind, version)
	}
	switch kind {
	case "offset_commit":
		var k kmsg.OffsetCommitKey
		if k.ReadFrom(key) != nil {
			return "", false
		}
		return jsonText(map[string]any{"type": kind, "version": k.Version, "group": k.Group, "topic": k.Topic, "partition": k.Partition})
	case "group_metadata":
		var k kmsg.GroupMetadataKey
		if k.ReadFrom(key) != nil {
			return "", false
		}
		return jsonText(map[string]any{"type": kind, "version": k.Version, "group": k.Group})
	default:
		var k kmsg.TxnMetadataKey
		if k.ReadFrom(key) != nil {
			return "", false
		}
		return jsonText(map[string]any{"type": kind, "version": k.Version, "transactional_id": k.TransactionalID})
	}
}

// DecodeValue reads the value of a record of an internal topic as JSON; the key says which record it is. What a client wrote
// (the metadata of a commit, the subscription and the assignment of a member) is never given: only its size.
func DecodeValue(topic string, key, value []byte) (text string, ok bool) {
	kind, version, decoded, known := kindOf(topic, key)
	if !known {
		return "", false
	}
	if !decoded {
		return undecoded(kind, version)
	}
	switch kind {
	case "offset_commit":
		var v kmsg.OffsetCommitValue
		if v.ReadFrom(value) != nil {
			return "", false
		}
		out := map[string]any{"type": kind, "version": v.Version, "offset": v.Offset, "metadata_size": len(v.Metadata), "commit_timestamp": v.CommitTimestamp}
		if v.Version >= 3 {
			out["leader_epoch"] = v.LeaderEpoch
		}
		if v.Version == 1 {
			out["expire_timestamp"] = v.ExpireTimestamp
		}
		return jsonText(out)
	case "group_metadata":
		var v kmsg.GroupMetadataValue
		if v.ReadFrom(value) != nil {
			return "", false
		}
		members := make([]map[string]any, 0, len(v.Members))
		for _, m := range v.Members {
			mo := map[string]any{"member_id": m.MemberID, "client_id": m.ClientID, "client_host": m.ClientHost,
				"session_timeout_ms": m.SessionTimeoutMillis, "rebalance_timeout_ms": m.RebalanceTimeoutMillis,
				"subscription_size": len(m.Subscription), "assignment_size": len(m.Assignment)}
			if m.InstanceID != nil {
				mo["instance_id"] = *m.InstanceID
			}
			members = append(members, mo)
		}
		out := map[string]any{"type": kind, "version": v.Version, "protocol_type": v.ProtocolType, "generation": v.Generation, "protocol": v.Protocol, "leader": v.Leader, "members": members}
		if v.Version >= 2 {
			out["current_state_timestamp"] = v.CurrentStateTimestamp
		}
		return jsonText(out)
	default:
		var v kmsg.TxnMetadataValue
		if v.ReadFrom(value) != nil {
			return "", false
		}
		topics := make([]map[string]any, 0, len(v.Topics))
		for _, t := range v.Topics {
			topics = append(topics, map[string]any{"topic": t.Topic, "partitions": t.Partitions})
		}
		return jsonText(map[string]any{"type": kind, "version": v.Version, "producer_id": v.ProducerID, "producer_epoch": v.ProducerEpoch,
			"timeout_ms": v.TimeoutMillis, "state": v.State.String(), "topics": topics,
			"last_update_timestamp": v.LastUpdateTimestamp, "start_timestamp": v.StartTimestamp})
	}
}
