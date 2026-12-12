package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"koncierge/internal/diag"
	"koncierge/internal/moves"
	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// samplesShown bounds the readings of a job that its page carries: the curve of the job does not need more.
const samplesShown = 300

// moveJobOut is a job of the list: the job, and for the one that is not over the estimate of its end.
type moveJobOut struct {
	store.MoveJob
	ETA *moves.ETA `json:"eta,omitempty"`
}

// moveItemOut is a partition of a job, with the bytes it has copied when it is in progress.
type moveItemOut struct {
	store.MoveItem
	Copied *int64 `json:"copied,omitempty"`
}

// MoveProgress is the progress of a job on its page: how much was copied, at what speed, the estimate of the end and the readings
// that the curve is drawn from. Everything comes from the last capture and from the readings written by the job: the route asks
// nothing of the cluster.
type MoveProgress struct {
	moves.Progress
	Samples []store.MoveSample `json:"samples"`
	// Brokers is what a job that is not over still asks of each broker (nil for the others, and for a balance of the leaders,
	// which copies nothing); SendUnknown the bytes to send whose leader the last capture does not say.
	Brokers     []moves.BrokerLoad `json:"brokers,omitempty"`
	SendUnknown int64              `json:"send_unknown_bytes,omitempty"`
	// Pause says what caused the pause of a job in pause for the health of the cluster; nil for any other.
	Pause *MovePause `json:"pause,omitempty"`
}

// MovePause is what a pause for the health of the cluster says: the partitions that caused it (50 at most) and what the last capture
// says of each, what they have in common said without a cause, the count of the rest, and, once the health has been back for 10
// minutes, since when. Nothing resumes the job but a click.
type MovePause struct {
	Partitions []pausedPartition `json:"partitions,omitempty"`
	// Total is how many partitions caused the pause (under_min_isr) or name the lost broker (broker_lost); the page counts the rest
	// from it, and sends to the problem of the overview that lists them all.
	Total int `json:"total,omitempty"`
	// StillUnder counts, among Partitions, those that the last capture still reads under their minimum.
	StillUnder int `json:"still_under,omitempty"`
	// Common lists the brokers out of the ISR of every partition still under its minimum.
	Common []int32 `json:"common,omitempty"`
	// Named counts, by state in the job, the partitions that name the lost broker.
	Named map[string]int `json:"named,omitempty"`
	// ReadAt is the capture the states come from (ms).
	ReadAt int64 `json:"read_at,omitempty"`
	// HealthySince is the date since which nothing holds the job any more, said once it lasts 10 minutes (ms).
	HealthySince int64 `json:"healthy_since,omitempty"`
	// Now is what holds the job at the last observation of its health (under_min_isr, broker_lost, health_unknown), empty when
	// nothing does; the page words what it says from it, not from the reason of the pause, which is the moment it began.
	Now string `json:"now,omitempty"`
}

// pausedPartition is a partition that a pause names, as the last capture reads it.
type pausedPartition struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	Known     bool    `json:"known"`
	Replicas  []int32 `json:"replicas,omitempty"`
	ISR       []int32 `json:"isr,omitempty"`
	Min       int32   `json:"min,omitempty"`
	Under     bool    `json:"under,omitempty"`
}

// pauseOf says what a pause for the health caused, from what the job kept and the last capture; nil for a job that is not in such a pause.
func (c *Cluster) pauseOf(job store.MoveJob) *MovePause {
	if job.State != store.MovePaused || !moves.WaitsForHealth(job.Reason) {
		return nil
	}
	out := &MovePause{Now: c.moves.HealthNow(job)}
	if since, ok := c.moves.HealthySince(job); ok {
		out.HealthySince = since
	}
	if len(job.PauseDetail) == 0 {
		return out
	}
	var d moves.PauseDetail
	if json.Unmarshal(job.PauseDetail, &d) != nil {
		return out
	}
	out.Total, out.Named = d.Total, d.Named
	if len(d.Partitions) == 0 {
		return out
	}
	refs := make([]source.PartitionRef, len(d.Partitions))
	for i, p := range d.Partitions {
		refs[i] = source.PartitionRef{Topic: p.Topic, Partition: p.Partition}
	}
	topo := c.moves.Capture()
	if topo != nil {
		out.ReadAt = topo.At
	}
	now, common := diag.PartitionsNow(topo, refs)
	for _, n := range now {
		out.Partitions = append(out.Partitions, pausedPartition{Topic: n.Ref.Topic, Partition: n.Ref.Partition, Known: n.Known,
			Replicas: n.Replicas, ISR: n.ISR, Min: n.Min, Under: n.Under})
		if n.Under {
			out.StillUnder++
		}
	}
	out.Common = common
	return out
}

