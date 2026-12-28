package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// ruleBench is a bench whose cluster has a threshold on the CPU of the brokers, read a few
// minutes.
func ruleBench(t *testing.T) *bench {
	t.Helper()
	const yaml = "clusters:\n  - id: demo\n    name: Demo\n    sim: agents\n    metrics: {sim: true}\n    hosts: {sim: true}\n" +
		"alerts:\n  rules:\n    - {name: cpu-hot, metric: broker.process_cpu, op: \">\", value: 0.4, for: 3m, severity: severe}\n"
	b := newBench(t, yaml)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.reg.SetRules(cfg.Alerts.Rules); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := 0; i < 8; i++ {
		for _, c := range b.reg.List() {
			c.Collector().CollectTopology(ctx)
			c.Collector().CollectOffsets(ctx)
			c.Collector().CollectBrokerAgents(ctx)
			c.Collector().CollectHostAgents(ctx)
		}
		b.clk.Advance(time.Minute)
		b.run("cluster_status", `{"cluster":"demo"}`) // the rules look at the cluster as it is read
	}
	return b
}

// A threshold crossed is in the status of the cluster, with what it compares, its objects with
// their reading and the screen of each, and in the detail of the broker it names.
func TestAThresholdIsInTheStatusWithItsConditionAndReadings(t *testing.T) {
	b := ruleBench(t)
	st := b.run("cluster_status", `{"cluster":"demo"}`)
	var found map[string]any
	for _, it := range st["problems"].([]any) {
		if p := it.(map[string]any); p["kind"] == "rule_crossed" {
			found = p
		}
	}
	if found == nil {
		t.Fatalf("no threshold among %v", st["problems"])
	}
	if found["subject"] != "cpu-hot" || found["severity"] != "severe" || found["id"] != "rule_crossed:cpu-hot" ||
		!strings.Contains(found["condition"].(string), "broker.process_cpu > 0.4 ratio for 3 min") || !strings.Contains(found["meaning"].(string), "alerts.rules") {
		t.Errorf("%+v", found)
	}
	obj := found["objects"].([]any)[0].(map[string]any)
	if obj["name"] != "4" || obj["reading"].(float64) < 0.4 || !strings.HasSuffix(obj["link"].(string), "/c/demo/b/4") {
		t.Errorf("%+v", obj)
	}
	d := b.run("broker_detail", `{"cluster":"demo","broker":4}`)
	for _, it := range d["problems"].([]any) {
		if it.(map[string]any)["kind"] == "rule_crossed" {
			return
		}
	}
	t.Errorf("broker 4: %v", d["problems"])
}

func rulesIssue(metric, op, unit string, value float64, name string, readings map[string]float64, order ...string) diag.Issue {
	var hits []diag.Crossing
	for _, o := range order {
		hits = append(hits, diag.Crossing{Object: o, Value: readings[o]})
	}
	return diag.RuleIssue(name, "warn", diag.RuleInfo{Metric: metric, Op: op, Value: value, Unit: unit, For: 5 * 60_000}, hits)
}

