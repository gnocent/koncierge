package clusters

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/moves"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// outsideFinished is how many finished jobs are read to say what a job already accounts for.
const outsideFinished = 20

// outsideJobs gathers what the jobs of Koncierge account for: the active one, and the finished ones that ended after the oldest reading
// the capture shows (a job older than every reading cannot explain anything). A job that cannot be read is an error: nothing is then said
// to be outside Koncierge.
func (c *Cluster) outsideJobs(ctx context.Context, topo *source.Topology) ([]diag.OutsideJob, error) {
	if c.moves == nil {
		return nil, nil
	}
	floor := topo.At
	if topo.MovesAt > 0 {
		floor = min(floor, topo.MovesAt)
	}
	for i := range topo.Topics {
		if topo.Topics[i].ConfigAt > 0 {
			floor = min(floor, topo.Topics[i].ConfigAt)
		}
	}
	for i := range topo.Brokers {
		if topo.Brokers[i].ConfigAt > 0 {
			floor = min(floor, topo.Brokers[i].ConfigAt)
		}
	}
	list, err := c.moves.Store().MoveJobs(ctx, c.Cfg.ID, outsideFinished)
	if err != nil {
		return nil, err
	}
	var out []diag.OutsideJob
	for _, j := range list {
		if !readJob(j, floor) {
			continue
		}
		items, err := c.moves.Store().MoveItems(ctx, j.ID, "", 1<<30, 0)
		if err != nil {
			return nil, err
		}
		oj := diag.OutsideJob{ID: j.ID, Active: j.Active(), Ended: j.Ended, Parts: map[string]bool{}, Topics: map[string]bool{}, Brokers: moves.Brokers(items)}
		for _, it := range items {
			if it.Reached >= store.ReachSent {
				oj.Parts[source.PartitionKey(it.Topic, it.Partition)] = true
			}
			if it.Reached >= store.ReachThrottled {
				oj.Topics[it.Topic] = true
			}
		}
		oj.Left = leftTopics(j, oj.Topics)
		out = append(out, oj)
	}
	return out, nil
}

// readJob says whether a job can explain something in the capture: an active one, a finished one that ended after the oldest reading,
// and a finished one that said it left a throttle, however old (its link to the throttle stays as long as the throttle does).
func readJob(j store.MoveJob, floor int64) bool {
	return j.Active() || j.Ended > floor || strings.HasPrefix(j.Reason, moves.ReasonThrottleLeft+":")
}

// leftTopics reads the topics that a finished job said it left throttled (reason throttle_left:a,b (+n)). The reason lists only the first
// few: when it says more, every topic the job throttled is taken as left, so that none is hidden.
func leftTopics(j store.MoveJob, throttled map[string]bool) []string {
	rest, ok := strings.CutPrefix(j.Reason, moves.ReasonThrottleLeft+":")
	if j.Active() || !ok {
		return nil
	}
	list, more, _ := strings.Cut(rest, " (+")
	if more != "" {
		out := make([]string, 0, len(throttled))
		for t := range throttled {
			out = append(out, t)
		}
		return out
	}
	return strings.Split(list, ",")
}

// outsideRun is what the capture shows that no job of Koncierge started, with how far it has got and where it ends: the one reading
// that /moves/outside, the operations under way, the fleet and the assistant share, so that they give the same figures. start asks for
// its start too (the events of the history). Only the latest reading feeds the speed; a reading of the past is told without one.
func (c *Cluster) outsideRun(ctx context.Context, topo *source.Topology, all, start bool) (diag.Outside, error) {
	jobs, err := c.outsideJobs(ctx, topo)
	if err != nil {
		return diag.Outside{}, err
	}
	out := diag.OutsideOf(topo, jobs, all)
	var view collector.Snapshot
	if c.coll != nil {
		view = c.coll.Latest()
	}
	var track *moves.OutsideTrack
	if view.Topology != nil && view.Topology.At == topo.At {
		if track = &c.outside; out.MovePartitions == 0 {
			track.Reset()
		}
	}
	diag.OutsideProgressOf(&out, topo, jobs, track, view.SizesBefore, view.SizesBeforeAt, c.clk.Now().UnixMilli(), view.SizesSteady)
	if start {
		err = c.outsideArrivals(ctx, &out, topo, jobs)
	}
	return out, err
}

// outside answers what the last capture shows that Koncierge did not start (REA-2). It reads the collection and the store, never the
// cluster; ?all=1 lifts the limits of the panel to those of a form.
func (h *handlers) outside(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	view := c.coll.Latest()
	topo := view.Topology
	if topo == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	all, _ := strconv.ParseBool(r.URL.Query().Get("all"))
	out, err := c.outsideRun(r.Context(), topo, all, true)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}
