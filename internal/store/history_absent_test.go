package store

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

func without(t *source.Topology, name string) {
	t.Topics = slices.DeleteFunc(t.Topics, func(tp source.Topic) bool { return tp.Name == name })
}

// A held topic stays open and writes nothing; it comes back: no deletion, no creation.
func TestAbsentHeldThenBackWritesNothing(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	without(second, "orders")
	c, evs := e.ingestWith(second, &Exact{HoldAbsent: true})
	if len(evs) != 0 || c.Held == nil || !slices.Equal(c.Held.Absent, []string{"orders"}) {
		t.Fatalf("capture %+v events %v", c, eventTypes(evs))
	}
	if n := e.count(second.At, `SELECT count(*) FROM topic_iv WHERE name = 'orders' AND valid_to IS NULL`); n != 1 {
		t.Fatalf("open rows %d", n)
	}
	third := next(first, 60*time.Second)
	c, evs = e.ingestWith(third, &Exact{HoldAbsent: true})
	if len(evs) != 0 || c.Held != nil {
		t.Fatalf("back: %+v %v", c.Held, eventTypes(evs))
	}
}

// A confirmed absence gives the same rows and the same event as Ingest without the hold.
func TestAbsentConfirmedWritesWhatIngestWould(t *testing.T) {
	ref, first := exactEnv(t)
	second := next(first, 30*time.Second)
	without(second, "orders")
	_, want := ref.ingest(clone(second), CaptureOK)
	wantEvents(t, want, EvTopicDeleted)

	e, _ := exactEnv(t)
	c, evs := e.ingestWith(clone(second), &Exact{HoldAbsent: true})
	cur, _, err := e.h.LastEvent(e.ctx)
	if err != nil || len(evs) != 0 {
		t.Fatalf("%v %v", err, evs)
	}
	got, err := e.h.CloseAbsent(e.ctx, c, c.Held.Absent)
	if err != nil {
		t.Fatal(err)
	}
	wantEvents(t, got, EvTopicDeleted)
	a, b := want[0], got[0]
	if a.TsLo != b.TsLo || a.TsHi != b.TsHi || a.Subject != b.Subject || string(a.Details) != string(b.Details) || b.TsLo != first.At || b.TsHi != second.At {
		t.Fatalf("want %+v got %+v", a, b)
	}
	q := `SELECT count(*) FROM topic_iv WHERE name = 'orders' AND valid_to = ?`
	if ref.count(second.At, q, second.At) != 1 || e.count(second.At, q, second.At) != 1 {
		t.Fatal("valid_to")
	}
	q = `SELECT count(*) FROM partition_iv WHERE topic = 'orders' AND valid_to IS NULL`
	if e.count(second.At, q) != 0 {
		t.Fatal("partitions still open")
	}
	fw, err := e.h.EventsAfter(e.ctx, cur, 10)
	if err != nil || len(fw.Events) != 1 || fw.Events[0].Type != EvTopicDeleted {
		t.Fatalf("%v %+v", err, fw.Events)
	}
	if evs, err := e.h.CloseAbsent(e.ctx, c, nil); err != nil || evs != nil {
		t.Fatalf("empty list wrote %v %v", evs, err)
	}
}

// Closed and reopened between the capture and the confirmation: the next reading finds it absent again.
func TestAbsentSurvivesARestart(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	without(second, "orders")
	e.ingestWith(second, &Exact{HoldAbsent: true})
	e.reopen()
	third := next(first, 60*time.Second)
	without(third, "orders")
	c, evs := e.ingestWith(third, &Exact{HoldAbsent: true})
	if len(evs) != 0 || c.Held == nil || !slices.Equal(c.Held.Absent, []string{"orders"}) {
		t.Fatalf("%v %v", c.Held, eventTypes(evs))
	}
	got, err := e.h.CloseAbsent(e.ctx, c, c.Held.Absent)
	if err != nil {
		t.Fatal(err)
	}
	wantEvents(t, got, EvTopicDeleted)
	if got[0].TsLo != first.At || got[0].TsHi != third.At {
		t.Fatalf("%+v", got[0])
	}
}

// A deletion that the journal of the controllers dates is not held: it keeps its exact hour.
func TestAbsentDatedByTheJournalIsClosedAtOnce(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	without(second, "orders")
	at := first.At + 12_000
	c, evs := e.ingestWith(second, &Exact{HoldAbsent: true, Meta: newFakeMeta().set(EvTopicDeleted, "orders", at)})
	wantEvents(t, evs, EvTopicDeleted)
	if c.Held != nil || evs[0].TsHi != at {
		t.Fatalf("%+v %+v", c.Held, evs[0])
	}
}

// Partitions a late reading lacks are not closed, so their return is no added partitions.
func TestMissingPartitionsHeldAreNotAddedBack(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	for i := range second.Topics {
		if second.Topics[i].Name == "orders" {
			second.Topics[i].Partitions = second.Topics[i].Partitions[:1]
		}
	}
	_, evs := e.ingestWith(second, &Exact{HoldAbsent: true})
	if len(evs) != 0 {
		t.Fatalf("%v", eventTypes(evs))
	}
	third := next(first, 60*time.Second)
	_, evs = e.ingestWith(third, &Exact{HoldAbsent: true})
	if len(evs) != 0 {
		t.Fatalf("%v", eventTypes(evs))
	}
}

