package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The three climbs: after their script, the lines that the brokers run, and the metadata still in 3.9.
func TestClimbPresets(t *testing.T) {
	for _, tc := range []struct {
		preset string
		lines  map[string]int
	}{
		{"climb", map[string]int{"3.9": 5, "4.0": 7}},
		{"climbed", map[string]int{"4.0": 12}},
		{"climb96", map[string]int{"3.8": 1, "3.9": 63, "4.0": 31, "4.1": 1}},
	} {
		clk := clock.NewManual(time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC))
		c, err := New(tc.preset, clk)
		if err != nil {
			t.Fatal(err)
		}
		// Step by step, as a replay goes through the script.
		for range 6 * 60 {
			clk.Advance(time.Minute)
			c.sync()
		}
		total := 0
		for _, n := range tc.lines {
			total += n
		}
		got := map[string]int{}
		for _, r := range c.Releases(context.Background(), brokerRange(1, int32(total))) {
			got[r.Line]++
		}
		for line, n := range tc.lines {
			if got[line] != n {
				t.Errorf("%s: %d brokers in %s, want %d (%v)", tc.preset, got[line], line, n, got)
			}
		}
		f, err := c.Features(context.Background())
		if err != nil || f.MetadataVersion != "3.9-IV0" {
			t.Errorf("%s: metadata %v %v", tc.preset, f, err)
		}
	}
}
