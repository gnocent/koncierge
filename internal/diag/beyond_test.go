package diag

import "testing"

// A lag of zero is no proof that a group runs when a partition of it stands past the end of the log: the
// lag says zero because the commit is above the end, not because the group has read everything. Such a
// group is judged on its advances like one with a lag.
func TestAGroupBeyondTheEndIsNotActiveByItsNilLag(t *testing.T) {
	now := 100 * minute
	// Nothing seen of its advances: unknown. Two advances long ago: inactive. Two recent ones: active.
	cases := []struct {
		name string
		a    Advances
		want string
	}{
		{"no advance seen", Advances{}, ActivityUnknown},
		{"stopped long ago", Advances{Last: now - 60*minute, Prev: now - 61*minute}, ActivityInactive},
		{"it still advances", Advances{Last: now - minute, Prev: now - 2*minute}, ActivityActive},
	}
	for _, c := range cases {
		got := JudgeBeyond(c.a, 0, now, SourceStream, 2)
		if got.State != c.want || got.BeyondEnd != 2 {
			t.Errorf("%s: %+v, want %s and 2 beyond the end", c.name, got, c.want)
		}
		// Without a partition past the end, the same lag of zero is active, as before.
		if got := JudgeBeyond(c.a, 0, now, SourceStream, 0); got.State != ActivityActive || got.BeyondEnd != 0 {
			t.Errorf("%s, none beyond the end: %+v", c.name, got)
		}
	}
	// A lag elsewhere is judged as always, beyond or not.
	if got := JudgeBeyond(Advances{}, 50, now, SourceStream, 1); got.State != ActivityUnknown || got.BeyondEnd != 1 {
		t.Errorf("a lag and a partition beyond the end: %+v", got)
	}
}
