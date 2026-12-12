package assistant

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// brokerTenFenced is the problem of the isolation of broker 10, on the host m1.
func brokerTenFenced() diag.Issue {
	return diag.Issue{ID: "broker_fenced:10", Kind: diag.KindBrokerFenced, Severity: diag.Warn, Subject: "10", Total: 2,
		Focus:  diag.Focus{Machine: "m1", Brokers: []int32{10}},
		Counts: diag.Counts{Brokers: 1, Partitions: 85, UnderReplicated: 85},
		Items:  []diag.Item{{Name: "orders", Value: 55}, {Name: "payments", Value: 30}},
		Since:  t0.Add(-12 * time.Minute).UnixMilli()}
}

// fencedMap is cannedMap with broker 10 isolated: lost to the map, and told fenced.
func fencedMap() canned {
	m := cannedMap(10)
	for _, r := range m["racks"].([]any) {
		for _, h := range r.(canned)["machines"].([]any) {
			for _, b := range h.(canned)["brokers"].([]any) {
				if b.(canned)["id"] == 10 {
					b.(canned)["fenced"] = true
				}
			}
		}
	}
	return m
}

// An isolated broker is worded as one that runs: isolated, not down; what to look at is the cut and the
// session, and it is never told to reassign its partitions; the host is not said lost.
func TestFencedBrokerOnCannedAnswers(t *testing.T) {
	bodies := map[string]any{
		"/clusters/prod/map":    fencedMap(),
		"/clusters/prod/topics": cannedTopics(cannedTopic("orders", 0, 0, 55, 10, 20), cannedTopic("payments", 0, 0, 30, 10, 30), cannedTopic("clean", 0, 0, 0, 10)),
	}
	en := diagnoseCanned(t, "", bodies, brokerTenFenced())
	for _, want := range []string{"Broker 10 is isolated: it runs and still answers, but the controller has set it aside; partitions affected: 85.", "isolated for 12 min", "Partitions under-replicated: 85"} {
		if !strings.Contains(en.Summary, want) {
			t.Errorf("en summary %q lacks %q", en.Summary, want)
		}
	}
	if strings.Contains(en.Summary, "down for") || strings.Contains(en.Summary, "lost as a whole") {
		t.Errorf("an isolated broker is not down: %q", en.Summary)
	}
	var todo string
	for _, f := range en.Facts {
		if f.Label == "What to look at" {
			todo = f.Value
		}
		if f.Label == "Host" && strings.Contains(f.Value, "lost") {
			t.Errorf("the host is not lost: %q", f.Value)
		}
	}
	for _, want := range []string{"network between this broker and the controllers", "session", "becomes lost"} {
		if !strings.Contains(todo, want) {
			t.Errorf("what to look at %q lacks %q", todo, want)
		}
	}
	if strings.Contains(todo, "reassign") {
		t.Errorf("its partitions are not to be moved while the cut may end: %q", todo)
	}
	if !slices.Contains(linksOf(en.Links), "Broker 10 /c/prod/b/10") {
		t.Errorf("links %v lack the broker", linksOf(en.Links))
	}

	fr := diagnoseCanned(t, "fr", bodies, brokerTenFenced())
	for _, want := range []string{"Le broker 10 est isolé : il tourne et répond encore, mais le contrôleur l’a écarté ; partitions touchées : 85.", "isolé depuis 12 min"} {
		if !strings.Contains(fr.Summary, want) {
			t.Errorf("fr summary %q lacks %q", fr.Summary, want)
		}
	}
}

// The objects of broker_fenced are topics, as those of broker_lost: they lead to the screen of the topic.
func TestFencedBrokerObjectsLeadToTheirTopic(t *testing.T) {
	x := &exec{}
	for _, kind := range []string{"broker_lost", "broker_fenced"} {
		out := x.objects("prod", issue{Kind: kind}, []json.RawMessage{json.RawMessage(`{"name":"orders","value":4}`)})
		if len(out) != 1 || out[0].Name != "orders" || !strings.HasSuffix(out[0].Link, "/c/prod/t/orders") {
			t.Errorf("%s: objects %+v", kind, out)
		}
	}
}
