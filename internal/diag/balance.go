package diag

import (
	"math"
	"slices"
	"sort"

	"koncierge/internal/source"
)

// The balance of the load between the members of a group, and the delays that are judged long. Pure functions: what a page
// shows of them is worded elsewhere. All thresholds are here.
const (
	// BalanceUnbalancedX is the factor of the fair share from which the busiest member makes a group unbalanced.
	BalanceUnbalancedX = 1.5
	// BalanceExitX is the factor under which a group already held unbalanced is called balanced again: between it and
	// BalanceUnbalancedX the group stays as it was, so a reading that falls at 1.46 then 1.48 is not two states.
	BalanceExitX = 1.4
	// BalanceNoise is the share of the threshold that the measure of the rates may be off by: 3 members for 4 partitions of equal rates make
	// exactly 1.5, which the rates read from two samples give as 1.49 half the time. A group is unbalanced from BalanceUnbalancedX less that share.
	BalanceNoise = 0.02
	// BalanceCauseTolerance: the cause is the partitions when the busiest member is within that factor of the best split that
	// whole partitions allow; the assignment otherwise.
	BalanceCauseTolerance = 1.05
	// BalanceEvenTolerance: the rates of the partitions are called equal when the highest is within that factor of the lowest.
	BalanceEvenTolerance = 1.10
	// BalanceMinRate is the total rate (messages per second) under which a group is not judged.
	BalanceMinRate = 1.0
	// BalanceMaxOptions bounds the numbers of members that would split the partitions evenly.
	BalanceMaxOptions = 3

	// SessionHighMs and RebalanceHighMs are the delays, in milliseconds, beyond which the delay of a member is underlined; AssignSlowMs
	// the time of an assignment beyond which it is.
	SessionHighMs   = 60_000
	RebalanceHighMs = 600_000
	AssignSlowMs    = 10_000
)

// The states of Balance.
const (
	BalanceBalanced      = "balanced"
	BalanceUnbalanced    = "unbalanced"
	BalanceIdle          = "idle"           // not unbalanced, but a member has no partition
	BalanceNoMember      = "no_member"      // no member to share the partitions between
	BalanceUnmeasured    = "unmeasured"     // the rates are not known, or too low to judge (under BalanceMinRate), or nothing is assigned: the partitions are counted, nothing more
	BalanceNotApplicable = "not_applicable" // a share group (the broker spreads the records) or a manual one (no member)
)

// The causes of an unbalanced group.
const (
	CausePartitions = "partitions" // the split in whole partitions does not allow better
	CauseAssignment = "assignment" // a better split exists
)

// BalanceMember is what a member holds.
type BalanceMember struct {
	ID         string   `json:"id"`
	Partitions int      `json:"partitions"`
	Rate       *float64 `json:"rate,omitempty"` // messages per second to read
	X          *float64 `json:"x,omitempty"`    // its rate over the fair share
	// Read is what it reads (msg/s), Lag what waits on its partitions, BehindMs the age of the oldest message it has not read
	// (AddMemberLags); null when one of them is not collected.
	Read     *float64 `json:"read"`
	Lag      *int64   `json:"lag"`
	BehindMs *int64   `json:"behind_ms"`
}

// BalanceEven is what would make the load even, for a cause in the partitions: that many partitions in all, or one of those numbers
// of members. Said in text: adding partitions is a gesture of the topic.
type BalanceEven struct {
	Partitions int   `json:"partitions"`
	Members    []int `json:"members,omitempty"`
}

