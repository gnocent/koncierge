package alerts

import (
	"strings"
	"testing"
)

const t1400 = int64(1767103200000) // 2025-12-30T14:00:00Z

func clearDigest(lang string) Notification {
	return Notification{Cluster: "c", ID: "digest", Kind: "digest", Phase: PhaseDigest, Severity: "warn", Total: 30, At: t1400 + 3600000, Lang: lang,
		Digest: &Digest{Hour: t1400, Cap: 20,
			Types:  []DigestType{{"rule_crossed", 12}, {"group_late", 10}, {"broker_lost", 5}, {"zz_new", 3}},
			Others: 3, More: 2, Ended: 1, Linked: 1,
			Top: []DigestEntry{
				{Kind: "rule_crossed", Subject: "retard", Severity: "severe", Items: []string{"a", "b"}},
				{Kind: "broker_lost", Subject: "5", Severity: "warn", Ended: true, Items: []string{"5"}, Unmeasured: 1, Of: 3},
				{Kind: "group_late", Severity: "warn", Items: []string{"g"}, Unmeasured: 1, Of: 1, UnmeasuredSince: t1230},
			},
			Events: []DigestEvent{{Rule: "r", N: 2}}}}
}

func TestTheDigestIsToldInClearWords(t *testing.T) {
	fr := clearDigest("fr")
	if got, want := fr.clearHeadline(), "[À surveiller] c : 30 alertes gardées par le plafond, de 14:00 à 15:00 UTC, 20 messages par heure au plus"; got != want {
		t.Errorf("fr headline %q, want %q", got, want)
	}
	for _, s := range []string{"\nPar problème : Seuil franchi 12, En retard 10, Broker perdu 5 et 1 autre problème (3 alertes)",
		"\nLes plus graves :\n- [À traiter] Seuil franchi, retard (a, b)\n- [À surveiller] Broker perdu, 5, 1 sur 3 plus mesuré, terminée\n- [À surveiller] En retard (g), plus mesuré depuis le 30/12 à 19:41 UTC\n- et 2 de plus\n\nTerminées",
		"\nTerminées : 1", "\nÉvénements : r 2", "\net 1 alerte liée"} {
		if !strings.Contains(fr.clearBody(), s) {
			t.Errorf("fr: %q is not in\n%s", s, fr.clearBody())
		}
	}
	en := clearDigest("en")
	if got, want := en.clearHeadline(), "[To watch] c: 30 alerts kept by the cap, 14:00 to 15:00 UTC, 20 messages per hour at most"; got != want {
		t.Errorf("en headline %q, want %q", got, want)
	}
	for _, s := range []string{"\nBy problem: Threshold crossed 12, Late 10, Broker lost 5 and 1 more problem (3 alerts)", "\n- [To watch] Broker lost, 5, 1 of 3 no longer measured, over\n",
		"\nMost severe:\n- [To handle]", "\n- and 2 more\n\nOver: 1", "\nEvents: r 2", "\nand 1 linked alert"} {
		if !strings.Contains(en.clearBody(), s) {
			t.Errorf("en: %q is not in\n%s", s, en.clearBody())
		}
	}
	events := Notification{Cluster: "c", Phase: PhaseDigest, Lang: "en", Digest: &Digest{Events: []DigestEvent{{Rule: "r", N: 1}}}}
	if got, want := events.clearHeadline(), "[For info] c: 1 event kept by the cap"; got != want {
		t.Errorf("events only: %q, want %q", got, want)
	}
}

func TestAReminderIsToldInClearWords(t *testing.T) {
	n := Notification{Cluster: "c", Kind: KindReminder, Phase: PhaseReminder, Severity: "severe", At: t1230 + 3600000, Total: 2, Lang: "fr",
		Alerts: []ReminderAlert{
			{Kind: "rule_crossed", Severity: "severe", Subject: "retard", Items: []string{"a", "b", "c"}, Total: 5, Since: t1230, Linked: 1, Link: "https://k/x"},
			{Kind: "broker_lost", Severity: "warn", Subject: "5", Items: []string{"5"}, Total: 1, Since: t1230, Unmeasured: 1},
		}}
	want := `[À traiter] c : 2 alertes que personne n’a prises
- [À traiter] Seuil franchi, retard (a, b, c et 2 de plus), depuis le 30/12 à 19:41 UTC et 1 alerte liée : https://k/x
- [À surveiller] Broker perdu, 5, depuis le 30/12 à 19:41 UTC, plus mesuré`
	if got := n.clearBody(); got != want {
		t.Errorf("fr:\n%s\nwant:\n%s", got, want)
	}
	en := n
	en.Lang, en.Alerts = "en", n.Alerts[:1]
	en.Alerts[0].Link, en.Link = "", "https://k/alerts"
	if got := en.clearText(); !strings.HasSuffix(got, "alert\n\nhttps://k/alerts") {
		t.Errorf("the link is not apart from the list: %q", got)
	}
	want = `[To handle] c: 1 alert nobody has taken
- [To handle] Threshold crossed, retard (a, b, c and 2 more), since 30/12 at 19:41 UTC and 1 linked alert`
	if got := en.clearBody(); got != want {
		t.Errorf("en:\n%s\nwant:\n%s", got, want)
	}
}

