package collector

import (
	"fmt"
	"testing"
)

// New24h says how many names were first seen in 24 h, only when the group is changing.
func TestClientsViewNew24hOnlyWhenChurning(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	ids := []string{"a-1"}
	tr.Observe(t0, read("g", ids...))
	now := t0 + dMs
	for i := 0; i < 3; i++ {
		ids = append(ids, fmt.Sprintf("n-%d", i))
	}
	tr.Observe(now, read("g", ids...))
	if v, _ := tr.View("g", now); v.Churning || v.New24h != 0 {
		t.Fatalf("steady: %+v", v)
	}
	for i := 0; i < 30; i++ {
		ids = append(ids, fmt.Sprintf("m-%d", i))
	}
	tr.Observe(now+hMs, read("g", ids...))
	v, _ := tr.View("g", now+hMs)
	if !v.Churning || v.New24h != 33 {
		t.Fatalf("churning: %+v", v)
	}
}

// ReadMs is the last reading of a group, only when the last reading did not read it.
func TestClientsViewReadMsOnlyWhenUnread(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	tr.Observe(t0, read("g", "a-1"))
	tr.Observe(t0+hMs, read("g", "a-1"))
	if v, _ := tr.View("g", t0+hMs); v.ReadMs != 0 {
		t.Fatalf("read: %+v", v)
	}
	tr.Observe(t0+2*hMs, []GroupSeen{{Name: "g", Read: false}})
	if v, _ := tr.View("g", t0+2*hMs); v.Read || v.ReadMs != t0+hMs {
		t.Fatalf("unread: %+v", v)
	}
}

// StartedMs is the start of Koncierge, only while "gone" is not told yet.
func TestClientsViewStartedMsOnlyInTheWindow(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	hosted := func() []GroupSeen {
		return []GroupSeen{{Name: "g", Read: true, Members: []MemberSeen{{ClientID: "a-1", Host: "10.0.0.1"}}}}
	}
	tr.Observe(t0, hosted())
	v, _ := tr.View("g", t0)
	if v.GoneFromMs == 0 || v.StartedMs != t0 {
		t.Fatalf("in the window: %+v", v)
	}
	if h, _ := tr.HostsView(t0); h.GoneFromMs == 0 || h.StartedMs != t0 {
		t.Fatalf("hosts in the window: %+v", h)
	}
	later := t0 + dMs
	tr.Observe(later, hosted())
	if v, _ = tr.View("g", later); v.GoneFromMs != 0 || v.StartedMs != 0 {
		t.Fatalf("after the window: %+v", v)
	}
	if h, _ := tr.HostsView(later); h.GoneFromMs != 0 || h.StartedMs != 0 {
		t.Fatalf("hosts after the window: %+v", h)
	}
}

// The addresses say how many were new in 24 h when they change, and the last reading when unread.
func TestClientsHostsViewNew24hAndReadMs(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	seen := func(n int) []GroupSeen {
		var ms []MemberSeen
		for i := 0; i < n; i++ {
			ms = append(ms, MemberSeen{ClientID: fmt.Sprintf("c-%d", i), Host: fmt.Sprintf("10.0.0.%d", i)})
		}
		return []GroupSeen{{Name: "g", Read: true, Members: ms}}
	}
	tr.Observe(t0, seen(1))
	now := t0 + dMs
	tr.Observe(now, seen(2))
	if v, _ := tr.HostsView(now); v.Churning || v.New24h != 0 || v.ReadMs != 0 {
		t.Fatalf("steady: %+v", v)
	}
	tr.Observe(now+hMs, seen(60))
	if v, _ := tr.HostsView(now + hMs); !v.Churning || v.New24h != 59 {
		t.Fatalf("churning: %+v", v)
	}
	tr.Observe(now+2*hMs, []GroupSeen{{Name: "g", Read: false}})
	if v, _ := tr.HostsView(now + 2*hMs); v.Read || v.ReadMs != now+hMs {
		t.Fatalf("unread: %+v", v)
	}
}

// GoneMinMs and GoneMaxMs are the shortest and the longest span first to last sight among the names gone shown.
func TestClientsViewGoneSpans(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	for day := int64(0); day <= 9; day++ {
		names := []string{"stay-1", "long-1"}
		if day >= 2 {
			names = append(names, "short-1")
		}
		tr.Observe(t0+day*dMs, read("g", names...))
	}
	said := t0 + 11*dMs + hMs
	tr.Observe(said, read("g", "stay-1"))
	v, _ := tr.View("g", said)
	if v.GoneTotal != 2 || v.GoneMinMs != 7*dMs || v.GoneMaxMs != 9*dMs {
		t.Fatalf("two gone: %+v", v)
	}
	if v, _ = tr.View("g", said+dMs+hMs); v.GoneMinMs != 0 || v.GoneMaxMs != 0 {
		t.Fatalf("none gone: %+v", v)
	}
}

// The reading that tells names gone carries the spans of the names it lists.
func TestClientDeltaCarriesTheSpansOfTheGone(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	for day := int64(0); day <= 9; day++ {
		names := []string{"stay-1", "long-1"}
		if day >= 2 {
			names = append(names, "short-1")
		}
		tr.Observe(t0+day*dMs, read("g", names...))
	}
	var d ClientDelta
	for _, x := range tr.Observe(t0+11*dMs+hMs, read("g", "stay-1")) {
		d = x
	}
	if d.GoneTotal != 2 || d.GoneMinMs != 7*dMs || d.GoneMaxMs != 9*dMs {
		t.Fatalf("%+v", d)
	}
	for _, x := range tr.Observe(t0+11*dMs+2*hMs, read("g", "stay-1", "new-1")) {
		d = x
	}
	if d.GoneMinMs != 0 || d.GoneMaxMs != 0 {
		t.Errorf("nothing gone: %+v", d)
	}
}
