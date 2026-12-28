package diag

import "testing"

// Only the assignors that stop everyone, in the classic protocol, are said to; a name not known is silent.
func TestAssignorsThatStopEveryone(t *testing.T) {
	for _, c := range []struct {
		typ, pt, as string
		want        bool
	}{
		{"classic", "consumer", "range", true},
		{"", "consumer", "roundrobin", true},
		{"classic", "consumer", "sticky", true},
		{"classic", "connect", "default", true},
		{"classic", "consumer", "cooperative-sticky", false},
		{"classic", "consumer", "stream", false},
		{"classic", "connect", "compatible", false},
		{"classic", "connect", "sessioned", false},
		{"classic", "consumer", "my-assignor", false},
		{"classic", "consumer", "", false},
		{"consumer", "consumer", "range", false},
		{"share", "share", "range", false},
		{"classic", "consumer", "default", false},
	} {
		if got := StopsEveryone(c.typ, c.pt, c.as); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
	if !EagerNote(true, 2, 5) || EagerNote(true, 1, 9) || EagerNote(true, 3, 4) || EagerNote(false, 3, 9) {
		t.Error("thresholds: 5 rebalances, 2 members")
	}
}

// A cooperative assignor never stops everyone, whatever the number of rebalances: the group is not said to stop.
func TestStopsEveryoneByAssignor(t *testing.T) {
	for _, c := range []struct {
		typ, proto, assignor string
		want                 bool
	}{{"classic", "consumer", "range", true}, {"classic", "consumer", "sticky", true}, {"classic", "consumer", "cooperative-sticky", false},
		{"consumer", "consumer", "uniform", false}, {"classic", "connect", "default", true}, {"classic", "connect", "sessioned", false}} {
		if got := StopsEveryone(c.typ, c.proto, c.assignor); got != c.want {
			t.Errorf("%v: %v", c, got)
		}
	}
}
