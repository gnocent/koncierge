package alerts

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTemplateBodyEscapesQuotesLinesAndAccents(t *testing.T) {
	n := sampleStart()
	n.Subject = "ordres \"é\"\nsuite"
	b, err := templateBody(`{"titre": "{{.Titre}}", "cluster": "{{.Cluster}}", "objets": "{{.Objets_liste}}", "lien": "{{.Lien}}"}`, n)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("not JSON: %s (%v)", b, err)
	}
	if got["titre"] != n.Headline() || !strings.Contains(got["titre"], "é\"\nsuite") || got["cluster"] != "prod" || got["objets"] != "g1, g2 and 1 more" || got["lien"] != n.Link {
		t.Errorf("values: %v", got)
	}
}

func TestATemplateChannelSendsItsTemplateAndAnUnreadableOneSendsTheGenericBody(t *testing.T) {
	n := sampleStart()
	b, _ := webhookBodyOf("template", `{"g": "{{.Gravite}}"}`, n)
	if string(b) != `{"g": "warn"}` {
		t.Errorf("body: %s", b)
	}
	got, _ := webhookBodyOf("template", `{"g": "{{.Nope}}"}`, n)
	want, _ := genericBody(n)
	if string(got) != string(want) {
		t.Errorf("fallback: %s", got)
	}
}

// A template of a channel gets the objects of a digest, of a reminder and the text of a comment, not the title alone.
func TestTemplateValuesOfDigestReminderAndComment(t *testing.T) {
	d := templateValues(Notification{Phase: PhaseDigest, Cluster: "c", Severity: "warn", Total: 2,
		Digest: &Digest{Top: []DigestEntry{{Kind: "group_stuck", Subject: "orders-s3-sink"}}, More: 3}})["Objets_liste"]
	if d != "group_stuck orders-s3-sink and 3 more" {
		t.Fatalf("digest: %q", d)
	}
	r := templateValues(Notification{Phase: PhaseReminder, Alerts: []ReminderAlert{{Kind: "k", Subject: "s"}}})["Objets_liste"]
	if r != "k s" {
		t.Fatalf("reminder: %q", r)
	}
	c := templateValues(Notification{Phase: PhaseComment, Comment: &Comment{Text: "look at the lag"}})["Objets_liste"]
	if c != "look at the lag" {
		t.Fatalf("comment: %q", c)
	}
	if v := templateValues(Notification{Phase: PhaseStart, Link: "https://k/x"})["Que_faire"]; v != "https://k/x" {
		t.Fatalf("anchor: %q", v)
	}
}

// The alerts of a digest and of a reminder that have several objects have no subject: their objects are in the list.
func TestTemplateValuesNamesTheObjectsOfAlertsWithoutSubject(t *testing.T) {
	d := templateValues(Notification{Phase: PhaseDigest, Digest: &Digest{Top: []DigestEntry{{Kind: "lag", Items: []string{"a", "b"}}}}})["Objets_liste"]
	if d != "lag (a, b)" {
		t.Fatalf("digest: %q", d)
	}
	r := templateValues(Notification{Phase: PhaseReminder, Alerts: []ReminderAlert{{Kind: "lag", Items: []string{"a", "b"}}}})["Objets_liste"]
	if r != "lag (a, b)" {
		t.Fatalf("reminder: %q", r)
	}
}
