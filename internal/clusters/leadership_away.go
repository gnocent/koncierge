package clusters

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// awayWindow is how far back the jobs of demotion are looked for: a demotion older than that is not followed.
const awayWindow = 30 * 24 * time.Hour

// awayTables counts the tables of the partitions built to judge the demotions (read by the tests: a cluster without a
// demotion builds none).
var awayTables atomic.Int64

// awayJobsRead bounds the jobs read to find the demotions of the window.
const awayJobsRead = 500

// openDemotion is a demotion of leaders (a placement.leaders job with away) that is not given back yet: its job is active, or at
// least one of the reorderings it did still has exactly the order it laid down. Nothing is kept for it: it is read from the journal of the jobs
// and the last capture, so that a return, or any other change of order, closes the partition by itself.
type openDemotion struct {
	Job    int64   `json:"job"`
	State  string  `json:"state"`
	Reason string  `json:"reason,omitempty"`
	Away   []int32 `json:"away"`
	// Open is the partitions of the job that still have the order it laid down.
	Open int `json:"open"`
	// Ready is, among them, those whose old first replica is in sync at the last capture (what « give back what is ready » gives
	// back); NotReady the others. Ready + NotReady = Open.
	Ready    int `json:"ready"`
	NotReady int `json:"not_ready"`
	// Held is the partitions of its perimeter (laid, failed, cancelled, not yet done, elections) that an away broker still leads at
	// the last capture (see judgeDemotion): it is not bounded by Open.
	Held int `json:"held"`
	// Failed is the partitions that the job could not do (a job done with refusals).
	Failed  int   `json:"failed"`
	Created int64 `json:"created"`

	parts map[source.PartitionRef]bool
}

// openDemotions gives the demotions still open at the capture, the latest job first. A partition belongs to the latest job that
// laid it down (or still has to), never to two.
//
// judgeDemotion says whether a demotion is open and what it holds, from its items, the capture and what the more recent
// demotions already claimed (claimed, counted: shared from the latest job to the oldest). Pure. One rule:
//   - A demotion is open if its job is active, or if a reordering it laid (done, order now = After) is still in place. An
//     election alone neither opens a demotion nor keeps it open: there is nothing to give back, its failure is read in the job
//     and the leaders left to the broker in "ready?".
//   - Only an open demotion holds. Held is the partitions of its perimeter (reorderings laid, failed, cancelled or not yet
//     done, and its elections) that no more recent open job claimed, led at the capture by an away broker of which another
//     broker is the first replica, or whose demotion did not succeed (a reordering not laid). A partition is counted once; one
//     that was laid goes to the job that laid the order.
//   - A done reordering whose capture is older than the end of the job, or (job still active) that still shows the order before,
//     counts as laid (unknown rather than 0).
//   - A given back demotion (closed) holds nothing. The problem is lifted on held, never on a count of failures.
func judgeDemotion(active bool, ended, at int64, away []int32, items []store.MoveItem, now map[source.PartitionRef]source.Partition, claimed, counted map[source.PartitionRef]bool) (parts map[source.PartitionRef]bool, held int, open bool) {
	parts = map[source.PartitionRef]bool{}
	mine := map[source.PartitionRef]bool{}
	late := ended > 0 && at < ended
	laidAny := false
	var undone []source.PartitionRef
	for _, it := range items {
		ref := source.PartitionRef{Topic: it.Topic, Partition: it.Partition}
		x, ok := now[ref]
		if !ok || claimed[ref] || it.Election() {
			continue
		}
		laid := it.State == store.ItemDone && (slices.Equal(x.Replicas, it.After) || late || (active && slices.Equal(x.Replicas, it.Before)))
		if it.State == store.ItemDone && !laid {
			continue
		}
		if !laid {
			undone = append(undone, ref)
			continue
		}
		claimed[ref], mine[ref] = true, true
		laidAny = true
		if len(x.Adding)+len(x.Removing) == 0 {
			parts[ref] = true
		}
	}
	open = active || laidAny
	if !open {
		return nil, 0, false
	}
	for _, ref := range undone {
		if !claimed[ref] {
			claimed[ref], mine[ref] = true, true
		}
	}
	for _, it := range items {
		ref := source.PartitionRef{Topic: it.Topic, Partition: it.Partition}
		x, ok := now[ref]
		if !ok || counted[ref] || (claimed[ref] && !mine[ref]) || (!it.Election() && !mine[ref]) {
			continue
		}
		// An election counts only while another broker is the first replica: otherwise the away broker leads its own order.
		if it.Election() && !mine[ref] && (len(x.Replicas) == 0 || x.Replicas[0] == x.Leader) {
			continue
		}
		if slices.Contains(away, x.Leader) {
			counted[ref] = true
			held++
		}
	}
	return parts, held, true
}

