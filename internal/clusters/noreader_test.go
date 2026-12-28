package clusters

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/sim"
)

// A topic has no reader when it holds data that no consumer group reads; the internal topics and the empty ones are not
// counted, now as at a past date.
func TestTopicsListNoReader(t *testing.T) {
	r := filtersRig(t, 10)
	for name, messages := range map[string]int64{"new-unread": 100, "new-empty": 0} {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: name, Partitions: 2, RF: 3, Messages: messages}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(10)
	type row struct {
		Name     string `json:"name"`
		NoReader *bool  `json:"no_reader"`
	}
	const route = "/api/v1/clusters/demo/topics?nature=all&limit=10000"
	cases := []string{"__consumer_offsets", "new-empty", "orders", "new-unread"}
	var kept, flagged []string
	for _, x := range fetchPage[row](t, r, route+"&readers=none").Items {
		if slices.Contains(cases, x.Name) {
			kept = append(kept, x.Name)
		}
	}
	seen := 0
	for _, x := range fetchPage[row](t, r, route).Items {
		if x.NoReader == nil {
			t.Fatalf("%s: no_reader is absent, live", x.Name)
		}
		if slices.Contains(cases, x.Name) {
			seen++
			if *x.NoReader {
				flagged = append(flagged, x.Name)
			}
		}
	}
	want := []string{"new-unread"}
	if seen != len(cases) || !slices.Equal(kept, want) || !slices.Equal(flagged, want) {
		t.Errorf("seen %d, readers=none keeps %v, no_reader is true for %v, want %v", seen, kept, flagged, want)
	}

	r.run(60)
	past := fmt.Sprintf("%s&at=%d", route, r.clk.Now().UnixMilli()-5*60*1000)
	kept = nil
	for _, x := range fetchPage[row](t, r, past+"&readers=none").Items {
		if slices.Contains(cases, x.Name) {
			kept = append(kept, x.Name)
		}
	}
	if !slices.Equal(kept, want) {
		t.Errorf("at a past date, readers=none keeps %v, want %v", kept, want)
	}
	for _, x := range fetchPage[row](t, r, past).Items {
		if x.NoReader == nil {
			t.Fatalf("%s: no_reader is absent at a past date", x.Name)
		}
	}
}
