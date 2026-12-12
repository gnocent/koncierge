package clusters

import (
	"context"
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

type countingJournal struct{ reads int }

func (c *countingJournal) AuditObjects(_ context.Context, cluster string, subjects []string, _, _ int64) ([]store.AuditEntry, bool, error) {
	c.reads++
	return []store.AuditEntry{{ID: 7, Ts: 50, Actor: "alice", Action: "action.topic.config", Target: cluster + "/" + subjects[0]}}, false, nil
}

// One test by role (arbitrage 7): the journal is read for the roles that may read it, and only for them.
func TestChronicleGesturesByRole(t *testing.T) {
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	for _, c := range []struct {
		role string
		see  bool
	}{{"reader", false}, {"operator", true}, {"super", true}} {
		j := &countingJournal{}
		got, _, err := readChronicleGestures(context.Background(), j, "prod", self, nil, 0, 100, c.see)
		if err != nil {
			t.Fatal(err)
		}
		if c.see && (len(got) != 1 || got[0].ID != 7 || got[0].Actor != "alice" || got[0].Object != self || j.reads != 1) {
			t.Errorf("%s: %+v reads=%d", c.role, got, j.reads)
		}
		if !c.see && (len(got) != 0 || j.reads != 0) {
			t.Errorf("%s sees the journal: %+v reads=%d", c.role, got, j.reads)
		}
	}
}