// The lower bound of the deletion is the last capture that saw the topic, over many captures without it, and after a
// restart between them.
func TestAbsentBoundIsTheLastCaptureThatSawTheTopic(t *testing.T) {
	for _, restart := range []bool{false, true} {
		e, first := exactEnv(t)
		var c Capture
		for i := 1; i <= 49; i++ {
			topo := next(first, time.Duration(i)*30*time.Second)
			without(topo, "orders")
			c, _ = e.ingestWith(topo, &Exact{HoldAbsent: true})
			if restart && i == 10 {
				e.reopen()
			}
			if c.Held == nil || !slices.Equal(c.Held.Absent, []string{"orders"}) {
				t.Fatalf("restart %v capture %d: %+v", restart, i, c.Held)
			}
		}
		last := next(first, 50*30*time.Second)
		without(last, "orders")
		c, _ = e.ingestWith(last, &Exact{HoldAbsent: true})
		got, err := e.h.CloseAbsent(e.ctx, c, c.Held.Absent)
		if err != nil {
			t.Fatal(err)
		}
		wantEvents(t, got, EvTopicDeleted)
		if got[0].TsLo != first.At || got[0].TsHi != last.At {
			t.Fatalf("restart %v: %+v", restart, got[0])
		}
	}
}

// While a coordinator hands its groups over to another, neither lists them and no error says so: with HoldAbsent, a group is
// closed at the second reading without it, and its deletion goes back to the last reading that saw it.
func TestAGroupMissingFromOneReadingIsNotDeleted(t *testing.T) {
	e := newHEnv(t)
	hold := func() *Exact { return &Exact{HoldAbsent: true} }
	full := baseTopo(hist0.UnixMilli())
	e.ingestWith(full, hold())
	without := func(d time.Duration) *source.Topology {
		c := next(full, d)
		c.Groups = slices.DeleteFunc(c.Groups, func(g source.Group) bool { return g.Name == "billing" })
		return c
	}
	_, evs := e.ingestWith(without(30*time.Second), hold())
	wantEvents(t, evs)
	_, evs = e.ingestWith(next(full, time.Minute), hold()) // back: nothing was created
	wantEvents(t, evs)

	// A partial reading closes nothing and does not count, but the group was last seen before it.
	partial := without(90 * time.Second)
	partial.GroupsIncomplete = true
	_, evs = e.ingestWith(partial, hold())
	wantEvents(t, evs)
	_, evs = e.ingestWith(without(2*time.Minute), hold())
	wantEvents(t, evs)
	last := without(150 * time.Second)
	_, evs = e.ingestWith(last, hold())
	wantEvents(t, evs, EvGroupDeleted)
	if ev := eventOf(t, evs, EvGroupDeleted); ev.Subject != "billing" || ev.TsLo != full.At+60_000 || ev.TsHi != last.At {
		t.Errorf("%+v", ev)
	}
}

// A group listed again counts from zero, even in the middle of a rebalance that nothing else is written about.
func TestAGroupSeenInARebalanceIsNoLongerMissing(t *testing.T) {
	e := newHEnv(t)
	hold := func() *Exact { return &Exact{HoldAbsent: true} }
	full := baseTopo(hist0.UnixMilli())
	e.ingestWith(full, hold())
	without := func(d time.Duration) *source.Topology {
		c := next(full, d)
		c.Groups = slices.DeleteFunc(c.Groups, func(g source.Group) bool { return g.Name == "billing" })
		return c
	}
	_, evs := e.ingestWith(without(30*time.Second), hold())
	noDeleted(t, evs)
	moving := next(full, time.Minute)
	for i := range moving.Groups {
		if moving.Groups[i].Name == "billing" {
			moving.Groups[i].State = "PreparingRebalance"
		}
	}
	_, evs = e.ingestWith(moving, &Exact{HoldAbsent: true, Tells: func(*source.Group) bool { return true }})
	noDeleted(t, evs)
	_, evs = e.ingestWith(without(90*time.Second), hold())
	noDeleted(t, evs)
}

// Absent from two captures, then back under another identifier: the deletion goes back to the last capture that saw
// the topic, not to the one before the return.
func TestAbsentThenRecreatedIsBoundedByTheLastCaptureThatSawIt(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	without(second, "orders")
	e.ingestWith(second, &Exact{HoldAbsent: true})
	third := next(first, 60*time.Second)
	without(third, "orders")
	e.ingestWith(third, &Exact{HoldAbsent: true})
	fourth := next(first, 90*time.Second)
	for i := range fourth.Topics {
		if fourth.Topics[i].Name == "orders" {
			fourth.Topics[i].ID = "recreated-" + fourth.Topics[i].ID
		}
	}
	_, evs := e.ingestWith(fourth, &Exact{HoldAbsent: true})
	var del *Event
	for i := range evs {
		if evs[i].Type == EvTopicDeleted && evs[i].Subject == "orders" {
			del = &evs[i]
		}
	}
	if del == nil || del.TsLo != first.At || del.TsHi != fourth.At {
		t.Fatalf("deletion %+v, first %d fourth %d (%v)", del, first.At, fourth.At, eventTypes(evs))
	}
}
