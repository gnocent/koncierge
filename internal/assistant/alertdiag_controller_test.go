package assistant

import (
	"encoding/json"
	"testing"

	"koncierge/internal/diag"
)

// A silent dedicated controller is worded with what the quorum still allows, in both languages.
func TestTheHeadlineOfAControllerLost(t *testing.T) {
	warn := diag.Issue{Kind: diag.KindControllerLost, Severity: diag.Warn, Total: 1, Items: []diag.Item{{Name: "3001"}}, Quorum: &diag.QuorumInfo{Responding: 2, Voters: 3}}
	if got, want := headline(warn), "Controller 3001 is silent: the quorum holds with 2 voters out of 3."; got != want {
		t.Errorf("en, warn: %q", got)
	}
	if got, want := headlineFR(warn), "Le contrôleur 3001 est muet : le quorum tient avec 2 votants sur 3."; got != want {
		t.Errorf("fr, warn: %q", got)
	}
	severe := diag.Issue{Kind: diag.KindControllerLost, Severity: diag.Severe, Total: 2, Items: []diag.Item{{Name: "3001"}, {Name: "3002"}}, Quorum: &diag.QuorumInfo{Responding: 1, Voters: 3}}
	if got, want := headline(severe), "2 controllers are silent: 1 voter out of 3 answers, the quorum is lost, no more change of metadata (no topic created, no leader elected)."; got != want {
		t.Errorf("en, severe: %q", got)
	}
	if got, want := headlineFR(severe), "2 contrôleurs sont muets : 1 votant sur 3, le quorum est perdu, plus aucun changement de métadonnées (ni topic créé, ni leader élu)."; got != want {
		t.Errorf("fr, severe: %q", got)
	}
	d := &diagnosing{cluster: "prod"}
	d.issueFacts(severe)
	if len(d.facts) != 3 || d.facts[0].Value != "1 out of 3" || d.facts[1].Label != "Controller 3001" {
		t.Errorf("facts: %+v", d.facts)
	}
}

// The objects of controller_lost are controllers: they get no link to a topic.
func TestControllerLostObjectsHaveNoTopicLink(t *testing.T) {
	x := &exec{}
	out := x.objects("prod", issue{Kind: "controller_lost"}, []json.RawMessage{json.RawMessage(`{"name":"3001"}`)})
	if len(out) != 1 || out[0].Name != "3001" || out[0].Link != "" {
		t.Errorf("objects: %+v", out)
	}
}

// The diagnosis of an alert says it without the interface: the sentence, the voters that answer and
// each silent controller, in both languages.
func TestControllerLostDiagnosis(t *testing.T) {
	iss := diag.Issue{ID: diag.KindControllerLost, Kind: diag.KindControllerLost, Severity: diag.Warn, Total: 1, Items: []diag.Item{{Name: "3001"}}, Quorum: &diag.QuorumInfo{Responding: 2, Voters: 3}}
	en := diagnoseCanned(t, "", nil, iss)
	if en.Summary != "Controller 3001 is silent: the quorum holds with 2 voters out of 3." || len(en.Facts) != 2 || en.Facts[0].Value != "2 out of 3" || en.Facts[1].Label != "Controller 3001" {
		t.Errorf("en: %+v", en)
	}
	fr := diagnoseCanned(t, "fr", nil, iss)
	if fr.Summary != "Le contrôleur 3001 est muet : le quorum tient avec 2 votants sur 3." || fr.Facts[0].Label != "Votants qui répondent" || fr.Facts[1].Label != "Contrôleur 3001" {
		t.Errorf("fr: %+v", fr)
	}
}

// A quorum that no longer answers says how many voters it had and none that answer, in both languages,
// and names the controllers silent before the loss.
func TestTheQuorumThatNoLongerAnswersIsWorded(t *testing.T) {
	iss := diag.Issue{ID: diag.KindControllerLost, Kind: diag.KindControllerLost, Severity: diag.Severe, Total: 1, Items: []diag.Item{{Name: "3001"}}, Quorum: &diag.QuorumInfo{Voters: 3, Unread: true}}
	if got, want := headline(iss), "The controller quorum no longer answers (3 voters known): no more change of metadata (no topic created, no leader elected). Silent already before: 3001."; got != want {
		t.Errorf("en: %q", got)
	}
	if got, want := headlineFR(iss), "Le quorum des contrôleurs ne répond plus (3 votants connus) : plus aucun changement de métadonnées (ni topic créé, ni leader élu). Déjà muets avant : 3001."; got != want {
		t.Errorf("fr: %q", got)
	}
	none := iss
	none.Items, none.Total = nil, 0
	if got, want := headline(none), "The controller quorum no longer answers (3 voters known): no more change of metadata (no topic created, no leader elected)."; got != want {
		t.Errorf("en, none silent before: %q", got)
	}
	en := diagnoseCanned(t, "", nil, iss)
	if len(en.Facts) != 3 || en.Facts[0].Label != "Voters known" || en.Facts[0].Value != "3" || en.Facts[1].Label != "Voters answering" || en.Facts[1].Value != "unknown: the quorum does not answer" || en.Facts[2].Label != "Controller 3001" {
		t.Errorf("en facts: %+v", en.Facts)
	}
	fr := diagnoseCanned(t, "fr", nil, iss)
	if fr.Facts[0].Label != "Votants connus" || fr.Facts[1].Value != "inconnu : le quorum ne répond pas" {
		t.Errorf("fr facts: %+v", fr.Facts)
	}
}
