package diag

import "math"

// Basis of the date a disk is full.
const (
	// FullBasisDay: the pace of the last day.
	FullBasisDay = "day"
	// FullBasisWeek: the trend of the week.
	FullBasisWeek = "week"
)

// FullDate is the one day (ms) a disk is full: the nearer of what the last day and the trend of the week say, with the
// basis that gave it and its pace (share a day). 0 when neither says a date. The day wins a tie. Every page, problem
// and tool tells this date, and none picks between the two.
func FullDate(p Projection, pace Pace) (on int64, basis string, perDay float64) {
	if pace.FullAtDay > 0 && pace.TakenDay != nil {
		on, basis, perDay = pace.FullAtDay, FullBasisDay, *pace.TakenDay
	}
	if p.State == StateFull && (on == 0 || p.FullAt < on) {
		on, basis, perDay = p.FullAt, FullBasisWeek, p.PerDay
	}
	return on, basis, perDay
}

// Discount takes out of the readings of a disk what a copy brought (net > 0, a share of the disk) or took away (net < 0)
// in the last day: the readings before the end of that day are moved by the whole of it, those of the day by what is left
// of it at their time, the last one is left alone. What arrives by copy is not growth, and the pace and the trend do not
// take it for one. The samples are not changed.
func Discount(samples []Sample, net float64) []Sample {
	n := len(samples)
	if n == 0 || net == 0 {
		return samples
	}
	end := samples[n-1].T
	out := make([]Sample, n)
	for i, s := range samples {
		f := math.Min(1, math.Max(0, float64(end-s.T)/MinHistory))
		out[i] = Sample{T: s.T, V: s.V + net*f}
	}
	return out
}

// Percent is a share (0 to 1) in whole percent, the nearest, but never at or over a threshold that the share does not reach:
// a disk at 89.92 % under a limit of 90 % is 89, so that the percent never says a limit that the problem does not.
func Percent(share float64, thresholds ...float64) int {
	p := int(math.Round(share * 100))
	for _, t := range thresholds {
		if share < t && p >= int(math.Round(t*100)) {
			p = int(math.Round(t*100)) - 1
		}
	}
	return p
}
