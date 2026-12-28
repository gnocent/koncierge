package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

func topicsPtr(names ...string) *[]string { return &names }

// A problem group_no_position is worded from the problem itself, in both languages: the group, the topics it has no
// position on, since when, what to do and the limit (a consumer that never commits by choice is told too).
func TestAlertDiagnosisOfAGroupWithoutPosition(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	since := now.Add(-12 * time.Minute).UnixMilli()
	one := diag.Issue{ID: "group_no_position", Kind: diag.KindGroupNoPosition, Severity: diag.Warn, Total: 1, Since: since,
		Focus: diag.Focus{Groups: []string{"billing"}}, Items: []diag.Item{{Name: "billing", Value: 1, Since: since, Topics: topicsPtr("orders")}}}
	several := diag.Issue{ID: "group_no_position", Kind: diag.KindGroupNoPosition, Severity: diag.Warn, Total: 1, Since: since,
		Items: []diag.Item{{Name: "billing", Value: 5, Since: since, Topics: topicsPtr("a", "b", "c", "d", "e")}}}
	groups := diag.Issue{ID: "group_no_position", Kind: diag.KindGroupNoPosition, Severity: diag.Warn, Total: 3, Since: since,
		Items: []diag.Item{{Name: "billing", Value: 1, Since: since, Topics: topicsPtr("orders")}, {Name: "mailer", Value: 1, Since: since + 1, Topics: topicsPtr("mails")}, {Name: "audit", Value: 2, Since: since + 2, Topics: topicsPtr("x", "y")}}}
	bare := diag.Issue{ID: "group_no_position", Kind: diag.KindGroupNoPosition, Severity: diag.Warn, Total: 1, Items: []diag.Item{{Name: "billing", Value: 1}}}

	for _, tc := range []struct {
		name, lang string
		iss        diag.Issue
		summary    string
		facts      map[string]string
	}{
		{"one topic", "en", one,
			"Group billing has members assigned topic orders, which is written to, and no committed position on it. Restart the consumers of the group: a client that starts again asks the broker for the topic afresh. A consumer that never commits by choice is reported too.",
			map[string]string{"Group": "billing", "Topics without position": "orders", "Since": "2026-11-17 09:48 UTC (12 min ago)"}},
		{"five topics", "en", several,
			"Group billing has members assigned 5 topics that are written to, and no committed position on them. Restart the consumers of the group: a client that starts again asks the broker for the topic afresh. A consumer that never commits by choice is reported too.",
			map[string]string{"Topics without position": "a, b, c and 2 more"}},
		{"three groups", "en", groups,
			"3 groups have members assigned a topic that is written to, and no committed position on it. Restart the consumers of each group: a client that starts again asks the broker for the topic afresh. A consumer that never commits by choice is reported too.",
			map[string]string{"Groups": "billing, mailer, audit", "Group": "billing"}},
		{"no topic, no date", "en", bare,
			"Group billing has members assigned a topic that is written to, and no committed position on it. Restart the consumers of the group: a client that starts again asks the broker for the topic afresh. A consumer that never commits by choice is reported too.",
			map[string]string{"Group": "billing"}},
		{"un topic", "fr", one,
			"Le consumer group billing a des membres affectés au topic orders, qui reçoit des messages, et n’a commité aucune position dessus. Redémarrez les consommateurs du consumer group : un client qui redémarre redemande le topic au broker. Un consommateur qui ne commite jamais par choix est signalé aussi.",
			map[string]string{"Groupe": "billing", "Topics sans position": "orders", "Depuis": "2026-11-17 09:48 UTC (il y a 12 min)"}},
		{"cinq topics", "fr", several,
			"Le consumer group billing a des membres affectés à 5 topics qui reçoivent des messages, et n’a commité aucune position sur ces topics. Redémarrez les consommateurs du consumer group : un client qui redémarre redemande le topic au broker. Un consommateur qui ne commite jamais par choix est signalé aussi.",
			map[string]string{"Topics sans position": "a, b, c et 2 autres"}},
		{"trois groupes", "fr", groups,
			"3 consumer groups ont des membres affectés à un topic qui reçoit des messages, et n’ont commité aucune position dessus. Redémarrez les consommateurs de chaque consumer group : un client qui redémarre redemande le topic au broker. Un consommateur qui ne commite jamais par choix est signalé aussi.",
			map[string]string{"Groupes": "billing, mailer, audit"}},
		{"sans topic ni date", "fr", bare,
			"Le consumer group billing a des membres affectés à un topic qui reçoit des messages, et n’a commité aucune position dessus. Redémarrez les consommateurs du consumer group : un client qui redémarre redemande le topic au broker. Un consommateur qui ne commite jamais par choix est signalé aussi.",
			nil},
	} {
		dg := b.cat.AlertDiagnoser(func() time.Time { return now })
		if tc.lang == "fr" {
			dg = dg.In("fr")
		}
		d, err := dg.Diagnose(context.Background(), "prod", tc.iss)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if d.Summary != tc.summary {
			t.Errorf("%s: summary %q, want %q", tc.name, d.Summary, tc.summary)
		}
		if tc.lang == "fr" {
			diagnosisInFrench(t, tc.name, d)
		}
		got := map[string]string{}
		for _, f := range d.Facts {
			got[f.Label] = f.Value
		}
		for label, want := range tc.facts {
			if tc.lang == "fr" && label == "Group" {
				label = "Groupe"
			}
			if got[label] != want {
				t.Errorf("%s: %s = %q, want %q (all: %v)", tc.name, label, got[label], want, got)
			}
		}
		if tc.name == "one topic" {
			for _, f := range d.Facts {
				if f.Label == "Group" && f.Link != "/c/prod/g/billing" || f.Label == "Topics without position" && f.Link != "/c/prod/t/orders" {
					t.Errorf("link of %s: %q", f.Label, f.Link)
				}
			}
		}
		if len(d.Facts) > maxDiagnosisFacts || strings.Contains(d.Summary, "group no position") {
			t.Errorf("%s: %d facts, summary %q", tc.name, len(d.Facts), d.Summary)
		}
	}
}

// The problem names groups: it is listed against the group it names when a group is diagnosed, and never against a
// topic that happens to bear the same name.
func TestAGroupWithoutPositionNamesGroupsOnly(t *testing.T) {
	it := issue{ID: "group_no_position", Kind: "group_no_position"}
	it.Focus.Groups = []string{"orders"}
	items := []issue{it}
	if got := naming(items, "orders", true); len(got) != 1 {
		t.Errorf("the group: %+v", got)
	}
	if got := naming(items, "orders", false); len(got) != 0 {
		t.Errorf("a topic of the same name: %+v", got)
	}
}
