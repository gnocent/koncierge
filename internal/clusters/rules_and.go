package clusters

import (
	"context"

	"koncierge/internal/diag"
	"koncierge/internal/rules"
)

// The conditions added to a rule (alerts.rules[].and) are read for the same objects as the main one: each is an
// absolute value of its own metric, read as a rule of that metric would read it, and joined to the readings of the main
// condition by the name of the object. An object that has no value for one of them has none in the reading (nil), which
// the tracker takes as no crossing.

// readings gives the value of each object a rule is about that has one that is recent, and, for a rule with added
// conditions, the value of each of them on the object. An object without a value of the main condition is not in the
// answer: it is not a crossing.
func (s *ruleSources) readings(r *rules.Rule) []rules.Reading {
	main := s.mainReadings(r)
	if len(r.And) == 0 {
		return main
	}
	extra := make([][]rules.Reading, len(r.And))
	for i, c := range r.And {
		extra[i] = s.mainReadings(addedAsRule(r, c))
	}
	return joinAdded(main, extra)
}

// addedAsRule is the rule that an added condition would be on its own: its metric, absolute, with the objects the rule
// judges (brokers, match, except) and none of its other conditions.
func addedAsRule(r *rules.Rule, c rules.Cond) *rules.Rule {
	cr := *r
	cr.Def, cr.Op, cr.Value = c.Def, c.Op, c.Value
	cr.Vs, cr.Floor, cr.And = "", 0, nil
	return &cr
}

// joinAdded sets, on each reading of the main condition, the value of each added one (extra[i], the readings of the
// condition i) for the same object; nil when that condition has none for it.
func joinAdded(main []rules.Reading, extra [][]rules.Reading) []rules.Reading {
	if len(extra) == 0 {
		return main
	}
	by := make([]map[string]float64, len(extra))
	for i, list := range extra {
		by[i] = make(map[string]float64, len(list))
		for _, rd := range list {
			by[i][rd.Object] = rd.Value
		}
	}
	for j := range main {
		main[j].Added = make([]*float64, len(extra))
		for i := range extra {
			if v, ok := by[i][main[j].Object]; ok {
				main[j].Added[i] = &v
			}
		}
	}
	return main
}

// andInfo says the added conditions of a rule as the problem and the routes give them; nil without any.
func andInfo(r *rules.Rule) []diag.RuleAnd {
	if len(r.And) == 0 {
		return nil
	}
	out := make([]diag.RuleAnd, len(r.And))
	for i, c := range r.And {
		out[i] = diag.RuleAnd{Metric: c.Def.Name, Op: c.Op, Value: c.Value, Unit: c.Def.Unit}
	}
	return out
}

// andRules are the added conditions of a rule, each as the rule of its own metric that it would be alone.
func andRules(r *rules.Rule) []*rules.Rule {
	out := make([]*rules.Rule, len(r.And))
	for i, c := range r.And {
		out[i] = addedAsRule(r, c)
	}
	return out
}

// joinReplayAdded gives each point of the replay of a rule the value of each added condition at its slice: one series
// for each condition, read for the objects of the points, from the slice readFirst to last. A slice that has no
// measure for a condition leaves nil, which crosses nothing.
func (c *Cluster) joinReplayAdded(ctx context.Context, r *rules.Rule, src *ruleSources, points map[string][]rules.Point, readFirst, last, step int64) error {
	if len(r.And) == 0 {
		return nil
	}
	from := readFirst - step // a rate looks one slice back
	var slots []int64
	for t := from; t <= last; t += step {
		slots = append(slots, t)
	}
	for _, p := range points {
		for i := range p {
			p[i].Added = make([]*float64, len(r.And))
		}
	}
	for n, cr := range andRules(r) {
		spec, _ := replaySpec(cr)
		var times *relTimes
		if spec.rate {
			var err error
			if times, err = c.readTimes(ctx, slots); err != nil {
				return err
			}
		}
		var objects []relObject
		for _, o := range src.relObjects(cr) {
			if _, ok := points[o.object]; ok {
				objects = append(objects, o)
			}
		}
		for lo := 0; lo < len(objects); lo += replayBatch {
			chunk := objects[lo:min(lo+replayBatch, len(objects))]
			keys := make([]string, len(chunk))
			for i, o := range chunk {
				keys[i] = o.key
			}
			rows, err := c.coll.SlotValuesAt(ctx, spec.kind, keys, int32(step), slots)
			if err != nil {
				return err
			}
			for _, o := range chunk {
				row := rows[o.key]
				if row == nil {
					continue
				}
				at := map[int64]float64{}
				for _, pt := range replayPoints(cr, spec, row, times, 1, 0, from, step) {
					at[pt.At] = pt.Value
				}
				main := points[o.object]
				for i := range main {
					if v, ok := at[main[i].At]; ok {
						main[i].Added[n] = &v
					}
				}
			}
		}
	}
	return nil
}
