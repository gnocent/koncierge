package diag_test

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/remedy"
)

// Every kind of the catalogue has a class; the roots are the four of the plan.
func TestLinkClassOfEveryKind(t *testing.T) {
	for _, k := range remedy.Kinds() {
		if !diag.HasLinkClass(k) {
			t.Errorf("%s has no class of link", k)
		}
	}
	for _, k := range []string{diag.KindRackLost, diag.KindMachineLost, diag.KindBrokerLost, diag.KindBrokerFenced} {
		if diag.ClassOf(k) != diag.LinkRoot {
			t.Errorf("%s is not a root", k)
		}
	}
	if diag.ClassOf(diag.KindRetentionRisk) != diag.LinkMarked || diag.ClassOf(diag.KindGrowingLag) != diag.LinkHeld || diag.ClassOf("unknown") != diag.LinkNever {
		t.Error("classes")
	}
}

func TestRootsAreTheRootKinds(t *testing.T) {
	got := diag.Roots([]diag.Issue{{Kind: diag.KindGrowingLag}, {Kind: diag.KindBrokerFenced, Focus: diag.Focus{Brokers: []int32{3}}}, {Kind: diag.KindDiskFull}, {Kind: diag.KindRackLost}})
	if len(got) != 2 || got[0].Kind != diag.KindBrokerFenced || got[1].Kind != diag.KindRackLost {
		t.Errorf("%v", got)
	}
}