func TestAThresholdIsDiagnosedInBothLanguages(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	ctx := context.Background()
	for _, tc := range []struct {
		name         string
		iss          diag.Issue
		en, fr       string
		enFact, frFt map[string]string
		link         string
	}{
		{"brokers", rulesIssue("broker.network_idle", "<", "ratio", 0.3, "network-threads-busy", map[string]float64{"1": 0.12, "2": 0.25}, "1", "2"),
			"The rule network-threads-busy is crossed: broker.network_idle < 30% for 5 min (2 brokers).",
			"La règle network-threads-busy est franchie : broker.network_idle < 30 % pendant 5 min (2 brokers).",
			map[string]string{"Rule": "network-threads-busy: broker.network_idle < 30% for 5 min", "Broker 1": "12%", "Broker 2": "25%"},
			map[string]string{"Règle": "network-threads-busy : broker.network_idle < 30 % pendant 5 min", "Broker 1": "12 %"},
			"/c/prod/b/1"},
		{"group", rulesIssue("group.lag_seconds", ">", "seconds", 120, "payments-late", map[string]float64{"payments-eu": 3600}, "payments-eu"),
			"The rule payments-late is crossed: group.lag_seconds > 2 min for 5 min (group payments-eu).",
			"La règle payments-late est franchie : group.lag_seconds > 2 min pendant 5 min (consumer group payments-eu).",
			map[string]string{"payments-eu": "60 min"}, map[string]string{"payments-eu": "60 min"}, "/c/prod/g/payments-eu"},
		{"mount", rulesIssue("host.fs_used_ratio", ">", "ratio", 0.9, "fs-90", map[string]float64{"kafka-b:/data/broker-5": 0.934}, "kafka-b:/data/broker-5"),
			"The rule fs-90 is crossed: host.fs_used_ratio > 90% for 5 min (host kafka-b:/data/broker-5).",
			"La règle fs-90 est franchie : host.fs_used_ratio > 90 % pendant 5 min (machine kafka-b:/data/broker-5).",
			map[string]string{"kafka-b:/data/broker-5": "93.4%"}, map[string]string{"kafka-b:/data/broker-5": "93,4 %"}, "/c/prod/m/kafka-b"},
		{"topics", rulesIssue("topic.bytes", ">", "bytes", 1<<30, "big", map[string]float64{"a": 3 << 30, "b": 2 << 30}, "a", "b"),
			"The rule big is crossed: topic.bytes > 1 GiB for 5 min (2 topics).",
			"La règle big est franchie : topic.bytes > 1 Gio pendant 5 min (2 topics).",
			map[string]string{"a": "3 GiB"}, map[string]string{"a": "3 Gio"}, "/c/prod/t/a"},
	} {
		for _, lang := range []string{"en", "fr"} {
			d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(ctx, "prod", tc.iss)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			want, facts := tc.en, tc.enFact
			if lang == "fr" {
				want, facts = tc.fr, tc.frFt
				diagnosisInFrench(t, tc.name, d)
			}
			if d.Summary != want {
				t.Errorf("%s %s: summary %q, want %q", tc.name, lang, d.Summary, want)
			}
			got := map[string]string{}
			links := map[string]string{}
			for _, f := range d.Facts {
				got[f.Label], links[f.Label] = f.Value, f.Link
			}
			for label, v := range facts {
				if got[label] != v {
					t.Errorf("%s %s: %s = %q, want %q (all %v)", tc.name, lang, label, got[label], v, got)
				}
			}
			found := false
			for _, l := range links {
				found = found || l == tc.link
			}
			if !found {
				t.Errorf("%s %s: no fact links to %s: %v", tc.name, lang, tc.link, links)
			}
		}
	}
}

