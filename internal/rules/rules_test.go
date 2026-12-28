package rules

import (
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func f(v float64) *float64 { return &v }

func good() Spec {
	return Spec{Name: "network-threads-busy", Metric: "broker.network_idle", Op: "<", Value: f(0.3), For: 5 * time.Minute, Severity: "warn"}
}

// Every mistake of a rule is refused with the name of the rule, so that `koncierge check`
// shows which one to fix.
func TestACompileRefusesWhatIsWrongAndNamesTheRule(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*Spec)
		want string
	}{
		"unknown metric":       {func(s *Spec) { s.Metric = "broker.nope" }, "unknown"},
		"unknown scope":        {func(s *Spec) { s.Metric = "cluster.cpu" }, "unknown"},
		"no scope":             {func(s *Spec) { s.Metric = "network_idle" }, "scope.metric"},
		"bad operator":         {func(s *Spec) { s.Op = "=>" }, "operator"},
		"no operator":          {func(s *Spec) { s.Op = "" }, "quote"},
		"no value":             {func(s *Spec) { s.Value = nil }, "value is required"},
		"bad regex":            {func(s *Spec) { s.Metric = "topic.bytes"; s.Match = "(unclosed" }, "match"},
		"negative duration":    {func(s *Spec) { s.For = -time.Minute }, "cannot be negative"},
		"unknown severity":     {func(s *Spec) { s.Severity = "critical" }, "severity"},
		"match on brokers":     {func(s *Spec) { s.Match = "^1" }, "match"},
		"brokers on a group":   {func(s *Spec) { s.Metric = "group.lag_seconds"; s.Brokers = []int32{1} }, "brokers"},
		"brokers on a topic":   {func(s *Spec) { s.Metric = "topic.bytes"; s.Brokers = []int32{1} }, "brokers"},
		"a name in capitals":   {func(s *Spec) { s.Name = "Busy" }, "name"},
		"a name with a space":  {func(s *Spec) { s.Name = "network busy" }, "name"},
		"a negative broker id": {func(s *Spec) { s.Brokers = []int32{-1} }, "brokers"},
	} {
		s := good()
		tc.edit(&s)
		_, err := Compile(s)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %q lacks %q", name, err, tc.want)
		}
		if s.Name == "network-threads-busy" && !strings.Contains(err.Error(), "network-threads-busy") {
			t.Errorf("%s: %q does not name the rule", name, err)
		}
	}
}

func TestACompileTakesTheRulesOfTheFramingAndTheirDefaults(t *testing.T) {
	r, err := Compile(good())
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "network-threads-busy" || r.Def.Scope != ScopeBroker || r.Def.Unit != "ratio" || r.Severity != "warn" || r.For != 5*time.Minute {
		t.Errorf("%+v", r)
	}
	// The severity is warn when the rule says none; every scope has metrics.
	for _, m := range []string{"broker.process_cpu", "host.cpu_busy", "host.memory_used_ratio", "host.fs_used_ratio", "host.net_receive_bytes", "host.net_transmit_bytes",
		"group.lag_seconds", "group.lag_messages", "topic.produced", "topic.bytes"} {
		r, err := Compile(Spec{Name: "r", Metric: m, Op: ">=", Value: f(1)})
		if err != nil || r.Severity != "warn" {
			t.Errorf("%s: %v %+v", m, err, r)
		}
	}
	if _, err := Compile(Spec{Name: "r", Metric: "group.lag_seconds", Op: ">", Value: f(60), Match: "^payments-", Clusters: []string{"prod"}}); err != nil {
		t.Error(err)
	}
	if _, err := Compile(Spec{Name: "r", Metric: "host.cpu_busy", Op: ">", Value: f(0.9), Brokers: []int32{1, 2}}); err != nil {
		t.Errorf("a host rule can be limited to the hosts of some brokers: %v", err)
	}
}

func TestTwoRulesCannotShareAName(t *testing.T) {
	a, b := good(), good()
	b.Metric = "broker.process_cpu"
	_, err := CompileAll([]Spec{a, b})
	if err == nil || !strings.Contains(err.Error(), "network-threads-busy") || !strings.Contains(err.Error(), "twice") {
		t.Errorf("%v", err)
	}
	b.Name = "cpu"
	if rs, err := CompileAll([]Spec{a, b}); err != nil || len(rs) != 2 {
		t.Errorf("%v %d", err, len(rs))
	}
}

