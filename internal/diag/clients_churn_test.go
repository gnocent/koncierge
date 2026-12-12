package diag

import (
	"slices"
	"testing"
)

func TestClientsChurning(t *testing.T) {
	now := 100 * dayMs
	for _, c := range []struct {
		n     int
		hosts bool
		want  bool
	}{{9, false, false}, {10, false, true}, {19, true, false}, {20, true, true}} {
		if got := ClientsChurning(c.n, 0, now, c.hosts); got != c.want {
			t.Errorf("%d (hosts %v): %v", c.n, c.hosts, got)
		}
	}
	// An eviction of less than 24 h says "changing names", one of 24 h or more does not.
	if !ClientsChurning(0, now-dayMs+1, now, false) || ClientsChurning(0, now-dayMs, now, false) {
		t.Error("eviction window")
	}
}

func TestClientsGoneSaid(t *testing.T) {
	gone := []string{"a", "b"}
	if got := ClientsGoneSaid(gone, 3, false); !slices.Equal(got, gone) {
		t.Errorf("%v", got)
	}
	if ClientsGoneSaid(gone, 0, false) != nil {
		t.Error("a group emptied of all its members: one mention, not one per client")
	}
	if ClientsGoneSaid(gone, 3, true) != nil {
		t.Error("changing names: none said")
	}
}
