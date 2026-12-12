package assistant

import (
	"testing"

	"koncierge/internal/diag"
)

// A silent topic is worded with its silence and the rate it usually has, in both languages.
func TestTheHeadlineOfASilentTopic(t *testing.T) {
	rate := 920.4
	one := diag.Issue{Kind: diag.KindProducerSilent, Total: 1, Items: []diag.Item{{Name: "payments.auth", Value: (2*60 + 14) * 60_000, Reading: &rate}}}
	if got, want := headline(one), "Topic payments.auth has been silent for 2 h 14 min (usually 920 msg/min)."; got != want {
		t.Errorf("en: %q", got)
	}
	if got, want := headlineFR(one), "Le topic payments.auth est muet depuis 2 h 14 min (920 msg/min d’habitude)."; got != want {
		t.Errorf("fr: %q", got)
	}
	many := one
	many.Total = 3
	if got := headline(many); got != "3 topics usually written to have gone silent." {
		t.Errorf("en, several: %q", got)
	}
	for ms, want := range map[int64]string{30_000: "1 min", 59 * 60_000: "59 min", 60 * 60_000: "1 h 00 min", 47*3600_000 + 59*60_000: "47 h 59 min", 72 * 3600_000: "3 days"} {
		if got := silentFor(ms, false); got != want {
			t.Errorf("%d ms: %q, want %q", ms, got, want)
		}
	}
	if got := silentFor(72*3600_000, true); got != "3 jours" {
		t.Errorf("fr days: %q", got)
	}
}
