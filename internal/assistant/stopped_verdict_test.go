package assistant

import (
	"testing"

	"koncierge/internal/diag"
)

// The sentence of stopped_with_lag says "stopped" only of groups that all are; one caught by the
// retention or not told is worded by its verdict, in both languages.
func TestStoppedWithLagHeadlineSaysTheVerdicts(t *testing.T) {
	items := []diag.Item{{Name: "a", Value: 9, Verdict: diag.VerdictStopped}, {Name: "b", Value: 5, Verdict: diag.VerdictRetention}, {Name: "c", Value: 1, Verdict: diag.VerdictUnknown}}
	iss := diag.Issue{ID: "stopped_with_lag", Kind: diag.KindStoppedWithLag, Total: 3, Counts: diag.Counts{Lag: 15}, Items: items,
		ByVerdict: map[string]int{diag.VerdictStopped: 1, diag.VerdictRetention: 1, diag.VerdictUnknown: 1}}
	if got, want := headline(iss), "3 groups are behind with no reader (1 stopped, 1 threatened by retention, 1 undetermined); messages waiting: 15."; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
	if got, want := headlineFR(iss), "3 consumer groups sont en retard sans lecteur (1 arrêté, 1 menacé par la rétention, 1 indéterminé) ; messages en attente : 15."; got != want {
		t.Errorf("fr: %q, want %q", got, want)
	}
	one := diag.Issue{ID: "stopped_with_lag", Kind: diag.KindStoppedWithLag, Total: 1, Counts: diag.Counts{Lag: 7}, Items: items[2:], ByVerdict: map[string]int{diag.VerdictUnknown: 1}}
	if got, want := headlineFR(one), "Le consumer group c est en retard sans lecteur (1 indéterminé) ; messages en attente : 7."; got != want {
		t.Errorf("fr, one: %q, want %q", got, want)
	}
	// All stopped: the sentence stays what it was.
	all := diag.Issue{ID: "stopped_with_lag", Kind: diag.KindStoppedWithLag, Total: 1, Counts: diag.Counts{Lag: 9}, Items: items[:1], ByVerdict: map[string]int{diag.VerdictStopped: 1}}
	if got, want := headline(all), "Group a stopped with 9 messages waiting."; got != want {
		t.Errorf("all stopped: %q, want %q", got, want)
	}
}
