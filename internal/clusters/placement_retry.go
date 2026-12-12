package clusters

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// retryRate is the throttle of the job that a retry runs again: the default of the retry, when the request gives none.
func (c *Cluster) retryRate(ctx context.Context, id int64) int64 {
	job, _, err := c.moves.Failed(ctx, id)
	if err != nil {
		return 0
	}
	return job.Rate
}

// planRetry runs again the partitions that a finished job left in failure: those still where the job found them go
// to where it wanted them, as an undo goes back (a partition moved since, a rule broken or a broker lost are left and
// counted); those already there are counted. The new job is an ordinary one, and its chain keeps the origin of the first.
func planRetry(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody, p *prepared) (func(placement.Cluster) ([]placement.Move, []placement.Refusal), error) {
	job, items, err := c.moves.Failed(ctx, b.Job)
	if errors.Is(err, store.ErrNotFound) {
		return nil, api.NotFound("unknown job")
	}
	if err != nil {
		return nil, err
	}
	if job.Active() {
		return nil, api.BadRequest("job " + strconv.FormatInt(job.ID, 10) + " is still running: retry what it failed once it has ended")
	}
	origin, err := c.moves.Origin(ctx, job)
	if err != nil {
		return nil, err
	}
	if origin == actLeaders {
		return nil, api.BadRequest("the elections of leaders cannot be run again as a move of copies")
	}
	p.plan.Target = "job:" + strconv.FormatInt(b.Job, 10)
	p.undone = &job
	if c.destructiveOrigin(ctx, job) {
		p.plan.Destructive, p.plan.Confirm = true, strconv.FormatInt(b.Job, 10)
	}
	at := map[source.PartitionRef][]int32{}
	for i := range topo.Topics {
		for _, x := range topo.Topics[i].Partitions {
			at[source.PartitionRef{Topic: topo.Topics[i].Name, Partition: x.ID}] = x.Replicas
		}
	}
	// The move is read backward for the undo: what the job wanted is where it goes, where it found the partition is where it stands.
	var again []placement.Move
	already := 0
	for _, it := range items {
		if now, ok := at[source.PartitionRef{Topic: it.Topic, Partition: it.Partition}]; ok && slices.Equal(now, it.After) {
			already++
			continue
		}
		again = append(again, placement.Move{Topic: it.Topic, Partition: it.Partition, From: it.After, To: it.Before})
	}
	if len(items) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "nothing_to_retry"})
	}
	if already > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "retry_already", Detail: strconv.Itoa(already)})
	}
	return func(pc placement.Cluster) ([]placement.Move, []placement.Refusal) {
		back, skipped := placement.Undo(pc, again)
		for _, s := range []struct {
			code string
			n    int
		}{{"retry_changed", skipped.Changed}, {"retry_breaks_rule", skipped.Rule}, {"retry_broker_lost", skipped.Lost}} {
			if s.n > 0 {
				p.plan.Warnings = append(p.plan.Warnings, note{Code: s.code, Detail: strconv.Itoa(s.n)})
			}
		}
		return back, nil
	}, nil
}
