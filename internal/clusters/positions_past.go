package clusters

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// pastSpeedWindow is the span, in seconds, before the date of a view over which the speeds of its partitions are averaged.
const pastSpeedWindow = 3 * speedWindow

// withPastReads completes the positions of a group in a view at a date with what the stored series say: what it reads and
// what is produced (means over pastSpeedWindow), the age of the oldest message not read (computed as by the lag grid) and
// the messages lost. What is not measured stays absent, as do the partitions past heatMaxRead, the most late read first.
// The summary takes what the positions add up to. It returns the speed written to each partition, for the balance of the
// members (those assigned without a position are read too).
func (h *handlers) withPastReads(ctx context.Context, c *Cluster, v *view, g *source.Group, positions []positionOut, summary *groupOut) (func(string, int32) (float64, bool), error) {
	if g.Type == "share" { // no commit: nothing to read
		return v.partitionRate(), nil
	}
	lag := func(i int) int64 {
		if l := positions[i].Lag; l != nil {
			return *l
		}
		return -1
	}
	order := make([]int, len(positions))
	held := map[source.PartitionRef]bool{}
	for i := range positions {
		order[i], positions[i].past = i, true
		held[source.PartitionRef{Topic: positions[i].Topic, Partition: positions[i].Partition}] = true
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(lag(b), lag(a)) })
	read := order[:min(len(order), heatMaxRead)]
	if len(read) < len(positions) {
		n := len(read)
		summary.PositionsRead = &n
	}

	// The partitions to read: those of the positions, then those assigned without one.
	var refs []source.PartitionRef
	for _, i := range read {
		refs = append(refs, source.PartitionRef{Topic: positions[i].Topic, Partition: positions[i].Partition})
	}
	assigned := map[source.PartitionRef]bool{}
	for _, m := range g.Members {
		for topic, ids := range m.Assigned {
			for _, id := range ids {
				if ref := (source.PartitionRef{Topic: topic, Partition: id}); !held[ref] {
					assigned[ref] = true
				}
			}
		}
	}
	others := slices.SortedFunc(maps.Keys(assigned), func(a, b source.PartitionRef) int {
		return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	refs = append(refs, others[:min(len(others), heatMaxRead-len(read))]...)
	endKeys, commitKeys := make([]string, len(refs)), make([]string, len(refs))
	for i, p := range refs {
		endKeys[i], commitKeys[i] = source.PartitionKey(p.Topic, p.Partition), source.CommitKey(g.Name, p.Topic, p.Partition)
	}

	to, step := v.At/1000, collector.StepCoarse
	q := lagByQuery{first: to - pastSpeedWindow, to: to, end: frozenEnd(to, int64(step), true, h.reg.clk.Now()), past: true, colStep: pastSpeedWindow + 1, cols: 1}
	got, err := seriesByKind(ctx, c, []string{collector.KindEnd, collector.KindCommit}, [][]string{endKeys, commitKeys[:len(read)]}, step, q.first, q.to)
	if err != nil {
		return nil, err
	}
	ends, commits := got[0], got[1]
	parts := make([]heatRanked, len(refs))
	produced := make(map[string]float64, len(refs))
	for i, p := range refs {
		var commit series.Block
		if i < len(read) {
			commit = commits[commitKeys[i]]
		}
		parts[i] = lagPartition(p.Topic, p.Partition, ends[endKeys[i]], commit, q)
		if r := parts[i].produced[0]; r != nil {
			produced[endKeys[i]] = *r
		}
	}
	if err := cmp.Or(h.deepenBehind(ctx, c, g.Name, parts[:len(read)], ends, commits, step, q.first, q.end, q.colStep, q.cols), h.completeBehind(ctx, c, g.Name, parts[:len(read)], q.first, h.agesEnd(q.to, q.past), q.colStep, q.cols)); err != nil {
		return nil, err
	}
	starts := map[string]map[int32]int64{}
	for key, start := range h.pastValues(ctx, c, collector.KindStart, endKeys[:len(read)], v.At) {
		if topic, p, ok := splitKey(key); ok {
			if starts[topic] == nil {
				starts[topic] = map[int32]int64{}
			}
			starts[topic][p] = start
		}
	}
	for j, i := range read {
		po, p := &positions[i], &parts[j]
		po.Rate = p.read[0]
		if p.age != noCell {
			age := p.age * 1000
			po.Behind, po.BehindOpen = &age, p.open && !p.settled
			b := summary.Behind
			if b == nil {
				// The partitions not read may have waited longer.
				b = &diag.Behind{Open: len(read) < len(positions)}
				summary.Behind = b
			}
			b.Lo, b.Hi, b.Est = max(b.Lo, age), max(b.Hi, age), max(b.Est, age)
			b.Open = b.Open || (p.open && !p.settled)
		}
	}
	withLost(positions, starts)

	var total, lost int64
	lagKnown, lostKnown := false, true
	for _, po := range positions {
		if po.Lag != nil {
			total, lagKnown = total+*po.Lag, true
		}
		if po.Lost != nil {
			lost += *po.Lost
		} else {
			lostKnown = false
		}
	}
	if lagKnown {
		summary.Lag = &total
		if lostKnown {
			summary.Lost = &lost
		}
	}
	return func(topic string, p int32) (float64, bool) {
		r, ok := produced[source.PartitionKey(topic, p)]
		return r, ok
	}, nil
}