// readyBack is, among the partitions that still have the order the job laid, those whose old first replica is in sync now: the
// ones that the return gives back (see guardBack), counted from the ISR of the last capture.
func readyBack(items []store.MoveItem, parts map[source.PartitionRef]bool, now map[source.PartitionRef]source.Partition) int {
	n := 0
	seen := map[source.PartitionRef]bool{}
	for _, it := range items {
		ref := source.PartitionRef{Topic: it.Topic, Partition: it.Partition}
		if !parts[ref] || seen[ref] || it.Election() || len(it.Before) == 0 {
			continue
		}
		seen[ref] = true
		if slices.Contains(now[ref].ISR, it.Before[0]) {
			n++
		}
	}
	return n
}

func (c *Cluster) openDemotions(ctx context.Context, topo *source.Topology) ([]openDemotion, error) {
	out, _, err := c.openDemotionsPartial(ctx, topo)
	return out, err
}

// openDemotionsPartial is openDemotions that also says that the jobs read were cut at awayJobsRead: only the demotions of the
// window (or still active) are asked of the database, and a cut is said, never silent.
func (c *Cluster) openDemotionsPartial(ctx context.Context, topo *source.Topology) ([]openDemotion, bool, error) {
	jobs, err := c.moves.Store().MoveJobsOfKind(ctx, c.Cfg.ID, actLeaders, topo.At-awayWindow.Milliseconds(), awayJobsRead+1)
	if err != nil {
		return nil, false, err
	}
	partial := len(jobs) > awayJobsRead
	if partial {
		jobs = jobs[:awayJobsRead]
	}
	out := []openDemotion{}
	type demotionJob struct {
		job  store.MoveJob
		away []int32
	}
	var demotions []demotionJob
	for _, j := range jobs {
		var req demoteRequest
		if json.Unmarshal(j.Request, &req) == nil && len(req.Away) > 0 {
			demotions = append(demotions, demotionJob{j, req.Away})
		}
	}
	if len(demotions) == 0 {
		// No demotion (an equalising of the leaders is not one): nothing else is read, nothing built (at 100 000
		// partitions, the map of the partitions is not). `updated` of a job does not follow its items: no memo is safe.
		return out, partial, nil
	}
	awayTables.Add(1)
	now := make(map[source.PartitionRef]source.Partition)
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			now[source.PartitionRef{Topic: tp.Name, Partition: x.ID}] = x
		}
	}
	claimed, counted := map[source.PartitionRef]bool{}, map[source.PartitionRef]bool{}
	for _, dj := range demotions {
		j, req := dj.job, demoteRequest{Away: dj.away}
		items, err := c.moves.Store().MoveItems(ctx, j.ID, "", 1<<30, 0)
		if err != nil {
			return nil, false, err
		}
		d := openDemotion{Job: j.ID, State: j.State, Reason: j.Reason, Away: req.Away, Created: j.Created}
		parts, held, open := judgeDemotion(j.Active(), j.Ended, topo.At, req.Away, items, now, claimed, counted)
		if !open {
			continue
		}
		d.parts, d.Open, d.Held, d.Failed = parts, len(parts), held, j.Counts[store.ItemFailed]
		d.Ready = readyBack(items, parts, now)
		d.NotReady = d.Open - d.Ready
		out = append(out, d)
	}
	return out, partial, nil
}

// awayUnknown says why the demotions cannot be judged: no capture, a capture older than staleAfter (the collection has
// stopped: what it says is not the state of now), or the journal of the jobs unreadable. Empty when they can.
func (c *Cluster) awayUnknown(topo *source.Topology, err error) string {
	switch {
	case topo == nil:
		return "no_reading"
	case err != nil:
		return "journal_unreadable"
	case c.clk.Now().UnixMilli()-topo.At > staleAfter.Milliseconds():
		return "capture_old"
	}
	return ""
}

