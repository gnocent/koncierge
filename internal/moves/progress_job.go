package moves

import (
	"context"
	"slices"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Progress is how far the copy of a job has got, as the last capture and the readings of the job say it: nothing is asked of the
// cluster. The figures are dated (CaptureAt, SizesAt): a cluster that stops answering shows the last it said.
type Progress struct {
	// Copied is what was copied (the done partitions and the replicas being copied, each bounded by its partition), ToCopy what
	// the job has to copy in all, the partitions that failed or were cancelled left out. Both are bytes.
	Copied int64 `json:"copied"`
	ToCopy int64 `json:"to_copy"`
	// BytesKnown says that sizes of replicas were read: when they were not, Copied counts only the partitions that are done.
	BytesKnown bool `json:"bytes_known"`
	// CopiedAtLeast says that a partition in progress is not read: Copied is then a minimum.
	CopiedAtLeast bool `json:"copied_at_least,omitempty"`
	// CaptureAt and SizesAt date the capture that the partitions in progress come from and the reading of its sizes (ms; 0: none).
	CaptureAt int64 `json:"capture_at,omitempty"`
	SizesAt   int64 `json:"sizes_at,omitempty"`
	// Throttle is the limit of each broker, bytes per second.
	Throttle int64 `json:"throttle"`
	// ETA is the estimate of the end, for a job that has not ended.
	ETA *ETA `json:"eta,omitempty"`
}

// Progress works out the progress of a job from the last capture. byPartition gives what each partition in progress has copied;
// samples are the readings of the job, by date, from the hour before the last one that found it running: what an estimate reads.
func (r *Runner) Progress(ctx context.Context, job store.MoveJob) (p Progress, byPartition map[source.PartitionRef]int64, samples []store.MoveSample, err error) {
	moving, err := r.st.MoveItems(ctx, job.ID, store.ItemMoving, 1<<30, 0)
	if err != nil {
		return p, nil, nil, err
	}
	var sizes []source.ReplicaSize
	var every time.Duration
	var muted []int32
	if t := r.latest(); t != nil {
		sizes, p.CaptureAt, p.SizesAt = t.ReplicaSizes, t.At, t.LogDirsAt
		every = time.Duration(t.LogDirsEvery) * time.Millisecond
		muted = mutedReceivers(moving, silentOf(t, Receivers(moving)))
	}
	p.Copied, byPartition, p.BytesKnown = Copied(job.Bytes[store.ItemDone], moving, sizes)
	p.CopiedAtLeast = p.BytesKnown && len(byPartition) < len(moving)
	p.ToCopy = job.Bytes[store.ItemDone] + job.Bytes[store.ItemMoving] + job.Bytes[store.ItemPending]
	p.Throttle = job.Rate
	var rows []store.MoveBrokerSample
	if samples, rows, err = r.st.MoveSamplesSince(ctx, job.ID, etaHistory); err != nil {
		return p, nil, nil, err
	}
	if job.Active() {
		eta := Estimate(ETAInput{Samples: samples, LeftBytes: max(0, p.ToCopy-p.Copied),
			LeftParts: job.Counts[store.ItemPending] + job.Counts[store.ItemMoving], Paused: job.State == store.MovePaused,
			BytesKnown: p.BytesKnown, SizesEvery: every, Muted: muted, PerBroker: job.PerBroker, Now: r.clk.Now()})
		if eta.State == ETAStalled && len(boundReceivers(moving, sizes)) > 0 {
			// A replica past its planned size is still copied, and its count no longer moves.
			eta.State = ETAMeasuring
		}
		if eta.EndMs > 0 {
			// What is left of the receivers is that of their partitions still to do: the others change nothing.
			pending, err := r.st.MoveItems(ctx, job.ID, store.ItemPending, 1<<30, 0)
			if err != nil {
				return p, nil, nil, err
			}
			eta.upTo(ReceiversOf(ReceiversInput{Job: job, Items: append(pending, moving...), Topo: r.latest(),
				Samples: samples, Rows: rows, Now: r.clk.Now()}))
		}
		p.ETA = &eta
	}
	return p, byPartition, samples, nil
}

// silent says that the collection has nothing new of the sizes of a broker: set aside, or, when directories are read at
// all, none of its own was.
func silent(t *source.Topology, id int32) bool {
	return slices.Contains(t.LogDirsKept, id) ||
		len(t.LogDirs) > 0 && !slices.ContainsFunc(t.LogDirs, func(d source.LogDir) bool { return d.Broker == id && d.Err == "" && !d.Offline })
}

func silentOf(t *source.Topology, ids []int32) []int32 {
	return slices.DeleteFunc(slices.Clone(ids), func(id int32) bool { return !silent(t, id) })
}

// boundReceivers says which brokers receive a replica that has reached the size its partition had in the plan. One pass over
// the sizes, whatever the number of partitions in progress.
func boundReceivers(moving []store.MoveItem, sizes []source.ReplicaSize) map[int32]bool {
	planned := map[source.PartitionRef][]store.MoveItem{}
	for _, it := range moving {
		if n := int64(len(arriving(it))); n > 0 && it.Bytes/n > 0 {
			planned[refOf(it)] = append(planned[refOf(it)], it)
		}
	}
	out := map[int32]bool{}
	for _, s := range sizes {
		for _, it := range planned[source.PartitionRef{Topic: s.Topic, Partition: s.Partition}] {
			if ids := arriving(it); slices.Contains(ids, s.Broker) && s.Size >= it.Bytes/int64(len(ids)) {
				out[s.Broker] = true
			}
		}
	}
	return out
}

// mutedReceivers lists, sorted, the receivers of the partitions in progress whose sizes the collection keeps from before a silence.
func mutedReceivers(moving []store.MoveItem, kept []int32) []int32 {
	var out []int32
	for _, id := range Receivers(moving) {
		if slices.Contains(kept, id) {
			out = append(out, id)
		}
	}
	return out
}

// HeldShare is the part of the throttle that the last comparable job of the cluster held (see store.LastHeldShare): of the same
// kind, and of partitions of a size close to avgBytes, that of the plan. The base of the high bound of the estimate of a plan.
// false when no job says.
func (r *Runner) HeldShare(ctx context.Context, kind string, avgBytes int64) (float64, bool, error) {
	return r.st.LastHeldShare(ctx, r.cluster, kind, avgBytes)
}

// Store is the store that the jobs are kept in: what says how a job ended (its audit line, the jobs after it) is read there.
func (r *Runner) Store() *store.Store { return r.st }
