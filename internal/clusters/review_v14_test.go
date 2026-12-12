package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// A transitive level compares a schema with every version, and the preview only asks about the
// last one: it says so, in a warning that names the level, and says nothing at a level that is not
// transitive.
func TestAPreviewAtATransitiveLevelSaysItTestedTheLastVersionOnly(t *testing.T) {
	r, reg := writeRig(t)
	codes := func(p planIn) []string {
		var out []string
		for _, w := range p.Warnings {
			out = append(out, w.Code)
		}
		return out
	}
	if p := r.plan(register("orders-value", orderCompatible)); slices.Contains(codes(p), "compat_latest_only") {
		t.Fatalf("at BACKWARD: %+v", p.Warnings)
	}
	reg.SetLevel("orders-value", "FULL_TRANSITIVE")
	p := r.plan(register("orders-value", orderCompatible))
	var got string
	for _, w := range p.Warnings {
		if w.Code == "compat_latest_only" {
			got = w.Detail
		}
	}
	if got != "FULL_TRANSITIVE" {
		t.Errorf("at FULL_TRANSITIVE: %+v", p.Warnings)
	}
	// A subject that does not exist yet has nothing to compare with, whatever the level.
	reg.SetLevel("", "BACKWARD_TRANSITIVE")
	if p := r.plan(register("brand-new-value", orderCompatible)); slices.Contains(codes(p), "compat_latest_only") {
		t.Errorf("a new subject: %+v", p.Warnings)
	}
}

// The subjects of a registry are merged in linear time: ten thousand are the ordinary size of a large
// one, and a hundred thousand must not take seconds. (The bound is wide: a slow machine is not a regression.)
func TestTheSubjectsOfALargeRegistryAreMergedInLinearTime(t *testing.T) {
	const n = 100_000
	all := make([]string, 0, n)
	live := make([]string, 0, n)
	for i := range n {
		name := fmt.Sprintf("subject-%06d-value", i)
		all = append(all, name)
		if i%10 != 0 {
			live = append(live, name)
		}
	}
	// A registry that does not know the parameter gives the live subjects only: they come in `all` too.
	live = append(live, "only-live-value")
	start := time.Now()
	out := mergeSubjects(live, all)
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("merging %d subjects took %v", n, d)
	}
	if len(out.names) != n+1 || !slices.IsSorted(out.names) || len(out.deleted) != n/10 || out.deleted["only-live-value"] || !out.deleted["subject-000000-value"] || out.deleted["subject-000001-value"] {
		t.Errorf("merged: %d names, %d deleted", len(out.names), len(out.deleted))
	}
	if out := mergeSubjects([]string{"b", "a"}, nil); !slices.Equal(out.names, []string{"a", "b"}) || len(out.deleted) != 0 {
		t.Errorf("live only: %+v", out)
	}
}
