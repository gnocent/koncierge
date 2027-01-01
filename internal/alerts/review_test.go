package alerts

import (
	"context"
	"mime"
	"net/mail"
	"strings"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The comment of a threshold carries the number of objects that the start counts, as the start does.
func TestTheCommentOfAThresholdKeepsItsScope(t *testing.T) {
	r := newRig(t)
	f := &fakeCommenter{}
	r.commented(20, f)
	r.diagnoser(func(ctx context.Context, cluster string, iss diag.Issue) (Diagnosis, error) {
		d := kafkaB
		d.Facts = []store.Fact{{Label: "5", Value: "95 %", Link: "/c/c/b/5"}}
		return d, nil
	})
	crossed := diag.Issue{ID: "rule_crossed:cpu", Kind: "rule_crossed", Severity: diag.Severe, Subject: "cpu", Total: 2, Items: []diag.Item{{Name: "5"}, {Name: "6"}}}
	r.confirm(crossed)
	r.waitComment(crossed.ID)
	r.until("the comment in the journal", func() bool {
		rows, _ := r.st.AlertEventsAfter(r.ctx, 0, 10)
		return len(rows) == 2 && strings.Contains(string(rows[1].Payload), `"phase":"comment"`)
	})
	rows, _ := r.st.AlertEventsAfter(r.ctx, 0, 10)
	if !strings.Contains(string(rows[1].Payload), `"scope":"broker"`) {
		t.Errorf("no scope in %s", rows[1].Payload)
	}
}

// What the courriers say, as review found it wrong.
func TestTheClearTextOfTheReview(t *testing.T) {
	// 7, 8: a result that is unknown says to check; the word of the decision follows the language.
	info := ApprovalInfo{State: ApprovalFailed, Unknown: true, Kind: "group.delete", Target: "g", Author: "ann", DecidedBy: "bob", DecisionReason: "Décision prise"}
	fr := Notification{Cluster: "c", Phase: PhaseApproval, Approval: &info, Lang: "fr"}
	if b := fr.clearBody(); !strings.Contains(b, "\nDécision : Décision prise\nRésultat inconnu, la demande a peut-être été exécutée : vérifiez le cluster avant de la refaire.") {
		t.Errorf("fr: %q", b)
	}
	en := fr
	en.Lang = "en"
	if b := en.clearBody(); !strings.Contains(b, "\nDecision: Décision prise\nResult unknown, the request may have run: check the cluster before asking again.") {
		t.Errorf("en: %q", b)
	}
	// 6: the gesture of a removal of leaders, and not the one of an election; the generic body does not carry it.
	away := ApprovalInfo{State: ApprovalAsked, Kind: "placement.leaders", Target: "c", Author: "ann", Gesture: "placement.leadersAway"}
	n := Notification{Cluster: "c", Phase: PhaseApproval, Approval: &away, Lang: "fr"}
	if h := n.clearHeadline(); !strings.HasSuffix(h, "retirer les leaders de brokers, c") {
		t.Errorf("headline %q", h)
	}
	if g := n.rendered().Approval.Gesture; g != "" || away.Gesture == "" {
		t.Errorf("the generic body carries the gesture %q, or the stored one was changed", g)
	}
	// 9: a threshold that ships is named, one that a person wrote keeps its name.
	for subject, want := range map[string]string{"slow_writes": "Seuil franchi, écritures lentes", "mon-seuil": "Seuil franchi, mon-seuil"} {
		if got := clearName("rule_crossed", subject, true); got != want {
			t.Errorf("%s: %q, want %q", subject, got, want)
		}
	}
	if got := clearName("rule_crossed", "slow_writes", false); got != "Threshold crossed, slow writes" {
		t.Errorf("en: %q", got)
	}
	// 13: the label of a fact is not « Groupe ».
	d := Notification{Cluster: "c", Kind: "group_late", Phase: PhaseStart, Lang: "fr", Diagnosis: &Diagnosis{Facts: []store.Fact{{Label: "Groupe", Value: "g"}, {Label: "Groupes", Value: "g, h"}}}}
	if got := d.clearDiagnosis(true); !strings.Contains(got, "- Consumer group : g") || !strings.Contains(got, "- Consumer groups : g, h") {
		t.Errorf("labels: %q", got)
	}
}

// French punctuation is held with its word in what leaves (title and body), an address is not touched, English is left alone.
func TestFrenchTypographyIsHeldInWhatLeaves(t *testing.T) {
	if got, want := held("c : Seuil franchi ; 12 % ! ? « oui » https://k/x"), "c\u00a0: Seuil franchi\u00a0; 12\u00a0%\u00a0!\u00a0? «\u00a0oui\u00a0» https://k/x"; got != want {
		t.Errorf("held: %q, want %q", got, want)
	}
	n := rulePlain()
	n.Link = "https://k/c/x"
	m, err := mail.ReadMessage(strings.NewReader(string(message("a@x", []string{"b@x"}, n))))
	if err != nil {
		t.Fatal(err)
	}
	if subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject")); !strings.Contains(subject, "kafka-dense-01\u00a0: Seuil franchi") {
		t.Errorf("the subject: %q", subject)
	}
	if text := n.clearText(); !strings.Contains(text, "- iot.metrics-app-0014\u00a0: 6") || !strings.Contains(text, "sur 4 consumer groups.") {
		t.Errorf("the text: %q", text)
	}
	body, err := teamsBody(n)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "- iot.metrics-app-0014\u00a0: 6") && !strings.Contains(string(body), `\u00a0:`) {
		t.Errorf("the Teams body: %s", body)
	}
	if !strings.Contains(n.clearText(), "6 088 528 messages") || strings.Contains(n.clearText(), "https://k/c/x\u00a0") || !strings.HasSuffix(n.clearText(), "\nhttps://k/c/x") {
		t.Errorf("body: %q", n.clearText())
	}
	if en := (Notification{Cluster: "c", Kind: "topic_offline", Subject: "a", Phase: PhaseStart, Lang: "en"}); strings.Contains(en.clearText(), "\u00a0") {
		t.Errorf("english: %q", en.clearText())
	}
}

// An end whose start is not known says when it ended, and not the epoch.
func TestAnEndWithoutAStartSaysItsDate(t *testing.T) {
	for lang, want := range map[string]string{"fr": "\n\nTerminé le 30/12 à 19:41 UTC", "en": "\n\nEnded on 30/12 at 19:41 UTC"} {
		n := Notification{Cluster: "c", Kind: "topic_offline", Subject: "a", Phase: PhaseEnd, At: t1230, Lang: lang}
		if got := n.clearBody(); !strings.HasSuffix(got, want) || strings.Contains(got, "1970") {
			t.Errorf("%s: %q", lang, got)
		}
	}
}
