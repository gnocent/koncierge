package clusters

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// JobReader is what the tie of the changes to the jobs reads of the store.
type JobReader interface {
	MoveJobsNear(ctx context.Context, cluster string, from, to int64) ([]store.MoveJob, error)
	MovedIn(ctx context.Context, job int64, refs []source.PartitionRef) (map[source.PartitionRef]bool, error)
}

// refOfSubject reads the partition that a change of replicas names (`topic/partition`).
func refOfSubject(subject string) (source.PartitionRef, bool) {
	i := strings.LastIndex(subject, "/")
	n, err := strconv.Atoi(subject[i+1:])
	if i <= 0 || err != nil {
		return source.PartitionRef{}, false
	}
	return source.PartitionRef{Topic: subject[:i], Partition: int32(n)}, true
}

// JobSpansNear gives the periods during which a job of Koncierge worked on the cluster at some moment of [from, to] (ms), as spans
// that diag.MatchJobs reads, with the jobs by id: the partitions of a span are those among refs that the job sent to Kafka (one
// query for the jobs, one for the partitions each of them sent, whatever the number of refs). A function of this shape, injected,
// is how F2 gives the matching its declared operations in the same list.
func JobSpansNear(ctx context.Context, src JobReader, cluster string, from, to int64, refs []source.PartitionRef) ([]diag.JobSpan, map[int64]store.MoveJob, error) {
	jobs, err := src.MoveJobsNear(ctx, cluster, from, to)
	if err != nil {
		return nil, nil, err
	}
	var spans []diag.JobSpan
	byID := map[int64]store.MoveJob{}
	for _, job := range jobs {
		sent, err := src.MovedIn(ctx, job.ID, refs)
		if err != nil {
			return nil, nil, err
		}
		byID[job.ID] = job
		spans = append(spans, diag.JobSpan{ID: job.ID, Cluster: cluster, From: job.Created, To: job.Ended, Parts: func(r source.PartitionRef) bool { return sent[r] }})
	}
	return spans, byID, nil
}

// MatchMoveJobs ties the changes of replicas of a page to the job of Koncierge that moved the partition: the partition is one that
// the job sent, and the life of the job, widened by gestureLead before and by a capture interval and gestureSlack after, overlaps the
// interval of the change. The changes whose windows are close are read together: for each group, one query for the jobs alive
// then of the cluster, and one for the partitions each of them sent (the primary key of the job), so that a page of changes of one
// job reads twice. A correlation, not a proof: the page says so, with the link to the job. A change that no job explains is absent.
func MatchMoveJobs(ctx context.Context, src JobReader, changes []Change, interval func(cluster string) time.Duration) (map[string]store.MoveJob, error) {
	type pending struct {
		diag.PartitionChange
		lo, hi int64 // the window in which a job may be alive for it
	}
	by := map[string][]pending{}
	for _, c := range changes {
		ref, ok := refOfSubject(c.Subject)
		if c.Type != store.EvReplicasChanged || !ok {
			continue
		}
		from := c.TsLo
		if from <= 0 || from > c.TsHi {
			from = c.TsHi
		}
		slack := interval(c.Cluster) + gestureSlack
		by[c.Cluster] = append(by[c.Cluster], pending{
			PartitionChange: diag.PartitionChange{Key: c.ID, Cluster: c.Cluster, Ref: ref, TsLo: c.TsLo, TsHi: c.TsHi},
			lo:              from - slack.Milliseconds(), hi: c.TsHi + gestureLead.Milliseconds(),
		})
	}
	out := map[string]store.MoveJob{}
	for cluster, todo := range by {
		slices.SortFunc(todo, func(a, b pending) int { return cmp.Compare(a.lo, b.lo) })
		for i := 0; i < len(todo); {
			j, hi := i+1, todo[i].hi
			for j < len(todo) && todo[j].lo <= hi {
				hi = max(hi, todo[j].hi)
				j++
			}
			group := todo[i:j]
			i = j
			refs := make([]source.PartitionRef, len(group))
			for k, p := range group {
				refs[k] = p.Ref
			}
			spans, byID, err := JobSpansNear(ctx, src, cluster, group[0].lo, hi, refs)
			if err != nil {
				return out, err
			}
			changesOf := make([]diag.PartitionChange, len(group))
			for k, p := range group {
				changesOf[k] = p.PartitionChange
			}
			for key, id := range diag.MatchJobs(changesOf, spans, gestureLead, func(c string) time.Duration { return interval(c) + gestureSlack }) {
				out[key] = byID[id]
			}
		}
	}
	return out, nil
}
