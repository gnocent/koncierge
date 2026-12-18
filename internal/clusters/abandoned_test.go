package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// A group that nobody reads and whose position has not moved for more than alerts.abandoned_days stops weighing on
// the color of its family: the family of orders is red while analytics (stopped, 333 messages behind) is recent,
// and no longer after 3 days; the group stays listed, with its lag, without a color. 0 never sets a group aside.
func TestAStoppedGroupForDaysNoLongerColorsItsFamily(t *testing.T) {
	r := newRig(t)
	family := func() string {
		var families struct {
			Items []diag.FamilyView `json:"items"`
		}
		r.get("/api/v1/clusters/demo/families", &families)
		for _, f := range families.Items {
			if f.Name == "orders" {
				return f.State
			}
		}
		t.Fatal("no family orders")
		return ""
	}
	listed := func() groupOut {
		var list struct {
			Items []groupOut `json:"items"`
		}
		r.get("/api/v1/clusters/demo/groups?q=analytics", &list)
		if len(list.Items) != 1 {
			t.Fatalf("analytics is not listed: %+v", list.Items)
		}
		return list.Items[0]
	}
	r.run(9)
	if got := family(); got != diag.StateWarn {
		t.Fatalf("a group stopped a minute ago: %q", got)
	}
	r.clk.Advance(2 * 24 * time.Hour)
	r.run(3)
	if got := family(); got != diag.StateWarn {
		t.Errorf("stopped for 2 days, under the 3: %q", got)
	}
	r.clk.Advance(2 * 24 * time.Hour)
	r.run(3)
	if got := family(); got != diag.StateOK {
		t.Errorf("stopped for 4 days: %q", got)
	}
	if a := listed(); a.Health != "" || a.Lag == nil || *a.Lag != 1998 {
		t.Errorf("it stays listed, with its lag and no color: %+v", a)
	}
	r.reg.SetAbandoned(0)
	if got := family(); got != diag.StateWarn {
		t.Errorf("abandoned_days 0 sets none aside: %q", got)
	}
}
