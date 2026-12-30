package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"testing"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// A topic deleted by a gesture that Kafka did not answer is tied to it; next to a gesture refused for good it is not; unreadable
// details break nothing.
func TestMatchGesturesTiesAnUnansweredGesture(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.UnixMilli(1_000_000))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	put := func(at time.Duration, action, target string, d any) int64 {
		clk.Set(time.UnixMilli(1_000_000).Add(at))
		if err := st.Audit(ctx, "t.durand", action, target, d); err != nil {
			t.Fatal(err)
		}
		var id int64
		st.Meta.QueryRow(`SELECT max(id) FROM audit`).Scan(&id)
		return id
	}
	lost := put(0, "action.failed.topic.delete", "atelier/lost", map[string]any{"state": "unknown"})
	put(0, "action.failed.topic.delete", "atelier/refused", map[string]any{"state": "failed"})
	if _, err := st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`, 1_000_000, "a", "action.failed.topic.delete", "atelier/garbled", "not json"); err != nil {
		t.Fatal(err)
	}
	mk := func(id int64, subject string) Change {
		ts := int64(1_000_000 + 20_000)
		return Change{ID: fmt.Sprintf("atelier/w/%d", id), Cluster: "atelier", Event: store.Event{ID: id, TsLo: ts, TsHi: ts, Type: store.EvTopicDeleted, Subject: subject}}
	}
	got, err := MatchGestures(ctx, st, []Change{mk(1, "lost"), mk(2, "refused"), mk(3, "garbled")}, func(string) time.Duration { return 30 * time.Second })
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int64{"atelier/w/1": lost}; !maps.Equal(got, want) {
		t.Errorf("tied: %v, want %v", got, want)
	}
}

type unsureJournal struct{}

func (unsureJournal) AuditObjects(_ context.Context, cluster string, _ []string, _, _ int64) ([]store.AuditEntry, bool, error) {
	return []store.AuditEntry{
		{ID: 1, Ts: 50, Action: "action.failed.topic.delete", Target: cluster + "/orders", Details: json.RawMessage(`{"unsure":true}`)},
		{ID: 2, Ts: 60, Action: "action.topic.config", Target: cluster + "/orders"},
		{ID: 3, Ts: 70, Action: "action.placement.leaders", Target: cluster + "/orders", Details: json.RawMessage(`{"away":true}`)},
	}, false, nil
}

// The chronicle of a topic carries the mark of an unanswered gesture to its element, and an element that names brokers is not one.
func TestChronicleGestureCarriesTheUnsureMark(t *testing.T) {
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	got, _, err := readChronicleGestures(context.Background(), unsureJournal{}, "prod", self, nil, 0, 100, true)
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	for _, g := range got {
		if g.Unsure != (g.ID == 1) || g.Away != (g.ID == 3) {
			t.Errorf("gesture %d: unsure %v, away %v", g.ID, g.Unsure, g.Away)
		}
	}
	if d := string(chronicleGestureDetails(got[2])); d != `{"unsure":true}` {
		t.Errorf("details %s", d)
	}
	// A gesture that did not end well is the kind that makes a change all the same.
	if !gestureKind(chronicle.Item{Type: store.EvTopicDeleted}, chronicle.Item{Type: "action.failed.topic.delete"}) {
		t.Error("gestureKind does not read action.failed.")
	}
}
