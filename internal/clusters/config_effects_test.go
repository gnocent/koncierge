package clusters

import (
	"reflect"
	"testing"
)

func TestConfigEffects(t *testing.T) {
	ms := func(v int64) *int64 { return &v }
	ratio := 0.4
	parts := func(kept ...int64) []RetentionPartition {
		var out []RetentionPartition
		for i, k := range kept {
			out = append(out, RetentionPartition{Partition: int32(i), Verdict: RetSize, KeptMs: ms(k)})
		}
		return out
	}
	under := &EffectiveRetention{SetMs: week, Counts: map[string]int{RetTime: 3}, FillMax: &ratio}
	early := &EffectiveRetention{SetMs: week, Counts: map[string]int{RetSize: 1, RetTime: 2}, Early: 1,
		Partitions: []RetentionPartition{{Partition: 0, Verdict: RetTime, KeptMs: ms(week)}, {Partition: 1, Verdict: RetSize, KeptMs: ms(dayMs)}}}
	two := &EffectiveRetention{SetMs: week, Counts: map[string]int{RetSize: 2}, Early: 2, Partitions: parts(3*dayMs, 2*dayMs)}
	late := &EffectiveRetention{SetMs: -1, Counts: map[string]int{RetSize: 2}, Partitions: parts(3*dayMs, 2*dayMs)}
	unmeasured := &EffectiveRetention{SetMs: week, Counts: map[string]int{}, Unknown: map[string]int{ReasonNoRate: 1}, FillMax: &ratio}

	in := func(ret *EffectiveRetention) effectInput {
		return effectInput{Partitions: 3, Replicas: 3, Erase: true, Retention: ret}
	}
	compacted := in(nil)
	compacted.Erase = false
	eaten := in(under)
	eaten.Eaten = &effectReader{Group: "billing", BehindMs: 5000}
	replicas := func(n int) effectInput { return effectInput{Replicas: n} }
	ok := func(code string, params map[string]any) *ConfigEffect {
		return &ConfigEffect{OK: true, Code: code, Params: params}
	}
	no := func(level, code string, params map[string]any) *ConfigEffect {
		return &ConfigEffect{Level: level, Code: code, Params: params}
	}

	for _, c := range []struct {
		name, key, value string
		in               effectInput
		want             *ConfigEffect
	}{
		{"no size limit", "retention.bytes", "-1", in(nil), ok("unlimited", nil)},
		{"size limit on a compacted topic", "retention.bytes", "100", compacted, ok("unlimited", nil)},
		{"one partition erased early", "retention.bytes", "100", in(early), no("warn", "size_first", map[string]any{"partitions": 1, "partition": int32(1), "kept_ms": dayMs})},
		{"two erased early", "retention.bytes", "100", in(two), no("warn", "size_first", map[string]any{"partitions": 2, "kept_ms": 2 * dayMs})},
		{"the size decides, nothing lost of the time", "retention.bytes", "100", in(late), ok("size_first", map[string]any{"partitions": 2, "kept_ms": 2 * dayMs})},
		{"limit not reached", "retention.bytes", "100", in(under), ok("not_reached", map[string]any{"fill": 0.4})},
		{"limit not measured", "retention.bytes", "100", in(nil), nil},
		{"a limit reached without a rate", "retention.bytes", "100", in(unmeasured), nil},
		{"time on a compacted topic", "retention.ms", "1000", compacted, ok("not_applied", nil)},
		{"no time limit", "retention.ms", "-1", in(nil), ok("forever", nil)},
		{"a reader at the end", "retention.ms", "1000", eaten, no("bad", "reader_at_end", map[string]any{"group": "billing", "behind_ms": int64(5000)})},
		{"kept by the others", "retention.ms", "1000", in(early), ok("kept", map[string]any{"kept": 2, "of": 3})},
		{"time not measured", "retention.ms", "1000", in(nil), nil},
		{"time, a partition not measured", "retention.ms", "1000", in(unmeasured), nil},
		{"every replica needed", "min.insync.replicas", "3", replicas(3), no("warn", "none_may_stop", map[string]any{"replicas": 3})},
		{"one copy is enough", "min.insync.replicas", "1", replicas(3), no("warn", "one_copy", nil)},
		{"a single replica", "min.insync.replicas", "1", replicas(1), no("warn", "one_copy", nil)},
		{"a broker may stop", "min.insync.replicas", "2", replicas(3), ok("may_stop", map[string]any{"brokers": 1})},
		{"replicas unknown", "min.insync.replicas", "2", replicas(0), nil},
		{"never a stale leader", "unclean.leader.election.enable", "false", in(nil), ok("never_stale", nil)},
		{"a stale leader", "unclean.leader.election.enable", "true", in(nil), no("bad", "stale_leader", nil)},
		{"a key that is never at fault", "segment.ms", "1000", in(nil), nil},
		{"a value that is no number", "retention.ms", "", in(under), nil},
	} {
		if got := configEffect(c.key, c.value, c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
