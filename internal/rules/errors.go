package rules

import (
	"fmt"
	"strconv"
	"strings"
)

// FieldError is a refusal of a rule that names the field of the rule at fault and a stable code,
// so that a screen can say it in its own words; the text (Error) stays the English one that the
// start-up and `koncierge check` print.
type FieldError struct {
	// Field is the key of the rule: name, metric, op, value, for, vs, floor, severity, clusters,
	// brokers, match, except, off_in, and.
	Field string
	// Code is stable: bad_name, duplicate_name, bad_metric, unknown_metric, op_required, bad_op,
	// value_required, negative_for, bad_vs, floor_needs_vs, vs_without_series, negative_floor,
	// bad_severity, negative_broker, brokers_scope, match_for_broker, bad_pattern,
	// unknown_environment, duplicate_environment, unknown_cluster, and_unknown_metric, and_bad_op, and_value_required, bad_number, and_too_many, and_other_objects, and_same_condition.
	Code string
	msg  string
}

func (e *FieldError) Error() string { return e.msg }

// NewFieldError builds the refusal of a field that the checks of the configuration (not of the
// rule alone) find wrong.
func NewFieldError(field, code, format string, args ...any) *FieldError {
	return &FieldError{Field: field, Code: code, msg: fmt.Sprintf(format, args...)}
}

// Key is what decides when the rule is crossed: the metric, the comparison, the reference, the
// duration, the objects it looks at (brokers, match, except) and its added conditions. The name, the severity, the
// clusters and the environments where it is not followed are not in it: two rules that differ
// only by those cross at the same moments.
func (r *Rule) Key() string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
	ids := make([]string, len(r.brokers))
	for i, id := range r.brokers {
		ids[i] = strconv.Itoa(int(id))
	}
	parts := []string{r.Def.Name, r.Op, f(r.Value), r.Vs, f(r.Floor), r.For.String(), strings.Join(ids, ","), r.MatchListed(), r.ExceptListed()}
	// The added conditions come last, and only when there are some: the key of a rule without and is what it always was.
	// They keep the order of the rule: the values a tracker holds for them are ranged in that order.
	if len(r.And) > 0 {
		conds := make([]string, len(r.And))
		for i, c := range r.And {
			conds[i] = c.Def.Name + " " + c.Op + " " + f(c.Value)
		}
		parts = append(parts, strings.Join(conds, ";"))
	}
	return strings.Join(parts, "|")
}
