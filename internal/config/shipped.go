package config

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"koncierge/internal/rules"
)

// ShippedSetting is an entry of alerts.shipped: where a problem that Koncierge recognises (a genre of the
// diagnosis, see rules.ShippedCatalog) is not followed. An entry is there only when it differs from the
// default of the problem: taking it out gives the default back. An empty off_in follows the problem
// everywhere, which is not the same as no entry for a problem that is cut by default.
//
// The shipped thresholds (rules.ShippedThresholds) also take a value and a duration, a rule that Koncierge brings
// being set like one of the operators: nil gives those of the definition.
type ShippedSetting struct {
	Name  string         `yaml:"name"`
	OffIn []string       `yaml:"off_in"`
	Value *float64       `yaml:"value"`
	For   *time.Duration `yaml:"for"`
}

// RuleSpecs gives the rules to follow: those of the operators, then the shipped thresholds as the settings have
// them (value, duration, environments where they are cut).
func (a Alerts) RuleSpecs() []rules.Spec {
	out := slices.Clone(a.Rules)
	for _, t := range rules.ShippedThresholds() {
		var e *ShippedSetting
		for i := range a.Shipped {
			if a.Shipped[i].Name == t.Name {
				e = &a.Shipped[i]
			}
		}
		if e == nil {
			out = append(out, t.Spec(nil, nil, nil))
			continue
		}
		out = append(out, t.Spec(e.Value, e.For, e.OffIn))
	}
	return out
}

// OffInOf gives the environments where a shipped problem is cut in this configuration: the entry of the
// settings when there is one, else the default of the problem.
func (a Alerts) OffInOf(s rules.Shipped) []string {
	for _, e := range a.Shipped {
		if e.Name == s.Name {
			return append([]string{}, e.OffIn...)
		}
	}
	return slices.Clone(s.OffIn)
}

// validateShipped checks the entries of alerts.shipped: a known problem that may be cut, its environments
// known and written once, each problem once.
func (c *Config) validateShipped() error {
	seen := map[string]bool{}
	for _, e := range c.Alerts.Shipped {
		where := fmt.Sprintf("alerts.shipped %q", e.Name)
		if t, ok := rules.LookupShippedThreshold(e.Name); ok {
			if seen[e.Name] {
				return rules.NewFieldError("name", "duplicate_name", "%s: written twice", where)
			}
			seen[e.Name] = true
			if err := validateOffIn(where, e.OffIn); err != nil {
				return err
			}
			if e.Value != nil {
				if err := validateShippedValue(where, t, *e.Value); err != nil {
					return err
				}
			}
			if _, err := rules.CompileShipped(t.Spec(e.Value, e.For, e.OffIn)); err != nil {
				return err
			}
			continue
		}
		if e.Value != nil || e.For != nil {
			return rules.NewFieldError("value", "not_a_threshold", "%s: value and for only go with a shipped threshold (%s)", where, shippedThresholdNames())
		}
		s, ok := rules.LookupShipped(e.Name)
		switch {
		case !ok:
			return rules.NewFieldError("name", "unknown_problem", "%s: unknown problem", where)
		case !s.Cuttable:
			return rules.NewFieldError("name", "not_cuttable", "%s: cannot be cut: it says that Koncierge no longer sees the cluster, no longer records, or speaks to another cluster", where)
		case seen[e.Name]:
			return rules.NewFieldError("name", "duplicate_name", "%s: written twice", where)
		}
		seen[e.Name] = true
		if err := validateOffIn(where, e.OffIn); err != nil {
			return err
		}
	}
	return nil
}

// validateShippedValue checks the value of a shipped threshold by the unit of its metric: a whole number of restarts, a time in ms
// over 0, else a share.
func validateShippedValue(where string, t rules.ShippedThreshold, v float64) error {
	m, _ := rules.Lookup(t.Metric)
	switch {
	case t.Name == rules.BrokerRestarts:
		if v < 1 || v != math.Trunc(v) {
			return rules.NewFieldError("value", "value_not_a_count", "%s: value %v: expected a whole number of restarts, at least 1", where, v)
		}
	case m.Unit == "ms":
		if v <= 0 || math.IsInf(v, 0) || math.IsNaN(v) {
			return rules.NewFieldError("value", "value_not_a_duration", "%s: value %v: expected a time in ms over 0", where, v)
		}
	case v <= 0 || v > 1:
		return rules.NewFieldError("value", "value_out_of_range", "%s: value %v: expected a share over 0 and up to 1 (0.2 is 20 %%)", where, v)
	}
	return nil
}

func validateOffIn(where string, offIn []string) error {
	for i, env := range offIn {
		if env != rules.EnvUndeclared && !slices.Contains(rules.Environments, env) {
			return rules.NewFieldError("off_in", "unknown_environment", "%s: off_in %q: expected one of %s, or %s", where, env, strings.Join(rules.Environments, ", "), rules.EnvUndeclared)
		}
		if slices.Contains(offIn[:i], env) {
			return rules.NewFieldError("off_in", "duplicate_environment", "%s: off_in %q: written twice", where, env)
		}
	}
	return nil
}

func shippedThresholdNames() string {
	var names []string
	for _, t := range rules.ShippedThresholds() {
		names = append(names, t.Name)
	}
	return strings.Join(names, ", ")
}
