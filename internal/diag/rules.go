package diag

import "slices"

// KindRuleCrossed: a threshold of the operators (alerts.rules) holds, and has held for its
// duration (internal/rules). One problem for each rule, the objects being those that cross it.
// It is declared with the other kinds, in issues.go.

// RuleInfo says which rule a problem of the kind rule_crossed comes from. The name of the rule
// is the Subject of the problem.
type RuleInfo struct {
	// Metric is "<scope>.<name>", Op the comparator, Value the threshold in the unit of the
	// metric, Unit that unit, and For the duration of the rule, in ms. A relative rule has Vs
	// ("1h" or "1d", the same measure earlier, or "peers", the median of the other brokers of the
	// rack, for a metric of brokers), Value is then a variation in % and Floor the reference
	// under which the rule says nothing (unit of the metric).
	Metric string  `json:"metric"`
	Op     string  `json:"op"`
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	For    int64   `json:"for"`
	Vs     string  `json:"vs,omitempty"`
	Floor  float64 `json:"floor,omitempty"`
	// And are the conditions added to the main one, which must hold at once on the same object; each is an absolute
	// value of its own metric.
	And []RuleAnd `json:"and,omitempty"`
}

// RuleAnd is a condition added to a rule: Metric is "<scope>.<name>", Op the comparator, Value the threshold in the unit
// of the metric, Unit that unit.
type RuleAnd struct {
	Metric string  `json:"metric"`
	Op     string  `json:"op"`
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
}

// Crossing is an object that crosses a rule, with its value in the unit of the metric. For a
// relative rule, Ref is the reference it is compared with (nil for an object known only by a
// restart, which no reading has confirmed) and Change the variation from it, in %.
type Crossing struct {
	Object string
	Value  float64
	Ref    *float64
	Change *float64
	// Added are the values of the added conditions on the object, in the order of RuleInfo.And.
	Added []float64
	// Unread says that no value of the object has been read since it was taken over after a restart.
	Unread bool
	// Unmeasured says that the object stays in the problem with no value now; MeasuredAt is when the last one was read (ms), 0 when not known.
	Unmeasured bool
	MeasuredAt int64
}

// RuleIssue is the problem of a rule that is crossed by these objects, worst first. The items
// are cut at maxItems like those of the other problems; Total keeps the number of objects.
// The caller sets the focus and the teams, which it knows better than this does.
func RuleIssue(name, severity string, info RuleInfo, hits []Crossing) Issue {
	iss := Issue{ID: KindRuleCrossed + ":" + name, Kind: KindRuleCrossed, Severity: severity, Subject: name, Rule: &info, Total: len(hits)}
	for _, h := range hits[:min(len(hits), maxItems)] {
		v := h.Value
		it := Item{Name: h.Object, Reading: &v, Ref: h.Ref, Change: h.Change}
		if len(h.Added) > 0 {
			added := slices.Clone(h.Added)
			it.Added = &added
		}
		it.Unmeasured, it.MeasuredAt = h.Unmeasured, h.MeasuredAt
		if h.Unread || info.Vs != "" && h.Ref == nil {
			it.Reading = nil // the threshold, held for an object that was never read: not a measure
		}
		iss.Items = append(iss.Items, it)
	}
	return iss
}

// WritesInfo is what the problem of the threshold slow_writes adds to its rule: the cause of the cluster (the broker that the slow
// brokers wait for, absent when none is named, and the longest step), the brokers that wait for it, and the means of the cluster in
// ms, each absent when unknown.
type WritesInfo struct {
	Broker  *int32   `json:"broker,omitempty"`
	Step    string   `json:"step"`
	Waiting []int32  `json:"waiting"`
	MeanMs  *float64 `json:"mean_ms,omitempty"`
	UsualMs *float64 `json:"usual_ms,omitempty"`
}
