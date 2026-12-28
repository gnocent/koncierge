package rules

import (
	"strings"
	"testing"
	"time"
)

func relSpec() Spec {
	return Spec{Name: "chute-production", Metric: "topic.produced", Op: "<", Value: f(-50), Vs: "1d", Floor: f(10), For: 10 * time.Minute, Match: "^prod\\."}
}

func relRule(t *testing.T, edit func(*Spec)) *Rule {
	t.Helper()
	s := relSpec()
	if edit != nil {
		edit(&s)
	}
	r, err := Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestARelativeRuleIsCrossedByAFall(t *testing.T) {
	r := relRule(t, nil)
	if !r.Relative() || r.Vs != "1d" || r.Floor != 10 {
		t.Fatalf("%+v", r)
	}
	for _, tc := range []struct {
		v, ref float64
		want   bool
	}{
		{40, 100, true},   // -60 %
		{50, 100, false},  // -50 % is not under -50 %
		{60, 100, false},  // -40 %
		{150, 100, false}, // a rise
		{0, 100, true},    // -100 %
	} {
		ref := tc.ref
		if got := r.CrossedRef(tc.v, &ref); got != tc.want {
			t.Errorf("%v vs %v: %v, expected %v", tc.v, tc.ref, got, tc.want)
		}
	}
}

func TestARelativeRuleIsCrossedByASpike(t *testing.T) {
	r := relRule(t, func(s *Spec) { s.Op = ">"; s.Value = f(100); s.Vs = "1h"; s.Floor = nil })
	ref := 10.0
	for v, want := range map[float64]bool{30: true, 20: false, 25: true, 5: false} {
		if got := r.CrossedRef(v, &ref); got != want {
			t.Errorf("%v vs %v: %v, expected %v", v, ref, got, want)
		}
	}
	if c, ok := r.Change(30, &ref); !ok || c != 200 {
		t.Errorf("change %v %v", c, ok)
	}
}

func TestARelativeRuleSaysNothingWithoutAUsableReference(t *testing.T) {
	r := relRule(t, func(s *Spec) { s.Floor = nil })
	zero, neg := 0.0, -5.0
	for name, ref := range map[string]*float64{"absent": nil, "zero": &zero, "negative": &neg} {
		if r.CrossedRef(0, ref) {
			t.Errorf("%s: crossed", name)
		}
		if _, ok := r.Change(0, ref); ok {
			t.Errorf("%s: a change", name)
		}
	}
	// Even when the operator would take a fall of any size.
	up := relRule(t, func(s *Spec) { s.Op = "<="; s.Value = f(1000); s.Floor = nil })
	if up.CrossedRef(0, &zero) || up.Crossed(0) {
		t.Error("a zero reference or none is crossed")
	}
}

func TestTheFloorIgnoresASmallReference(t *testing.T) {
	r := relRule(t, nil)
	for ref, want := range map[float64]bool{2: false, 9.9: false, 10: true, 100: true} {
		ref := ref
		if got := r.CrossedRef(0, &ref); got != want {
			t.Errorf("reference %v: %v, expected %v", ref, got, want)
		}
	}
}

func TestARelativeRuleHoldsForItsDurationThenLeavesAndKeepsTheReference(t *testing.T) {
	r, tr := relRule(t, nil), &Tracker{}
	ref := func(v float64) *float64 { return &v }
	step := func(at int64, v float64, rf *float64) []Hit {
		return tr.Step(r, t0+at*sec, []Reading{{Object: "prod.a", Value: v, Ref: rf}})
	}
	if len(step(0, 40, ref(100))) != 0 || len(step(300, 40, ref(100))) != 0 {
		t.Fatal("in before its duration")
	}
	hits := step(600, 30, ref(100))
	if len(hits) != 1 || hits[0].Value != 30 || hits[0].Ref == nil || *hits[0].Ref != 100 {
		t.Fatalf("%+v", hits)
	}
	// A reference that is gone cannot be judged: the object stays in, not measured, with the last value that
	// crossed; it leaves after the duration once a judged value is back under the threshold.
	if hits := step(700, 30, nil); len(hits) != 1 || hits[0].Value != 30 {
		t.Fatalf("%+v", hits)
	}
	if hits := step(1300, 30, nil); len(hits) != 1 || !hits[0].Unmeasured {
		t.Fatalf("%+v", hits)
	}
	step(1400, 90, ref(100))
	if hits := step(2000, 90, ref(100)); len(hits) != 0 {
		t.Fatalf("%+v", hits)
	}
}

func TestTheWorstFallComesFirst(t *testing.T) {
	r, tr := relRule(t, func(s *Spec) { s.For = 0 }), &Tracker{}
	a, b, c := 1000.0, 10.0, 100.0
	hits := tr.Step(r, t0, []Reading{
		{Object: "prod.mild", Value: 400, Ref: &a},  // -60 %
		{Object: "prod.worst", Value: 0, Ref: &b},   // -100 %
		{Object: "prod.middle", Value: 20, Ref: &c}, // -80 %
		{Object: "prod.fine", Value: 90, Ref: &c},   // -10 %
	})
	if got := names(hits); got != "prod.worst,prod.middle,prod.mild" {
		t.Errorf("%s", got)
	}
}

func TestARuleWithoutVsIsWhatItWas(t *testing.T) {
	r := rule(t, "<", 0.3, 0)
	if r.Relative() || r.Vs != "" || r.Floor != 0 {
		t.Fatalf("%+v", r)
	}
	ref := 1000.0
	// The reference is not looked at: the value alone is compared.
	if !r.CrossedRef(0.2, &ref) || r.CrossedRef(0.4, &ref) || !r.Crossed(0.2) || r.Crossed(0.3) {
		t.Error("an absolute rule changed")
	}
	tr := &Tracker{}
	hits := tr.Step(r, t0, []Reading{{Object: "1", Value: 0.2, Ref: &ref}, {Object: "2", Value: 0.1}})
	if names(hits) != "2,1" {
		t.Errorf("%s", names(hits))
	}
}

func TestARelativeRuleIsDescribed(t *testing.T) {
	if got := relRule(t, nil).Describe(); got != "topic.produced vs 1d < -50% (floor 10) for 10m" {
		t.Errorf("%q", got)
	}
	if got := relRule(t, func(s *Spec) { s.Floor = nil; s.For = 0; s.Vs = "1h" }).Describe(); got != "topic.produced vs 1h < -50%" {
		t.Errorf("%q", got)
	}
}

func TestACompileRefusesWhatIsWrongWithVs(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*Spec)
		want string
	}{
		"vs not 1h or 1d":     {func(s *Spec) { s.Vs = "2h" }, "1h or 1d"},
		"vs a week":           {func(s *Spec) { s.Vs = "7d" }, "vs"},
		"floor without vs":    {func(s *Spec) { s.Vs = "" }, "needs vs"},
		"floor 0 without vs":  {func(s *Spec) { s.Vs = ""; s.Floor = f(0) }, "needs vs"},
		"negative floor":      {func(s *Spec) { s.Floor = f(-1) }, "negative"},
		"no series, receive":  {func(s *Spec) { s.Metric = "host.net_receive_bytes"; s.Match = "" }, "no series"},
		"no series, transmit": {func(s *Spec) { s.Metric = "host.net_transmit_bytes"; s.Match = "" }, "host.net_transmit_bytes"},
	} {
		_, err := Compile(func() Spec { s := relSpec(); tc.edit(&s); return s }())
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "chute-production") {
			t.Errorf("%s: %q", name, err)
		}
	}
	// The metrics that keep a series are accepted, the brokers' ones included.
	for _, m := range []string{"broker.network_idle", "broker.bytes_in", "host.cpu_busy", "host.memory_used_ratio", "host.fs_used_ratio", "host.disk_read_bytes", "host.disk_written_bytes",
		"group.lag_messages", "group.lag_seconds", "topic.bytes", "topic.produced"} {
		if _, err := Compile(Spec{Name: "r", Metric: m, Op: "<", Value: f(-50), Vs: "1h"}); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
}
