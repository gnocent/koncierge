package rules

import (
	"errors"
	"strings"
	"testing"
)

func TestARuleOfBeforeCompilesTheSameAndIsFollowedEverywhere(t *testing.T) {
	r, err := Compile(good())
	if err != nil {
		t.Fatal(err)
	}
	if r.ExceptListed() != "" || len(r.OffInListed()) != 0 {
		t.Fatalf("a rule without except and off_in lists %q %v", r.ExceptListed(), r.OffInListed())
	}
	for _, env := range append([]string{""}, Environments...) {
		if !r.AppliesEnv(env) {
			t.Errorf("environment %q: the rule is not followed", env)
		}
	}
}

func TestExceptSetsAnObjectAside(t *testing.T) {
	s := Spec{Name: "late", Metric: "group.lag_seconds", Op: ">", Value: f(60), Match: "^pay-", Except: "^pay-batch-"}
	r, err := Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Wants("pay-auth") || r.Wants("pay-batch-1") || r.Wants("other") {
		t.Fatalf("wants: auth %v batch %v other %v", r.Wants("pay-auth"), r.Wants("pay-batch-1"), r.Wants("other"))
	}
	if r.ExceptListed() != "^pay-batch-" {
		t.Fatalf("listed %q", r.ExceptListed())
	}
	s.Match = ""
	r, _ = Compile(s)
	if !r.Wants("anything") || r.Wants("pay-batch-2") {
		t.Fatal("except alone")
	}
}

func TestOffInFollowsTheEnvironmentAndTheUndeclared(t *testing.T) {
	s := good()
	s.OffIn = []string{"development", "undeclared"}
	r, err := Compile(s)
	if err != nil {
		t.Fatal(err)
	}
	if r.AppliesEnv("development") || r.AppliesEnv("") || r.AppliesEnv("undeclared") {
		t.Fatal("off environments are followed")
	}
	if !r.AppliesEnv("production") || !r.AppliesEnv("integration") {
		t.Fatal("other environments are not followed")
	}
}

