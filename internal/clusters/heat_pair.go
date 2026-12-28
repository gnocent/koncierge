package clusters

import (
	"context"
	"slices"

	"koncierge/internal/collector"
)

// agesEnd is the last second whose slices of ages by topic are read for a view at the date to (seconds): a slice holds the worst age
// seen in its five minutes, so that at a date that is past the one in progress would say an age taken after it, and move (frozenEnd).
func (h *handlers) agesEnd(to int64, past bool) int64 {
	return frozenEnd(to, int64(collector.StepAgg), past, h.reg.clk.Now()) - 1
}

// completeBehind gives the ages that even the end of the log read back cannot date (open: the log had passed the position
// before the first point kept, 72 h) the age the collector keeps by topic over 15 days (group_pair_behind), the source of the
// list. That age is the greatest of the topic's partitions, so it replaces the age of the worst of the open ones, column by
// column, and the age of the group at the date of the view (age); what it cannot date stays a lower bound. ranked must hold
// all the partitions that are read, dated by deepenBehind: the worst of a topic is looked for among them. to is the last second
// whose slices are read (agesEnd).
func (h *handlers) completeBehind(ctx context.Context, c *Cluster, group string, ranked []heatRanked, first, to, colStep int64, cols int) error {
	byTopic := map[string][]int{}
	for i := range ranked {
		if p := &ranked[i]; p.open {
			byTopic[p.topic] = append(byTopic[p.topic], i)
		}
	}
	if len(byTopic) == 0 {
		return nil
	}
	topics := make([]string, 0, len(byTopic))
	keys := make([]string, 0, len(byTopic))
	for topic := range byTopic {
		topics = append(topics, topic)
	}
	slices.Sort(topics)
	for _, topic := range topics {
		keys = append(keys, group+"|"+topic)
	}
	slice := int64(collector.StepAgg)
	got, err := c.coll.SeriesOf(ctx, collector.KindGroupPairBehind, keys, collector.StepAgg, first-slice, to+1)
	if err != nil {
		return err
	}
	for n, topic := range topics {
		points := got[keys[n]].Points(first-slice, to+1)
		idx := byTopic[topic]
		for j := range cols {
			from := first + int64(j)*colStep
			var age, worst int64 = noCell, noCell
			at := -1
			for _, pt := range points {
				if pt.T >= from && pt.T < from+colStep {
					age = max(age, pt.V)
				}
			}
			for _, i := range idx {
				if v := ranked[i].behind[j]; v > worst {
					worst, at = v, i
				}
			}
			if at >= 0 && age >= worst {
				p := &ranked[at]
				if p.openAt == nil { // from here on the ages say, one by one, which of them are a bound
					p.openAt = make([]bool, len(p.behind))
					for k, v := range p.behind {
						p.openAt[k] = v > 0
					}
				}
				p.behind[j], p.openAt[j] = age, false
			}
		}
		// The age at the date of the view: the last slice kept up to it.
		var last int64 = noCell
		for _, pt := range points {
			if pt.T <= to {
				last = pt.V
			}
		}
		worst, at := noCell, -1
		for _, i := range idx {
			if ranked[i].age > worst {
				worst, at = ranked[i].age, i
			}
		}
		if at >= 0 && last >= worst {
			ranked[at].age = last
			for _, i := range idx {
				ranked[i].settled = true
			}
		}
		for _, i := range idx {
			if p := &ranked[i]; p.openAt != nil {
				p.open = slices.Contains(p.openAt, true)
			}
		}
	}
	return nil
}
