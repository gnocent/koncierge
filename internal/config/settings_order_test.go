package config

import (
	"slices"
	"testing"
)

// The order of the teams and of the masking rules decides: a change of order is named. That of the clusters is not.
func TestAChangeOfOrderIsNamed(t *testing.T) {
	a, b, c := "  - {name: a, topics: ['^a']}\n", "  - {name: b, topics: ['^b']}\n", "  - {name: c, topics: ['^c']}\n"
	_, _, changed, moved, err := SectionChanges("teams:\n"+a+b+c, "teams:\n"+b+a+c, "teams")
	if err != nil || changed.Count != 0 || moved.Count != 2 || !slices.Equal(moved.Names, []string{"b", "a"}) {
		t.Errorf("%v %+v %+v", err, changed, moved)
	}
	// One goes away: the others keep their order.
	_, removed, _, moved, _ := SectionChanges("teams:\n"+a+b+c, "teams:\n"+a+c, "teams")
	if removed.Count != 1 || moved.Count != 0 {
		t.Errorf("%+v %+v", removed, moved)
	}
	_, _, _, moved, _ = SectionChanges("masking:\n  rules:\n  "+a+"  "+b, "masking:\n  rules:\n  "+b+"  "+a, "masking")
	if moved.Count != 2 {
		t.Errorf("masking: %+v", moved)
	}
	_, _, _, moved, _ = SectionChanges("clusters:\n  - id: a\n  - id: b\n", "clusters:\n  - id: b\n  - id: a\n", "clusters")
	if moved.Count != 0 {
		t.Errorf("clusters: %+v", moved)
	}
}
