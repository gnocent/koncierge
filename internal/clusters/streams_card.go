package clusters

import "koncierge/internal/streams"

// streamBackView is the range of the return of an instance, as the page of the application says it (figure 3a).
type streamBackView struct {
	LoMs int64 `json:"lo_ms"`
	HiMs int64 `json:"hi_ms"`
}

// streamCardBackOf is the range of the return of an instance that the last pass gives a card (null when no estimate is known).
func streamCardBackOf(rep *streamsReport, app *streams.Application) *streamBackView {
	r := rep.Apps[app.Name]
	if r == nil {
		return nil
	}
	var back *streamBackView
	for _, e := range r.Estimates {
		if !e.Known {
			continue
		}
		if back == nil {
			back = &streamBackView{LoMs: e.MinMs, HiMs: e.MaxMs}
			continue
		}
		back.LoMs, back.HiMs = min(back.LoMs, e.MinMs), max(back.HiMs, e.MaxMs)
	}
	return back
}

// streamsCopiesOf gives the smallest and the largest replication factor of the changelogs of the stores of an
// application that the topology of the pass knows (0, 0 when none).
func streamsCopiesOf(app *streams.Application, facts streamsFacts) (lo, hi int) {
	for _, s := range app.Stores {
		n := facts.Topics[s.Changelog].Replicas
		if n <= 0 {
			continue
		}
		if lo == 0 || n < lo {
			lo = n
		}
		hi = max(hi, n)
	}
	return lo, hi
}

// streamsStoreCopiesOf gives the replication factor of the changelog of each store, one not known left out.
func streamsStoreCopiesOf(app *streams.Application, facts streamsFacts) map[string]int {
	out := map[string]int{}
	for _, s := range app.Stores {
		if n := facts.Topics[s.Changelog].Replicas; n > 0 {
			out[s.Changelog] = n
		}
	}
	return out
}

// streamStepStore is a store of a step: Bytes and Copies are null when not known.
type streamStepStore struct {
	Name   string `json:"name"`
	Bytes  *int64 `json:"bytes"`
	Copies *int   `json:"copies"`
	Approx bool   `json:"approx"`
}

// streamStep is a sub-topology as the list draws it.
type streamStep struct {
	Index      int    `json:"index"`
	Partitions int    `json:"partitions"`
	Reads      string `json:"reads"`
	Lag        int64  `json:"lag"`
	LagKnown   bool   `json:"lag_known"`
	// BehindMs is the largest age of the topics the step reads: 0 when up to date, nil when nothing
	// dates it, neither a known reading up to date nor a message waiting.
	BehindMs *int64            `json:"behind_ms"`
	Stores   []streamStepStore `json:"stores"`
}

// streamCardStepsOf gives the steps of an application: the first reads the sources, and its lag is their sum, unknown
// when one of them is; each other reads its repartition. rep is nil at a date and before the first pass: no size then.
func streamCardStepsOf(rep *streamsReport, app *streams.Application) []streamStep {
	var r *streamsAppReport
	if rep != nil {
		r = rep.Apps[app.Name]
	}
	stores := map[string]streamStepStore{}
	for _, s := range app.Stores {
		v := streamStepStore{Name: s.Name, Approx: s.Approx}
		if r != nil {
			if n, ok := r.StoreCopies[s.Changelog]; ok {
				v.Copies = &n
			}
			if r.State != nil {
				for _, st := range r.State.Stores {
					if st.Changelog == s.Changelog && st.Complete {
						v.Bytes = &st.Bytes
					}
				}
			}
		}
		stores[s.Name] = v
	}
	out := make([]streamStep, len(app.Subtopologies))
	for i, sub := range app.Subtopologies {
		step := streamStep{Index: sub.Index, Partitions: sub.Partitions, Reads: sub.Reads, Stores: []streamStepStore{}}
		topics, known, undated := 0, true, false
		add := func(lag int64, lagKnown bool, behind *int64) {
			topics++
			step.Lag += lag
			known = known && lagKnown
			// A topic that waits, or whose wait is not known, without an age: the age of another is not the step's.
			undated = undated || ((!lagKnown || lag > 0) && behind == nil)
			if behind != nil && (step.BehindMs == nil || *behind > *step.BehindMs) {
				step.BehindMs = behind
			}
		}
		if sub.Reads != "" {
			for _, rp := range app.Repartitions {
				if rp.Topic == sub.Reads {
					add(rp.Lag, rp.LagKnown, rp.BehindMs)
				}
			}
		} else if i == 0 {
			for _, s := range app.Sources {
				add(s.Lag, s.LagKnown, s.BehindMs)
			}
		}
		if undated && step.BehindMs != nil && *step.BehindMs < 60_000 {
			step.BehindMs = nil // from a minute the age stays: it is a minimum that is true
		}
		if step.LagKnown = known && topics > 0; !step.LagKnown {
			step.Lag = 0 // an age found on another topic stays: the step is at least that late
		} else if step.Lag == 0 {
			step.BehindMs = new(int64)
		}
		for _, name := range sub.Stores {
			step.Stores = append(step.Stores, stores[name])
		}
		out[i] = step
	}
	return out
}

// streamCardRisingOf says whether the lag of the application rises, as the pass judged it for each sub-topology
// (streamsSubLag.Rising): null when it did not judge every one (no curve, a curve not read now), never false by default.
func streamCardRisingOf(rep *streamsReport, app *streams.Application) *bool {
	r := rep.Apps[app.Name]
	if r == nil || len(r.Lags) == 0 {
		return nil
	}
	rising := false
	for _, l := range r.Lags {
		if !l.Known || !l.NowKnown {
			return nil
		}
		rising = rising || l.Rising
	}
	return &rising
}