// A relative rule is worded with its reference: the condition says the fall against the day before
// (or the rise against an hour earlier), and each object its reading, the reference and the change.
func TestARelativeThresholdIsDiagnosedWithItsReferenceAndItsChange(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	ctx := context.Background()
	crossing := func(object string, reading, ref float64) diag.Crossing {
		change := (reading - ref) / ref * 100
		return diag.Crossing{Object: object, Value: reading, Ref: &ref, Change: &change}
	}
	for _, tc := range []struct {
		name         string
		info         diag.RuleInfo
		hit          diag.Crossing
		en, fr       string
		enFact, frFt string
	}{
		{"fall", diag.RuleInfo{Metric: "topic.produced", Op: "<", Value: -50, Unit: "messages/s", For: 10 * 60_000, Vs: "1d", Floor: 10},
			crossing("prod.paiements", 120, 480),
			"The rule chute is crossed: topic.produced fell by more than 50% compared with yesterday for 10 min (topic prod.paiements).",
			"La règle chute est franchie : topic.produced a chuté de plus de 50 % par rapport à hier pendant 10 min (topic prod.paiements).",
			"120 messages/s over 5 min against 480 messages/s yesterday at the same time (-75%)", "120 messages/s sur 5 min contre 480 messages/s hier à la même heure (-75 %)"},
		{"rise", diag.RuleInfo{Metric: "topic.produced", Op: ">=", Value: 100, Unit: "messages/s", For: 5 * 60_000, Vs: "1h"},
			crossing("web.pages", 600, 100),
			"The rule chute is crossed: topic.produced rose by at least 100% compared with an hour earlier for 5 min (topic web.pages).",
			"La règle chute est franchie : topic.produced a augmenté d’au moins 100 % par rapport à une heure plus tôt pendant 5 min (topic web.pages).",
			"600 messages/s over 5 min against 100 messages/s an hour earlier (+500%)", "600 messages/s sur 5 min contre 100 messages/s une heure plus tôt (+500 %)"},
	} {
		iss := diag.RuleIssue("chute", "warn", tc.info, []diag.Crossing{tc.hit})
		for _, lang := range []string{"en", "fr"} {
			d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(ctx, "prod", iss)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			want, fact := tc.en, tc.enFact
			if lang == "fr" {
				want, fact = tc.fr, tc.frFt
				diagnosisInFrench(t, tc.name, d)
			}
			if d.Summary != want {
				t.Errorf("%s %s: summary %q, want %q", tc.name, lang, d.Summary, want)
			}
			found := false
			for _, f := range d.Facts {
				found = found || (f.Label == tc.hit.Object && f.Value == fact)
			}
			if !found {
				t.Errorf("%s %s: no fact %q = %q in %+v", tc.name, lang, tc.hit.Object, fact, d.Facts)
			}
		}
	}
}

// The status of the cluster gives the model the reference and the change of an object of a relative
// rule, and its condition in words.
func TestTheStatusGivesTheReferenceOfARelativeRule(t *testing.T) {
	r := ref{Name: "prod.paiements"}
	if err := json.Unmarshal([]byte(`{"name":"prod.paiements","reading":120,"reference":480,"change":-75}`), &r); err != nil {
		t.Fatal(err)
	}
	if r.Reading == nil || *r.Reading != 120 || r.Reference == nil || *r.Reference != 480 || r.Change == nil || *r.Change != -75 {
		t.Errorf("%+v", r)
	}
	rule := &ruleOf{Metric: "topic.produced", Op: "<", Value: -50, Unit: "messages/s", For: 600_000, Vs: "1d", Floor: 10}
	if got, want := rule.condition(), "topic.produced fell by more than 50% compared with yesterday, ignored when the reference is under 10 messages/s for 10 min"; got != want {
		t.Errorf("condition %q, want %q", got, want)
	}
}

// The reading of a rate against its reference says what it is, a slice of 5 minutes, and is rounded as the
// interface rounds a rate (one decimal under 10, none above): the card of the home says 5,5 msg/s where the
// diagnosis said 5,45 messages/s, as if they were two figures.
func TestTheReadingOfARateIsNamedAndRoundedAsTheInterface(t *testing.T) {
	r := &ruleOf{Metric: "topic.produced", Op: "<", Value: -50, Unit: "messages/s", Vs: "1d"}
	if got, want := relativeReading(r, 5.4537, 25.5362, true), "5,5 messages/s sur 5 min contre 26 messages/s hier à la même heure (-79 %)"; got != want {
		t.Errorf("fr: %q, want %q", got, want)
	}
	if got, want := relativeReading(r, 5.4537, 25.5362, false), "5.5 messages/s over 5 min against 26 messages/s yesterday at the same time (-79%)"; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
	// A ratio is not a rate: nothing is said of a slice.
	pct := &ruleOf{Metric: "broker.network_idle", Op: "<", Value: -50, Unit: "ratio", Vs: "1h"}
	if got := relativeReading(pct, 0.1, 0.4, false); strings.Contains(got, "5 min") {
		t.Errorf("a ratio: %q", got)
	}
}