func TestAnApprovalIsToldInClearWords(t *testing.T) {
	info := ApprovalInfo{ID: 1, State: ApprovalRefused, Kind: "topic.delete", Target: "orders", Author: "ann", DecidedBy: "bob", Reason: "ménage", DecisionReason: "non"}
	n := Notification{Cluster: "c", Kind: KindApproval, Phase: PhaseApproval, Approval: &info, Lang: "fr"}
	want := "c : Demande refusée : supprimer un topic, orders\nDemandée par ann, décidée par bob\nMotif : ménage\nDécision : non"
	if got := n.clearBody(); got != want {
		t.Errorf("fr:\n%s\nwant:\n%s", got, want)
	}
	n.Lang = "en"
	want = "c: Request refused: delete a topic, orders\nRequested by ann, decided by bob\nReason: ménage\nDecision: non"
	if got := n.clearBody(); got != want {
		t.Errorf("en:\n%s\nwant:\n%s", got, want)
	}
	asked := ApprovalInfo{State: ApprovalAsked, Kind: "zz.new", Author: "ann"}
	if got, want := (Notification{Cluster: "c", Phase: PhaseApproval, Approval: &asked, Lang: "fr"}).clearBody(), "c : Demande d’approbation : zz.new\nDemandée par ann"; got != want {
		t.Errorf("asked: %q, want %q", got, want)
	}
	unknown := ApprovalInfo{State: ApprovalFailed, Unknown: true, Kind: "group.delete", Target: "g", Author: "ann", DecidedBy: "bob"}
	if got := (Notification{Cluster: "c", Phase: PhaseApproval, Approval: &unknown, Lang: "en"}).clearHeadline(); got != "c: Result unknown: delete a consumer group, g" {
		t.Errorf("unknown: %q", got)
	}
}

func TestAnEventIsToldWithTheNamesOfTheScreen(t *testing.T) {
	one := Notification{Cluster: "c", Phase: PhaseEvent, Kind: KindEvent, Since: t1230, Last: t1230, Total: 1, Items: []string{"g1"}, EventTypes: []string{"group_created"}, Lang: "fr"}
	if got, want := one.clearBody(), "[c] Consumer group g1 créé à 19:41 UTC"; got != want {
		t.Errorf("one fr: %q, want %q", got, want)
	}
	one.Lang = "en"
	if got, want := one.clearBody(), "[c] Consumer group g1 created at 19:41 UTC"; got != want {
		t.Errorf("one en: %q, want %q", got, want)
	}
	many := Notification{Cluster: "c", Phase: PhaseEvent, Kind: KindEvent, Since: t1230, Last: t1230 + 300000, Total: 4, Objects: 4, Items: []string{"g1", "g2", "g3"},
		EventTypes: []string{"group_created", "topic_created"}, Lang: "fr", By: byOutside}
	if got, want := many.clearBody(), "[c] 4 événements (Consumer group créé, Topic créé) entre 19:41 et 19:46 UTC : g1, g2, g3 et 1 autre, hors de Koncierge"; got != want {
		t.Errorf("many fr: %q, want %q", got, want)
	}
	same := many
	same.EventTypes, same.Lang = []string{"group_deleted"}, "en"
	if got, want := same.clearBody(), "[c] 4 consumer groups deleted between 19:41 and 19:46 UTC: g1, g2, g3 and 1 other, outside Koncierge"; got != want {
		t.Errorf("same en: %q, want %q", got, want)
	}
	if strings.Contains(one.clearBody(), "Groupe") || strings.Contains(many.clearBody(), "group_created") {
		t.Errorf("a code or the old word is said")
	}
}