func TestExceptAndOffInAreRefusedWhenWrong(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*Spec)
		want string
	}{
		"unknown environment": {func(s *Spec) { s.OffIn = []string{"staging"} }, "off_in"},
		"twice":               {func(s *Spec) { s.OffIn = []string{"development", "development"} }, "twice"},
		"bad except":          {func(s *Spec) { s.Metric = "topic.bytes"; s.Except = "(open" }, "except"},
		"except on a broker":  {func(s *Spec) { s.Except = "^1" }, "except"},
	} {
		s := good()
		tc.edit(&s)
		_, err := Compile(s)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Every refusal of Compile names a field and a code that do not change.
func TestEveryRefusalHasAFieldAndACode(t *testing.T) {
	for name, tc := range map[string]struct {
		edit        func(*Spec)
		field, code string
	}{
		"name":     {func(s *Spec) { s.Name = "Bad" }, "name", "bad_name"},
		"metric":   {func(s *Spec) { s.Metric = "broker.nope" }, "metric", "unknown_metric"},
		"op":       {func(s *Spec) { s.Op = "" }, "op", "op_required"},
		"value":    {func(s *Spec) { s.Value = nil }, "value", "value_required"},
		"for":      {func(s *Spec) { s.For = -1 }, "for", "negative_for"},
		"severity": {func(s *Spec) { s.Severity = "x" }, "severity", "bad_severity"},
		"floor":    {func(s *Spec) { s.Floor = f(1) }, "floor", "floor_needs_vs"},
		"brokers":  {func(s *Spec) { s.Brokers = []int32{-1} }, "brokers", "negative_broker"},
		"match":    {func(s *Spec) { s.Match = "^1" }, "match", "match_for_broker"},
		"off_in":   {func(s *Spec) { s.OffIn = []string{"x"} }, "off_in", "unknown_environment"},
	} {
		s := good()
		tc.edit(&s)
		_, err := Compile(s)
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != tc.field || fe.Code != tc.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := CompileAll([]Spec{good(), good()})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "duplicate_name" {
		t.Errorf("twice: %v", err)
	}
}

// Two rules that differ only by their severity, name, clusters or environments cross together: same key.
func TestTheKeyIgnoresWhatDoesNotDecideACrossing(t *testing.T) {
	a, _ := Compile(good())
	s := good()
	s.Name, s.Severity, s.Clusters, s.OffIn = "other", "severe", []string{"x"}, []string{"development"}
	b, _ := Compile(s)
	if a.Key() != b.Key() {
		t.Errorf("%q %q", a.Key(), b.Key())
	}
	for name, edit := range map[string]func(*Spec){
		"value":   func(s *Spec) { s.Value = f(0.4) },
		"for":     func(s *Spec) { s.For = time1m },
		"brokers": func(s *Spec) { s.Brokers = []int32{1} },
		"op":      func(s *Spec) { s.Op = "<=" },
	} {
		s := good()
		edit(&s)
		c, _ := Compile(s)
		if c.Key() == a.Key() {
			t.Errorf("%s: same key", name)
		}
	}
	g1, _ := Compile(Spec{Name: "g", Metric: "group.lag_seconds", Op: ">", Value: f(1), Match: "a", Except: "b"})
	g2, _ := Compile(Spec{Name: "g", Metric: "group.lag_seconds", Op: ">", Value: f(1), Match: "a"})
	if g1.Key() == g2.Key() {
		t.Error("except is not in the key")
	}
}

const time1m = 60 * 1e9

func TestAndIsRefusedWithAStableCode(t *testing.T) {
	ok := Condition{Metric: HostMemoryUsed, Op: ">=", Value: f(0.8)}
	base := Spec{Name: "busy", Metric: HostCPUBusy, Op: ">", Value: f(0.9)}
	for name, tc := range map[string]struct {
		and  []Condition
		code string // empty: accepted
	}{
		"one":            {[]Condition{ok}, ""},
		"two":            {[]Condition{ok, {Metric: HostNetReceive, Op: ">", Value: f(1e6)}}, ""},
		"opposite sense": {[]Condition{{Metric: HostCPUBusy, Op: "<", Value: f(0.1)}}, ""},
		"three":          {[]Condition{ok, {Metric: HostNetReceive, Op: ">", Value: f(1)}, {Metric: HostNetTransmit, Op: ">", Value: f(1)}}, "and_too_many"},
		"other objects":  {[]Condition{{Metric: HostFSUsed, Op: ">", Value: f(0.9)}}, "and_other_objects"},
		"other scope":    {[]Condition{{Metric: TopicBytes, Op: ">", Value: f(1)}}, "and_other_objects"},
		"as the main":    {[]Condition{{Metric: HostCPUBusy, Op: ">=", Value: f(0.5)}}, "and_same_condition"},
		"twice":          {[]Condition{ok, {Metric: HostMemoryUsed, Op: ">", Value: f(0.7)}}, "and_same_condition"},
	} {
		s := base
		s.And = tc.and
		_, err := Compile(s)
		if tc.code == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != "and" || fe.Code != tc.code || !strings.Contains(err.Error(), `"busy"`) {
			t.Errorf("%s: got %v, want code %s", name, err, tc.code)
		}
	}
	// A broker rule joins brokers, and the two disk metrics join each other.
	if _, err := Compile(Spec{Name: "d", Metric: HostDiskRead, Op: ">", Value: f(1), And: []Condition{{Metric: HostDiskWritten, Op: ">", Value: f(1)}}}); err != nil {
		t.Errorf("disks: %v", err)
	}
	if _, err := Compile(Spec{Name: "b", Metric: "broker.network_idle", Op: "<", Value: f(0.3), Vs: VsPeers, And: []Condition{{Metric: "broker.request_handler_idle", Op: "<", Value: f(0.3)}}}); err != nil {
		t.Errorf("broker peers: %v", err)
	}
}