// moveProgress works the progress of a job out and gives each partition in progress of the page its copied bytes.
func (c *Cluster) moveProgress(ctx context.Context, job store.MoveJob, page []moveItemOut) (*MoveProgress, *moveSummary, error) {
	p, by, samples, err := c.moves.Progress(ctx, job)
	if err != nil {
		return nil, nil, err
	}
	for i := range page {
		if page[i].State != store.ItemMoving {
			continue
		}
		n := by[source.PartitionRef{Topic: page[i].Topic, Partition: page[i].Partition}]
		page[i].Copied = &n
	}
	shown := store.ReduceSamples(samples, samplesShown)
	if shown == nil {
		shown = []store.MoveSample{}
	}
	loads, unknown, err := c.moves.Loads(ctx, job, by)
	if err != nil {
		return nil, nil, err
	}
	return &MoveProgress{Progress: p, Samples: shown, Brokers: loads, SendUnknown: unknown, Pause: c.pauseOf(job)}, c.moveSummaryOf(ctx, job, samples), nil
}

// moveSummary is how a job that is done went: how long it took and how long it ran, at what speed for each broker that received,
// the part of the throttle held, and, for a rebalance, the spread of each criterion face to its tolerance over the part and the
// criteria of its request: what was left to even out. The spreads are those measured when the job ended (CriteriaAt), kept in the
// line of the audit that closes it; a job from before that, or whose line was pruned, says the spreads of today (CriteriaToday).
type moveSummary struct {
	DurationMs      int64   `json:"duration_ms"`
	RunningMs       int64   `json:"running_ms"`
	RatePerReceiver float64 `json:"rate_per_receiver,omitempty"`
	HeldShare       float64 `json:"held_share,omitempty"`
	// Criteria are in percent, in the order of the request.
	Criteria []summaryCriterion `json:"criteria,omitempty"`
	// CriteriaAt dates the spreads (ms); CriteriaToday says they are those of the last capture, not of the end of the job.
	CriteriaAt    int64 `json:"criteria_at,omitempty"`
	CriteriaToday bool  `json:"criteria_today,omitempty"`
	// Gone is what the job covered and the cluster no longer has: family, team or topics. Nothing is measured on the cluster whole
	// in its place.
	Gone string `json:"gone,omitempty"`
	// NoNext says that the next plan is not offered: what the job covered is gone, or, for spreads of today, another job has run
	// since and the spreads are no longer those the job left.
	NoNext bool `json:"no_next,omitempty"`
}

type summaryCriterion struct {
	Name      string  `json:"name"`
	Tolerance float64 `json:"tolerance"`
	Spread    float64 `json:"spread"`
}

// summaries keeps the spreads of a job per capture: they are worked out on the whole cluster, and the page of a job is read often.
type summaries struct {
	mu sync.Mutex
	by map[int64]summaryMemo
}

type summaryMemo struct {
	at       int64
	criteria []summaryCriterion
}

// endMeasure is what a rebalance keeps of its end: the spreads, in the details of the line of the audit that closes the job.
type endMeasure struct {
	At       int64              `json:"at"`
	Criteria []summaryCriterion `json:"criteria"`
}

// measureEnd takes the spreads of a rebalance that ends done, on the cluster as it has just been read; what is not a rebalance, or
// whose part is gone, keeps nothing.
func (c *Cluster) measureEnd(ctx context.Context, job store.MoveJob, topo *source.Topology) any {
	if job.Kind != actRebalance || len(job.Request) == 0 {
		return nil
	}
	crit, gone := c.spreadsOn(ctx, topo, job)
	if gone != "" || len(crit) == 0 {
		return nil
	}
	return endMeasure{At: c.clk.Now().UnixMilli(), Criteria: crit}
}

// keptSpreads reads the spreads that the end of a job kept; false when there are none (a job from before, a line pruned).
func (c *Cluster) keptSpreads(ctx context.Context, job store.MoveJob) (endMeasure, bool) {
	e, ok, err := c.moves.Store().AuditOf(ctx, "move."+store.MoveDone, fmt.Sprintf("%s/%d", c.Cfg.ID, job.ID))
	if err != nil || !ok {
		return endMeasure{}, false
	}
	var d struct {
		Measure *endMeasure `json:"measure"`
	}
	if json.Unmarshal(e.Details, &d) != nil || d.Measure == nil || len(d.Measure.Criteria) == 0 {
		return endMeasure{}, false
	}
	return *d.Measure, true
}

// moveSummaryOf works out the summary of a job that is done; nil for any other.
func (c *Cluster) moveSummaryOf(ctx context.Context, job store.MoveJob, samples []store.MoveSample) *moveSummary {
	if job.State != store.MoveDone {
		return nil
	}
	out := &moveSummary{DurationMs: max(0, job.Ended-job.Created)}
	out.RunningMs = out.DurationMs
	var got, taken float64
	for i := 1; i < len(samples); i++ {
		a, b := samples[i-1], samples[i]
		if b.At <= a.At {
			continue
		}
		span := float64(b.At - a.At)
		if !a.Running {
			out.RunningMs -= int64(span)
		} else if b.Running && a.Receivers > 0 && a.Muted == 0 && b.Muted == 0 {
			got += float64(max(0, b.Copied-a.Copied))
			taken += span / 1000 * float64(a.Receivers)
		}
	}
	out.RunningMs = max(0, out.RunningMs)
	if taken > 0 {
		out.RatePerReceiver = got / taken
	}
	if share, ok := store.HeldShare(samples); ok {
		out.HeldShare = share
	}
	if job.Kind == actRebalance && len(job.Request) > 0 {
		c.spreadsOfSummary(ctx, job, out)
	}
	return out
}

