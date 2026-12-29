package assistant

import (
	"strings"
	"testing"

	"koncierge/internal/diag"
)

func TestWritesSentenceNamesTheBrokerAndWhoWaits(t *testing.T) {
	five, ms := int32(5), 55.4
	rule := &diag.RuleInfo{Metric: "broker.slow_write_ms", Op: ">", Value: 20, Unit: "ms"}
	mk := func(subject string, total int, step string, waiting []int32) diag.Issue {
		return diag.Issue{Subject: subject, Total: total, Rule: rule, Items: []diag.Item{{Name: "5", Reading: &ms}},
			Writes: &diag.WritesInfo{Broker: &five, Step: step, Waiting: waiting}}
	}
	for _, c := range []struct {
		iss    diag.Issue
		en, fr string
	}{
		{mk("slow_writes", 1, "copies", []int32{1, 2, 3, 4, 9, 10, 11, 12}), "makes 8 brokers wait", "fait attendre 8 brokers"},
		{mk("slow_writes", 1, "queue", nil), "queue", "file d’attente"},
		{mk("slow_writes", 1, "leader", nil), "on its own", "chez lui"},
		{mk("slow_writes", 1, "response", nil), "response", "réponse"},
		{mk("slow_writes", 5, "copies", nil), "5 brokers", "5 brokers"},
		{mk("writes_throttled", 1, "", nil), "throttled", "bridés"},
	} {
		if got := ruleHeadline(c.iss); !strings.Contains(got, c.en) || strings.Contains(got, "broker.slow_write_ms") {
			t.Errorf("en %q lacks %q", got, c.en)
		}
		if got := ruleHeadlineFR(c.iss); !strings.Contains(got, c.fr) || strings.Contains(got, "broker.slow_write_ms") {
			t.Errorf("fr %q lacks %q", got, c.fr)
		}
	}
	other := diag.Issue{Subject: "mine", Total: 1, Rule: rule, Items: []diag.Item{{Name: "5", Reading: &ms}}}
	if !strings.Contains(ruleHeadline(other), "is crossed") {
		t.Error("another rule keeps its sentence")
	}
}

// The cause of the cluster is said of its broker only, and the time is that of the whole write.
func TestWritesSentenceOfAnotherBrokerAndOfTheWholeWrite(t *testing.T) {
	five, seven, ms := int32(5), int32(7), 45.3 // said whole, as on the screens
	rule := &diag.RuleInfo{Metric: "broker.slow_write_ms", Op: ">", Value: 20, Unit: "ms"}
	mk := func(w *diag.WritesInfo) diag.Issue {
		return diag.Issue{Subject: "slow_writes", Total: 1, Rule: rule, Items: []diag.Item{{Name: "5", Reading: &ms}}, Writes: w}
	}
	for _, c := range []struct {
		name   string
		w      *diag.WritesInfo
		en, fr string
	}{
		{"another broker is the cause", &diag.WritesInfo{Broker: &seven, Step: "copies", Waiting: []int32{1, 5}}, "Slow writes around broker 5: 45 ms per write when last over the limit.", "Écritures lentes autour du broker 5 : 45 ms par écriture au dernier dépassement."},
		{"no cause said: the time may be another broker's", nil, "Slow writes around broker 5: 45 ms per write when last over the limit.", "Écritures lentes autour du broker 5 : 45 ms par écriture au dernier dépassement."},
		{"no cause named, copies", &diag.WritesInfo{Step: "copies"}, "Broker 5: waits for its copies, 45 ms per write.", "Broker 5 : attend ses copies, 45 ms par écriture."},
		{"copies, nobody waiting", &diag.WritesInfo{Broker: &five, Step: "copies"}, "Broker 5: waits for its copies, 45 ms per write.", "Broker 5 : attend ses copies, 45 ms par écriture."},
		{"copies, only itself", &diag.WritesInfo{Broker: &five, Step: "copies", Waiting: []int32{5}}, "Broker 5: waits for its copies, 45 ms per write.", "Broker 5 : attend ses copies, 45 ms par écriture."},
		{"one waits", &diag.WritesInfo{Broker: &five, Step: "copies", Waiting: []int32{5, 2}}, "Broker 5 makes 1 broker wait, 45 ms per write.", "Le broker 5 fait attendre 1 broker, 45 ms par écriture."},
		{"leader", &diag.WritesInfo{Broker: &five, Step: "leader"}, "Broker 5: 45 ms per write, mostly on its own side.", "Broker 5 : 45 ms par écriture, surtout chez lui."},
		{"queue", &diag.WritesInfo{Broker: &five, Step: "queue"}, "Broker 5: 45 ms per write, mostly in its queue.", "Broker 5 : 45 ms par écriture, surtout en file d’attente."},
		{"response", &diag.WritesInfo{Broker: &five, Step: "response"}, "Broker 5: 45 ms per write, mostly the response.", "Broker 5 : 45 ms par écriture, surtout la réponse."},
	} {
		if got := writesSentence(mk(c.w), false); got != c.en {
			t.Errorf("%s en: %q, want %q", c.name, got, c.en)
		}
		if got := writesSentence(mk(c.w), true); got != c.fr {
			t.Errorf("%s fr: %q, want %q", c.name, got, c.fr)
		}
	}
}
