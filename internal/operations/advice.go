package operations

import (
	"cmp"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Kinds of advice.
const (
	AdviceOver        = "over"         // more units are stopped or catching up than the parallelism, or two racks
	AdviceWaitISR     = "wait_isr"     // a unit is stopped or its replicas are not back in the ISR
	AdviceWaitLeaders = "wait_leaders" // the replicas are back, the leaders are on their way (automatic rebalance on)
	AdviceGo          = "go"           // the next units can be stopped without a partition going offline or under its minimum
	AdviceBlocked     = "blocked"      // units are left, none can be stopped without that
	AdviceDone        = "done"         // every unit was followed
	AdviceStale       = "stale"        // no capture for three intervals: the advice is that of a while ago
)

// staleIntervals is the number of intervals of capture without a new one after which the advice is said old.
const staleIntervals = 3

// Sample is the number of replicas out of the ISR on the brokers of the units in progress, at a capture.
type Sample struct {
	At       int64 `json:"at"`
	OutOfISR int   `json:"out_of_isr"`
}

// sampleWindow is how far back the rate of the ISR is measured.
const sampleWindow = 5 * 60_000

// Candidate is a unit not yet followed, with what its loss would do now.
type Candidate struct {
	Unit        string `json:"unit"`
	Safe        bool   `json:"safe"`
	Offline     int    `json:"offline"`       // partitions that would go offline
	UnderMinISR int    `json:"under_min_isr"` // partitions that would go under their minimum
	Structural  int    `json:"structural"`    // of them, partitions of a topic whose minimum equals its factor: counted apart
	// AtMercy are the partitions it holds that have, or would be left with, a single replica in sync.
	AtMercy int `json:"at_mercy,omitempty"`
	// Unknown: nothing refuses the unit, but the topology, an ISR, the configuration of a broker, the minimum of a topic it holds or the quorum is not read.
	// Never Safe then.
	Unknown bool `json:"unknown,omitempty"`
	// QuorumUnplaced: Safe, with a reserve. Controllers that run nobody knows where, or that a quorum not read may hide, are
	// for the person to check: the rule of Judge ("yes, but").
	QuorumUnplaced bool `json:"quorum_unplaced,omitempty"`
}

// Advice is what to say now: "you can go on" or "wait, the ISR are not back".
type Advice struct {
	Kind string `json:"kind"`
	// Touch are the units not to touch: those in progress.
	Touch []string `json:"touch,omitempty"`
	// Beyond are the units in progress that the declared parallelism does not cover (over).
	Beyond []string `json:"beyond,omitempty"`
	// Go are the units that can go on (go), in the order to take them (Order).
	Go []string `json:"go,omitempty"`
	// ETA is the estimated moment when the ISR are whole (wait_isr), 0 when the rate does not tell.
	ETA        int64       `json:"eta,omitempty"`
	OutOfISR   int         `json:"out_of_isr,omitempty"`
	Candidates []Candidate `json:"candidates,omitempty"`
}

// AdviseInput is what the advice reads.
type AdviseInput struct {
	In       diag.Input
	Defs     []UnitDef
	Units    []store.OperationUnit
	Parallel int
	Samples  []Sample // the last five minutes, the latest last
	Now      int64
	EveryMs  int64 // the interval of the captures
}

// Advise is the advice at this capture (pure; the units evaluated are at most maxUnits).
func Advise(a AdviseInput) Advice {
	def := map[string]UnitDef{}
	for _, d := range a.Defs {
		def[d.ID] = d
	}
	if a.EveryMs > 0 && a.Now-a.In.Topology.At > staleIntervals*a.EveryMs {
		return Advice{Kind: AdviceStale}
	}
	within, beyond := Running(a.Units, a.Defs, a.Parallel)
	touch := append(slices.Clone(within), beyond...)
	if len(beyond) > 0 {
		return Advice{Kind: AdviceOver, Touch: touch, Beyond: beyond}
	}
	if len(within) > 0 {
		cur := TakeSnapshot(a.In, nil)
		out := 0
		for _, id := range within {
			out += sum(cur.OutOfISR, def[id].Brokers)
		}
		state := map[string]store.OperationUnit{}
		for _, u := range a.Units {
			state[u.Unit] = u
		}
		waitLeaders := true
		for _, id := range within {
			if u := state[id]; u.State == store.UnitDown || u.Synced == 0 {
				waitLeaders = false
			}
		}
		if out > 0 || !waitLeaders {
			return Advice{Kind: AdviceWaitISR, Touch: touch, OutOfISR: out, ETA: eta(a.Samples, a.Now)}
		}
		return Advice{Kind: AdviceWaitLeaders, Touch: touch}
	}
	var pend, done []UnitDef
	// By the moment they came back: the last one done says the rack to go on with.
	byBack := slices.Clone(a.Units)
	slices.SortStableFunc(byBack, func(x, y store.OperationUnit) int { return cmp.Compare(x.Back, y.Back) })
	for _, u := range byBack {
		switch u.State {
		case store.UnitPending:
			pend = append(pend, def[u.Unit])
		case store.UnitChecked, store.UnitWorse, store.UnitMarked:
			done = append(done, def[u.Unit])
		}
	}
	if len(pend) == 0 {
		return Advice{Kind: AdviceDone}
	}
	adv := Advice{Kind: AdviceBlocked}
	safe := map[string]bool{}
	for _, d := range pend {
		c := candidate(a.In, d)
		adv.Candidates = append(adv.Candidates, c)
		safe[d.ID] = c.Safe
	}
	for _, d := range Order(pend, done, a.In.Topology.Quorum) {
		if safe[d.ID] {
			adv.Go = append(adv.Go, d.ID)
		}
	}
	if len(adv.Go) > 0 {
		adv.Kind = AdviceGo
	}
	return adv
}

// Evaluate says what the loss of each unit would do now (at most maxUnits are evaluated).
func Evaluate(in diag.Input, defs []UnitDef) []Candidate {
	var out []Candidate
	for _, d := range defs[:min(len(defs), maxUnits)] {
		out = append(out, candidate(in, d))
	}
	return out
}

// candidate says what the loss of a unit would do, from the ISR now, the partitions of the topics whose minimum equals the
// factor counted apart (they go under their minimum with any replica lost, a state of the topic, not of the unit). A unit
// that leaves the metadata quorum without its majority is never safe; where only voters of unknown place decide, it is safe
// with a reserve.
func candidate(in diag.Input, d UnitDef) Candidate {
	c := Candidate{Unit: d.ID}
	if in.Topology == nil {
		c.Unknown = true
		return c
	}
	ex, ok := diag.Expose(in, d.Kind, d.ID)
	if !ok {
		return c
	}
	scope := map[int32]bool{}
	for _, b := range ex.Brokers {
		scope[b] = true
	}
	c.Offline, c.UnderMinISR = ex.Offline, ex.UnderMinISR
	// Counted on the topology: the topics of the exposure are only those with a copy on the unit, and cut.
	bounded := in.Topology.MinBounded()
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if len(tp.Partitions) == 0 || int(tp.Partitions[0].Need(tp.MinISR, bounded)) < len(tp.Partitions[0].Replicas) {
			continue
		}
		for _, p := range tp.Partitions {
			left := int32(0)
			for _, r := range p.ISR {
				if !scope[r] {
					left++
				}
			}
			if left > 0 && left < p.Need(tp.MinISR, bounded) {
				c.Structural++
			}
		}
	}
	mercy, unreadISR := atMercy(in.Topology, scope)
	c.AtMercy = mercy
	quorumKept := ex.Quorum == nil || ex.Quorum.Kept+ex.Quorum.Unknown >= ex.Quorum.Need
	c.Safe = quorumKept && c.Offline == 0 && c.UnderMinISR-c.Structural == 0 && c.AtMercy == 0
	if unreadISR > 0 || unreadBrokerConfig(in.Topology, ex.Brokers) {
		c.Safe, c.Unknown = false, true
	}
	if c.Safe && (diag.QuorumUnread(in.Topology) || unreadMinimum(in.Topology, ex.Brokers)) {
		c.Safe, c.Unknown = false, true
	}
	c.QuorumUnplaced = c.Safe && (diag.QuorumBlind(in.Topology, d.Kind, scope) || ex.Quorum != nil && ex.Quorum.Kept < ex.Quorum.Need)
	return c
}

// unreadMinimum says whether a topic with a replica on the brokers has a minimum that is not read: it counts for one above,
// which is then only a floor.
func unreadMinimum(t *source.Topology, brokers []int32) bool {
	for i := range t.Topics {
		tp := &t.Topics[i]
		if !tp.ConfigUnread && tp.MinISR > 0 {
			continue
		}
		for _, p := range tp.Partitions {
			if slices.ContainsFunc(p.Replicas, func(b int32) bool { return slices.Contains(brokers, b) }) {
				return true
			}
		}
	}
	return false
}

// eta estimates when the replicas out of the ISR are all back, at the rate of the last five minutes: 0 when they do not come
// back (or too few samples).
func eta(s []Sample, now int64) int64 {
	var win []Sample
	for _, x := range s {
		if now-x.At <= sampleWindow {
			win = append(win, x)
		}
	}
	if len(win) < 2 {
		return 0
	}
	first, last := win[0], win[len(win)-1]
	if last.OutOfISR == 0 {
		return now
	}
	dt := last.At - first.At
	gone := first.OutOfISR - last.OutOfISR
	if dt <= 0 || gone <= 0 {
		return 0
	}
	return now + int64(float64(last.OutOfISR)/float64(gone)*float64(dt))
}