// awayLeaders is the leaders that the brokers of the open demotions lead at the capture, whatever the job: the total, to set
// against the ones the jobs hold (the others were left, or come from a topic created since).
func awayLeaders(topo *source.Topology, open []openDemotion) int {
	n := 0
	for _, c := range awayLeadersByBroker(topo, open) {
		n += c
	}
	return n
}

// awayLeadersByBroker is the same count, broker by broker (every broker of an open demotion has its entry, 0 included): the
// band reads it here instead of reading the map of the cluster again.
func awayLeadersByBroker(topo *source.Topology, open []openDemotion) map[int32]int {
	held := heldBrokers(open)
	by := make(map[int32]int, len(held))
	for _, id := range held {
		by[id] = 0
	}
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			if slices.Contains(held, x.Leader) {
				by[x.Leader]++
			}
		}
	}
	return by
}

// heldBrokers are the brokers of the demotions still open: a new first replica is never taken among them.
func heldBrokers(open []openDemotion) []int32 {
	var held []int32
	for _, d := range open {
		for _, id := range d.Away {
			if !slices.Contains(held, id) {
				held = append(held, id)
			}
		}
	}
	slices.Sort(held)
	return held
}

// leadershipAway says the demotions still open, how many leaders they still hold and in which state their job is (the last
// capture, never a new reading).
func (h *handlers) leadershipAway(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	topo := c.coll.Latest().Topology
	if topo == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	open, partial, err := c.openDemotionsPartial(r.Context(), topo)
	out := awayAnswer{Demotions: open, At: topo.At, Partial: partial}
	if why := c.awayUnknown(topo, err); why != "" {
		out.Demotions, out.Unknown = []openDemotion{}, why
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	out.Leaders = awayLeadersByBroker(topo, open)
	held, total := 0, awayLeaders(topo, open)
	for _, d := range open {
		held += d.Held
	}
	left := max(total-held, 0)
	out.Held, out.Away, out.Left = &held, &total, &left
	api.WriteJSON(w, http.StatusOK, out)
}

// awayAnswer is the answer of leadership-away. The counts are absent, never 0, when the state is unknown.
type awayAnswer struct {
	Demotions []openDemotion `json:"demotions"`
	// Held is the leaders the jobs still hold; Away the leaders of all the away brokers; Left the difference (left, or
	// taken by a topic created since).
	Held *int `json:"held,omitempty"`
	Away *int `json:"away_leaders,omitempty"`
	Left *int `json:"left,omitempty"`
	// Leaders is the leaders that each away broker leads at the last capture (by broker id). Absent when unknown.
	Leaders map[int32]int `json:"leaders,omitempty"`
	Unknown string        `json:"unknown,omitempty"`
	// Partial says that more demotions than the journal was read for exist: the list is cut (never silently).
	Partial bool  `json:"partial,omitempty"`
	At      int64 `json:"at"`
}

// guardBack weighs the return of a demotion (the undo of its job): the partitions whose old first replica is not in sync
// are not given back (demoted_not_back, a blocker), or, with ready_only, left out and counted (undo_not_ready), so that
// what is ready goes back and the demotion stays open for the rest. ready_only on the undo of another job is refused.
func (c *Cluster) guardBack(job store.MoveJob, topo *source.Topology, done *[]placement.Move, readyOnly, chosen bool, p *prepared) error {
	demotion := isDemotion(job)
	if !demotion {
		if readyOnly {
			return api.BadRequest("ready_only applies to the undo of a demotion of leaders, not of job " + strconv.FormatInt(job.ID, 10))
		}
	}
	now := make(map[source.PartitionRef]source.Partition)
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			now[source.PartitionRef{Topic: tp.Name, Partition: x.ID}] = x
		}
	}
	notBack := 0
	kept := make([]placement.Move, 0, len(*done))
	for _, m := range *done {
		// The first replica to lay down must be in sync, on every undo of a reordering (the same brokers in another order),
		// the undo of an undo and the partitions picked one by one included. Without a pick, only a partition still as the job
		// left it is given back: the others are skipped by the undo itself.
		x, ok := now[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}]
		if ok && len(m.From) > 0 && len(m.From) == len(m.To) && !slices.Equal(m.From, m.To) && sameSet(m.From, m.To) &&
			(chosen || slices.Equal(x.Replicas, m.To)) && !slices.Contains(x.ISR, m.From[0]) {
			notBack++
			// Out of a demotion, what is not ready is left out and counted, never a block of the whole undo.
			if readyOnly || !demotion {
				continue
			}
		}
		kept = append(kept, m)
	}
	switch {
	case notBack == 0:
	case readyOnly || !demotion:
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "undo_not_ready", Detail: strconv.Itoa(notBack)})
	default:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "demoted_not_back", Detail: strconv.Itoa(notBack)})
	}
	*done = kept
	return nil
}