// A delay is written without cutting what is under its unit, in the words of the interface.
func TestAShortDurationCutsNothing(t *testing.T) {
	for _, c := range []struct {
		d      time.Duration
		en, fr string
	}{
		{45 * time.Second, "45 s", "45 s"},
		{5 * time.Minute, "5 min", "5 min"},
		{90 * time.Second, "1 min 30 s", "1 min 30 s"},
		{time.Hour, "1 h", "1 h"},
		{90 * time.Minute, "1 h 30 min", "1 h 30 min"},
		{51 * time.Hour, "2 d 3 h", "2 j 3 h"},
		{0, "0 s", "0 s"},
	} {
		if got := shortDuration(c.d, false); got != c.en {
			t.Errorf("%v: %q, want %q", c.d, got, c.en)
		}
		if got := shortDuration(c.d, true); got != c.fr {
			t.Errorf("%v in French: %q, want %q", c.d, got, c.fr)
		}
	}
}

// A rule against the other brokers of the rack is not worded as one against yesterday: the words say the rack, the reading
// says the median it is compared with.
func TestARuleAgainstTheRackIsWordedWithTheRack(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	ref := 61.0
	change := (142 - ref) / ref * 100
	iss := diag.RuleIssue("p99-rack", "warn", diag.RuleInfo{Metric: "broker.produce_p99_ms", Op: ">", Value: 80, Unit: "ms", For: 15 * 60_000, Vs: "peers", Floor: 20},
		[]diag.Crossing{{Object: "7", Value: 142, Ref: &ref, Change: &change}})
	for lang, want := range map[string][2]string{
		"en": {"The rule p99-rack is crossed: broker.produce_p99_ms rose by more than 80% compared with the other brokers of the rack for 15 min (broker 7).",
			"142 ms against 61 ms, the median of the other brokers of the rack (+133%)"},
		"fr": {"La règle p99-rack est franchie : broker.produce_p99_ms a augmenté de plus de 80 % par rapport aux autres brokers du rack pendant 15 min (broker 7).",
			"142 ms contre 61 ms, la médiane des autres brokers du rack (+133 %)"},
	} {
		d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(context.Background(), "prod", iss)
		if err != nil {
			t.Fatal(err)
		}
		if d.Summary != want[0] {
			t.Errorf("%s: summary %q, want %q", lang, d.Summary, want[0])
		}
		found := false
		for _, f := range d.Facts {
			found = found || f.Label == "Broker 7" && f.Value == want[1]
		}
		if !found {
			t.Errorf("%s: no fact: %+v", lang, d.Facts)
		}
	}
	if got := (&ruleOf{Metric: "broker.produce_p99_ms", Op: ">", Value: 80, Unit: "ms", Vs: "peers"}).condition(); strings.Contains(got, "yesterday") || !strings.Contains(got, "the other brokers of the rack") {
		t.Errorf("condition %q", got)
	}
}

// The mail and the webhook carry the facts of the diagnosis: an object that is no longer measured says so next to its last value.
func TestAnUnmeasuredThresholdSaysSoInTheMailAndTheWebhook(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: prod\n    sim: small\n")
	iss := rulesIssue("broker.network_idle", "<", "ratio", 0.3, "quiet", map[string]float64{"1": 0.12}, "1")
	at := time.Date(2026, 12, 25, 10, 2, 0, 0, time.UTC)
	iss.Items[0].Unmeasured, iss.Items[0].MeasuredAt = true, at.UnixMilli()
	for lang, want := range map[string]string{"en": "12%, no longer measured since 2026-12-25 10:02 UTC", "fr": "12 %, plus mesuré depuis 2026-12-25 10:02 UTC"} {
		d, err := b.cat.AlertDiagnoser(b.clk.Now).In(lang).Diagnose(context.Background(), "prod", iss)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, f := range d.Facts {
			if f.Label == "Broker 1" {
				got = f.Value
			}
		}
		if got != want {
			t.Errorf("%s: %q, want %q", lang, got, want)
		}
	}
}
