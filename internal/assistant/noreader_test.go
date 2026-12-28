package assistant

import (
	"slices"
	"testing"
)

// max_readers 0 lists the topics that hold data and no consumer group reads: not the internal nor the empty ones.
func TestListTopicsNoReader(t *testing.T) {
	b := scenario(t) // payments.audit is created empty
	got := names(b.run("list_topics", `{"max_readers":0,"nature":"all","sort":"name","limit":50}`)["topics"], "name")
	if !slices.Contains(got, "audit-log") {
		t.Errorf("max_readers 0 leaves an unread topic out: %v", got)
	}
	for _, n := range []string{"__consumer_offsets", "payments.audit", "clickstream"} {
		if slices.Contains(got, n) {
			t.Errorf("max_readers 0 lists %s: %v", n, got)
		}
	}
}
