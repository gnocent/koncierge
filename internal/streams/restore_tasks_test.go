package streams

import (
	"strings"
	"testing"
)

// D1: the table of the restoration by task (sub-topology, partition number).
func TestRestoreByTaskTable(t *testing.T) {
	start := int64(1000 * minuteMs)
	min := func(m int64) int64 { return start + m*minuteMs }
	blocked := func(topic string, part int32, sub int, bytes, resume int64) Received {
		return Received{Topic: topic, Partition: part, Sub: sub, Bytes: bytes, Samples: samplesAt(start,
			Sample{0, 100, 1000}, Sample{1, 100, 1500}, Sample{4, 100, 1700}, Sample{resume, 400, 2000})}
	}
	mk := func(instances, held, left, came int, rs ...Received) RestoreCase {
		return RestoreCase{Receiver: "i", Start: start, ReadTo: start + 6*hourMs, Received: rs, Instances: instances, HeldBefore: held, Left: left, Came: came}
	}
	muted := func(part int32, bytes int64) Received {
		return Received{Topic: "m", Partition: part, Bytes: bytes, Samples: quiet(start)}
	}
	local := Received{Topic: "l", Partition: 3, Bytes: 7, Samples: samplesAt(start, Sample{0, 100, 1000}, Sample{1, 400, 1500})}
	lost := blocked("t", 0, 0, 9, 30)
	lost.LostAt = min(20)
	lostAfter := blocked("t", 0, 0, 9, 6)
	lostAfter.LostAt = min(20)
	// a join: topic a is mute, topic b blocked, the bytes carried by a
	joinA := Received{Topic: "a", Partition: 2, Bytes: 4_000_000, Samples: quiet(start)}
	joinB := blocked("b", 2, 0, 0, 8)
	// a blocked topic at the start, then calm: the restoration still has its end
	calm := blocked("t", 0, 0, 5_000_000, 8)
	for _, c := range []struct {
		name    string
		in      RestoreCase
		verdict string
		bytes   int64
		to      int64
	}{
		{"continuous", mk(3, 2, 1, 0, blocked("t", 0, 0, 6_000_000, 6)), VerdictKept, 6_000_000, min(6)},
		{"mute", mk(3, 2, 1, 0, muted(0, 5)), VerdictSilent, 0, 0},
		{"mixed: a witness and a mute task with bytes", mk(3, 2, 1, 0, blocked("t", 0, 0, 5, 6), muted(1, 8)), VerdictSilent, 0, 0},
		{"local disk", mk(3, 2, 1, 0, local), VerdictShort, 0, min(1)},
		{"standby of a part: free and witness, bytes of the witness", mk(3, 2, 1, 0, local, blocked("t", 0, 0, 5, 6)), VerdictKept, 5, min(6)},
		{"pass at +30 s without sample", mk(3, 2, 1, 0, Received{Topic: "t", Bytes: 5}), VerdictOpen, 5, 0},
		{"pass at +75 s with samples that say nothing yet", mk(3, 2, 1, 0, Received{Topic: "t", Bytes: 5, Samples: samplesAt(start, Sample{0, 100, 100}, Sample{1, 100, 100})}), VerdictOpen, 5, 0},
		{"pass at +75 s without sample", mk(3, 2, 1, 0, Received{Topic: "t", Bytes: 5}), VerdictOpen, 5, 0},
		{"pod A died at +20 min before its task resumed", mk(3, 2, 1, 0, lost), VerdictRedeploy, 0, 0},
		{"a partition lost after the resumption of its task", mk(3, 2, 1, 0, lostAfter), VerdictKept, 9, min(6)},
		{"a join with a mute topic: the task is a witness, bytes counted", mk(3, 2, 1, 0, joinA, joinB), VerdictKept, 4_000_000, min(8)},
		{"late first then calm topic: kept, never silent", mk(3, 2, 1, 0, calm), VerdictKept, 5_000_000, min(8)},
		{"collection stopped at +30 s, back at +3 h", mk(3, 2, 1, 0, Received{Topic: "t", Bytes: 5, Samples: []Sample{
			{At: start, Commit: 100, End: 100}, {At: start + 30_000, Commit: 100, End: 100}, {At: min(180), Commit: 100, End: 100}}}), VerdictGap, 0, 0},
		{"one message every 5 minutes", mk(3, 2, 1, 0, Received{Topic: "t", Bytes: 5, Samples: everyMessage(start)}), VerdictSilent, 0, 0},
		{"2 to 1", mk(2, 1, 1, 0, blocked("t", 0, 0, 5, 6)), VerdictKept, 5, min(6)},
		{"1 to 1", mk(1, 1, 1, 1, blocked("t", 0, 0, 5, 6)), VerdictKept, 5, min(6)},
		{"1 pod out of 4", mk(4, 3, 1, 1, blocked("t", 0, 0, 5, 6)), VerdictKept, 5, min(6)},
		{"2 pods out of 4", mk(4, 2, 2, 2, blocked("t", 0, 0, 5, 6)), VerdictRedeploy, 5, min(6)},
	} {
		if c.name == "pass at +30 s without sample" {
			c.in.ReadTo = start + 30_000
		}
		if strings.HasPrefix(c.name, "pass at +75 s") {
			c.in.ReadTo = start + 75_000
		}
		r := ReadRestore(c.in)
		if r.Verdict != c.verdict || r.Bytes != c.bytes || r.To != c.to {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}

// everyMessage: one message every 5 minutes, read at once by the group.
func everyMessage(start int64) []Sample {
	var out []Sample
	for m := int64(0); m <= 360; m += 5 {
		out = append(out, Sample{At: start + m*minuteMs, Commit: 100 + m/5, End: 100 + m/5})
	}
	return out
}
