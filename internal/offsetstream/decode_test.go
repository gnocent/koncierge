package offsetstream

import (
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// The hand decoder of the value of a commit reads what kmsg reads, on every
// value version and every kind of metadata (none, null, short, long), and
// refuses every cut of it without panicking.
func TestTheValueOfACommitIsReadAsKmsgReadsIt(t *testing.T) {
	for version := int16(0); version <= commitValueMax; version++ {
		for _, meta := range []string{"", "m", "a metadata that is a little longer than the others, 0123456789"} {
			v := kmsg.OffsetCommitValue{Version: version, Offset: 1234567890123, LeaderEpoch: 7, Metadata: meta,
				CommitTimestamp: 1_731_000_000_123, ExpireTimestamp: 1_731_999_999_999}
			raw := v.AppendTo(nil)

			var want kmsg.OffsetCommitValue
			if err := want.ReadFrom(raw); err != nil {
				t.Fatalf("v%d: kmsg cannot read its own bytes: %v", version, err)
			}
			offset, at, ok := commitValue(raw)
			if !ok || offset != want.Offset || at != want.CommitTimestamp {
				t.Errorf("v%d metadata %q: got %d at %d (%v), kmsg %d at %d", version, meta, offset, at, ok, want.Offset, want.CommitTimestamp)
			}
			for n := 0; n < len(raw); n++ {
				if _, _, ok := commitValue(raw[:n]); ok && n < len(raw)-tailOf(version) {
					t.Errorf("v%d: a value cut to %d of %d bytes was read", version, n, len(raw))
				}
			}
		}
	}
}

// tailOf is what follows the commit time in a value: the expiry of the version
// 1, the (empty) tagged fields of the version 4.
func tailOf(version int16) int {
	switch version {
	case 1:
		return 8
	case 4:
		return 1
	}
	return 0
}

// A null metadata (what a Java client may write) is read like an empty one.
func TestTheValueOfACommitWithNullMetadataIsRead(t *testing.T) {
	// version 3, offset 9, epoch -1, metadata null (-1), time 5
	raw := []byte{0, 3, 0, 0, 0, 0, 0, 0, 0, 9, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 5}
	if offset, at, ok := commitValue(raw); !ok || offset != 9 || at != 5 {
		t.Errorf("got %d at %d (%v)", offset, at, ok)
	}
	// version 4: the compact encoding of a null string is 0
	raw = []byte{0, 4, 0, 0, 0, 0, 0, 0, 0, 9, 0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0, 0, 0, 0, 0, 5, 0}
	if offset, at, ok := commitValue(raw); !ok || offset != 9 || at != 5 {
		t.Errorf("v4: got %d at %d (%v)", offset, at, ok)
	}
}

func TestTheKeyOfACommitIsSplitWithoutCopying(t *testing.T) {
	for _, version := range []int16{0, 1} {
		k := kmsg.OffsetCommitKey{Version: version, Group: "group-é", Topic: "topic.with.dots", Partition: 123456}
		raw := k.AppendTo(nil)
		g, tp, p, ok := commitKey(raw)
		if !ok || string(g) != k.Group || string(tp) != k.Topic || p != k.Partition {
			t.Errorf("v%d: %q %q %d (%v)", version, g, tp, p, ok)
		}
		for n := 0; n < len(raw); n++ {
			if _, _, _, ok := commitKey(raw[:n]); ok {
				t.Errorf("v%d: a key cut to %d of %d bytes was read", version, n, len(raw))
			}
		}
	}
	if _, _, _, ok := commitKey([]byte{0, 1, 0xff, 0xff, 0, 0}); ok {
		t.Error("a null group was read")
	}
}

func BenchmarkCommitValueByHand(b *testing.B) {
	v := kmsg.OffsetCommitValue{Version: 3, Offset: 42, LeaderEpoch: 1, Metadata: "AQAAAAAAAGdSVGJxxxx", CommitTimestamp: 1_731_000_000_000}
	raw := v.AppendTo(nil)
	b.ReportAllocs()
	for b.Loop() {
		commitValue(raw)
	}
}

func BenchmarkCommitValueByKmsg(b *testing.B) {
	v := kmsg.OffsetCommitValue{Version: 3, Offset: 42, LeaderEpoch: 1, Metadata: "AQAAAAAAAGdSVGJxxxx", CommitTimestamp: 1_731_000_000_000}
	raw := v.AppendTo(nil)
	b.ReportAllocs()
	for b.Loop() {
		var out kmsg.OffsetCommitValue
		out.ReadFrom(raw)
	}
}

func BenchmarkCommitKeyByHand(b *testing.B) {
	k := kmsg.OffsetCommitKey{Version: 1, Group: "payments-consumer", Topic: "payments.events", Partition: 17}
	raw := k.AppendTo(nil)
	b.ReportAllocs()
	for b.Loop() {
		commitKey(raw)
	}
}

func BenchmarkCommitKeyByKmsg(b *testing.B) {
	k := kmsg.OffsetCommitKey{Version: 1, Group: "payments-consumer", Topic: "payments.events", Partition: 17}
	raw := k.AppendTo(nil)
	b.ReportAllocs()
	for b.Loop() {
		var out kmsg.OffsetCommitKey
		out.ReadFrom(raw)
	}
}
