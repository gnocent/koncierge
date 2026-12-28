package clusters

import "time"

// usualKinds says, for each of the 14 days before the local day `day` (as localDay numbers it), index k-1 for k days
// before, whether it is of the kind of that day: a weekend day for a Saturday or a Sunday, a working day else. A public
// holiday is a working day here: the calendar of the country is not known.
func usualKinds(day int64) [usualBack]bool {
	weekend := func(d int64) bool {
		w := time.Unix(d*86400, 0).UTC().Weekday()
		return w == time.Saturday || w == time.Sunday
	}
	var out [usualBack]bool
	for k := range usualBack {
		out[k] = weekend(day) == weekend(day-int64(k)-1)
	}
	return out
}

// usualPick gives the means to take the median of: the known ones of the days of the same kind among the 14 days before
// (at least 4 working days, 2 weekend days), when the series is old enough (old); else the known ones of the last 7 days.
// weekly says which. How many are needed follows the kind of the target.
func usualPick(kinds [usualBack]bool, means [usualBack]float64, has [usualBack]bool, old bool) (vals []float64, weekly bool) {
	// Among the 7 days before, 2 are of the kind of a weekend day, 5 of the kind of a working day.
	same := 0
	for k := range usualDays {
		if kinds[k] {
			same++
		}
	}
	need := usualMinWorkDays
	if same <= 2 {
		need = usualMinWeekendDays
	}
	var alike []float64
	for k := range usualBack {
		if has[k] && kinds[k] {
			alike = append(alike, means[k])
		}
	}
	if old && len(alike) >= need {
		return alike, true
	}
	for k := range usualDays {
		if has[k] {
			vals = append(vals, means[k])
		}
	}
	return vals, false
}
