package rules

import (
	"slices"
	"strings"
)

// MaxAnd is how many conditions a rule may add to its main one (three in all).
const MaxAnd = 2

// Condition is a condition added to the main one of a rule (alerts.rules[].and): a metric, a comparator and a value,
// in the unit of the metric. Neither vs nor floor: an added condition is an absolute value.
type Condition struct {
	Metric string   `yaml:"metric"`
	Op     string   `yaml:"op"`
	Value  *float64 `yaml:"value"`
}

// Cond is a condition that was checked.
type Cond struct {
	Def   Metric
	Op    string
	Value float64
}

// Object spaces: what a rule names as an object. Two metrics of the same scope may still name different objects (a
// host, one of its mount points, one of its disks), and only metrics of the same space can be joined by object.
const (
	SpaceBroker = "broker"
	SpaceGroup  = "group"
	SpaceTopic  = "topic"
	SpaceHost   = "host"  // the machine: "<host>"
	SpaceMount  = "mount" // a mount point: "<host>:<mount point>"
	SpaceDisk   = "disk"  // a disk: "<host>:<device>"
)

// Space says which objects a metric is about; empty for a name that is not a metric.
func Space(metric string) string {
	m, ok := Lookup(metric)
	if !ok {
		return ""
	}
	switch {
	case metric == HostFSUsed:
		return SpaceMount
	case metric == HostDiskRead || metric == HostDiskWritten:
		return SpaceDisk
	}
	switch m.Scope {
	case ScopeBroker:
		return SpaceBroker
	case ScopeGroup:
		return SpaceGroup
	case ScopeTopic:
		return SpaceTopic
	}
	return SpaceHost
}

// compileAnd checks the conditions added to a rule.
func compileAnd(main Metric, mainOp string, specs []Condition, fail func(field, code, format string, args ...any) error) ([]Cond, error) {
	if len(specs) > MaxAnd {
		return nil, fail("and", "and_too_many", "%d conditions added: at most %d, three with the main one", len(specs), MaxAnd)
	}
	out := make([]Cond, 0, len(specs))
	seen := []Cond{{Def: main, Op: mainOp}}
	for _, c := range specs {
		def, ok := Lookup(c.Metric)
		if !ok {
			return nil, fail("and", "and_unknown_metric", "%q: unknown metric (%s)", c.Metric, known(""))
		}
		if !slices.Contains([]string{"<", "<=", ">", ">="}, c.Op) {
			return nil, fail("and", "and_bad_op", "%q: expected one of the operators <, <=, >, >=", c.Op)
		}
		if c.Value == nil {
			return nil, fail("and", "and_value_required", "%s: value is required", c.Metric)
		}
		if bad(*c.Value) {
			return nil, fail("and", "bad_number", "%s: value must be a finite number, not NaN or infinity", c.Metric)
		}
		if Space(def.Name) != Space(main.Name) {
			return nil, fail("and", "and_other_objects", "%s is about other objects than %s (%s, not %s): a condition joins the same objects", def.Name, main.Name, Space(def.Name), Space(main.Name))
		}
		for _, o := range seen {
			if o.Def.Name == def.Name && sense(o.Op) == sense(c.Op) {
				return nil, fail("and", "and_same_condition", "%s %s twice: the same metric in the same direction says nothing more", def.Name, sense(c.Op))
			}
		}
		cond := Cond{Def: def, Op: c.Op, Value: *c.Value}
		seen = append(seen, cond)
		out = append(out, cond)
	}
	return out, nil
}

// sense is the direction of a comparator: "above" for > and >=, "below" for < and <=.
func sense(op string) string {
	if strings.HasPrefix(op, ">") {
		return "above"
	}
	return "below"
}

// Crossed says whether a value is on the wrong side of the threshold of the condition.
func (c Cond) Crossed(v float64) bool {
	switch c.Op {
	case "<":
		return v < c.Value
	case "<=":
		return v <= c.Value
	case ">":
		return v > c.Value
	default:
		return v >= c.Value
	}
}