// Balance is the share of the load between the members of a group.
type Balance struct {
	State   string          `json:"state"`
	Members []BalanceMember `json:"members,omitempty"`
	// FairRate is the rate each member would read if the load were even; WorstX the busiest member's rate over it; BestX the same
	// for the best split in whole partitions (the greedy one: exact for partitions of equal rates, a bound that can be reached
	// otherwise, BestApprox).
	FairRate   *float64 `json:"fair_rate,omitempty"`
	WorstX     *float64 `json:"worst_x,omitempty"`
	BestX      *float64 `json:"best_x,omitempty"`
	BestApprox bool     `json:"best_approx,omitempty"`
	// Idle is the number of members with no partition while the group reads some.
	Idle  int          `json:"idle,omitempty"`
	Cause string       `json:"cause,omitempty"`
	Even  *BalanceEven `json:"even,omitempty"`
	// Behind is the number of members with a partition late (AddMemberLags); null when it is not known.
	Behind *int `json:"behind"`
}

// PartitionRead is what is collected of the reading of a partition: the speed (msg/s), the lag and the age (ms) of the oldest
// message not read; nil for what is not.
type PartitionRead struct {
	Read          *float64
	Lag, BehindMs *int64
}

// AddMemberLags completes the balance of g, as MemberBalance gave it, with what its members read and how late they are. A
// member is behind when one of its partitions has waited as long as judge takes for a delay (DelayWarn). The count is left
// unknown when a member not seen late has a partition with no age.
func AddMemberLags(b *Balance, g *source.Group, at func(topic string, p int32) PartitionRead) {
	if len(b.Members) == 0 {
		return
	}
	count, known := 0, true
	for i, m := range g.Members {
		var read float64
		var lag, age int64
		readKnown, lagKnown, ageKnown, late := true, true, true, false
		for topic, ps := range m.Assigned {
			for _, p := range ps {
				po := at(topic, p)
				if po.Read != nil {
					read += *po.Read
				} else {
					readKnown = false
				}
				if po.Lag != nil {
					lag += *po.Lag
				} else {
					lagKnown = false
				}
				if po.BehindMs != nil {
					age = max(age, *po.BehindMs)
					late = late || *po.BehindMs >= DelayWarn*1000
				} else {
					ageKnown = false
				}
			}
		}
		bm := &b.Members[i]
		if readKnown {
			bm.Read = &read
		}
		if lagKnown {
			bm.Lag = &lag
		}
		if ageKnown {
			bm.BehindMs = &age
		}
		switch {
		case late:
			count++
		case !ageKnown:
			known = false
		}
	}
	if known {
		b.Behind = &count
	}
}

// MemberBalance says how evenly the load of a group is shared between its members. rate gives the messages per second
// written to a partition, false when not known; a group with one partition unknown is not measured. A share group, a manual
// one and a group with no member are left out (State).
func MemberBalance(g *source.Group, rate func(topic string, p int32) (float64, bool)) Balance {
	switch {
	case g == nil || g.Type == "share":
		return Balance{State: BalanceNotApplicable}
	case g.ProtocolType == "" && len(g.Members) == 0:
		return Balance{State: BalanceNotApplicable} // manual: nothing is shared
	case len(g.Members) == 0:
		return Balance{State: BalanceNoMember}
	}
	b := Balance{Members: make([]BalanceMember, len(g.Members))}
	var rates []float64
	known := true
	total, parts := 0.0, 0
	for i, m := range g.Members {
		bm := BalanceMember{ID: m.ID}
		sum := 0.0
		for topic, ps := range m.Assigned {
			for _, p := range ps {
				bm.Partitions++
				r, ok := rate(topic, p)
				if !ok {
					known = false
					continue
				}
				sum += r
				rates = append(rates, r)
			}
		}
		parts += bm.Partitions
		if bm.Partitions == 0 {
			b.Idle++
		}
		bm.Rate = &sum
		total += sum
		b.Members[i] = bm
	}
	if parts == 0 { // members, and nothing assigned to them yet: there is nothing to measure, and they are there
		for i := range b.Members {
			b.Members[i].Rate = nil
		}
		return Balance{State: BalanceUnmeasured, Members: b.Members, Idle: b.Idle}
	}
	if !known {
		for i := range b.Members {
			b.Members[i].Rate = nil
		}
		b.State = BalanceUnmeasured
		return b
	}
	m := float64(len(g.Members))
	fair := total / m
	b.FairRate = &fair
	worst := 0.0
	for i := range b.Members {
		if total > 0 {
			x := *b.Members[i].Rate / fair
			b.Members[i].X = &x
			worst = max(worst, x)
		}
	}
	if total <= 0 { // no traffic: nothing says the load is even
		b.State = BalanceUnmeasured
		if b.Idle > 0 {
			b.State = BalanceIdle
		}
		return b
	}
	b.WorstX = &worst
	best := bestSplit(rates, len(g.Members)) / fair
	b.BestX = &best
	b.BestApprox = !allEqual(rates, 1+1e-9)
	switch {
	case len(g.Members) >= 2 && total >= BalanceMinRate && worst >= BalanceUnbalancedX*(1-BalanceNoise):
		b.State = BalanceUnbalanced
		b.Cause = CauseAssignment
		if worst <= best*BalanceCauseTolerance {
			b.Cause = CausePartitions
			if allEqual(rates, BalanceEvenTolerance) {
				b.Even = evenOptions(parts, len(g.Members))
			}
		}
	case b.Idle > 0:
		b.State = BalanceIdle
	case total < BalanceMinRate: // too little traffic to judge the share: neither balanced nor not
		b.State = BalanceUnmeasured
	default:
		b.State = BalanceBalanced
	}
	return b
}

