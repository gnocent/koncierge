package assistant

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/rules"
)

func plainOfRule(t *testing.T, lang string, iss diag.Issue) (summary string, facts []string) {
	t.Helper()
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(context.Background(), "prod", iss)
	if err != nil {
		t.Fatal(err)
	}
	if d.Plain == nil {
		t.Fatal("no plain text")
	}
	for _, f := range d.Plain.Facts {
		facts = append(facts, f.Label+" = "+f.Value)
		if f.Label == "Rule" || f.Label == "Règle" {
			t.Errorf("the rule is in the plain text: %+v", f)
		}
	}
	return d.Plain.Summary, facts
}

func TestThePlainTextOfAThreshold(t *testing.T) {
	lag := diag.RuleIssue("retard-commandes", "warn", diag.RuleInfo{Metric: "group.lag_messages", Op: ">", Value: 500, Unit: "messages", For: 120_000},
		[]diag.Crossing{{Object: "iot.a", Value: 6088528}, {Object: "iot.b", Value: 5419}, {Object: "iot.c", Value: 1}, {Object: "iot.d", Value: 2}})
	delay := diag.RuleIssue("tard", "warn", diag.RuleInfo{Metric: "group.lag_seconds", Op: ">", Value: 120, Unit: "seconds"}, []diag.Crossing{{Object: "g", Value: 300}})
	idle := diag.RuleIssue("idle", "warn", diag.RuleInfo{Metric: "broker.network_idle", Op: "<", Value: 0.3, Unit: "ratio", For: 300_000,
		And: []diag.RuleAnd{{Metric: "broker.process_cpu", Op: ">=", Value: 0.9, Unit: "ratio"}}},
		[]diag.Crossing{{Object: "7", Value: 0.12, Added: []float64{0.95}}, {Object: "8", Value: 0.2, Added: []float64{0.91}}})
	fall := diag.RuleIssue("chute", "warn", diag.RuleInfo{Metric: "topic.produced", Op: "<", Value: -50, Unit: "messages/s", Vs: "1d"},
		[]diag.Crossing{{Object: "orders", Value: 120, Ref: ptr(480.0)}})
	mounts := diag.RuleIssue("disque", "warn", diag.RuleInfo{Metric: "host.fs_used_ratio", Op: ">", Value: 0.9, Unit: "ratio"},
		[]diag.Crossing{{Object: "h:/a", Value: 0.95}, {Object: "h:/b", Value: 0.93}, {Object: "h:/c", Value: 0.92}})
	atLeast := diag.RuleIssue("retard", "warn", diag.RuleInfo{Metric: "group.lag_messages", Op: ">=", Value: 500, Unit: "messages", For: 120_000},
		[]diag.Crossing{{Object: "iot.a", Value: 700}, {Object: "iot.b", Value: 900}})
	almostFull := diag.RuleIssue("disque", "warn", diag.RuleInfo{Metric: "host.fs_used_ratio", Op: "<=", Value: 0.1, Unit: "ratio"},
		[]diag.Crossing{{Object: "h:/a", Value: 0.05}, {Object: "h:/b", Value: 0.08}, {Object: "h:/c", Value: 0.1}})
	gone := diag.RuleIssue("retard", "warn", diag.RuleInfo{Metric: "group.lag_messages", Op: ">", Value: 500, Unit: "messages"},
		[]diag.Crossing{{Object: "g", Value: 700, Unmeasured: true, MeasuredAt: 1767123672000}})
	for _, c := range []struct {
		name, lang string
		iss        diag.Issue
		summary    string
		fact       string
	}{
		{"lag fr", "fr", lag, "Plus de 500 messages de retard pendant 2 min, sur 4 consumer groups.", "iot.a = 6" + groupSep + "088" + groupSep + "528 messages"},
		{"lag en", "en", lag, "More than 500 messages behind for 2 min, on 4 consumer groups.", "iot.a = 6,088,528 messages"},
		{"delay fr", "fr", delay, "Plus de 2 min de retard, sur le consumer group g.", "g = 5 min"},
		{"idle fr", "fr", idle, "Threads réseau libres : moins de 30 %, et cPU du broker", ""},
		{"fall fr", "fr", fall, "Production du topic : baisse de plus de 50 % par rapport à hier, sur le topic orders.", ""},
		{"fall en", "en", fall, "Topic production: down by more than 50% compared with yesterday, on topic orders.", ""},
		{"mounts fr", "fr", mounts, "Système de fichiers de la machine : plus de 90 %, sur 3 systèmes de fichiers.", ""},
		{"at least fr", "fr", atLeast, "500 messages ou plus de retard pendant 2 min, sur 2 consumer groups.", ""},
		{"at least en", "en", atLeast, "500 messages or more behind for 2 min, on 2 consumer groups.", ""},
		{"at most fr", "fr", almostFull, "Système de fichiers de la machine : 10 % ou moins, sur 3 systèmes de fichiers.", ""},
		{"at most en", "en", almostFull, "File system of the machine: 10% or less, on 3 file systems.", ""},
		{"gone fr", "fr", gone, "", "g = 700 messages, plus mesuré depuis le 30/12/2025 à 19:41 UTC"},
		{"gone en", "en", gone, "", "g = 700 messages, not measured since 30/12/2025 at 19:41 UTC"},
	} {
		sum, facts := plainOfRule(t, c.lang, c.iss)
		if c.name == "idle fr" {
			c.summary = "Threads réseau libres : moins de 30 %, et CPU du broker : 90 % ou plus pendant 5 min, sur 2 brokers."
			c.fact = "Broker 7 = 12 % ; CPU du broker 95 %"
		}
		if c.summary != "" && sum != c.summary {
			t.Errorf("%s: summary %q, want %q", c.name, sum, c.summary)
		}
		if c.fact != "" && !contains(facts, c.fact) {
			t.Errorf("%s: no fact %q in %q", c.name, c.fact, facts)
		}
	}
}

