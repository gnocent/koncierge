package clusters

import (
	"context"
	"slices"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// operationWork is a work going on beside an operation: the job of Koncierge, the reassignments started elsewhere, and the
// leaders taken off brokers and not given back.
type operationWork struct {
	Kind     string  `json:"kind"` // the action of the job; reassignment for what was started elsewhere
	Job      int64   `json:"job,omitempty"`
	External bool    `json:"external,omitempty"`
	Brokers  []int32 `json:"brokers,omitempty"`
	From     int64   `json:"from,omitempty"` // when the job was made (ms); for what was started elsewhere, when its oldest move was first seen, absent when not known
	Done     int     `json:"done,omitempty"`
	Of       int     `json:"of,omitempty"` // partitions; for elections alone, the elections
	Failed   int     `json:"failed,omitempty"`
	Percent  *int    `json:"percent,omitempty"`
	ETAState string  `json:"eta_state,omitempty"`
	EndMs    int64   `json:"end_ms,omitempty"`
	// Ready and NotReady count the leaders taken off that can be given back now and those that cannot; nothing says when.
	Ready    *int         `json:"ready,omitempty"`
	NotReady *int         `json:"not_ready,omitempty"`
	Blocked  *workBlocked `json:"blocked,omitempty"`
}

// workBlocked is what holds a job in pause. Since is its last change: the pause may be older.
type workBlocked struct {
	Since  int64      `json:"since,omitempty"`
	Reason string     `json:"reason,omitempty"`
	Detail *MovePause `json:"detail,omitempty"`
}

// sharesOf gives what a job did, out of what it has to do, and what it could not. The elections of a job that only elects are
// counted apart (Counts holds the failed ones alone).
func sharesOf(job store.MoveJob) (done, of, failed int) {
	by := job.Counts
	for state, n := range job.Counts {
		of += n
		if state == store.ItemFailed {
			of -= n
		}
	}
	if of == 0 && len(job.Elections) > 0 {
		by = job.Elections
	}
	of = 0
	for _, n := range by {
		of += n
	}
	return by[store.ItemDone], of, by[store.ItemFailed]
}

// workOf lists the works going on: the job of Koncierge first, then the reassignments started elsewhere, then the leaders
// still taken off. topo may be nil (no capture): the job alone is then known.
func (c *Cluster) workOf(ctx context.Context, topo *source.Topology) ([]operationWork, error) {
	out := []operationWork{}
	var active int64
	if c.moves != nil {
		job, err := c.moves.Active(ctx)
		if err != nil {
			return nil, err
		}
		if job != nil {
			active = job.ID
			w := operationWork{Kind: job.Kind, Job: job.ID, Brokers: job.Brokers, From: job.Created}
			w.Done, w.Of, w.Failed = sharesOf(*job)
			if w.Of > 0 {
				pc := min(100, w.Done*100/w.Of)
				w.Percent = &pc
			}
			p, _, _, err := c.moves.Progress(ctx, *job)
			if err != nil {
				return nil, err
			}
			if p.ETA != nil {
				w.ETAState, w.EndMs = p.ETA.State, p.ETA.EndMs
			}
			if job.State == store.MovePaused {
				w.Blocked = &workBlocked{Since: job.Updated, Reason: job.Reason, Detail: c.pauseOf(*job)}
			}
			out = append(out, w)
		}
	}
	if topo == nil {
		return out, nil
	}
	o, err := c.outsideRun(ctx, topo, true, true)
	if err != nil {
		return nil, err
	}
	if o.MovePartitions > 0 {
		w := operationWork{Kind: OpReassignment, External: true, Of: o.MovePartitions, From: o.SinceMs}
		if o.ETA != nil {
			w.ETAState, w.EndMs = o.ETA.State, o.ETA.EndMs
		}
		for _, t := range o.Moves {
			for _, p := range t.Parts {
				w.Brokers = append(append(w.Brokers, p.Adding...), p.Removing...)
			}
		}
		slices.Sort(w.Brokers)
		w.Brokers = slices.Compact(w.Brokers)
		out = append(out, w)
	}
	if c.moves == nil {
		return out, nil
	}
	open, err := c.openDemotions(ctx, topo)
	if err != nil {
		return nil, err
	}
	for _, d := range open {
		ready, notReady := d.Ready, d.NotReady
		if d.Job == active { // one work, one line
			out[0].Brokers, out[0].Ready, out[0].NotReady = d.Away, &ready, &notReady
			continue
		}
		out = append(out, operationWork{Kind: actLeaders, Job: d.Job, Brokers: d.Away, From: d.Created, Ready: &ready, NotReady: &notReady})
	}
	return out, nil
}
