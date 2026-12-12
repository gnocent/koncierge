package diag

import "math"

// What coincides with the rise of a lag (a burst of production, a reading that is slow), one rule for the screens of
// the groups, the alerts and the flow upstream: a figure of now against the median of the same hour over 7 days, for
// what is produced into the topic that decides and for what the group reads. Never a cause: the two coincide, nothing
// is said to explain the other.
const (
	// LagBurstRatio is the share of its habit from which a production is a burst: at least 1.5 times.
	LagBurstRatio = 1.5
	// LagSlowRatio is the share of its habit under which a reading is slow: under 70 %.
	LagSlowRatio = 0.70
)

// The reasons that a habit is missing, as the usual values give them, and the two that the rule finds itself. Each is what it
// is: a reason is never taken for another, and none is guessed.
const (
	UsualShortHistory = "short_history" // less than 7 days of history (AgeDays says how many)
	UsualFewDays      = "few_days"      // less than 5 days of the 7 are measured in this hour
	UsualNoSeries     = "no_series"     // the pass of the usual values has no figure for it (the topic is not in it), or none that it explains
	UsualNoNow        = "no_now"        // what is produced or read now is not measured
)

// UsualFigure is the usual value of a figure: Now is its mean over the last hour, Value the median of the same hour over the
// 7 days before; Reason says why Value is absent, AgeDays how old the series is ("short_history"). A topic that the pass does
// not have is {Reason: UsualNoSeries}. A Value of 0 is a habit: that of a figure that is usually silent.
type UsualFigure struct {
	Now, Value *float64
	Reason     string
	AgeDays    int
}

// LagContextOut says what coincides with the rise of a lag. Burst is the production over its habit (a ratio, from 1.5);
// BurstFromSilence says the same of a topic that is usually silent (a median of 0) and receives a batch, which has no ratio.
// Slow is the reading over its own (a ratio, under 0.7); IsSlow says that the reading is slow, a reader that has stopped included
// (a share of 0, hence the pointer: it is read from IsSlow, never from Slow != 0). None of them and no UsualMissing: nothing is unusual. UsualMissing says
// that no habit can be compared with (a reason above), AgeDays how old the series is then.
type LagContextOut struct {
	Burst            *float64 `json:"burst,omitempty"`
	BurstFromSilence bool     `json:"burst_from_silence,omitempty"`
	Slow             *float64 `json:"slow,omitempty"`
	IsSlow           bool     `json:"-"`
	UsualMissing     string   `json:"usual_missing,omitempty"`
	AgeDays          int      `json:"age_days,omitempty"`
}

// Ratio is the figure of now over its habit, false when the two cannot be set against each other (a habit of 0 has no ratio).
func (u UsualFigure) Ratio() (float64, bool) {
	if u.Now == nil || u.Value == nil || *u.Value <= 0 {
		return 0, false
	}
	return *u.Now / *u.Value, true
}

// None says that nothing is unusual and nothing is missing.
func (c LagContextOut) None() bool { return c == LagContextOut{} }

// missing says why the figure cannot be compared with its habit, "" when it can. The habit comes first (it is what the pass
// says, with the age of its series), then the figure of now.
func (u UsualFigure) missing() string {
	switch {
	case u.Value == nil && u.Reason != "":
		return u.Reason
	case u.Value == nil && u.Now == nil:
		return UsualNoNow
	case u.Value == nil:
		return UsualNoSeries
	case u.Now == nil:
		return UsualNoNow
	}
	return ""
}

// LagContext compares what is produced into the topic that decides, and what the group reads, with their habits. What it
// finds is given: a production at least 1.5 times its habit (or any production of a topic that is usually silent: a burst
// from silence), a reading under 70 % of its own. Finding nothing, and one of the two figures not being comparable, it says why
// (the production first); the habit is never guessed.
func LagContext(produced, read UsualFigure) LagContextOut {
	var out LagContextOut
	pMissing, rMissing := produced.missing(), read.missing()
	if pMissing == "" {
		switch {
		case *produced.Value <= 0:
			out.BurstFromSilence = *produced.Now > 0
		case *produced.Now/(*produced.Value) >= LagBurstRatio:
			v := round(*produced.Now/(*produced.Value), 1)
			out.Burst = &v
		}
	}
	if rMissing == "" && *read.Value > 0 && *read.Now/(*read.Value) < LagSlowRatio {
		v := round(*read.Now/(*read.Value), 2)
		out.Slow, out.IsSlow = &v, true
	}
	if out.Burst == nil && !out.BurstFromSilence && out.Slow == nil && (pMissing != "" || rMissing != "") {
		out.UsualMissing = pMissing
		src := produced
		if pMissing == "" {
			out.UsualMissing, src = rMissing, read
		}
		if out.UsualMissing == UsualShortHistory {
			out.AgeDays = src.AgeDays
		}
	}
	return out
}

func round(v float64, digits int) float64 {
	k := math.Pow(10, float64(digits))
	return math.Round(v*k) / k
}