// The year is said when it is not the one of now.
func TestPlainWhenSaysTheYearWhenItDiffers(t *testing.T) {
	now := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	if got := plainWhen(1767123672000, now, true); got != "30/12/2025 à 19:41 UTC" {
		t.Errorf("fr %q", got)
	}
	if got := plainWhen(1767123672000, now.AddDate(-1, 0, 0), false); got != "30/12 at 19:41 UTC" {
		t.Errorf("en %q", got)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func ptr[T any](v T) *T { return &v }

// The plain text starts with the sentence of the slow writes, and the generic text keeps its rule.
func TestThePlainTextStartsWithTheSentenceOfTheSlowWrites(t *testing.T) {
	five, ms := int32(5), 55.0
	iss := diag.RuleIssue("slow_writes", "warn", diag.RuleInfo{Metric: "broker.slow_write_ms", Op: ">", Value: 20, Unit: "ms"}, []diag.Crossing{{Object: "5", Value: ms}})
	iss.Writes = &diag.WritesInfo{Broker: &five, Step: "copies", Waiting: []int32{1, 2, 3, 4, 5, 6, 7, 8, 9}}
	sum, _ := plainOfRule(t, "fr", iss)
	if !strings.HasPrefix(sum, "Le broker 5 fait attendre 8 brokers, 55 ms par écriture. ") {
		t.Errorf("summary %q", sum)
	}
}

// No unit of a metric stays in English in the words of a person, and a 0/1 says yes or no; ruleValue keeps them for the webhook.
func TestPlainValueSaysEveryUnitInFrench(t *testing.T) {
	english := []string{"restarts", "requests", "events", "elections", "descriptors", "0/1", "bytes", "seconds", "ratio"}
	for _, m := range rules.Catalog() {
		got := plainValue(3, m.Unit, true)
		for _, w := range english {
			if strings.Contains(got, w) {
				t.Errorf("%s (%s): %q", m.Name, m.Unit, got)
			}
		}
	}
	for v, want := range map[float64]string{1: "1 redémarrage", 3: "3 redémarrages"} {
		if got := plainValue(v, "restarts", true); got != want {
			t.Errorf("%v: %q, want %q", v, got, want)
		}
	}
	for _, c := range []struct {
		v    float64
		fr   bool
		want string
	}{{1, true, "oui"}, {0, true, "non"}, {1, false, "yes"}, {0, false, "no"}} {
		if got := plainValue(c.v, "0/1", c.fr); got != c.want {
			t.Errorf("0/1 %v: %q", c.v, got)
		}
	}
	if got := ruleValue(3, "requests/s", true); got != "3 requests/s" {
		t.Errorf("ruleValue changed: %q", got)
	}
}

// The identifier of a broker is not a quantity: only the time is put in thousands, and the webhook keeps its own text.
func TestThePlainWritesSentenceGroupsTheTimeNotTheBroker(t *testing.T) {
	broker, ms := int32(1001), 1200.0
	rule := &diag.RuleInfo{Metric: "broker.slow_write_ms", Op: ">", Value: 100, Unit: "ms"}
	slow := diag.Issue{Subject: "slow_writes", Total: 1, Rule: rule, Items: []diag.Item{{Name: "1001", Reading: &ms}},
		Writes: &diag.WritesInfo{Broker: &broker, Step: "copies", Waiting: []int32{1001, 1, 2, 3, 4, 5, 6, 7, 8}}}
	throttled := diag.Issue{Subject: "writes_throttled", Total: 1, Rule: rule, Items: []diag.Item{{Name: "1001", Reading: &ms}}}
	for _, c := range []struct {
		iss  diag.Issue
		fr   bool
		want string
	}{
		{slow, true, "Le broker 1001 fait attendre 8 brokers, 1" + groupSep + "200 ms par écriture."},
		{slow, false, "Broker 1001 makes 8 brokers wait, 1,200 ms per write."},
		{throttled, true, "Producteurs bridés : 1" + groupSep + "200 ms par écriture (broker 1001)."},
		{throttled, false, "Producers are throttled: 1,200 ms per write (broker 1001)."},
	} {
		if got := plainRule(c.iss, c.fr); !strings.HasPrefix(got, c.want+" ") {
			t.Errorf("%v: %q, want %q", c.fr, got, c.want)
		}
	}
	if got := writesSentence(slow, false); !strings.Contains(got, "1200 ms") || !strings.Contains(got, "Broker 1001") {
		t.Errorf("the webhook text changed: %q", got)
	}
}

// A state is said as a state: « Contrôleur actif : oui », never « plus de non ».
func TestAStateIsSaidAsAState(t *testing.T) {
	for _, c := range []struct {
		op    string
		value float64
		yes   string
	}{{">", 0, "yes"}, {">=", 1, "yes"}, {"==", 1, "yes"}, {"<", 1, "no"}, {"<=", 0, "no"}, {"==", 0, "no"}} {
		for _, fr := range []bool{false, true} {
			got := plainCondition("broker.active_controller", c.op, c.value, "0/1", fr)
			want := plainName("broker.active_controller", fr) + pick(fr, ": ", " : ")
			if c.yes == "yes" {
				want += pick(fr, "yes", "oui")
			} else {
				want += pick(fr, "no", "non")
			}
			if got != want {
				t.Errorf("%s %v fr=%v: %q, want %q", c.op, c.value, fr, got, want)
			}
		}
	}
	if got := plainCondition("broker.active_controller", ">", 3, "0/1", true); strings.Contains(got, "oui") || strings.Contains(got, "non") {
		t.Errorf("another value keeps its figure: %q", got)
	}
}

// A relative rule and a condition say their units in words too; the webhook keeps those of the metrics.
func TestARelativeRuleSaysItsUnitsInFrench(t *testing.T) {
	r := &ruleOf{Metric: "broker.produce_failed", Op: "<", Value: -50, Unit: "requests/s", Vs: "1d"}
	reading, ref := 1200.0, 3000.0
	got := (&diagnosing{fr: true}).plainItemValue(r, diag.Item{Name: "3", Reading: &reading, Ref: &ref})
	if want := "1" + groupSep + "200 requêtes/s contre 3" + groupSep + "000 requêtes/s hier à la même heure (-60 %)"; got != want {
		t.Errorf("fr: %q", got)
	}
	if web := relativeReading(r, 1200, 3000, true); !strings.Contains(web, "requests/s") {
		t.Errorf("the webhook changed: %q", web)
	}
	if got := plainCondition("broker.produce_failed", ">", 1200, "requests/s", true); strings.Contains(got, "requests") {
		t.Errorf("condition: %q", got)
	}
}
