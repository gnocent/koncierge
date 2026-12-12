package streams

import "sort"

// MaxOtherRates is how many other retained restorations are given with an estimate.
const MaxOtherRates = 5

// Why no duration is told.
const (
	NoDurationNoRestore  = "no_restore"    // no restoration was retained: "durée inconnue"
	NoDurationAllApprox  = "all_approx"    // no store of sure attachment: no share, no duration
	NoDurationIncomplete = "state_unknown" // some size is unknown
	NoDurationStateless  = "stateless"     // nothing to bring back: the application, or this instance, holds no state
	NoDurationNoInstance = "no_instance"   // the application has stores but no member to carry them
)

// Estimate is the time an instance would need to come back at the rate seen last. Min and Max are ms; the span is a
// range whenever stores are approximate, so a single number never stands for an approximate share.
type Estimate struct {
	Known    bool
	Reason   string  // when not Known
	Rate     float64 // bytes per second, that of the latest retained restoration
	MinMs    int64
	MaxMs    int64
	Range    bool
	Others   []float64 // the rates of the other retained restorations, newest first, at most MaxOtherRates
	Excluded map[string]int
}

// EstimateOf estimates from the restorations (any order), for an instance carrying floor to ceil bytes.
// allApprox and complete come from State. Restorations that were not retained are counted by their verdict, in
// Excluded, to say why they are missing.
func EstimateOf(restores []Restore, floor, ceil int64, allApprox, complete bool) Estimate {
	e := Estimate{Excluded: map[string]int{}}
	var kept []Restore
	for _, r := range restores {
		if r.Verdict == VerdictKept {
			if rate, ok := r.Rate(); ok && rate > 0 {
				kept = append(kept, r)
			}
			continue
		}
		if r.Verdict != VerdictOpen {
			e.Excluded[r.Verdict]++
		}
	}
	sort.Slice(kept, func(a, b int) bool { return kept[a].From > kept[b].From })
	switch {
	case allApprox:
		e.Reason = NoDurationAllApprox
		return e
	case !complete:
		e.Reason = NoDurationIncomplete
		return e
	case ceil <= 0:
		e.Reason = NoDurationStateless
		return e
	case len(kept) == 0:
		e.Reason = NoDurationNoRestore
		return e
	}
	e.Rate, _ = kept[0].Rate()
	for _, r := range kept[1:] {
		if len(e.Others) == MaxOtherRates {
			break
		}
		rate, _ := r.Rate()
		e.Others = append(e.Others, rate)
	}
	e.Known = true
	e.MinMs = int64(float64(floor) / e.Rate * 1000)
	e.MaxMs = int64(float64(ceil) / e.Rate * 1000)
	e.Range = ceil > floor
	return e
}
