package sim

import (
	"testing"
	"time"
)

// The preset noposition: commandes-notifications and audit-lecteur are Stable, their members hold their topic, and no position of
// theirs is ever read, whatever the time; commandes-facturation commits on the same topic.
func TestThePresetNoPositionHasMembersAndNoPosition(t *testing.T) {
	c, clk := preset(t, "noposition")
	for _, after := range []time.Duration{0, 10 * time.Minute, 48 * time.Hour} {
		clk.Advance(after)
		topo := read(t, c)
		s := sample(t, c)
		for name, topic := range map[string]string{"commandes-notifications": "commandes.validees.v3", "audit-lecteur": "audit-log"} {
			g := topo.Group(name)
			if g == nil || g.State != "Stable" || len(g.Members) == 0 || len(g.Members[0].Assigned[topic]) == 0 {
				t.Fatalf("after %s, %s: %+v", after, name, g)
			}
			if got, ok := s.Commits[name]; !ok || len(got) != 0 {
				t.Errorf("after %s, %s has positions: %v", after, name, got)
			}
		}
		if got := s.Commits["commandes-facturation"]["commandes.validees.v3"]; len(got) != 6 {
			t.Errorf("after %s, commandes-facturation: %v", after, got)
		}
	}
	// The topic that the first reads is written to; the other is not.
	a := sample(t, c)
	clk.Advance(time.Minute)
	b := sample(t, c)
	sum := func(s map[int32]int64) (n int64) {
		for _, v := range s {
			n += v
		}
		return n
	}
	if sum(b.End["commandes.validees.v3"]) <= sum(a.End["commandes.validees.v3"]) || sum(b.End["audit-log"]) != sum(a.End["audit-log"]) {
		t.Errorf("the ends: %v %v", sum(a.End["commandes.validees.v3"]), sum(b.End["commandes.validees.v3"]))
	}
}
