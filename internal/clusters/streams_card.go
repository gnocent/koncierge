package clusters

import "koncierge/internal/streams"

// streamBackView is the range of the return of an instance, as the page of the application says it (figure 3a).
type streamBackView struct {
	LoMs int64 `json:"lo_ms"`
	HiMs int64 `json:"hi_ms"`
}

// streamCardExtraOf is what the last pass adds to a card: the lag of the application over the last hour at the grain collected
// (the sum of its sub-topologies at the dates where all of them are known; null under two points) and the range of the return of an instance
// (null when no estimate is known). Both come from the pass, never from the request.
func streamCardExtraOf(rep *streamsReport, app *streams.Application) ([]int64, *streamBackView) {
	r := rep.Apps[app.Name]
	if r == nil {
		return nil, nil
	}
	hour := r.LagHour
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
	if len(hour) < 2 {
		hour = nil
	}
	return hour, back
}

// streamsCardStores is the most stores a card carries.
const streamsCardStores = 12

// streamCardStore is the size of a store as the card draws its barrel: Bytes is null when a size is missing.
type streamCardStore struct {
	Bytes *int64 `json:"bytes"`
}

// streamCardStoresOf gives the sizes of the stores the pass already knows (null when the pass has not said), in the
// order of the stores of the application, at most streamsCardStores. It reads the report, never the cluster.
func streamCardStoresOf(rep *streamsReport, app *streams.Application) []streamCardStore {
	r := rep.Apps[app.Name]
	if r == nil || r.State == nil {
		return nil
	}
	out := []streamCardStore{}
	for _, s := range r.State.Stores {
		if len(out) == streamsCardStores {
			break
		}
		var b *int64
		if s.Complete {
			v := s.Bytes
			b = &v
		}
		out = append(out, streamCardStore{Bytes: b})
	}
	return out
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
