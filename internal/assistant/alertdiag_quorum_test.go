package assistant

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
)

// A quorum that is not read is worded in both languages, naming the right that is missing when the cluster refuses, and
// the diagnosis of its alert says the right as a fact; it names no object.
func TestAQuorumNotReadIsWorded(t *testing.T) {
	denied := diag.Issue{ID: diag.KindQuorumUnreadable, Kind: diag.KindQuorumUnreadable, Severity: diag.Warn, Subject: "Describe", Total: 1}
	if got, want := headline(denied), "The quorum of the metadata is not read: the cluster refuses the account (right Describe missing), so the controllers are not watched."; got != want {
		t.Errorf("en, refused: %q", got)
	}
	if got, want := headlineFR(denied), "Quorum non lisible : les contrôleurs ne sont pas surveillés (droit Describe manquant sur le cluster)."; got != want {
		t.Errorf("fr, refused: %q", got)
	}
	silent := denied
	silent.Subject = ""
	if got, want := headline(silent), "The quorum of the metadata is not read: the controllers are not watched."; got != want {
		t.Errorf("en: %q", got)
	}
	if got, want := headlineFR(silent), "Quorum non lisible : les contrôleurs ne sont pas surveillés."; got != want {
		t.Errorf("fr: %q", got)
	}
	inFrench(t, "the headline", headlineFR(denied))
	en := diagnoseCanned(t, "", nil, denied)
	if len(en.Facts) == 0 || en.Facts[len(en.Facts)-1].Value != "Describe" {
		t.Errorf("the diagnosis does not say the right: %+v", en)
	}
	if !slices.Contains(brokerKinds, diag.KindQuorumUnreadable) {
		t.Error("the problem names a topic or a group in the assistant")
	}
}
