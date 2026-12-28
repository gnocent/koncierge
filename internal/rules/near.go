package rules

// Near says how close an object is to the problem of a rule, from 0 (far) to 1 (at the threshold or past it); with
// added conditions, the farthest one decides. False when the distance is not known: a threshold of 0, a relative rule
// without a usable reference, or the value of an added condition that is not known.
func (r *Rule) Near(rd Reading) (float64, bool) {
	var near float64
	if r.Relative() {
		c, ok := r.Change(rd.Value, rd.Ref)
		if !ok || r.Value == 0 {
			return 0, false
		}
		// A variation of the other sign than the threshold goes away from it.
		near = max(0, min(c/r.Value, 1))
	} else {
		var ok bool
		if near, ok = nearTo(r.Op, rd.Value, r.Value); !ok {
			return 0, false
		}
	}
	for i, c := range r.And {
		if i >= len(rd.Added) || rd.Added[i] == nil {
			return 0, false
		}
		n, ok := nearTo(c.Op, *rd.Added[i], c.Value)
		if !ok {
			return 0, false
		}
		near = min(near, n)
	}
	return near, true
}

// nearTo is the distance of a value to a threshold: value / threshold upwards, threshold / value downwards.
func nearTo(op string, value, threshold float64) (float64, bool) {
	if threshold == 0 {
		return 0, false
	}
	ratio := value / threshold
	if op == "<" || op == "<=" {
		if value <= 0 {
			return 1, true
		}
		ratio = threshold / value
	}
	return max(0, min(ratio, 1)), true
}
