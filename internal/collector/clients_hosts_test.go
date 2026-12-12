package collector

import (
	"fmt"
	"slices"
	"testing"
)

func withHost(g string, pairs ...string) GroupSeen {
	gs := GroupSeen{Name: g, Read: true}
	for i := 0; i+1 < len(pairs); i += 2 {
		gs.Members = append(gs.Members, MemberSeen{ClientID: pairs[i], Host: pairs[i+1]})
	}
	return gs
}

// Two groups, followed for 9 days on one machine each; the address is gone only when both groups were read.
func TestClientsHostsGoneNeedsEveryGroupRead(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	for day := int64(0); day <= 8; day++ {
		tr.Observe(t0+day*dMs, []GroupSeen{withHost("g1", "a-1", "10.0.0.1", "b-1", "10.0.0.2"), withHost("g2", "c-1", "10.0.0.2")})
	}
	base := t0 + 8*dMs
	// g2 refused: the address 10.0.0.2 left g1 but one of its groups is not read: not gone.
	for h := int64(1); h <= 20; h++ {
		tr.Observe(base+h*hMs, []GroupSeen{withHost("g1", "a-1", "10.0.0.1"), {Name: "g2", Read: false}})
		if d := tr.HostDelta(); len(d.Gone) != 0 {
			t.Fatalf("gone with a group unread: %+v", d)
		}
	}
	// g2 read again, without the address: observed absence now counts, but the unobserved 20 h do not.
	tr.Observe(base+21*hMs, []GroupSeen{withHost("g1", "a-1", "10.0.0.1"), withHost("g2", "c-1", "10.0.0.3")})
	if d := tr.HostDelta(); len(d.Gone) != 0 {
		t.Fatalf("absence not observed said gone: %+v", d)
	}
	tr.Observe(base+21*hMs+3*dMs, []GroupSeen{withHost("g1", "a-1", "10.0.0.1"), withHost("g2", "c-1", "10.0.0.3")})
	if d := tr.HostDelta(); !slices.Equal(d.Gone, []string{"10.0.0.2"}) {
		t.Fatalf("expected 10.0.0.2 gone: %+v", d)
	}
}

// A right given for the first time reveals machines at once: none is new; later, a new address in a primed group is.
func TestClientsHostsRightGivenIsNotNew(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	for h := int64(0); h <= 30; h++ {
		tr.Observe(t0+h*hMs, []GroupSeen{withHost("g1", "a-1", "10.0.0.1")})
	}
	at := t0 + 30*hMs + 1000
	tr.Observe(at, []GroupSeen{withHost("g1", "a-1", "10.0.0.1"), withHost("g2", "z-1", "10.0.0.9", "z-2", "10.0.0.8")})
	if d := tr.HostDelta(); len(d.New) != 0 {
		t.Fatalf("addresses of a group just given: %+v", d)
	}
	tr.Observe(at+hMs, []GroupSeen{withHost("g1", "a-1", "10.0.0.1", "a-2", "10.0.0.5"), withHost("g2", "z-1", "10.0.0.9", "z-2", "10.0.0.8")})
	if d := tr.HostDelta(); !slices.Equal(d.New, []string{"10.0.0.5"}) {
		t.Fatalf("%+v", d)
	}
}

// 101 groups: the address is never said gone; 20 new addresses in 24 h: none is said.
func TestClientsHostsManyGroupsAndChurn(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	mk := func(withA bool) []GroupSeen {
		var gs []GroupSeen
		for i := 0; i < 101; i++ {
			if withA {
				gs = append(gs, withHost(fmt.Sprintf("g%03d", i), "a-1", "10.9.9.9"))
			} else {
				gs = append(gs, withHost(fmt.Sprintf("g%03d", i), "a-1", "10.0.0.1"))
			}
		}
		return gs
	}
	for day := int64(0); day <= 9; day++ {
		tr.Observe(t0+day*dMs, mk(day == 0 || day < 9))
	}
	tr.Observe(t0+9*dMs+1, mk(false))
	tr.Observe(t0+40*dMs, mk(false))
	if d := tr.HostDelta(); len(d.Gone) != 0 {
		t.Fatalf("101 groups: %+v", d)
	}
	var hosts []string
	for i := 0; i < 20; i++ {
		hosts = append(hosts, "x-1", fmt.Sprintf("10.1.0.%d", i))
	}
	tr.Observe(t0+41*dMs, []GroupSeen{withHost("g000", hosts...)})
	if d := tr.HostDelta(); !d.Churning || len(d.New) != 0 {
		t.Fatalf("%+v", d)
	}
}

// G17: an address that is gone from every group read keeps the groups of the last reading where it was present, not the last
// one in alphabetical order.
func TestHostGoneKeepsTheGroupsOfItsLastReading(t *testing.T) {
	got := mergeGroups([]string{"a", "b", "c"}, nil, map[string]bool{"a": true, "b": true, "c": true}, false)
	if want := []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("groups %v, want %v", got, want)
	}
	again := mergeGroups(got, nil, map[string]bool{"a": true, "b": true, "c": true}, false)
	if !slices.Equal(again, got) {
		t.Errorf("a second absence changed them: %v", again)
	}
	if got := mergeGroups([]string{"a", "b"}, nil, map[string]bool{"a": true}, false); !slices.Equal(got, []string{"b"}) {
		t.Errorf("a group not read stays, the read one it is absent from goes: %v", got)
	}
}