// bestSplit is the largest load of the greedy split of the rates over n members: the heaviest partition first, each to the member
// that has the least.
func bestSplit(rates []float64, n int) float64 {
	sorted := slices.Clone(rates)
	sort.Sort(sort.Reverse(sort.Float64Slice(sorted)))
	load := make([]float64, n)
	for _, r := range sorted {
		k := 0
		for i := range load {
			if load[i] < load[k] {
				k = i
			}
		}
		load[k] += r
	}
	return slices.Max(load)
}

// allEqual says that the highest of the rates is within factor of the lowest (a rate of 0 is equal to 0 only).
func allEqual(rates []float64, factor float64) bool {
	if len(rates) == 0 {
		return true
	}
	lo, hi := slices.Min(rates), slices.Max(rates)
	if lo <= 0 {
		return hi <= 0
	}
	return hi <= lo*factor
}

// evenOptions are what would share the partitions evenly between the members: the multiple of the members that is above the partitions,
// and the numbers of members that divide them (at most BalanceMaxOptions, the nearest to the members there are, the smaller first).
func evenOptions(parts, members int) *BalanceEven {
	if members <= 0 || parts <= 0 || parts%members == 0 {
		return nil
	}
	out := &BalanceEven{Partitions: members * ((parts + members - 1) / members)}
	var divs []int
	for d := 1; d <= parts; d++ {
		if parts%d == 0 && d != members && d >= 2 {
			divs = append(divs, d)
		}
	}
	sort.SliceStable(divs, func(i, j int) bool {
		di, dj := int(math.Abs(float64(divs[i]-members))), int(math.Abs(float64(divs[j]-members)))
		if di != dj {
			return di < dj
		}
		return divs[i] < divs[j]
	})
	if len(divs) > BalanceMaxOptions {
		divs = divs[:BalanceMaxOptions]
	}
	slices.Sort(divs)
	out.Members = divs
	return out
}

// Timeouts says which delays of a member are long. A delay that is not known (0) is judged by nothing.
type TimeoutJudge struct {
	SessionHigh   bool `json:"session_high,omitempty"`
	RebalanceHigh bool `json:"rebalance_high,omitempty"`
}

// JudgeTimeouts judges the delays that a member declared, in milliseconds: the session beyond 60 s, the rebalance beyond 10 min.
func JudgeTimeouts(sessionMs, rebalanceMs int32) TimeoutJudge {
	return TimeoutJudge{SessionHigh: sessionMs > SessionHighMs, RebalanceHigh: rebalanceMs > RebalanceHighMs}
}

// AssignSlow says that an assignment took too long to be left unsaid.
func AssignSlow(ms int64) bool { return ms > AssignSlowMs }