// guardBackOpen weighs the return of a job that is not a demotion (the undo of an undo lays the demotion down again) against
// the demotions still open, as a demotion is: the first replica to lay down is never a broker that an open demotion holds away
// (undo_first_held), and a partition that an open demotion laid is not taken over (demotion_overlaps, with the job and the
// number). The undo of a demotion itself gives the brokers back and is not concerned.
func (c *Cluster) guardBackOpen(ctx context.Context, job store.MoveJob, topo *source.Topology, done []placement.Move, chosen bool, p *prepared) error {
	open, err := c.openDemotions(ctx, topo)
	if err != nil || len(open) == 0 {
		return err
	}
	// The undo of an open demotion gives back every partition of it that no more recent open demotion claims: they are exempt
	// (even one whose order changed since and that is picked one by one). Any other partition is weighed as for any other undo.
	exempt := func(ref source.PartitionRef) bool { return false }
	if isDemotion(job) && slices.ContainsFunc(open, func(d openDemotion) bool { return d.Job == job.ID }) {
		exempt = func(ref source.PartitionRef) bool { return claimedByNewer(open, job.ID, ref) == 0 }
	}
	held := heldBrokers(open)
	firstHeld := 0
	overlap := map[int64]int{}
	now := make(map[source.PartitionRef]source.Partition)
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			now[source.PartitionRef{Topic: tp.Name, Partition: x.ID}] = x
		}
	}
	for _, m := range done {
		if len(m.From) == 0 || len(m.From) != len(m.To) || slices.Equal(m.From, m.To) || !sameSet(m.From, m.To) {
			continue
		}
		// A partition that is not as the job left it is skipped by the undo itself (unless picked): it is no concern here.
		if x, ok := now[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}]; !chosen && (!ok || !slices.Equal(x.Replicas, m.To)) {
			continue
		}
		if exempt(source.PartitionRef{Topic: m.Topic, Partition: m.Partition}) {
			continue
		}
		if slices.Contains(held, m.From[0]) {
			firstHeld++
		}
		for _, d := range open {
			if d.parts[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}] {
				overlap[d.Job]++
			}
		}
	}
	if firstHeld > 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "undo_first_held", Detail: strconv.Itoa(firstHeld)})
	}
	for _, d := range open {
		if n := overlap[d.Job]; n > 0 {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "demotion_overlaps", Detail: strconv.FormatInt(d.Job, 10) + ":" + strconv.Itoa(n)})
		}
	}
	return nil
}

// claimedByNewer gives the job of the open demotion, more recent than the job given, that laid the partition (0 when none).
func claimedByNewer(open []openDemotion, job int64, ref source.PartitionRef) int64 {
	for _, d := range open {
		if d.Job > job && d.parts[ref] {
			return d.Job
		}
	}
	return 0
}

// leaveClaimed takes out of an undo, but picked one by one, the partitions that a more recent open demotion laid: the undo
// would take them over. They are left and counted (undo_claimed); the rest goes back. Picked one by one, they stay and are
// weighed by guardBackOpen, which blocks.
func (c *Cluster) leaveClaimed(ctx context.Context, job store.MoveJob, topo *source.Topology, done *[]placement.Move, chosen bool, p *prepared) error {
	if chosen {
		return nil
	}
	open, err := c.openDemotions(ctx, topo)
	if err != nil || len(open) == 0 {
		return err
	}
	left := 0
	*done = slices.DeleteFunc(*done, func(m placement.Move) bool {
		if claimedByNewer(open, job.ID, source.PartitionRef{Topic: m.Topic, Partition: m.Partition}) == 0 {
			return false
		}
		left++
		return true
	})
	if left > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "undo_claimed", Detail: strconv.Itoa(left)})
	}
	return nil
}

// isDemotion says that a job is a demotion of leaders (placement.leaders carrying away brokers); the undo of any other job,
// an equalising of the leaders included, is not exempted from the guards of the open demotions.
func isDemotion(job store.MoveJob) bool {
	var req demoteRequest
	return job.Kind == actLeaders && json.Unmarshal(job.Request, &req) == nil && len(req.Away) > 0
}
