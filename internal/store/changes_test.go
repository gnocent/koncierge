package store

import (
	"fmt"
	"slices"
	"testing"
)

func TestChangeTypesAreChangesAndHaveAFamilyOrNone(t *testing.T) {
	for _, tp := range []string{EvReassignStarted, EvReassignFinished, EvLeaderChanged, EvISRShrunk, EvBrokerLeft, EvGroupRebalanced} {
		if slices.Contains(ChangeTypes, tp) {
			t.Errorf("%s is a state, not a change of the audit", tp)
		}
	}
	// v31, F1b: replicas_changed is a change, of the family of the moves, tied to the jobs that moved the partition.
	if !slices.Contains(ChangeTypes, EvReplicasChanged) || ChangeFamily(EvReplicasChanged) != FamilyMoves {
		t.Error("replicas_changed is a change of the family moves")
	}
	if got := ChangeTypesOf([]string{FamilyMoves}); !slices.Equal(got, []string{EvReplicasChanged}) {
		t.Errorf("moves: %v", got)
	}
	if got := ChangeTypesOf([]string{FamilyACL}); !slices.Equal(got, []string{EvACLAdded, EvACLRemoved}) {
		t.Errorf("acl: %v", got)
	}
	if got := ChangeTypesOf(nil); len(got) != len(ChangeTypes) {
		t.Errorf("all: %v", got)
	}
	if ChangeFamily(EvTopicCreated) != FamilyTopics || ChangeFamily(EvBrokerConfigChanged) != "" {
		t.Error("families")
	}
}

// The text of an event filter is found in the subject and in the details, whatever the case; with a budget a search that
// reads that many events without a whole page stops and says where to go on, and going on ends it with each event once.
func TestEventTextAndBudget(t *testing.T) {
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	for i := 1; i <= 20; i++ {
		who := "User:etl"
		if i == 3 || i == 18 {
			who = "User:Legacy-ETL"
		}
		if ok, err := e.h.RecordEvent(e.ctx, EvACLAdded, SevInfo, fmt.Sprintf("Topic:t%d", i), first.At, map[string]any{"principal": who, "i": i}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	to := first.At + 60_000
	subjects := func(evs []Event) []string {
		var out []string
		for _, ev := range evs {
			out = append(out, ev.Subject)
		}
		return out
	}
	f := EventFilter{Types: ChangeTypes, Text: "legacy-etl"}
	evs, next, stopped, err := e.h.SearchEventsBudget(e.ctx, 0, to, f, 10, nil)
	if err != nil || stopped || next != nil || !slices.Equal(subjects(evs), []string{"Topic:t18", "Topic:t3"}) {
		t.Fatalf("details, no budget: %v %v %v %v", subjects(evs), next, stopped, err)
	}
	if evs, _, _ = e.h.SearchEvents(e.ctx, 0, to, EventFilter{Text: "TOPIC:T1"}, 50, nil); len(evs) != 11 { // t1, t10..t19
		t.Errorf("a text in the subject: %d", len(evs))
	}
	// Budget of 6 events: t20..t15 read, t18 found; then t14..t9; then t8..t3 finds t3; then the end.
	f.Budget = 6
	var all []string
	var cur *EventCursor
	for n := 0; n < 10; n++ {
		evs, next, stopped, err = e.h.SearchEventsBudget(e.ctx, 0, to, f, 10, cur)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, subjects(evs)...)
		if next == nil {
			break
		}
		if !stopped {
			t.Fatalf("a cursor without a stop, with a page of 10 and 2 matches")
		}
		cur = next
	}
	if !slices.Equal(all, []string{"Topic:t18", "Topic:t3"}) {
		t.Errorf("by slices of 6: %v", all)
	}
	// The first slice stops with what it found and says so.
	evs, next, stopped, _ = e.h.SearchEventsBudget(e.ctx, 0, to, f, 10, nil)
	if !stopped || next == nil || !slices.Equal(subjects(evs), []string{"Topic:t18"}) {
		t.Errorf("first slice: %v %v %v", subjects(evs), next, stopped)
	}
}
