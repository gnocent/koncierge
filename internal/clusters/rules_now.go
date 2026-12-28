package clusters

import (
	"cmp"
	"encoding/json"
	"slices"

	"koncierge/internal/collector"
	"koncierge/internal/rules"
)

// The states of a rule now. What was not measured is never calm.
const (
	ruleCrossed    = "crossed"
	rulePast       = "past"
	ruleCalm       = "calm"
	ruleUnmeasured = "unmeasured"
	ruleUnknown    = "unknown"
	ruleCovered    = "covered"
	ruleIdle       = "idle"
)

const (
	ruleShown       = 3  // the objects that are named on each side of the threshold
	ruleSpreadSlots = 20 // the slices of the distance to the threshold
)

// ruleStateOut is the state of a threshold as of the last pass of the alerts, worked out from what the tracker
// keeps: nothing of the cluster is read.
type ruleStateOut struct {
	State string `json:"state"`
	// Why says why the state is unmeasured (not_read, no_agent, no_object, no_value) or unknown (cut).
	Why string `json:"why,omitempty"`
	// At is the last pass (ms), Measured the objects it read, MeasuredAt the last date a value was known.
	At         int64 `json:"at,omitempty"`
	Measured   int   `json:"measured"`
	MeasuredAt int64 `json:"measured_at,omitempty"`
	// Since and SinceBefore are those of Tracker.Standing and StandingBefore.
	Since       int64 `json:"since,omitempty"`
	SinceBefore bool  `json:"since_before,omitempty"`
	// Began is when the overrun started, as far as the tracker and the replay know; only while crossed or past.
	Began int64 `json:"began,omitempty"`
	// Objects ring, Waiting are over the threshold and not yet for the duration of the rule, the first of them
	// ringing at RingsAt.
	Objects int   `json:"objects"`
	Waiting int   `json:"waiting"`
	RingsAt int64 `json:"rings_at,omitempty"`
	// Over and Calm name the worst objects on each side; Spread counts the calm ones by distance.
	Over   []ruleObjectOut `json:"over,omitempty"`
	Calm   []ruleObjectOut `json:"calm,omitempty"`
	Spread []int           `json:"spread,omitempty"`
}

// ruleObjectOut is an object of a rule with its value, in the unit of the rule.
type ruleObjectOut struct {
	Name   string   `json:"name"`
	Value  float64  `json:"value"`
	Ref    *float64 `json:"ref,omitempty"`
	Change *float64 `json:"change,omitempty"`
	Near   *float64 `json:"near,omitempty"`
	// Unread says that the object is held since a restart and has no reading yet: it has no value.
	Unread bool `json:"unread,omitempty"`
	// Unmeasured says that the object is still held but no value of it is read now (Value is the last one, read at
	// MeasuredAt, ms; absent when it was not read since the start).
	Unmeasured bool  `json:"unmeasured,omitempty"`
	MeasuredAt int64 `json:"measured_at,omitempty"`
}

// MarshalJSON leaves the value out of an object that has none.
func (o ruleObjectOut) MarshalJSON() ([]byte, error) {
	type plain ruleObjectOut
	if !o.Unread {
		return json.Marshal(plain(o))
	}
	return json.Marshal(struct {
		Name   string `json:"name"`
		Unread bool   `json:"unread"`
	}{o.Name, true})
}

func ruleObject(r *rules.Rule, rd rules.Reading) ruleObjectOut {
	o := ruleObjectOut{Name: rd.Object, Value: rd.Value}
	if r.Relative() && rd.Ref != nil {
		o.Ref = rd.Ref
		if c, ok := r.Change(rd.Value, rd.Ref); ok {
			o.Change = &c
		}
	}
	if n, ok := r.Near(rd); ok {
		o.Near = &n
	}
	return o
}

