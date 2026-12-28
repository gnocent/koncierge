package clusters

import (
	"cmp"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// distLate is a partition that a consumer group reads late: the one whose oldest message not read has waited the longest.
type distLate struct {
	Partition int32  `json:"partition"`
	Group     string `json:"group"`
	Lag       int64  `json:"lag"`
	BehindMs  int64  `json:"behind_ms"`
	// Level is warn from diag.DelayWarn, bad from diag.DelayBad.
	Level string `json:"level"`
	// Others counts the other groups late on the partition.
	Others int `json:"others"`
}

// latePartitions names, for each partition, the group at fault among the late readers of the topic (diag.LateReaders).
// A partition whose delay is not dated, or is under diag.DelayWarn, is not listed.
func latePartitions(tp *source.Topic, groups []string, lagOf, behindOf func(group, topic string, p int32) (int64, bool)) []distLate {
	out := []distLate{}
	groups = slices.Sorted(slices.Values(groups))
	for _, p := range tp.Partitions {
		var worst distLate
		n := 0
		for _, g := range groups {
			age, ok := behindOf(g, tp.Name, p.ID)
			if !ok || age < diag.DelayWarn*1000 {
				continue
			}
			n++
			if age > worst.BehindMs {
				lag, _ := lagOf(g, tp.Name, p.ID)
				worst = distLate{Partition: p.ID, Group: g, Lag: lag, BehindMs: age, Level: diag.StateWarn}
			}
		}
		if n == 0 {
			continue
		}
		if worst.BehindMs >= diag.DelayBad*1000 {
			worst.Level = diag.StateBad
		}
		worst.Others = n - 1
		out = append(out, worst)
	}
	slices.SortFunc(out, func(a, b distLate) int { return cmp.Compare(a.Partition, b.Partition) })
	return out
}
