package clusters

import (
	"fmt"
	"testing"
	"time"
)

// The table of activity is the one that the activity answer gives over the 24
// hours that end at the instant it is given.
func TestTouchTable(t *testing.T) {
	r := newRig(t)
	r.run(140)
	to := r.clk.Now()
	tab, err := r.c.touchTable(r.ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	window := fmt.Sprintf("&min=1&from=%d&to=%d", to.Add(-24*time.Hour).UnixMilli(), to.UnixMilli())
	var last int64
	for of, got := range map[string]map[string]bool{"topics": tab.Written, "groups": tab.Active} {
		var page activityPage
		if code := r.get("/api/v1/clusters/demo/activity?of="+of+window, &page); code != 200 || len(page.Items) == 0 {
			t.Fatalf("%s: %d %+v", of, code, page)
		}
		if len(got) != page.Total || page.Total != len(page.Items) {
			t.Errorf("%s: table has %d, activity %d (%d listed)", of, len(got), page.Total, len(page.Items))
		}
		for _, it := range page.Items {
			if !got[it.Name] {
				t.Errorf("%s: %s missing from the table", of, it.Name)
			}
		}
	}
	// The last measure is the latest end of an object, topic or group.
	for _, of := range []string{"topics", "groups"} {
		var page activityPage
		r.get("/api/v1/clusters/demo/activity?of="+of+fmt.Sprintf("&from=%d&to=%d", to.Add(-24*time.Hour).UnixMilli(), to.UnixMilli()), &page)
		for _, it := range page.Items {
			last = max(last, it.To)
		}
	}
	if tab.Last == 0 || tab.Last != last || tab.Last > to.UnixMilli() {
		t.Errorf("last measure %d, activity says %d, to %d", tab.Last, last, to.UnixMilli())
	}

	// Before the history: nothing, and no date.
	empty, err := r.c.touchTable(r.ctx, t0.Add(-48*time.Hour))
	if err != nil || len(empty.Written)+len(empty.Active) != 0 || empty.Last != 0 {
		t.Errorf("before the history: %+v %v", empty, err)
	}
}
