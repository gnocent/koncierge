package alerts

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
)

func TestRoundsSeeTheRootsFirstThenTheRestInTheirOrder(t *testing.T) {
	issues := []diag.Issue{{Kind: diag.KindRuleCrossed}, {Kind: diag.KindBrokerFenced}, {Kind: diag.KindGrowingLag}, {Kind: diag.KindRackLost}, {Kind: diag.KindDiskFull}}
	if got := rounds(issues); !slices.Equal(got, []int{1, 3, 0, 2, 4}) {
		t.Errorf("%v", got)
	}
	if got := rounds(nil); len(got) != 0 {
		t.Errorf("%v", got)
	}
}