// worstRuleObjects sorts the worst first: the nearest to the threshold, then by the variation or the value in the
// direction of the rule.
func worstRuleObjects(r *rules.Rule, list []ruleObjectOut) []ruleObjectOut {
	key := func(o ruleObjectOut) float64 {
		v := o.Value
		if o.Change != nil {
			v = *o.Change
		}
		if r.Op == "<" || r.Op == "<=" {
			return -v
		}
		return v
	}
	near := func(o ruleObjectOut) float64 {
		if o.Near == nil {
			return -1
		}
		return *o.Near
	}
	slices.SortFunc(list, func(a, b ruleObjectOut) int {
		if a.Unread != b.Unread { // those without a value come last
			if a.Unread {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(near(b), near(a)), cmp.Compare(key(b), key(a)), cmp.Compare(a.Name, b.Name))
	})
	return list[:min(len(list), ruleShown)]
}

// ruleBegan is the oldest of seen, the date the tracker has (0 for none), and of the start of the episode that
// the replay left open. The replay may be old: its episode counts only if the tracker has not seen the rule
// hold nothing since the replay ended.
func ruleBegan(seen, quiet int64, rep replayOut) int64 {
	if len(rep.Episodes) == 0 || rep.Episodes[0].End != nil || quiet > rep.To {
		return seen
	}
	if start := rep.Episodes[0].Start; seen == 0 || start < seen {
		return start
	}
	return seen
}

// ruleNow is the state of a rule that the cluster follows, rep the replay kept for it.
func (c *Cluster) ruleNow(set *ruleSet, rule *rules.Rule, rep replayOut) *ruleStateOut {
	replayTo := rep.To // the last date for which the replay had a value, 0 when it had none
	out := &ruleStateOut{State: ruleUnmeasured, Why: "not_read", MeasuredAt: replayTo}
	if set == nil {
		return out
	}
	readings, at, measured := set.track.Last(rule)
	out.At, out.Measured, out.MeasuredAt = at, len(readings), max(measured, replayTo)

	last := make(map[string]rules.Reading, len(readings))
	for _, rd := range readings {
		last[rd.Object] = rd
	}
	var over []ruleObjectOut
	held := map[string]bool{}
	var first int64
	for _, o := range set.track.Overs(rule) {
		held[o.Object] = true
		rd, read := last[o.Object]
		// A reading that cannot be judged is not a value of the object: what it shows is its last crossing.
		if !read || o.Unmeasured {
			rd = rules.Reading{Object: o.Object, Value: o.Value, Ref: o.Ref}
			for i := range o.Added {
				rd.Added = append(rd.Added, &o.Added[i])
			}
		}
		obj := ruleObject(rule, rd)
		if !read && o.Unread {
			obj = ruleObjectOut{Name: o.Object, Unread: true}
		} else if o.Unmeasured {
			obj.Unmeasured, obj.MeasuredAt = true, o.MeasuredAt
		}
		over = append(over, obj)
		if o.Active {
			out.Objects++
			continue
		}
		out.Waiting++
		if first == 0 || o.Since < first {
			first = o.Since
		}
	}
	out.Over = worstRuleObjects(rule, over)

	var calm []ruleObjectOut
	var spread []int
	known := false
	for _, rd := range readings {
		if held[rd.Object] || !rule.Judged(rd) {
			known = known || held[rd.Object]
			continue
		}
		known = true
		o := ruleObject(rule, rd)
		calm = append(calm, o)
		if o.Near != nil {
			if spread == nil {
				spread = make([]int, ruleSpreadSlots)
			}
			spread[min(int(*o.Near*ruleSpreadSlots), ruleSpreadSlots-1)]++
		}
	}
	out.Calm, out.Spread = worstRuleObjects(rule, calm), spread

	switch {
	case out.Objects > 0:
		_, out.Since = set.track.Standing(rule)
		out.State, out.Why, out.SinceBefore = ruleCrossed, "", set.track.StandingBefore(rule)
		out.Began = ruleBegan(out.Since, set.track.Quiet(rule), rep)
	case out.Waiting > 0:
		out.State, out.Why, out.RingsAt = rulePast, "", first+rule.For.Milliseconds()
		out.Began = ruleBegan(first, set.track.Quiet(rule), rep)
	case known:
		out.State, out.Why = ruleCalm, ""
	case at != 0:
		out.Why = c.whyUnmeasured(rule)
	}
	return out
}

// whyUnmeasured says why the last pass had no value for a rule.
func (c *Cluster) whyUnmeasured(r *rules.Rule) string {
	var agents collector.Agents
	switch r.Def.Scope {
	case rules.ScopeHost:
		if agents = c.coll.Agents(); !agents.HostsOn {
			return "no_agent"
		}
	case rules.ScopeBroker:
		if r.Def.Name != rules.BrokerRestarts24h && !c.coll.Agents().BrokersOn {
			return "no_agent"
		}
	}
	if !c.hasRuleObject(r, agents) {
		return "no_object"
	}
	return "no_value"
}

// hasRuleObject says whether the cluster, as last read, has an object the rule is about; true when it cannot tell.
func (c *Cluster) hasRuleObject(r *rules.Rule, agents collector.Agents) bool {
	if r.Def.Scope == rules.ScopeHost {
		for _, h := range agents.Hosts {
			if !r.WantsAny(h.Brokers) {
				continue
			}
			if r.Wants(h.Name) {
				return true
			}
			for k := range h.Values {
				if k.Item != "" && r.Wants(h.Name+":"+k.Item) {
					return true
				}
			}
		}
		return len(agents.Hosts) == 0
	}
	t := c.coll.Latest().Topology
	if t == nil {
		return true
	}
	switch r.Def.Scope {
	case rules.ScopeBroker:
		for _, b := range t.Brokers {
			if r.WantsBroker(b.ID) {
				return true
			}
		}
	case rules.ScopeGroup:
		for i := range t.Groups {
			if r.Wants(t.Groups[i].Name) {
				return true
			}
		}
	default:
		for i := range t.Topics {
			if r.Wants(t.Topics[i].Name) {
				return true
			}
		}
	}
	return false
}
