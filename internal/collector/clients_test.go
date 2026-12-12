package collector

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

const (
	hMs = int64(3_600_000)
	dMs = 24 * hMs
)

func members(ids ...string) []MemberSeen {
	var out []MemberSeen
	for _, id := range ids {
		out = append(out, MemberSeen{ClientID: id})
	}
	return out
}

func read(name string, ids ...string) []GroupSeen {
	return []GroupSeen{{Name: name, Read: true, Members: members(ids...)}}
}

// A group is learned for 24 h without a word; after, a new name is said at its first sight, once.
func TestClientsLearnThenSayNew(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	if d := tr.Observe(t0, read("g", "a-1", "a-2")); len(d) != 0 {
		t.Fatalf("first reading says %v", d)
	}
	if d := tr.Observe(t0+hMs, read("g", "a-1", "a-2", "b-1")); len(d) != 0 {
		t.Fatalf("learning: %v", d)
	}
	_, primed, _ := tr.Since("g", t0+dMs-1)
	if primed {
		t.Error("primed before 24 h")
	}
	d := tr.Observe(t0+dMs, read("g", "a-1", "a-2", "b-1", "c-1"))
	if len(d) != 1 || !slices.Equal(d[0].New, []string{"c-1"}) {
		t.Fatalf("%+v", d)
	}
	if d := tr.Observe(t0+dMs+1000, read("g", "a-1", "a-2", "b-1", "c-1")); len(d) != 0 {
		t.Errorf("said twice: %v", d)
	}
}

// A group empty at the start is not followed until a member comes; the empty time does not count.
func TestClientsEmptyAtTheStartLearnsLater(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	tr.Observe(t0, read("g"))
	tr.Observe(t0+2*dMs, read("g", "a"))
	if _, primed, ok := tr.Since("g", t0+2*dMs+hMs); !ok || primed {
		t.Errorf("primed %v ok %v", primed, ok)
	}
	if d := tr.Observe(t0+2*dMs+hMs, read("g", "a", "b")); len(d) != 0 {
		t.Errorf("%v", d)
	}
}

// A client seen on 5 days over 7, absent for more than the minimum, is said gone once; if it returns and leaves, again.
func TestClientsGoneOnceAndBack(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	var last []ClientDelta
	for day := int64(0); day <= 8; day++ {
		ids := []string{"stay-1"}
		if day <= 7 {
			ids = append(ids, "batch-1")
		}
		last = tr.Observe(t0+day*dMs, read("g", ids...))
		if day <= 7 && len(last) != 0 && day < 2 {
			t.Fatalf("day %d: %v", day, last)
		}
	}
	// day 8: batch-1 was last seen on day 7 (24 h before: under 2 x its longest absence of 24 h): not yet gone.
	if len(last) != 0 {
		t.Fatalf("not yet: %v", last)
	}
	d := tr.Observe(t0+9*dMs+hMs, read("g", "stay-1"))
	if len(d) != 1 || !slices.Equal(d[0].Gone, []string{"batch-1"}) {
		t.Fatalf("%+v", d)
	}
	if d := tr.Observe(t0+10*dMs, read("g", "stay-1")); len(d) != 0 {
		t.Errorf("said twice: %v", d)
	}
	// Back: the mark is lifted.
	tr.Observe(t0+11*dMs, read("g", "stay-1", "batch-1"))
	if tr.groups["g"].rows["batch-1"].GoneMs != 0 {
		t.Error("gone_ms stays after the return")
	}
}

// Nobody is gone in the window after a start; a new client is still said.
func TestClientsWindowAfterAStartSaysNoGone(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	for day := int64(0); day <= 8; day++ {
		tr.Observe(t0+day*dMs, read("g", "stay-1", "batch-1"))
	}
	restart := t0 + 20*dMs
	tr2 := NewClientTracker(restart)
	tr2.Load(tr.Dirty())
	d := tr2.Observe(restart+int64(time.Minute/time.Millisecond), read("g", "stay-1", "fresh-1"))
	if len(d) != 1 || len(d[0].Gone) != 0 || !slices.Equal(d[0].New, []string{"fresh-1"}) {
		t.Fatalf("%+v", d)
	}
}

// Ten new names in 24 h: none is said one by one.
func TestClientsChurningSaysNone(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	tr.Observe(t0, read("g", "a"))
	ids := []string{"a"}
	for i := 0; i < 10; i++ {
		ids = append(ids, fmt.Sprintf("n%d", i))
	}
	d := tr.Observe(t0+dMs, read("g", ids...))
	if len(d) != 0 {
		t.Errorf("%+v", d)
	}
}