func TestACrossingFollowsTheOperator(t *testing.T) {
	for op, want := range map[string][3]bool{"<": {true, false, false}, "<=": {true, true, false}, ">": {false, false, true}, ">=": {false, true, true}} {
		s := good()
		s.Op = op
		r, err := Compile(s)
		if err != nil {
			t.Fatal(err)
		}
		got := [3]bool{r.Crossed(0.2), r.Crossed(0.3), r.Crossed(0.4)}
		if got != want {
			t.Errorf("%s: %v, expected %v", op, got, want)
		}
	}
}

func TestWhatARuleLooksAt(t *testing.T) {
	r, _ := Compile(Spec{Name: "r", Metric: "group.lag_seconds", Op: ">", Value: f(60), Match: "^payments-", Clusters: []string{"prod"}})
	if !r.Applies("prod") || r.Applies("test") || !r.Wants("payments-eu") || r.Wants("orders") {
		t.Errorf("%+v", r)
	}
	all, _ := Compile(good())
	if !all.Applies("anything") || !all.Wants("anything") || !all.WantsBroker(7) {
		t.Errorf("%+v", all)
	}
	s := good()
	s.Brokers = []int32{1, 2}
	some, _ := Compile(s)
	if !some.WantsBroker(2) || some.WantsBroker(3) || !some.WantsAny([]int32{9, 1}) || some.WantsAny([]int32{9}) {
		t.Errorf("%+v", some)
	}
	if got := all.Describe(); got != "broker.network_idle < 0.3 for 5m" {
		t.Errorf("%q", got)
	}
}

// ---- the state of a rule ----

const sec = int64(1000)

func rule(t *testing.T, op string, v float64, d time.Duration) *Rule {
	t.Helper()
	r, err := Compile(Spec{Name: "r", Metric: "broker.network_idle", Op: op, Value: f(v), For: d})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func read(vals ...any) []Reading {
	var out []Reading
	for i := 0; i < len(vals); i += 2 {
		out = append(out, Reading{Object: vals[i].(string), Value: vals[i+1].(float64)})
	}
	return out
}

func names(hits []Hit) string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Object)
	}
	return strings.Join(out, ",")
}

const t0 = int64(1_800_000_000_000)

func TestAnObjectEntersAfterTheDurationAndNotBefore(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	for _, at := range []int64{0, 60, 120, 240, 299} {
		if hits := tr.Step(r, t0+at*sec, read("1", 0.1)); len(hits) != 0 {
			t.Fatalf("after %d s: %s", at, names(hits))
		}
	}
	hits := tr.Step(r, t0+300*sec, read("1", 0.1))
	if names(hits) != "1" || hits[0].Value != 0.1 {
		t.Fatalf("after 5 minutes: %+v", hits)
	}
}

func TestAValueBackAboveTheThresholdBeforeTheDurationStartsItOver(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	tr.Step(r, t0, read("1", 0.1))
	tr.Step(r, t0+200*sec, read("1", 0.1))
	tr.Step(r, t0+250*sec, read("1", 0.9)) // up for one reading
	if hits := tr.Step(r, t0+400*sec, read("1", 0.1)); len(hits) != 0 {
		t.Fatalf("the count started again at 400 s: %s", names(hits))
	}
	if hits := tr.Step(r, t0+700*sec, read("1", 0.1)); names(hits) != "1" {
		t.Fatalf("300 s after 400 s: %+v", hits)
	}
}

func TestAnObjectLeavesAfterTheSameDurationUnderTheThreshold(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	tr.Step(r, t0, read("1", 0.1, "2", 0.1))
	if hits := tr.Step(r, t0+300*sec, read("1", 0.1, "2", 0.1)); names(hits) != "1,2" {
		t.Fatalf("%+v", hits)
	}
	// 1 goes back up and stays; 2 goes up for a minute only.
	tr.Step(r, t0+360*sec, read("1", 0.8, "2", 0.8))
	tr.Step(r, t0+400*sec, read("1", 0.8, "2", 0.1))
	// 1 and 2 both keep 0.1, the last value that crossed: the value under the threshold no longer orders them.
	if hits := tr.Step(r, t0+659*sec, read("1", 0.8, "2", 0.1)); names(hits) != "1,2" {
		t.Fatalf("1 has been up for 299 s only: %s", names(hits))
	}
	hits := tr.Step(r, t0+660*sec, read("1", 0.8, "2", 0.1))
	if names(hits) != "2" {
		t.Fatalf("1 has been up for 5 minutes: %s", names(hits))
	}
	// An object that comes back under before the end of the duration stays in, and the
	// count of its return starts over.
	tr.Step(r, t0+700*sec, read("2", 0.9))
	tr.Step(r, t0+900*sec, read("2", 0.1))
	if hits := tr.Step(r, t0+1100*sec, read("2", 0.9)); names(hits) != "2" {
		t.Fatalf("%s", names(hits))
	}
	if hits := tr.Step(r, t0+1399*sec, read("2", 0.9)); names(hits) != "2" {
		t.Fatalf("%s", names(hits))
	}
	if hits := tr.Step(r, t0+1400*sec, read("2", 0.9)); len(hits) != 0 {
		t.Fatalf("%s", names(hits))
	}
}

