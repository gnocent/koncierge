package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// eager_rebalances is told from the same judgement and the same counts as the note of a group: the groups that the note keeps,
// the most rebalanced first, and nothing when none is kept.
func TestEagerRebalancesIsTheProblemOfTheGroupsThatCarryTheNote(t *testing.T) {
	r := newRig(t)
	r.run(2)
	now := r.clk.Now().UnixMilli()
	r.c.eager.mu.Lock()
	r.c.eager.at, r.c.eager.counts, r.c.eager.cut = now, map[string]int{"hot": 7, "hotter": 12, "calm": 4, "coop": 30}, false
	r.c.eager.mu.Unlock()
	two := []source.Member{{ID: "a"}, {ID: "b"}}
	g := func(name, as string) source.Group {
		return source.Group{Name: name, Type: "classic", ProtocolType: "consumer", Protocol: as, Members: two}
	}
	in := diag.Input{Topology: &source.Topology{Groups: []source.Group{g("hot", "range"), g("calm", "range"), g("coop", "cooperative-sticky"), g("hotter", "sticky")}}}
	got := r.c.eagerIssue(r.ctx, in)
	if len(got) != 1 || got[0].Kind != diag.KindEagerRebalances || got[0].Severity != diag.Info {
		t.Fatalf("%+v", got)
	}
	if it := got[0].Items; len(it) != 2 || it[0].Name != "hotter" || it[0].Value != 12 || it[1].Name != "hot" || it[1].Value != 7 {
		t.Errorf("items: %+v", it)
	}
	in.Topology.Groups = in.Topology.Groups[1:3]
	if got := r.c.eagerIssue(r.ctx, in); len(got) != 0 {
		t.Errorf("no group kept: %+v", got)
	}
	if got := r.c.eagerIssue(r.ctx, diag.Input{}); len(got) != 0 {
		t.Errorf("no topology: %+v", got)
	}
}
