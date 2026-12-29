package rules

import (
	"fmt"
	"slices"
	"time"

	"koncierge/internal/brokermetrics"
)

// The shipped thresholds are rules that Koncierge brings (U-54): the same rules as those an operator writes, followed the same
// way (same tracker, same replay, the problem rule_crossed:<name>, an alert that is cut ends without a message), written in the
// code and set in alerts.shipped (value, for, off_in). Their names have an underscore, which a rule that is created cannot have
// (namePattern): no rule of the operators ever has the name of one.
const (
	ProduceFailures = "produce_failures"
	FetchFailures   = "fetch_failures"
	FileDescriptors = "file_descriptors"
	BrokerRestarts  = "broker_restarts"
	WritesThrottled = "writes_throttled"
	SlowWrites      = "slow_writes"
)

// The default values of the thresholds of the writes, in ms: the one source of the thresholds and of the route and the advice of the writes.
const (
	DefaultSlowWriteMs = 20.0
	DefaultThrottleMs  = 100.0
)

// ShippedThreshold is the definition of a shipped threshold, as it is without settings.
type ShippedThreshold struct {
	Name     string
	Metric   string
	Op       string
	Value    float64
	For      time.Duration
	Severity string
	Family   string
}

var shippedThresholds = []ShippedThreshold{
	{ProduceFailures, "broker.produce_failed_ratio", ">", 0.1, 5 * time.Minute, "warn", FamilyBrokers},
	{FetchFailures, "broker.fetch_failed_ratio", ">", 0.1, 5 * time.Minute, "warn", FamilyBrokers},
	{FileDescriptors, "broker.fd_used_ratio", ">", 0.9, 5 * time.Minute, "severe", FamilyBrokers},
	{BrokerRestarts, BrokerRestarts24h, ">", 3, 5 * time.Minute, "warn", FamilyBrokers},
	{WritesThrottled, brokerPrefix + string(brokermetrics.ProduceThrottleMean), ">", DefaultThrottleMs, 5 * time.Minute, "warn", FamilyBrokers},
	{SlowWrites, BrokerSlowWriteMs, ">", DefaultSlowWriteMs, 5 * time.Minute, "warn", FamilyBrokers},
}

// ShippedThresholds lists the shipped thresholds, in the order the screens show them.
func ShippedThresholds() []ShippedThreshold { return slices.Clone(shippedThresholds) }

// LookupShippedThreshold finds a shipped threshold by its name.
func LookupShippedThreshold(name string) (ShippedThreshold, bool) {
	for _, t := range shippedThresholds {
		if t.Name == name {
			return t, true
		}
	}
	return ShippedThreshold{}, false
}

// Spec is the rule of the threshold, with the value and the duration of the settings (nil: those of the definition) and the
// environments where it is not followed.
func (t ShippedThreshold) Spec(value *float64, dur *time.Duration, offIn []string) Spec {
	v, d := t.Value, t.For
	if value != nil {
		v = *value
	}
	if dur != nil {
		d = *dur
	}
	return Spec{Name: t.Name, Metric: t.Metric, Op: t.Op, Value: &v, For: d, Severity: t.Severity, OffIn: slices.Clone(offIn)}
}

// CompileShipped checks the rule of a shipped threshold: Compile, but for the name, which must be that of one.
func CompileShipped(s Spec) (*Rule, error) {
	if _, ok := LookupShippedThreshold(s.Name); !ok {
		return nil, &FieldError{Field: "name", Code: "bad_name", msg: fmt.Sprintf("alerts.shipped %q: not a shipped threshold", s.Name)}
	}
	return compile(s, true)
}

// CompileSet checks the rules that are followed: those of the operators, then the shipped thresholds, their names once.
func CompileSet(specs []Spec) ([]*Rule, error) {
	out := make([]*Rule, 0, len(specs))
	seen := make(map[string]bool, len(specs))
	for _, s := range specs {
		var r *Rule
		var err error
		if _, ok := LookupShippedThreshold(s.Name); ok {
			r, err = CompileShipped(s)
		} else {
			r, err = Compile(s)
		}
		if err != nil {
			return nil, err
		}
		if seen[r.Name] {
			return nil, &FieldError{Field: "name", Code: "duplicate_name", msg: fmt.Sprintf("alerts.rules %q: name used twice", r.Name)}
		}
		seen[r.Name] = true
		out = append(out, r)
	}
	return out, nil
}

// IsShippedThreshold says whether a rule is a shipped threshold.
func (r *Rule) IsShippedThreshold() bool {
	_, ok := LookupShippedThreshold(r.Name)
	return ok
}