func TestWithoutADurationTheObjectIsInAtOnceAndOutAtOnce(t *testing.T) {
	r, tr := rule(t, ">", 10, 0), &Tracker{}
	if hits := tr.Step(r, t0, read("a", 11.0, "b", 3.0)); names(hits) != "a" {
		t.Fatalf("%s", names(hits))
	}
	if hits := tr.Step(r, t0+sec, read("a", 9.0, "b", 3.0)); len(hits) != 0 {
		t.Fatalf("%s", names(hits))
	}
}

// A value that is not there is not a crossing. It does not bring an object in; it does not
// take one out either: an object that is in and has no value is not measured, which is no return under the threshold
// (it leaves only once a value is back under, or when it is gone, see TestAnObjectThatIsGoneLeavesAfterTheDuration).
func TestAMissingValueIsNeverACrossing(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	tr.Step(r, t0, read("1", 0.1))
	tr.Step(r, t0+100*sec, nil) // the pending count is broken
	tr.Step(r, t0+200*sec, read("1", 0.1))
	if hits := tr.Step(r, t0+400*sec, read("1", 0.1)); len(hits) != 0 {
		t.Fatalf("the gap broke the count: %s", names(hits))
	}
	if hits := tr.Step(r, t0+500*sec, read("1", 0.1)); names(hits) != "1" {
		t.Fatalf("%s", names(hits))
	}
	// Once in, a gap shorter than the duration changes nothing, the last value being kept...
	hits := tr.Step(r, t0+600*sec, nil)
	if names(hits) != "1" || hits[0].Value != 0.1 {
		t.Fatalf("%+v", hits)
	}
	if hits := tr.Step(r, t0+899*sec, nil); names(hits) != "1" {
		t.Fatalf("%s", names(hits))
	}
	// ... and the value that comes back under keeps it in.
	if hits := tr.Step(r, t0+900*sec, read("1", 0.05)); names(hits) != "1" || hits[0].Value != 0.05 {
		t.Fatalf("%+v", hits)
	}
	// A gap as long as the duration does not: it stays in, not measured, with the last value and its date.
	tr.Step(r, t0+1000*sec, nil)
	hits = tr.Step(r, t0+1300*sec, nil)
	if names(hits) != "1" || !hits[0].Unmeasured || hits[0].MeasuredAt != t0+900*sec || hits[0].Value != 0.05 {
		t.Fatalf("%+v", hits)
	}
	// A value back under, then held for the duration, takes it out.
	tr.Step(r, t0+1400*sec, read("1", 0.9))
	if hits := tr.Step(r, t0+1700*sec, read("1", 0.9)); len(hits) != 0 {
		t.Fatalf("%+v", hits)
	}
}

// One reading over the threshold, then silence, lifts nothing: the duration is counted between two measures, and a single one
// is not a duration.
func TestASingleCrossingFollowedBySilenceRaisesNothing(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	tr.Step(r, t0, read("1", 0.1))
	for _, at := range []int64{100, 300, 600, 900} {
		if hits := tr.Step(r, t0+at*sec, nil); len(hits) != 0 {
			t.Fatalf("at +%ds: %+v", at, hits)
		}
	}
}

