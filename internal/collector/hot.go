package collector

import (
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// hotOf finds where the lag of a group is: the partition that holds the most of it, out of every
// partition of which a commit and an end are known (end minus commit, 0 when the commit is past the
// end: the lag of a partition up to date counts, as it does for the diagnosis of the assistant). The
// first partition by topic then number wins a tie, so that the answer does not follow the order of
// the maps. The verdict decides whether it is hot (diag.Hot.Applies).
func hotOf(group string, off *source.OffsetsSample) diag.Hot {
	var h diag.Hot
	if off == nil {
		return h
	}
	for topic, parts := range off.Commits[group] {
		for p, commit := range parts {
			end, ok := off.End[topic][p]
			if !ok {
				continue
			}
			lag := max(end-commit, 0)
			h.Counted++
			h.Total += lag
			if h.Counted == 1 || lag > h.Lag || (lag == h.Lag && (topic < h.Topic || (topic == h.Topic && p < h.Partition))) {
				h.Topic, h.Partition, h.Lag = topic, p, lag
			}
		}
	}
	return h
}
