package alerts

import (
	"strings"
	"testing"

	"koncierge/internal/store"
)

func thresholdAlert(link, label string) *store.Alert {
	return &store.Alert{Cluster: "c", ID: "rule_crossed:r", Kind: "rule_crossed", Severity: "warn", Subject: "r", Total: 3, Items: []string{"a"},
		Diagnosis: &Diagnosis{Summary: "La règle r est franchie", Facts: []Fact{{Label: "Règle", Value: "r : …"}, {Label: label, Value: "1", Link: link}}}}
}

// A threshold carries its clear text and the kind of its objects; the end, which has no clear text, still knows the kind.
func TestAnnounceCopiesThePlainTextAndTheScopeOfAThreshold(t *testing.T) {
	e := &Engine{}
	a := thresholdAlert("/c/c/g/orders", "orders")
	plain := &store.Plain{Summary: "Plus de 500 messages de retard, sur 3 consumer groups."}
	start, _ := e.announce(a, PhaseStart, 1, &Diagnosis{Summary: "x", Facts: a.Diagnosis.Facts, Plain: plain}, nil)
	if start.Plain != plain || start.Scope != "group" {
		t.Errorf("start: plain %v, scope %q", start.Plain, start.Scope)
	}
	end, _ := e.announce(a, PhaseEnd, 2, nil, nil)
	if end.Plain != nil || end.Scope != "group" {
		t.Errorf("end: plain %v, scope %q", end.Plain, end.Scope)
	}
	other := thresholdAlert("/c/c/g/orders", "orders")
	other.Kind = "group_late"
	if n, _ := e.announce(other, PhaseStart, 1, other.Diagnosis, nil); n.Scope != "" || n.Plain != nil {
		t.Errorf("another kind says no scope: %q", n.Scope)
	}
}

func TestTheScopeOfAThresholdByTheScreenOfItsFigures(t *testing.T) {
	for _, c := range []struct{ link, label, want string }{
		{"/c/c/b/7", "Broker 7", "broker"},
		{"/c/c/t/orders", "orders", "topic"},
		{"/c/c/m/h1", "h1", "host"},
		{"/c/c/m/h1", "h1:/data", ""}, // a mount point: the machines are not what is counted
		{"", "x", ""},
	} {
		if got := scopeOf(thresholdAlert(c.link, c.label).Diagnosis); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.link, c.label, got, c.want)
		}
	}
}

// The generic webhook never says the clear text; the queue (the JSON of the notification) keeps it.
func TestThePlainTextIsNotInTheGenericBody(t *testing.T) {
	n := rulePlain()
	b, err := genericBody(n)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "plain") || strings.Contains(string(b), "scope") || strings.Contains(string(b), "6 088") {
		t.Errorf("generic body: %s", b)
	}
}

func TestBoundKeepsThePlainTextToo(t *testing.T) {
	facts := make([]Fact, 20)
	for i := range facts {
		facts[i].Value = strings.Repeat("é", 1000)
	}
	d := bound(Diagnosis{Plain: &store.Plain{Summary: strings.Repeat("é", 1000), Facts: facts}})
	if len([]rune(d.Plain.Summary)) != maxSummary || len(d.Plain.Facts) != maxFacts || len([]rune(d.Plain.Facts[0].Value)) != maxFactValue {
		t.Errorf("not bound: %d %d", len([]rune(d.Plain.Summary)), len(d.Plain.Facts))
	}
	if len(facts) != 20 || len([]rune(facts[0].Value)) != 1000 {
		t.Error("the diagnoser's facts were changed")
	}
}