// A rule of the lag of a consumer group whose positions are no longer read stays open: the group exists, it is not measured.
func TestALagRuleWhosePositionsAreNoLongerReadStaysOpen(t *testing.T) {
	r, err := Compile(Spec{Name: "slow", Metric: GroupLagMessages, Op: ">", Value: f(10), For: 5 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	tr := &Tracker{}
	tr.Step(r, t0, read("g", 50.0))
	tr.Step(r, t0+300*sec, read("g", 50.0))
	notGone := func(string) bool { return false }
	for _, at := range []int64{400, 900, 3600} {
		hits := tr.StepExisting(r, t0+at*sec, nil, notGone)
		if names(hits) != "g" || !hits[0].Unmeasured || hits[0].Value != 50 {
			t.Fatalf("at +%ds: %+v", at, hits)
		}
	}
}

// An object that no longer exists (a broker removed, a topic deleted) is not kept by the silence: it leaves after the
// duration, with the last value it had.
func TestAnObjectThatIsGoneLeavesAfterTheDuration(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	gone := func(o string) bool { return o == "1" }
	tr.Step(r, t0, read("1", 0.1))
	tr.Step(r, t0+300*sec, read("1", 0.1))
	if hits := tr.StepExisting(r, t0+400*sec, nil, gone); names(hits) != "1" || hits[0].Unmeasured {
		t.Fatalf("%+v", hits)
	}
	if hits := tr.StepExisting(r, t0+699*sec, nil, gone); names(hits) != "1" {
		t.Fatalf("%+v", hits)
	}
	if hits := tr.StepExisting(r, t0+700*sec, nil, gone); len(hits) != 0 {
		t.Fatalf("%+v", hits)
	}
}

// The duration of a rule is counted between measures: the same measure, read again by later steps, does not make a
// single crossing last.
func TestOneMeasureReadAgainDoesNotLastLongerThanItIs(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	for _, at := range []int64{0, 100, 200, 400, 600} {
		rd := []Reading{{Object: "1", Value: 0.1, At: t0}}
		if hits := tr.Step(r, t0+at*sec, rd); len(hits) != 0 {
			t.Fatalf("%d s: %+v", at, hits)
		}
	}
	// Measured again five minutes after the first: now it holds for the duration.
	if hits := tr.Step(r, t0+700*sec, []Reading{{Object: "1", Value: 0.1, At: t0 + 300*sec}}); names(hits) != "1" {
		t.Fatalf("%+v", hits)
	}
}

func TestTheWorstObjectsComeFirst(t *testing.T) {
	low, tr := rule(t, "<", 0.3, 0), &Tracker{}
	if hits := tr.Step(low, t0, read("b", 0.2, "a", 0.1, "c", 0.25, "d", 0.9)); names(hits) != "a,b,c" {
		t.Errorf("under: %s", names(hits))
	}
	high := rule(t, ">", 1, 0)
	high.Name = "h"
	if hits := tr.Step(high, t0, read("b", 2.0, "a", 5.0, "c", 2.0)); names(hits) != "a,b,c" {
		t.Errorf("over: %s", names(hits))
	}
}

func TestTheRulesDoNotShareTheirObjects(t *testing.T) {
	a, tr := rule(t, "<", 0.3, 0), &Tracker{}
	b := rule(t, "<", 0.3, 0)
	b.Name = "other"
	tr.Step(a, t0, read("1", 0.1))
	if hits := tr.Step(b, t0, read("2", 0.1)); names(hits) != "2" {
		t.Errorf("%s", names(hits))
	}
	if hits := tr.Step(a, t0+sec, read("1", 0.1)); names(hits) != "1" {
		t.Errorf("%s", names(hits))
	}
}

// What the tracker keeps is bounded by the objects that are over the threshold: thousands of
// objects under it leave nothing behind.
func TestTheTrackerForgetsWhatIsNotOverTheThreshold(t *testing.T) {
	r, tr := rule(t, ">", 10, time.Minute), &Tracker{}
	var many []Reading
	for i := 0; i < 5000; i++ {
		many = append(many, Reading{Object: "g" + string(rune('a'+i%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i/676)), Value: 1})
	}
	tr.Step(r, t0, many)
	if n := tr.Size(r); n != 0 {
		t.Errorf("%d objects kept", n)
	}
	many[0].Value = 50
	tr.Step(r, t0+sec, many)
	if n := tr.Size(r); n != 1 {
		t.Errorf("%d objects kept", n)
	}
}

// The documented list is the catalogue: a metric added without a line in the thresholds catalogue of
// the documentation, in both languages, fails here (the catalogue left the README for docs/).
func TestEveryMetricIsInTheReadmes(t *testing.T) {
	for file, head := range map[string]string{"../../docs/en/3-configure/thresholds-catalogue.md": "## Thresholds catalogue", "../../docs/fr/3-configure/thresholds-catalogue.md": "## Catalogue des seuils"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		start := strings.Index(text, head)
		if start < 0 {
			t.Fatalf("%s: no section %q", file, head)
		}
		section := text[start:]
		if end := strings.Index(section[len(head):], "\n## "); end >= 0 {
			section = section[:len(head)+end]
		}
		for _, m := range Catalog() {
			_, short, _ := strings.Cut(m.Name, ".")
			if !strings.Contains(section, "`"+short+"`") {
				t.Errorf("%s: the metric %s is not in the section %q", file, m.Name, head)
			}
		}
	}
}

// A tracker that starts again knows nothing of the objects that were in the problem before: those
// the alert still names are seeded as in. They go on as in, whatever the first reading says, and
// leave only after the duration under the threshold observed from now, or when they are gone: without a value they stay,
// not measured.
func TestASeededObjectLeavesOnlyAfterTheDurationObserved(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	tr.Seed(r, []string{"1", "2", "3"})
	// 1 is still under, 2 is back above, 3 has no value: 2 and 3 keep the seeded threshold. 3 is not measured.
	if hits := tr.Step(r, t0, read("1", 0.1, "2", 0.9)); names(hits) != "1,2,3" {
		t.Fatalf("first reading: %+v", hits)
	}
	if hits := tr.Step(r, t0+299*sec, read("1", 0.1, "2", 0.9)); names(hits) != "1,2,3" {
		t.Fatalf("299 s: %+v", hits)
	}
	if hits := tr.Step(r, t0+300*sec, read("1", 0.1, "2", 0.9)); names(hits) != "1,3" || !hits[1].Unmeasured || !hits[1].Unread {
		t.Fatalf("300 s: %+v", hits)
	}
}

// A seeded object that goes above the threshold for a moment keeps its count of return from
// the first reading that holds it above.
func TestASeededObjectBackUnderBeforeTheDurationStaysIn(t *testing.T) {
	r, tr := rule(t, "<", 0.3, 5*time.Minute), &Tracker{}
	tr.Seed(r, []string{"1"})
	tr.Step(r, t0, read("1", 0.9))
	tr.Step(r, t0+200*sec, read("1", 0.1)) // under again: the count of return is cancelled
	if hits := tr.Step(r, t0+400*sec, read("1", 0.9)); names(hits) != "1" {
		t.Fatalf("%+v", hits)
	}
	if hits := tr.Step(r, t0+700*sec, read("1", 0.9)); names(hits) != "" {
		t.Fatalf("%+v", hits)
	}
}

// While an object that was in falls back under the threshold for less than the duration, it is
// still in the problem with the last value that crossed the threshold, not with the value under
// it: that one would be mixed with the true ones by the worst-first order.
func TestDuringTheFallBackTheObjectKeepsTheLastValueThatCrossed(t *testing.T) {
	r, tr := rule(t, ">", 1000, 5*time.Minute), &Tracker{}
	tr.Step(r, t0, read("a", 1200.0))
	if hits := tr.Step(r, t0+300*sec, read("a", 1500.0)); len(hits) != 1 || hits[0].Value != 1500 {
		t.Fatalf("in: %v", hits)
	}
	for _, at := range []int64{360, 500, 599} {
		if hits := tr.Step(r, t0+at*sec, read("a", 200.0)); len(hits) != 1 || hits[0].Value != 1500 {
			t.Fatalf("at %d: %v", at, hits)
		}
	}
	if hits := tr.Step(r, t0+660*sec, read("a", 200.0)); len(hits) != 0 {
		t.Fatalf("end of the fall back: %v", hits)
	}
	// Back over the threshold during a fall back: the value is the new one.
	tr.Step(r, t0+700*sec, read("a", 1300.0))
	tr.Step(r, t0+1000*sec, read("a", 1300.0))
	tr.Step(r, t0+1100*sec, read("a", 100.0))
	if hits := tr.Step(r, t0+1200*sec, read("a", 1100.0)); len(hits) != 1 || hits[0].Value != 1100 {
		t.Fatalf("back over: %v", hits)
	}
}

// After a restart the seeded value is the threshold. A reading that crosses replaces it; one that is
// already under keeps it: there is no better value to show than the threshold.
func TestASeededObjectShowsTheThresholdUntilAReadingCrosses(t *testing.T) {
	r, tr := rule(t, ">", 1000, 5*time.Minute), &Tracker{}
	tr.Seed(r, []string{"a", "b"})
	hits := tr.Step(r, t0, read("a", 1500.0, "b", 200.0))
	if len(hits) != 2 || hits[0].Object != "a" || hits[0].Value != 1500 || hits[1].Object != "b" || hits[1].Value != 1000 {
		t.Fatalf("%v", hits)
	}
}

func TestTheDerivedMetricsAndTheFillAreInTheCatalog(t *testing.T) {
	for _, name := range []string{"broker.produce_failed_ratio", "broker.fetch_failed_ratio", "broker.fd_used_ratio", "broker.open_fds", "broker.max_fds", "broker.produce_requests", "broker.fetch_requests"} {
		if m, ok := Lookup(name); !ok || m.Scope != ScopeBroker {
			t.Errorf("%s: %+v", name, m)
		}
	}
	m, ok := Lookup(TopicFillRatio)
	if !ok || m.Scope != ScopeTopic || m.Unit != "ratio" || AllowsVs(TopicFillRatio) {
		t.Fatalf("%+v", m)
	}
	v := 0.9
	if _, err := Compile(Spec{Name: "full", Metric: TopicFillRatio, Op: ">", Value: &v, Vs: "1h"}); err == nil {
		t.Error("vs on a metric without a series")
	}
	if _, err := Compile(Spec{Name: "full", Metric: TopicFillRatio, Op: ">", Value: &v}); err != nil {
		t.Error(err)
	}
}

func TestReplayTopIsTheObjectThatStayedInTheLongest(t *testing.T) {
	v := 10.0
	r, err := Compile(Spec{Name: "x", Metric: "broker.process_cpu", Op: ">", Value: &v})
	if err != nil {
		t.Fatal(err)
	}
	step := ReplayStep.Milliseconds()
	pt := func(slot int64, val float64) Point { return Point{At: slot * step, Value: val} }
	rep := Replay(r, map[string][]Point{
		"a": {pt(1, 5), pt(2, 20), pt(3, 5), pt(4, 5), pt(5, 30), pt(6, 40)},
		"b": {pt(1, 5), pt(2, 12), pt(3, 5), pt(4, 5), pt(5, 5), pt(6, 5)},
	})
	top := rep.Top
	if top == nil || top.Object != "a" || top.Relative || len(top.Points) != 6 || top.Points[5].Value != 40 {
		t.Fatalf("%+v", top)
	}
	if len(top.Spans) != 2 || top.Spans[0].Open || top.Spans[0].Start != 2*step || top.Spans[1].Start != 5*step || top.Spans[1].End != 6*step || !top.Spans[1].Open {
		t.Errorf("%+v", top.Spans)
	}
	if calm := Replay(r, map[string][]Point{"a": {pt(1, 1), pt(2, 2)}}); calm.Top != nil {
		t.Errorf("a curve without a crossing: %+v", calm.Top)
	}
}

// A value that is not a finite number (NaN, an infinity) compares false with everything or
// always: it is refused, for the value, the floor and the added conditions.
func TestAValueThatIsNotAFiniteNumberIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		edit  func(*Spec)
		field string
	}{
		"NaN value":   {func(s *Spec) { s.Value = f(math.NaN()) }, "value"},
		"+Inf value":  {func(s *Spec) { s.Value = f(math.Inf(1)) }, "value"},
		"-Inf value":  {func(s *Spec) { s.Value = f(math.Inf(-1)) }, "value"},
		"NaN floor":   {func(s *Spec) { s.Vs = "hour"; s.Floor = f(math.NaN()) }, "floor"},
		"+Inf floor":  {func(s *Spec) { s.Vs = "hour"; s.Floor = f(math.Inf(1)) }, "floor"},
		"NaN in and":  {func(s *Spec) { s.And = []Condition{{Metric: HostMemoryUsed, Op: ">", Value: f(math.NaN())}} }, "and"},
		"-Inf in and": {func(s *Spec) { s.And = []Condition{{Metric: HostMemoryUsed, Op: ">", Value: f(math.Inf(-1))}} }, "and"},
	} {
		s := good()
		tc.edit(&s)
		_, err := Compile(s)
		fe, ok := err.(*FieldError)
		if !ok || fe.Field != tc.field || fe.Code != "bad_number" {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
