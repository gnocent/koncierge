package assistant

import (
	"strings"
	"testing"

	"koncierge/internal/diag"
)

// A stuck group is told in a sentence, in both languages, with its lag after a colon.
func TestHeadlineOfAStuckGroup(t *testing.T) {
	iss := diag.Issue{Kind: diag.KindGroupStuck, Total: 1, Counts: diag.Counts{Lag: 42310}, Items: []diag.Item{{Name: "billing", Value: 42310, Stalled: 4, Of: 6}}}
	if got := headline(iss); !strings.HasPrefix(got, "Group billing stuck") || !strings.Contains(got, "42310") {
		t.Errorf("en: %q", got)
	}
	if got := headlineFR(iss); !strings.HasPrefix(got, "Le consumer group billing est bloqué") || !strings.Contains(got, "42") {
		t.Errorf("fr: %q", got)
	}
	iss.Total = 3
	if got := headlineFR(iss); !strings.Contains(got, "3 consumer groups sont bloqués") {
		t.Errorf("fr, several: %q", got)
	}
}
