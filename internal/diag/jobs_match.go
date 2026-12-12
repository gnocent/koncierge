package diag

import (
	"time"

	"koncierge/internal/source"
)

// JobSpan is a period during which Koncierge worked on some partitions of a cluster: a job of moves (F1b) or, for F2, a declared
// operation.
type JobSpan struct {
	ID      int64
	Cluster string
	From    int64                          // ms, its start
	To      int64                          // ms, its end; 0 while it runs
	Parts   func(source.PartitionRef) bool // the partitions it touched; nil: every partition of the cluster
}

// PartitionChange is something the collection saw happen to one partition, dated between the last capture that read the old state
// (TsLo) and the first that read the new one (TsHi).
type PartitionChange struct {
	Key        string // returned as is
	Cluster    string
	Ref        source.PartitionRef
	TsLo, TsHi int64
}

// MatchJobs ties each change to the span that explains it: same cluster, partition touched, the span widened by lead before its
// start and by slack(cluster) after its end (or without end, while it runs) overlapping [TsLo, TsHi]; when two qualify, the one
// that started last. A correlation, not a proof. The result maps Key to the span's ID; a change without one is absent.
func MatchJobs(changes []PartitionChange, spans []JobSpan, lead time.Duration, slack func(cluster string) time.Duration) map[string]int64 {
	out := map[string]int64{}
	for _, c := range changes {
		lo, hi := c.TsLo, c.TsHi
		if lo <= 0 || lo > hi {
			lo = hi // a change dated by one capture only
		}
		var best *JobSpan
		for i := range spans {
			s := &spans[i]
			if s.Cluster != c.Cluster || (s.Parts != nil && !s.Parts(c.Ref)) {
				continue
			}
			if s.From-lead.Milliseconds() > hi || (s.To != 0 && s.To+slack(c.Cluster).Milliseconds() < lo) {
				continue
			}
			if best == nil || s.From > best.From || (s.From == best.From && s.ID > best.ID) {
				best = s
			}
		}
		if best != nil {
			out[c.Key] = best.ID
		}
	}
	return out
}
