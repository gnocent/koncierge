package collector

import (
	"slices"
	"testing"
)

// W12: a first start says nothing for 24 h, even for a client that came after the first reading; the first name said is said
// once; after a restart it is not said again; a group not read at the start is not followed until it is.
func TestClientsFirstStartSaysNothingThenOnceAndNotAgainAfterRestart(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	disk := diskRows{}
	tr.Observe(t0, read("g", "a-1"))
	for h := int64(1); h <= 30; h++ {
		ids := []string{"a-1", "b-1"} // b-1 was absent at the first reading only
		if h == 30 {
			ids = append(ids, "c-1")
		}
		d := tr.Observe(t0+h*hMs, read("g", ids...))
		disk.flush(tr)
		if h < 24 && len(d) != 0 {
			t.Fatalf("h %d: said in the first 24 h: %+v", h, d)
		}
		if h > 24 && h < 30 && len(d) != 0 {
			t.Fatalf("h %d: said %+v", h, d)
		}
		if h == 30 && (len(d) != 1 || !slices.Equal(d[0].New, []string{"c-1"})) {
			t.Fatalf("c-1 not said once: %+v", d)
		}
	}
	// Restart 1 h later: the rows are loaded, c-1 is not said again; u is not read at the start.
	now := t0 + 31*hMs
	tr2 := NewClientTracker(now)
	tr2.Load(disk.all())
	tr2.Resume(now)
	both := func(h int64, u GroupSeen) []GroupSeen {
		return []GroupSeen{{Name: "g", Read: true, Members: members("a-1", "b-1", "c-1")}, u}
	}
	if d := tr2.Observe(now, both(0, GroupSeen{Name: "u", Read: false})); len(d) != 0 {
		t.Fatalf("said again after the restart: %+v", d)
	}
	if _, _, ok := tr2.Since("u", now); ok {
		t.Error("a group not read at the start is followed")
	}
	if d := tr2.Observe(now+hMs, both(1, GroupSeen{Name: "u", Read: true, Members: members("x-1")})); len(d) != 0 {
		t.Errorf("a group read for the first time says: %+v", d)
	}
	if _, primed, ok := tr2.Since("u", now+hMs); !ok || primed {
		t.Errorf("u primed %v ok %v", primed, ok)
	}
}
