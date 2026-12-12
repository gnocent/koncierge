package diag

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestMatchJobs(t *testing.T) {
	const min = int64(60_000)
	ref := source.PartitionRef{Topic: "orders", Partition: 3}
	other := source.PartitionRef{Topic: "orders", Partition: 4}
	only := func(r source.PartitionRef) func(source.PartitionRef) bool {
		return func(x source.PartitionRef) bool { return x == r }
	}
	slack := func(string) time.Duration { return 90 * time.Second }
	spans := []JobSpan{
		{ID: 48, Cluster: "c", From: 100 * min, To: 160 * min, Parts: only(ref)},
		{ID: 50, Cluster: "c", From: 120 * min, To: 130 * min, Parts: only(ref)},
		{ID: 51, Cluster: "c", From: 200 * min, To: 0, Parts: nil}, // runs, every partition
		{ID: 52, Cluster: "other", From: 100 * min, To: 160 * min, Parts: nil},
	}
	at := func(key string, c string, r source.PartitionRef, lo, hi int64) PartitionChange {
		return PartitionChange{Key: key, Cluster: c, Ref: r, TsLo: lo * min, TsHi: hi * min}
	}
	got := MatchJobs([]PartitionChange{
		at("inside", "c", ref, 105, 106),        // only 48 qualifies at that time
		at("two", "c", ref, 125, 126),           // 48 and 50: the one that started last
		at("late", "c", ref, 161, 162),          // within the slack of 48's end (90 s)... 1 min after: tied
		at("after", "c", ref, 170, 171),         // an hour after the end: nobody
		at("else", "c", other, 105, 106),        // a partition the job did not touch
		at("lead", "c", ref, 98, 99),            // 2 minutes before the start: within the lead
		at("running", "c", other, 500, 501),     // 51 has no end and every partition
		at("cluster", "other", other, 105, 106), // the span of another cluster only
		at("one capture", "c", ref, 0, 110),     // dated by one capture
	}, spans, 2*time.Minute, slack)
	want := map[string]int64{"inside": 48, "two": 50, "late": 48, "lead": 48, "running": 51, "cluster": 52, "one capture": 48}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for k, id := range want {
		if got[k] != id {
			t.Errorf("%s: %d, want %d", k, got[k], id)
		}
	}
	for _, k := range []string{"after", "else"} {
		if _, ok := got[k]; ok {
			t.Errorf("%s tied to %d", k, got[k])
		}
	}
}
