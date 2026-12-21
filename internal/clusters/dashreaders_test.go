package clusters

import (
	"math"
	"testing"

	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// two groups that read the same topic: the lag of its readers is the sum of the two pairs, and it has two readers at least.
func TestReadersOfATopic(t *testing.T) {
	r := newRig(t)
	for _, g := range []string{"reader-a", "reader-b"} {
		if err := r.sim.CreateGroup(sim.GroupSpec{Name: g, Topics: []string{"clickstream"}}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 40)
	h := &handlers{s: r.server, reg: r.reg}
	pairs := readerPairs(r.c, []string{"clickstream"})["clickstream"]
	has := map[string]bool{}
	for _, k := range pairs {
		has[k] = true
	}
	if !has["reader-a|clickstream"] || !has["reader-b|clickstream"] {
		t.Fatalf("pairs of clickstream: %v", pairs)
	}
	m := measureOf(t, "topic_readers_lag")
	got, err := h.currentValues(r.ctx, r.c, m, []string{"clickstream"})
	if err != nil {
		t.Fatal(err)
	}
	byKey, err := h.latestOf(r.ctx, r.c, m, pairs)
	if err != nil || len(byKey) < 2 {
		t.Fatalf("pairs: %v %v", byKey, err)
	}
	sum := 0.0
	for _, v := range byKey {
		sum += v
	}
	if math.Abs(got["clickstream"]-sum) > 1e-9 {
		t.Errorf("lag of the readers = %v, pairs sum to %v", got, sum)
	}
	kind, keysOf := memberKeys(r.c, m, []string{"clickstream"})
	if kind != m.Kind || len(keysOf["clickstream"]) != len(pairs) {
		t.Errorf("memberKeys: %q %v", kind, keysOf)
	}

	n, err := h.currentValues(r.ctx, r.c, measureOf(t, "topic_readers"), []string{"clickstream", "no-such-topic"})
	if err != nil {
		t.Fatal(err)
	}
	snap := r.c.coll.Latest()
	in, err := r.c.input(r.ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	if want := float64(len(diag.TopicReaders(in, "clickstream"))); n["clickstream"] != want || want < 2 {
		t.Errorf("readers = %v, the diagnosis counts %v", n, want)
	}
	if _, ok := n["no-such-topic"]; ok {
		t.Errorf("an unknown topic has no count: %v", n)
	}
}

// the commits of a group come per second: the series holds the mean count of a slice of 30 s.
func TestCommitsAreShownPerSecond(t *testing.T) {
	r, h := newValuesRig(t)
	m := measureOf(t, "group_commits")
	if math.Abs(m.Scale*30-1) > 1e-12 {
		t.Fatalf("scale = %v, want 1/30", m.Scale)
	}
	groups := existingNames(r.c, r.c.coll.Latest(), dashboard.ObjGroup)
	raw, err := h.rawValues(r.ctx, r.c, m, groups)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.currentValues(r.ctx, r.c, m, groups)
	if err != nil {
		t.Fatal(err)
	}
	for g, v := range raw {
		if math.Abs(got[g]-v/30) > 1e-9 {
			t.Errorf("%s: %v, want %v", g, got[g], v/30)
		}
	}
}
