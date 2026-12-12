package clusters

import (
	"context"
	"slices"
	"strconv"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The operations: work in progress on a cluster. A reassignment is not a problem to the home screen (it is counted
// nowhere and is not an action), it is a line that says it is under way; so is a throttle on the brokers. The panel of
// the cluster keeps its problem "reassignment" and shows these lines under its pad.

// The kinds of operation.
const (
	OpReassignment = "reassignment"
	OpThrottle     = "throttle"
	OpDeclared     = "declared"
)

// FleetOperation is one operation of a cluster. It is live only: a reading of the past has none.
type FleetOperation struct {
	Kind string `json:"kind"`
	// For a reassignment: the partitions of the topics being moved now, whoever started them.
	Partitions int `json:"partitions,omitempty"`
	Topics     int `json:"topics,omitempty"`
	// Job, Done and Of, when Koncierge runs the move (a job of its own): the partitions done out of those it moves, and
	// Percent of them. Without a job none is given: a move started elsewhere says no progress, and External says so.
	Job     int64 `json:"job,omitempty"`
	Done    int   `json:"done,omitempty"`
	Of      int   `json:"of,omitempty"`
	Percent *int  `json:"percent,omitempty"`
	// ETAState and EndMs, EndLowMs, EndHighMs: the estimate of the end of the job of Koncierge, always an estimate (the same
	// computation as the page of the job, moves.Estimate); the ends are left out when the state says none (measuring, paused,
	// stalled).
	ETAState  string `json:"eta_state,omitempty"`
	EndMs     int64  `json:"end_ms,omitempty"`
	EndLowMs  int64  `json:"end_low_ms,omitempty"`
	EndHighMs int64  `json:"end_high_ms,omitempty"`
	// External says that the reassignment was not started by Koncierge: its progress and its end are not known.
	External bool `json:"external,omitempty"`
	// For a throttle: the limit of the brokers that carry it, in bytes per second. Nothing says since when.
	Rate    int64   `json:"rate,omitempty"`
	Brokers []int32 `json:"brokers,omitempty"`
	// For a declared operation (kind declared): its number, its kind, the units followed (Done) out of the total (Of), the
	// advice now ("go", "wait_isr", "blocked", "over", "stale" when old...), the unit it names and the problems it expects.
	Operation  int64  `json:"operation,omitempty"`
	Op         string `json:"op,omitempty"`
	Advice     string `json:"advice,omitempty"`
	AdviceUnit string `json:"advice_unit,omitempty"`
	Expected   int    `json:"expected,omitempty"`
}

// declaredOf is the operation declared and in progress, worked out by the engine alone: it needs neither a topology nor a healthy
// cluster (the advice then says it is old). nil when none is in progress (a programmed or a finished one is not).
func (c *Cluster) declaredOf() *FleetOperation {
	if c.ops == nil {
		return nil
	}
	st, ok := c.ops.Current()
	if !ok || !st.Op.Active() {
		return nil
	}
	op := FleetOperation{Kind: OpDeclared, Operation: st.Op.ID, Op: st.Op.Kind, Of: len(st.Units), Expected: c.ops.ExpectedNow()}
	for _, u := range st.Units {
		switch u.State {
		case store.UnitChecked, store.UnitWorse, store.UnitMarked:
			op.Done++
		}
	}
	if st.At > 0 {
		op.Advice = st.Advice.Kind
		if len(st.Advice.Go) > 0 {
			op.AdviceUnit = st.Advice.Go[0]
		} else if len(st.Advice.Touch) > 0 {
			op.AdviceUnit = st.Advice.Touch[0]
		}
	}
	return &op
}

// withDeclared puts the declared operation first in the list, which is otherwise unchanged.
func (c *Cluster) withDeclared(ops []FleetOperation) []FleetOperation {
	if d := c.declaredOf(); d != nil {
		return append([]FleetOperation{*d}, ops...)
	}
	return ops
}

// operationsOf lists the operations of a topology: the reassignment under way, and the throttles of the brokers (one line
// for each limit, with the brokers that have it). Never nil, for the JSON.
func (c *Cluster) operationsOf(ctx context.Context, topo *source.Topology) []FleetOperation {
	return c.withDeclared(c.liveOperationsOf(ctx, topo))
}

func (c *Cluster) liveOperationsOf(ctx context.Context, topo *source.Topology) []FleetOperation {
	out := []FleetOperation{}
	if topo == nil {
		return out
	}
	moving, topics := 0, 0
	for _, tp := range topo.Topics {
		n := 0
		for _, p := range tp.Partitions {
			if len(p.Adding) > 0 || len(p.Removing) > 0 {
				n++
			}
		}
		if n > 0 {
			moving, topics = moving+n, topics+1
		}
	}
	if moving > 0 {
		op := FleetOperation{Kind: OpReassignment, Partitions: moving, Topics: topics}
		if c.moves != nil {
			job, err := c.moves.Active(ctx)
			switch {
			case err != nil: // what runs is not known: neither said ours nor external
			case job == nil:
				op.External = true
			default:
				op.Job, op.Done = job.ID, job.Counts[store.ItemDone]
				for _, n := range job.Counts {
					op.Of += n
				}
				if op.Of > 0 {
					pc := min(100, op.Done*100/op.Of)
					op.Percent = &pc
				}
				if p, _, _, err := c.moves.Progress(ctx, *job); err == nil && p.ETA != nil {
					op.ETAState, op.EndMs, op.EndLowMs, op.EndHighMs = p.ETA.State, p.ETA.EndMs, p.ETA.EndLowMs, p.ETA.EndHighMs
				}
			}
		} else {
			op.External = true
		}
		out = append(out, op)
	}
	byRate := map[int64][]int32{}
	for _, b := range topo.Brokers {
		var rate int64
		for _, key := range []string{kafkaclient.LeaderThrottleRate, kafkaclient.FollowerThrottleRate} {
			if v, err := strconv.ParseInt(b.Config[key], 10, 64); err == nil && v > 0 && (rate == 0 || v < rate) {
				rate = v
			}
		}
		if rate > 0 {
			byRate[rate] = append(byRate[rate], b.ID)
		}
	}
	rates := make([]int64, 0, len(byRate))
	for rate := range byRate {
		rates = append(rates, rate)
	}
	slices.Sort(rates)
	for _, rate := range rates {
		out = append(out, FleetOperation{Kind: OpThrottle, Rate: rate, Brokers: byRate[rate]})
	}
	return out
}
