package kafkaclient

import (
	"encoding/binary"
	"math"
)

// The group of the workers of a Connect cluster (protocol type "connect"): each worker joins with its address and the offset of the
// configuration it has read, and the leader answers with who leads, the same offset and, since the incremental protocol, the delay
// before it rebalances again. Read on a bench in 3.9 and 4.4 (connect.md of the notes of E3b): both ends are in version 2 (protocol
// "sessioned"); versions 0 and 1 are read by the code of Kafka and have the same start. A form that is not known leaves the fields empty.

// ConnectWorker is what a member of a group of workers says of itself and of the assignment it got. Not part of any answer or journal.
type ConnectWorker struct {
	// URL and ConfigOffset are the member's: the address it announces, the offset of the configuration it read. Empty/zero when the
	// metadata is not known.
	URL          string
	ConfigOffset int64
	// Assigned says that the assignment was read; the rest is its content. Leader is the member id of the leader (the id of a member
	// of the group), LeaderURL its address, AssignError the code of the assignment (0 for none: not 0 means the member's configuration is
	// behind or the assignment was refused).
	Assigned    bool
	Leader      string
	LeaderURL   string
	AssignError int16
	// DelayMs is scheduled-delay: the wait before the next rebalance, in ms; DelayRead is false for version 0, which has none.
	DelayMs   int32
	DelayRead bool
}

// connectReader reads the types of the protocol: big-endian numbers and strings of an int16 length. A short buffer sets bad.
type connectReader struct {
	b   []byte
	bad bool
}

func (r *connectReader) take(n int) []byte {
	if r.bad || n < 0 || n > len(r.b) {
		r.bad = true
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *connectReader) int16() int16 {
	if b := r.take(2); b != nil {
		return int16(binary.BigEndian.Uint16(b))
	}
	return 0
}

func (r *connectReader) int64() int64 {
	if b := r.take(8); b != nil {
		return int64(binary.BigEndian.Uint64(b))
	}
	return 0
}

func (r *connectReader) str() string {
	n := int(r.int16())
	return string(r.take(n))
}

// maxConnectVersion is the last version of the protocol known; a greater one is not read.
const maxConnectVersion = 2

// decodeConnectWorker reads the metadata a worker joined with and its assignment; either may be empty or unknown.
func decodeConnectWorker(metadata, assignment []byte) *ConnectWorker {
	w := &ConnectWorker{}
	if r := (connectReader{b: metadata}); len(metadata) > 0 {
		if v := r.int16(); !r.bad && v >= 0 && v <= maxConnectVersion {
			if url, off := r.str(), r.int64(); !r.bad {
				w.URL, w.ConfigOffset = url, off
			}
		}
	}
	if r := (connectReader{b: assignment}); len(assignment) > 0 {
		v := r.int16()
		code, leader, leaderURL := r.int16(), r.str(), r.str()
		r.int64() // the offset of the configuration: the member's own is the one that is kept
		if r.bad || v < 0 || v > maxConnectVersion {
			return w
		}
		w.Assigned, w.AssignError, w.Leader, w.LeaderURL = true, code, leader, leaderURL
		// Since version 1 the assignment ends with scheduled-delay, an int32 after the lists of connectors and tasks (and of what is
		// revoked): the last four bytes. The lists are not read, which Koncierge has no use for.
		if v >= 1 && len(assignment) >= 4 {
			d := int64(int32(binary.BigEndian.Uint32(assignment[len(assignment)-4:])))
			if d >= 0 && d <= math.MaxInt32 {
				w.DelayMs, w.DelayRead = int32(d), true
			}
		}
	}
	return w
}
