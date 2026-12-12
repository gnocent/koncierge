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
	// CaptureAt and SizesAt date the capture that the partitions in progress come from and the reading of its sizes (ms; 0: none).
	CaptureAt int64 `json:"capture_at,omitempty"`
	SizesAt   int64 `json:"sizes_at,omitempty"`
	// Throttle is the limit of each broker, bytes per second.
	Throttle int64 `json:"throttle"`
	// ETA is the estimate of the end, for a job that has not ended.
	ETA *ETA `json:"eta,omitempty"`
}

// Progress works out the progress of a job from the last capture. byPartition gives what each partition in progress has copied;
// samples are the readings of the job, by date.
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
		muted = mutedReceivers(moving, t.LogDirsKept)
	}
	p.Copied, byPartition, p.BytesKnown = Copied(job.Bytes[store.ItemDone], moving, sizes)
	p.ToCopy = job.Bytes[store.ItemDone] + job.Bytes[store.ItemMoving] + job.Bytes[store.ItemPending]
	p.Throttle = job.Rate
	if samples, err = r.st.MoveSamples(ctx, job.ID, 0); err != nil {
		return p, nil, nil, err
	}
	if job.Active() {
		eta := Estimate(ETAInput{Samples: samples, LeftBytes: max(0, p.ToCopy-p.Copied),
			LeftParts: job.Counts[store.ItemPending] + job.Counts[store.ItemMoving], Paused: job.State == store.MovePaused,
			BytesKnown: p.BytesKnown, SizesEvery: every, Muted: muted, PerBroker: job.PerBroker, Now: r.clk.Now()})
		p.ETA = &eta
	}
	return p, byPartition, samples, nil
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
