package clusters

import (
	"context"
	"sort"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
)

// matrixSide is the most groups, and the most topics, a matrix draws.
const matrixSide = 12

// matrixData answers a block of the form matrix: the groups of the selection by the topics they read, a pair carrying the
// lag of the group on the topic and whether it lost messages there. Before the first reading of the positions the answer is
// empty (the state of the cluster says the collection is waiting), which is not "no group".
func (h *handlers) matrixData(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Matrix = &matrixData{Groups: []matrixGroup{}, Topics: []string{}, Pairs: []matrixPair{}}
	if c.coll == nil || b.Object != dashboard.ObjGroup {
		return out, nil
	}
	topo := c.coll.Latest().Topology
	lags := c.coll.Live().Lags
	if topo == nil || lags == nil {
		return out, nil
	}
	names, gone, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	names, more, err := h.capNames(ctx, c, b, names)
	if err != nil {
		return out, err
	}
	states := map[string]string{}
	var kept []string
	for _, n := range names {
		if g := topo.Group(n); g != nil && !gone[n] {
			states[n] = g.State
			kept = append(kept, n)
		}
	}
	m := matrixShape(kept, states, lags)
	m.MoreGroups += more
	if b.Measure == groupTopicDelay {
		dm, ok := dashboard.MeasureByName(b.Measure)
		if !ok {
			return out, api.BadRequest("unknown measure " + b.Measure)
		}
		keys := make([]string, 0, len(m.Pairs))
		for _, p := range m.Pairs {
			keys = append(keys, m.Groups[p.G].Name+"|"+m.Topics[p.T])
		}
		vals, err := h.latestOf(ctx, c, dm, keys)
		if err != nil {
			return out, err
		}
		matrixDelays(m, vals, b.Measure)
	}
	out.Matrix = m
	return out, nil
}

// matrixDelays sets the measure of the matrix and the delay of each pair from the last value of its group|topic series
// (seconds); a pair with no value keeps no delay.
func matrixDelays(m *matrixData, vals map[string]float64, measure string) {
	m.Measure = measure
	for i, p := range m.Pairs {
		if v, ok := vals[m.Groups[p.G].Name+"|"+m.Topics[p.T]]; ok {
			m.Pairs[i].Delay = &v
		}
	}
}

// matrixShape builds the matrix of the groups `names` from their positions. A pair whose lag was not read (Unreadable) is
// not drawn. Groups and topics are ranked by total lag, the highest first, then by name; at most matrixSide of each are
// kept and the rest is counted. A group with no position stays, as a row without bubble. The pairs are sorted by (g, t).
func matrixShape(names []string, states map[string]string, lags []diag.GroupLag) *matrixData {
	in := map[string]bool{}
	for _, n := range names {
		in[n] = true
	}
	type key struct{ g, t string }
	pairs := map[key]diag.GroupLag{}
	gTotal := map[string]int64{}
	tTotal := map[string]int64{}
	for _, l := range lags {
		if !in[l.Group] || l.Unreadable != "" {
			continue
		}
		pairs[key{l.Group, l.Topic}] = l
		gTotal[l.Group] += l.Lag
		tTotal[l.Topic] += l.Lag
	}
	groups := rankByTotal(names, gTotal)
	topics := make([]string, 0, len(tTotal))
	for t := range tTotal {
		topics = append(topics, t)
	}
	topics = rankByTotal(topics, tTotal)
	out := &matrixData{Groups: []matrixGroup{}, Topics: []string{}, Pairs: []matrixPair{}}
	if len(groups) > matrixSide {
		out.MoreGroups = len(groups) - matrixSide
		groups = groups[:matrixSide]
	}
	if len(topics) > matrixSide {
		out.MoreTopics = len(topics) - matrixSide
		topics = topics[:matrixSide]
	}
	out.Topics = topics
	for _, g := range groups {
		out.Groups = append(out.Groups, matrixGroup{Name: g, State: states[g]})
	}
	for gi, g := range groups {
		for ti, t := range topics {
			if l, ok := pairs[key{g, t}]; ok {
				out.Pairs = append(out.Pairs, matrixPair{G: gi, T: ti, Lag: l.Lag, Lost: l.Lost})
			}
		}
	}
	return out
}

// rankByTotal returns the names by total decreasing, then by name.
func rankByTotal(names []string, total map[string]int64) []string {
	out := append([]string(nil), names...)
	sort.Slice(out, func(i, j int) bool {
		if total[out[i]] != total[out[j]] {
			return total[out[i]] > total[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}
