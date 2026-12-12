package collector

import (
	"fmt"
	"slices"
	"sync"
	"testing"
)

// The view of a group: dates before the priming, names told new and gone, the bound of 20 with the totals.
func TestClientsViewTellsWhatWasSaid(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	if _, ok := tr.View("g", t0); ok {
		t.Fatal("a group unknown has a view")
	}
	tr.Observe(t0, read("g", "a-1"))
	v, ok := tr.View("g", t0)
	if !ok || !v.Read || v.SinceMs != t0 || v.ReadyMs != t0+dMs || v.GoneFromMs == 0 || v.NewTotal != 0 {
		t.Fatalf("before the priming: %+v", v)
	}
	ids := []string{"a-1"}
	for i := 0; i < 8; i++ {
		ids = append(ids, fmt.Sprintf("n-%d", i))
	}
	now := t0 + dMs
	tr.Observe(now, read("g", ids...))
	v, _ = tr.View("g", now)
	if v.ReadyMs != 0 || v.NewTotal != 8 || len(v.New) != 8 || v.Churning {
		t.Fatalf("after the priming: %+v", v)
	}
	// Past 24 h the mark goes.
	tr.Observe(now+dMs, read("g", ids...))
	if v, _ = tr.View("g", now+dMs); v.NewTotal != 0 {
		t.Errorf("new after 24 h: %+v", v)
	}
	// Changing names: none is listed.
	many := slices.Clone(ids)
	for i := 0; i < 12; i++ {
		many = append(many, fmt.Sprintf("m-%d", i))
	}
	tr.Observe(now+dMs+hMs, read("g", many...))
	if v, _ = tr.View("g", now+dMs+hMs); !v.Churning || len(v.New) != 0 || v.NewTotal != 0 {
		t.Errorf("churning: %+v", v)
	}
}

// A group not read at the last reading says when it began to be followed and nothing else, a view is a copy.
func TestClientsViewOfAGroupNotRead(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	tr.Observe(t0, read("g", "a-1"))
	tr.Observe(t0+hMs, []GroupSeen{{Name: "g", Read: false}})
	v, ok := tr.View("g", t0+hMs)
	if !ok || v.Read || v.SinceMs != t0 || v.ReadyMs != 0 || v.GoneFromMs != 0 || v.New != nil || v.Gone != nil {
		t.Fatalf("%+v", v)
	}
	tr2 := NewClientTracker(t0)
	tr2.Load(nil)
	tr2.Resume(t0)
	if _, ok := tr2.View("g", t0); ok {
		t.Error("a view of an empty tracker")
	}
	if _, ok := tr2.HostsView(t0); ok {
		t.Error("a view of addresses not followed")
	}
}

// The addresses: new since their first sight, gone with their true last sight, 20 at most with the total.
func TestClientsHostsView(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	seen := func(hosts ...string) []GroupSeen {
		var ms []MemberSeen
		for _, h := range hosts {
			ms = append(ms, MemberSeen{ClientID: "c-" + h, Host: h})
		}
		return []GroupSeen{{Name: "g", Read: true, Members: ms}}
	}
	tr.Observe(t0, seen("10.0.0.1"))
	if v, ok := tr.HostsView(t0); !ok || !v.Read || v.ReadyMs != t0+dMs || v.NewSince != nil {
		t.Fatalf("%+v", v)
	}
	tr.Observe(t0+dMs, seen("10.0.0.1", "10.0.0.2"))
	v, _ := tr.HostsView(t0 + dMs)
	if v.ReadyMs != 0 || v.NewSince["10.0.0.2"] != t0+dMs || len(v.NewSince) != 1 {
		t.Fatalf("%+v", v)
	}
	v.NewSince["x"] = 1 // a copy
	if v2, _ := tr.HostsView(t0 + dMs); len(v2.NewSince) != 1 {
		t.Error("the view points into the tracker")
	}
}

// A view is read while the collection writes: -race.
func TestClientsViewWhileCapturing(t *testing.T) {
	r := newRig(t)
	if _, ok := r.coll.ClientsOf("g"); ok {
		t.Fatal("a view before any capture")
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				r.coll.ClientsOf("g")
				r.coll.ClientHosts()
			}
		}
	}()
	for i := 0; i < 3; i++ {
		r.capture()
	}
	close(stop)
	wg.Wait()
	if _, ok := r.coll.ClientHosts(); !ok {
		t.Error("the addresses of the simulator are not followed")
	}
}

// A name told gone is shown for 24 h from the judgement, as a new one; its mark in the table stays until it is back or forgotten.
func TestClientsViewGoneForOneDay(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	for day := int64(0); day <= 7; day++ {
		tr.Observe(t0+day*dMs, read("g", "stay-1", "batch-1"))
	}
	said := t0 + 9*dMs + hMs
	tr.Observe(said, read("g", "stay-1"))
	if v, _ := tr.View("g", said); v.GoneTotal != 1 || !slices.Equal(v.Gone, []string{"batch-1"}) {
		t.Fatalf("on the day: %+v", v)
	}
	later := said + dMs + hMs
	tr.Observe(later, read("g", "stay-1"))
	if v, _ := tr.View("g", later); v.GoneTotal != 0 || v.Gone != nil || !v.Read {
		t.Errorf("after 24 h: %+v", v)
	}
	if tr.groups["g"].rows["batch-1"].GoneMs == 0 {
		t.Error("the judged fact is forgotten at the display window")
	}
}
