package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The mark is a row: put, kept as it was when put again, listed by cluster in one query, removed.
func TestCriticalMarks(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if _, err := st.CriticalMark(ctx, "banc", CriticalTopic, "orders"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no mark yet: %v", err)
	}
	if none, err := st.CriticalMarks(ctx, "banc", ""); err != nil || none == nil || len(none) != 0 {
		t.Errorf("a cluster without marks lists an empty list: %#v %v", none, err)
	}
	for _, m := range []CriticalMark{
		{"banc", CriticalTopic, "orders", "alice", 0}, {"banc", CriticalGroup, "orders", "alice", 0},
		{"banc", CriticalTopic, "audit", "bob", 0}, {"demo", CriticalTopic, "orders", "bob", 0},
	} {
		if changed, err := st.SetCritical(ctx, m.Cluster, m.Kind, m.Name, m.Author, true); err != nil || !changed {
			t.Fatalf("%+v: %v %v", m, changed, err)
		}
	}
	// The same name is a topic and a group; another cluster has its own marks.
	clk.Advance(time.Hour)
	if changed, err := st.SetCritical(ctx, "banc", CriticalTopic, "orders", "bob", true); err != nil || changed {
		t.Errorf("put again: %v %v", changed, err)
	}
	got, err := st.CriticalMark(ctx, "banc", CriticalTopic, "orders")
	if err != nil || got.Author != "alice" || got.Updated != t0.UnixMilli() {
		t.Errorf("the mark keeps its author and its date: %+v %v", got, err)
	}
	all, err := st.CriticalMarks(ctx, "banc", "")
	if err != nil || len(all) != 3 || all[0].Kind != CriticalGroup || all[1].Name != "audit" || all[2].Name != "orders" {
		t.Errorf("marks of banc, by kind then name: %+v %v", all, err)
	}
	if topics, err := st.CriticalMarks(ctx, "banc", CriticalTopic); err != nil || len(topics) != 2 {
		t.Errorf("topics of banc: %+v %v", topics, err)
	}
	if changed, err := st.SetCritical(ctx, "banc", CriticalTopic, "orders", "bob", false); err != nil || !changed {
		t.Errorf("remove: %v %v", changed, err)
	}
	if changed, err := st.SetCritical(ctx, "banc", CriticalTopic, "orders", "bob", false); err != nil || changed {
		t.Errorf("remove what is not there: %v %v", changed, err)
	}
	if _, err := st.CriticalMark(ctx, "banc", CriticalGroup, "orders"); err != nil {
		t.Errorf("the group of the same name keeps its mark: %v", err)
	}
	if _, err := st.SetCritical(ctx, "banc", "broker", "1", "bob", true); err == nil {
		t.Error("a kind other than topic and group was accepted")
	}
}
