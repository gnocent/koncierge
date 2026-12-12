package sim

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/offsetstream"
)

// __consumer_offsets of the cycle presets holds the records of the groups in the format of Kafka: what value_as=kafka reads, a
// commit and the metadata of a group per group, at the start and every six hours.
func TestCycleWritesRecordsInTheInternalFormat(t *testing.T) {
	clk := clock.NewManual(t0)
	c, err := New("cycle-calm", clk)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(7 * time.Hour) // the steps at 0 and at 6 h
	commits, groups := 0, 0
	for p := int32(0); p < 12; p++ {
		for _, r := range scanAll(t, c, "__consumer_offsets", p, 0) {
			key, ok := offsetstream.DecodeKey("__consumer_offsets", r.Key)
			if !ok {
				t.Fatalf("partition %d, offset %d: key %x not read: %s", p, r.Offset, r.Key, key)
			}
			val, ok := offsetstream.DecodeValue("__consumer_offsets", r.Key, r.Value)
			if !ok {
				t.Fatalf("partition %d, offset %d: value not read: %s", p, r.Offset, val)
			}
			switch {
			case strings.Contains(key, `"offset_commit"`) && strings.Contains(val, `"offset":`):
				commits++
			case strings.Contains(key, `"group_metadata"`) && strings.Contains(val, `"generation":`):
				groups++
			default:
				t.Errorf("a record that is neither: %s %s", key, val)
			}
		}
	}
	if want := 2 * len(cycleGroups); commits != want || groups != want {
		t.Errorf("%d commits and %d groups, want %d of each", commits, groups, want)
	}
}