// spreadsOfSummary says the spreads of a rebalance: those kept at its end, or else those of today; and what it covered, when that is
// gone.
func (c *Cluster) spreadsOfSummary(ctx context.Context, job store.MoveJob, out *moveSummary) {
	topo := c.coll.Latest().Topology
	if topo == nil {
		return
	}
	_, gone := c.requestScope(topo, job)
	out.Gone, out.NoNext = gone, gone != ""
	if kept, ok := c.keptSpreads(ctx, job); ok {
		out.Criteria, out.CriteriaAt = kept.Criteria, kept.At
		return
	}
	// No measure of the end: today's, said so, and the next plan only while nothing has run since.
	out.CriteriaToday, out.CriteriaAt = true, topo.At
	if later, err := c.moves.Store().MoveJobAfter(ctx, c.Cfg.ID, job.ID); err == nil && later {
		out.NoNext = true
	}
	if gone == "" {
		out.Criteria = c.spreadsLeft(ctx, topo, job)
	}
}

// requestScope resolves the part that a job covered on a reading; what it names that the cluster no longer has is gone (family,
// team or topics).
func (c *Cluster) requestScope(topo *source.Topology, job store.MoveJob) (*scopeSel, string) {
	var req jobRequest
	if json.Unmarshal(job.Request, &req) != nil || req.Within == nil {
		return nil, ""
	}
	sel, err := c.scopeOf(topo, req.Within)
	if err != nil {
		switch {
		case req.Within.Family != "":
			return nil, "family"
		case req.Within.Team != "":
			return nil, "team"
		}
		return nil, "topics"
	}
	return sel, ""
}

// spreadsLeft is the spread of each criterion of a rebalance on the last capture, over the part it covered, in percent.
func (c *Cluster) spreadsLeft(ctx context.Context, topo *source.Topology, job store.MoveJob) []summaryCriterion {
	c.sums.mu.Lock()
	memo, ok := c.sums.by[job.ID]
	c.sums.mu.Unlock()
	if ok && memo.at == topo.At {
		return memo.criteria
	}
	out, gone := c.spreadsOn(ctx, topo, job)
	if gone != "" {
		return nil
	}
	c.sums.mu.Lock()
	if c.sums.by == nil {
		c.sums.by = map[int64]summaryMemo{}
	}
	c.sums.by[job.ID] = summaryMemo{topo.At, out}
	c.sums.mu.Unlock()
	return out
}

// spreadsOn works out the spreads of the criteria of a rebalance on a reading, over the part its request covered. A part that the
// cluster no longer has is said (gone), never replaced by the cluster whole.
func (c *Cluster) spreadsOn(ctx context.Context, topo *source.Topology, job store.MoveJob) (out []summaryCriterion, gone string) {
	var req jobRequest
	if json.Unmarshal(job.Request, &req) != nil {
		return nil, ""
	}
	sel, gone := c.requestScope(topo, job)
	if gone != "" {
		return nil, gone
	}
	pc, err := c.placementOf(ctx, topo)
	if err != nil {
		return nil, ""
	}
	if sel != nil {
		pc = sel.reduce(pc)
	}
	by := req.Criteria
	if len(by) == 0 {
		by = placement.DefaultCriteria
	}
	for _, s := range spreadsOf(pc, nil, by, nil) {
		out = append(out, summaryCriterion{s.Name, s.Tolerance, s.After})
	}
	return out, ""
}

// jobScopeOut is what a rebalance of a part of the cluster covers today, for the foot of its page: how many topics the part holds on
// the last capture, or that it is gone.
type jobScopeOut struct {
	Topics int    `json:"topics"`
	Gone   string `json:"gone,omitempty"`
}

// jobScopeOf says it; nil for a job that is not a rebalance of a part of the cluster.
func (c *Cluster) jobScopeOf(job store.MoveJob) *jobScopeOut {
	var req jobRequest
	if job.Kind != actRebalance || len(job.Request) == 0 || json.Unmarshal(job.Request, &req) != nil || req.Within == nil || c.coll == nil {
		return nil
	}
	topo := c.coll.Latest().Topology
	if topo == nil {
		return nil
	}
	sel, gone := c.requestScope(topo, job)
	if gone != "" {
		return &jobScopeOut{Gone: gone}
	}
	return &jobScopeOut{Topics: len(sel.in)}
}
