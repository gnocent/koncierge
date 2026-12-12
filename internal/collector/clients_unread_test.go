package collector

import (
	"slices"
	"testing"
)

// A group refused for 3 h, then given back: nobody is gone, gap_max is intact; a client arrived in between is new, dated "between".
func TestClientsUnreadTimeIsNotAbsence(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs) // started long ago: no window
	for day := int64(0); day <= 8; day++ {
		tr.Observe(t0+day*dMs, read("g", "stay-1", "batch-1"))
	}
	base := t0 + 8*dMs
	row := tr.groups["g"].rows["batch-1"]
	gap := row.GapMaxMs
	// Refused (not described) for 3 hours, a reading every hour.
	for h := int64(1); h <= 3; h++ {
		tr.Observe(base+h*hMs, []GroupSeen{{Name: "g", Read: false}})
	}
	// Then given back, without batch-1: not gone (its absence was not observed), and a new client is said.
	d := tr.Observe(base+3*hMs+1000, read("g", "stay-1", "fresh-1"))
	if len(d) != 1 || len(d[0].Gone) != 0 || !slices.Equal(d[0].New, []string{"fresh-1"}) {
		t.Fatalf("%+v", d)
	}
	if d[0].LastReadMs != base {
		t.Errorf("dated between %d and now, got the last reading %d", base, d[0].LastReadMs)
	}
	if row.GapMaxMs != gap {
		t.Errorf("gap_max moved: %d -> %d", gap, row.GapMaxMs)
	}
	if row.LastMs != base {
		t.Errorf("last_ms is the true date: %d", row.LastMs-base)
	}
	// A group dropped from the list altogether is the same.
	tr.Observe(base+4*hMs, nil)
	if tr.groups["g"].rows["fresh-1"].JudgedMs == base+3*hMs+1000 {
		t.Error("judged_ms did not move on for a group absent from the list")
	}
}
