package collector

import (
	"fmt"
	"slices"
	"testing"
)

func manyMembers(n int, withHost bool) []MemberSeen {
	var out []MemberSeen
	for i := 0; i < n; i++ {
		m := MemberSeen{ClientID: fmt.Sprintf("app-%d", i)}
		if withHost {
			m.Host = fmt.Sprintf("10.0.0.%d", i)
		}
		out = append(out, m)
	}
	return out
}

// G1: the names learned while the follow is primed are not "new names": a group of 12 members, a cluster of 20 addresses, is not "changing".
func TestClientsLearnedNamesDoNotMakeChurn(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	seen := func(extra ...MemberSeen) []GroupSeen {
		return []GroupSeen{{Name: "g", Read: true, Members: append(manyMembers(20, true), extra...)}}
	}
	tr.Observe(t0, seen())
	tr.Observe(t0+hMs, seen())
	if v, _ := tr.View("g", t0+hMs); v.Churning {
		t.Error("group: learned names say changing names")
	}
	if v, _ := tr.HostsView(t0 + hMs); v.Churning {
		t.Error("cluster: learned addresses say changing names")
	}
	d := tr.Observe(t0+dMs, seen(MemberSeen{ClientID: "late-1", Host: "10.9.9.9"}))
	if len(d) != 1 || !slices.Equal(d[0].New, []string{"late-1"}) {
		t.Fatalf("a new name after the priming is not said: %+v", d)
	}
	if hd := tr.HostDelta(); !slices.Equal(hd.New, []string{"10.9.9.9"}) {
		t.Errorf("a new address after the priming is not said: %+v", hd)
	}
}
