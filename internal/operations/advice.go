package operations

import (
	"slices"

	"koncierge/internal/diag"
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
}

// Advice is what to say now: "you can go on" or "wait, the ISR are not back".
type Advice struct {
	Kind string `json:"kind"`
	// Touch are the units not to touch: those in progress.
	Touch []string `json:"touch,omitempty"`
	// Beyond are the units in progress that the declared parallelism does not cover (over).
	Beyond []string `json:"beyond,omitempty"`
	// Go are the units that can go on (go), those of the rack of the last one done first.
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
	var pend []UnitDef
	last := ""
	for _, u := range a.Units {
		switch u.State {
		case store.UnitPending:
			pend = append(pend, def[u.Unit])
		case store.UnitChecked, store.UnitWorse, store.UnitMarked:
			if def[u.Unit].Rack != "" {
				last = def[u.Unit].Rack
			}
		}
	}
	if len(pend) == 0 {
		return Advice{Kind: AdviceDone}
	}
	adv := Advice{Kind: AdviceBlocked}
	for _, d := range pend {
		adv.Candidates = append(adv.Candidates, candidate(a.In, d))
		if c := adv.Candidates[len(adv.Candidates)-1]; c.Safe {
			adv.Go = append(adv.Go, d.ID)
		}
	}
	// The rack of the last unit done goes first.
	if last != "" {
		slices.SortStableFunc(adv.Go, func(x, y string) int { return rackFirst(def[x].Rack, last) - rackFirst(def[y].Rack, last) })
	}
	if len(adv.Go) > 0 {
		adv.Kind = AdviceGo
	}
	return adv
}

func rackFirst(rack, last string) int {
	if rack == last {
		return 0
	}
	return 1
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
// factor counted apart (they go under their minimum with any replica lost, a state of the topic, not of the unit).
func candidate(in diag.Input, d UnitDef) Candidate {
	c := Candidate{Unit: d.ID}
	ex, ok := diag.Expose(in, d.Kind, d.ID)
	if !ok {
		return c
	}
	structural := map[string]bool{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if len(tp.Partitions) > 0 && int(max(tp.MinISR, 1)) >= len(tp.Partitions[0].Replicas) {
			structural[tp.Name] = true
		}
	}
	c.Offline, c.UnderMinISR = ex.Offline, ex.UnderMinISR
	for _, t := range ex.Topics {
		if structural[t.Name] {
			c.Structural += t.UnderMinISR
		}
	}
	c.Safe = c.Offline == 0 && c.UnderMinISR-c.Structural == 0
	return c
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
