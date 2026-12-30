package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/model"
	"koncierge/internal/moves"
	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const (
	// defaultRate is the throttle a plan proposes, in bytes per second.
	defaultRate = 50 << 20
	// shownMoves bounds the moves listed by a preview, whatever its size.
	shownMoves = 200
	// jobsListed bounds the jobs listed.
	jobsListed = 50
)

// placementView is what a plan of moves changes, by broker.
type placementView struct {
	Partitions int   `json:"partitions"`
	Bytes      int64 `json:"bytes"`
	// BetweenRacks is the share of Bytes copied from a leader in another rack.
	BetweenRacks int64 `json:"bytes_between_racks,omitempty"`
	Rate         int64 `json:"rate,omitempty"`
	Seconds      int64 `json:"seconds,omitempty"`
	// Estimate is the duration that the plan should take, from the busiest broker, the lots and the last job (planEstimate).
	Estimate *planEstimate `json:"estimate,omitempty"`
	// Scope says which part of the cluster a scoped rebalance covers; Avoid the brokers it was asked to send nothing to.
	Scope *scopeView `json:"scope,omitempty"`
	Avoid []int32    `json:"avoid,omitempty"`
	// Partial is set when a rebalance stopped at the ceiling of partitions of a plan: more is left to do.
	Partial *partialPlan `json:"partial,omitempty"`
	// Brokers are the ones the plan touches: they receive or lose copies, or
	// lead more or fewer partitions. A cluster of wholeUpTo brokers or fewer
	// lists them all. A broker that receives is always listed, which is all that
	// the blockers and the warnings read of them.
	Brokers []placement.BrokerBalance `json:"brokers"`
	// Untouched counts by rack the brokers that Brokers leaves out.
	Untouched []untouchedRack  `json:"untouched,omitempty"`
	Moves     []placement.Move `json:"moves"`
	// Since are, for an undo of picked partitions, those that changed since their job, the first shownMoves:
	// the placement the job had left them, which taking them back does not restore.
	Since []movedSince `json:"since,omitempty"`
	// Elections are the leaders an election changes, the first shownMoves.
	Elections []election `json:"elections,omitempty"`
	// A balance of the leaders reorders Partitions, elects Elected more that
	// keep their order, and says the spread of the leaders before and after.
	Elected int           `json:"elected,omitempty"`
	Spread  *leaderSpread `json:"leader_spread,omitempty"`
	// Criteria are the spreads of what a rebalance, or a plan given criteria,
	// evens out, in their order.
	Criteria []criterionSpread `json:"criteria,omitempty"`
	// Looser is what a rebalance would copy with the first criterion of copies
	// twice as tolerant, when that spares a fifth of the bytes at least. It is
	// said, not planned: the plan, and what it is fingerprinted by, stay those of
	// the tolerance asked.
	Looser *looserPlan `json:"looser,omitempty"`
	// Refused groups by reason the partitions that the plan could not place.
	Refused []refusedGroup `json:"refused,omitempty"`
	// Capped are the brokers a ceiling of CPU or network (cap_cpu, cap_net) left out of the
	// destinations, with what was measured; the cap_excluded warning names them.
	Capped []cappedBroker `json:"capped,omitempty"`
}

// partialPlan says that a rebalance stopped at the most partitions that a plan moves.
type partialPlan struct {
	Limit int `json:"limit"`
	// Budget is set when the plan stopped because the computation hit its budget, not the ceiling of partitions.
	Budget bool `json:"budget,omitempty"`
}

// rebalanceLimit is the most partitions that a rebalance moves in one plan; a variable so that a test lowers it.
var rebalanceLimit = placement.MostData

// wholeUpTo is the number of brokers up to which a preview lists them all, the
// ones the plan leaves alone in the background: it is then the map of the
// cluster. Past it, a preview lists the brokers the plan touches, as a cluster
// of hundreds of brokers would be drawn for a handful of them.
const wholeUpTo = 16

// untouchedRack counts the brokers of a rack that a preview does not list.
type untouchedRack struct {
	Rack    string `json:"rack"`
	Brokers int    `json:"brokers"`
}

// touched says that a plan changes what a broker holds, receives or leads: the
// difference that the preview draws.
func touched(b placement.BrokerBalance) bool {
	return b.In > 0 || b.Out > 0 || b.Leaders != b.LeadersTo
}

// touchedOf gives the brokers of a balance that a preview lists, and counts the
// others by rack, in the order of the racks. What is read of the whole balance
// (the time, the disks that fill) is read before this.
func touchedOf(pc placement.Cluster, all []placement.BrokerBalance) ([]placement.BrokerBalance, []untouchedRack) {
	if len(all) <= wholeUpTo {
		return all, nil
	}
	rackOf := make(map[int32]string, len(pc.Brokers))
	lost := map[int32]bool{}
	for _, b := range pc.Brokers {
		rackOf[b.ID] = b.Rack
		lost[b.ID] = b.Lost
	}
	listed := []placement.BrokerBalance{}
	left := map[string]int{}
	for _, b := range all {
		// A broker lost that still holds replicas stays in view, plan or not:
		// what is wrong comes first.
		if touched(b) || lost[b.ID] {
			listed = append(listed, b)
		} else {
			left[rackOf[b.ID]]++
		}
	}
	var untouched []untouchedRack
	for _, rack := range slices.Sorted(maps.Keys(left)) {
		untouched = append(untouched, untouchedRack{rack, left[rack]})
	}
	return listed, untouched
}

// looserPlan is the plan of a rebalance on a wider tolerance of one criterion,
// in percent of the mean, as Tolerance of a criterionSpread.
type looserPlan struct {
	Criterion  string  `json:"criterion"`
	Tolerance  float64 `json:"tolerance"`
	Partitions int     `json:"partitions"`
	Bytes      int64   `json:"bytes"`
}

// criterionSpread is the spread of a criterion before and after a plan, and its
// tolerance, in percent of the mean: in the rack where it is the widest for a
// criterion of copies, over the cluster for one of leaders.
type criterionSpread struct {
	Name      string  `json:"name"`
	Tolerance float64 `json:"tolerance"`
	Before    float64 `json:"before"`
	After     float64 `json:"after"`
}

// percent writes a share as a percentage to a tenth.
func percent(v float64) float64 { return math.Round(v*1000) / 10 }

// spreadsOf gives the spreads of the criteria of a plan, over the brokers that
// do not leave.
func spreadsOf(pc placement.Cluster, list []placement.Move, by []placement.Criterion, leaving []int32) []criterionSpread {
	var out []criterionSpread
	for _, s := range placement.Spreads(pc, list, by, leaving...) {
		out = append(out, criterionSpread{s.Name, percent(s.Tolerance), percent(s.Before), percent(s.After)})
	}
	return out
}

// rated says whether criteria weigh the throughput of the partitions.
func rated(by []placement.Criterion) bool {
	return slices.ContainsFunc(by, func(c placement.Criterion) bool { return c.Name == placement.ByProduced || c.Name == placement.ByRead })
}

// sparesMuch says that a plan of less bytes spares a fifth of the bytes of a
// plan of more, or better.
func sparesMuch(less, more int64) bool { return more > 0 && less*5 <= more*4 }

// looserKey is the key of the wide plan: all the request that shapes the plan (the ceilings too, and the brokers they leave
// out now: the same ceiling leaves out others when the measures change), and the size of the cluster.
func looserKey(cluster string, b actionBody, pc placement.Cluster) string {
	var capped []int32
	for _, br := range pc.Brokers {
		if br.Capped {
			capped = append(capped, br.ID)
		}
	}
	key, _ := json.Marshal([]any{cluster, b.Kind, b.Criteria, b.Within, b.Avoid, b.CapCPU, b.CapNet, capped, len(pc.Partitions), len(pc.Brokers)})
	return string(key)
}

// looserOf plans a rebalance on criteria wider than by, to say what a wider
// tolerance would spare to the one of a plan that copies main.Bytes. It gives
// nil when nothing widens or the gain is small.
func looserOf(key string, pc placement.Cluster, by []placement.Criterion, main placementView) *looserPlan {
	wider, widened, ok := placement.Looser(by)
	if !ok {
		return nil
	}
	now := placementNow()
	looserKeepsMu.Lock()
	kept, found := looserKeeps[key]
	looserKeepsMu.Unlock()
	if !found || now.Sub(kept.at) > looserLife {
		list, _ := rebalanceWide(pc, wider...)
		kept = looserKept{count: len(list), at: now}
		for _, m := range list {
			kept.bytes += m.Bytes
		}
		looserKeepsMu.Lock()
		for k, e := range looserKeeps {
			if now.Sub(e.at) > looserLife {
				delete(looserKeeps, k)
			}
		}
		looserKeeps[key] = kept
		looserKeepsMu.Unlock()
	}
	if !sparesMuch(kept.bytes, main.Bytes) {
		return nil
	}
	return &looserPlan{widened.Name, percent(widened.Tolerance), kept.count, kept.bytes}
}

// leaderSpread is the gap between the brokers alive that lead the most and the
// fewest partitions, as a percentage of their mean.
type leaderSpread struct {
	Before float64 `json:"before"`
	After  float64 `json:"after"`
}

// evenLeaders is the spread of the leaders that a balance aims at.
const evenLeaders = 0.10

// election gives a partition back to its first replica.
type election struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	From      int32  `json:"from"`
	To        int32  `json:"to"`
}

// keptPlan is the last plan of moves shown on a cluster: sizes move under
// traffic, and computing it again would give another plan each time.
type keptPlan struct {
	fingerprint string
	moves       []placement.Move
	refused     []placement.Refusal
	partial     bool        // the plan stopped at the ceiling of partitions of a plan, or on the budget of its computation
	budget      bool        // ... and it is the budget
	elect       []keptElect // a demotion: the partitions whose first replica is already elsewhere, an election alone delivers them
}

// keptElect is an election of a demotion, with the leader and the replicas it was planned on: the election gives the
// leader to the first replica, and it must be the one that was seen.
type keptElect struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	Leader    int32   `json:"leader"`
	Replicas  []int32 `json:"replicas"`
}

// The plans kept: a preview must not overwrite another one of the same cluster, so each cluster keeps up to
// keptPlansPerCluster of them, by fingerprint, for keptPlanLife.
const (
	keptPlansPerCluster = 8
	keptPlanLife        = store.ApprovalTTL // an approval may come that long after the preview
	looserLife          = 2 * time.Minute
)

// placementNow is the clock of the kept plans, set by the tests.
var placementNow = time.Now

type keptEntry struct {
	plan keptPlan
	at   time.Time
}

var (
	keptPlans   = map[string][]keptEntry{} // by cluster, the oldest first
	keptPlansMu sync.Mutex
)

func keepPlan(cluster, fingerprint string, plan keptPlan) {
	plan.fingerprint = fingerprint
	keptPlansMu.Lock()
	defer keptPlansMu.Unlock()
	now := placementNow()
	list := slices.DeleteFunc(keptPlans[cluster], func(e keptEntry) bool {
		return e.plan.fingerprint == fingerprint || now.Sub(e.at) > keptPlanLife
	})
	list = append(list, keptEntry{plan, now})
	if len(list) > keptPlansPerCluster {
		list = list[len(list)-keptPlansPerCluster:]
	}
	keptPlans[cluster] = list
}

// keptPlanOf gives the plan of a cluster kept under a fingerprint, if it is not too old.
func keptPlanOf(cluster, fingerprint string) (keptPlan, bool) {
	keptPlansMu.Lock()
	defer keptPlansMu.Unlock()
	for _, e := range keptPlans[cluster] {
		if e.plan.fingerprint == fingerprint && placementNow().Sub(e.at) <= keptPlanLife {
			return e.plan, true
		}
	}
	return keptPlan{}, false
}

// rebalanceWide plans the wide rebalance; a variable so that a test counts the calls.
var rebalanceWide = placement.Rebalance

// looserKept is the wide plan of a request, kept a short while: the fingerprint of a preview changes with the moves,
// the request does not.
type looserKept struct {
	count int
	bytes int64
	at    time.Time
}

var (
	looserKeeps   = map[string]looserKept{}
	looserKeepsMu sync.Mutex
)

// planKeptFor gives the plan seen, with what it refused, when the cluster is
// still where it found it and every broker it goes to is still there.
func planKeptFor(cluster, fingerprint string, pc placement.Cluster) (keptPlan, bool) {
	if fingerprint == "" {
		return keptPlan{}, false
	}
	kept, found := keptPlanOf(cluster, fingerprint)
	if !found {
		return keptPlan{}, false
	}
	from := make(map[source.PartitionRef]placement.Partition, len(pc.Partitions))
	for _, p := range pc.Partitions {
		from[source.PartitionRef{Topic: p.Topic, Partition: p.ID}] = p
	}
	alive := make(map[int32]bool, len(pc.Brokers))
	for _, b := range pc.Brokers {
		alive[b.ID] = !b.Lost
	}
	for _, m := range kept.moves {
		p, found := from[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}]
		if !found || p.Moving || !slices.Equal(p.Replicas, m.From) {
			return keptPlan{}, false
		}
		for _, id := range m.To {
			if !alive[id] {
				return keptPlan{}, false
			}
		}
	}
	for _, e := range kept.elect {
		p, found := from[source.PartitionRef{Topic: e.Topic, Partition: e.Partition}]
		// A leader that moved since (already first, or elsewhere) is left to the election; only a changed order makes the plan stale.
		if !found || p.Moving || !slices.Equal(p.Replicas, e.Replicas) {
			return keptPlan{}, false
		}
	}
	return kept, true
}

// placementOf gives the engine a reading of the cluster: the failure domains,
// the disks, the size of the partitions, and the brokers lost that still hold
// replicas.
func (c *Cluster) placementOf(ctx context.Context, topo *source.Topology) (placement.Cluster, error) {
	known, err := c.hist.KnownBrokers(ctx, topo.At)
	if err != nil {
		return placement.Cluster{}, err
	}
	var pattern *regexp.Regexp
	if c.Cfg.Hosts.Pattern != "" {
		pattern, _ = regexp.Compile(c.Cfg.Hosts.Pattern)
	}
	// A broker's fullest directory: nothing says which one Kafka will pick, and
	// a sum would hide a full one behind an empty one.
	disks := map[int32]source.LogDir{}
	unknown := map[int32]bool{}
	for _, d := range topo.LogDirs {
		if d.Err != "" || d.Total <= 0 {
			unknown[d.Broker] = true
			continue
		}
		if w, ok := disks[d.Broker]; !ok || float64(d.Usable)/float64(d.Total) < float64(w.Usable)/float64(w.Total) {
			disks[d.Broker] = d
		}
	}
	broker := func(b source.Broker, lost bool) placement.Broker {
		out := placement.Broker{ID: b.ID, Rack: b.Rack, Lost: lost, DiskTotal: -1, DiskUsable: -1,
			Machine: model.MachineOf(model.Broker{ID: b.ID, Host: b.Host, Port: b.Port, Rack: b.Rack}, c.Cfg.Hosts, pattern)}
		if d, ok := disks[b.ID]; ok && !unknown[b.ID] {
			out.DiskTotal, out.DiskUsable = d.Total, d.Usable
		}
		return out
	}
	pc := placement.Cluster{Brokers: make([]placement.Broker, 0, len(topo.Brokers))}
	listed := map[int32]bool{}
	for _, b := range topo.Brokers {
		pc.Brokers = append(pc.Brokers, broker(b, false))
		listed[b.ID] = true
	}
	sizes := make(map[source.PartitionRef]int64, len(topo.ReplicaSizes))
	for _, s := range topo.ReplicaSizes {
		ref := source.PartitionRef{Topic: s.Topic, Partition: s.Partition}
		sizes[ref] = max(sizes[ref], s.Size)
	}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			for _, id := range p.Replicas {
				if !listed[id] {
					listed[id] = true
					b, ok := known[id]
					if !ok {
						b = source.Broker{ID: id}
					}
					pc.Brokers = append(pc.Brokers, broker(b, true))
				}
			}
			// ISR is always given, empty when nothing is in sync: nil would say that every replica is.
			pc.Partitions = append(pc.Partitions, placement.Partition{Topic: tp.Name, ID: p.ID, Replicas: p.Replicas, Leader: p.Leader, ISR: append([]int32{}, p.ISR...),
				Size: sizes[source.PartitionRef{Topic: tp.Name, Partition: p.ID}], Moving: len(p.Adding)+len(p.Removing) > 0})
		}
	}
	return pc, nil
}

// planMoves computes a job of moves: what moves, what each broker becomes, what
// stops it. The moves of the preview are the moves that run.
func planMoves(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	if err := placement.CheckCriteria(b.Criteria); err != nil {
		return nil, api.BadRequest(err.Error())
	}
	if err := checkCeilings(b); err != nil {
		return nil, err
	}
	pc, err := c.placementOf(ctx, topo)
	if err != nil {
		return nil, err
	}
	rate := b.Rate
	if rate == 0 && b.Kind == actRetry {
		rate = c.retryRate(ctx, b.Job)
	}
	if rate == 0 {
		rate = defaultRate
	}
	if rate < 0 {
		return nil, api.BadRequest("the throttle is a number of bytes per second")
	}
	p := &prepared{}
	if g, mib := c.Cfg.Actions.Guardrails, float64(rate)/(1<<20); mib < g.MinThrottle {
		guard(c, p, "guard_throttle_low", mibText(g.MinThrottle))
	} else if mib > g.MaxThrottle {
		guard(c, p, "guard_throttle_high", mibText(g.MaxThrottle))
	}
	compute, err := planOfKind(ctx, c, topo, b, p)
	if err != nil {
		return nil, err
	}
	// Ceilings of CPU and network are for the destinations of a rebalance and of a drain.
	var capped []cappedBroker
	if b.Kind == actRebalance || b.Kind == actDrain {
		var inactive []string
		var unmeasured []int32
		capped, inactive, unmeasured = c.ceilings(&pc, b)
		p.plan.Warnings = append(p.plan.Warnings, ceilingNotes(capped, inactive, unmeasured)...)
	}
	// A broker set aside receives nothing, as one over a ceiling.
	for i := range pc.Brokers {
		if slices.Contains(b.Avoid, pc.Brokers[i].ID) {
			pc.Brokers[i].Capped = true
		}
	}
	if rated(b.Criteria) {
		compacted, known, err := c.throughput(ctx, topo, &pc)
		if err != nil {
			return nil, err
		}
		if !known {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "throughput_unknown"})
		}
		if compacted > 0 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "throughput_compacted", Detail: strconv.Itoa(compacted)})
		}
	}
	kept, seen := planKeptFor(c.Cfg.ID, b.seen, pc)
	if !seen {
		kept.moves, kept.refused = compute(pc)
		kept.partial, kept.budget = p.partial, p.budget
	}
	list, refused := kept.moves, kept.refused
	view := viewOf(pc, list, rate)
	if kept.partial {
		// Said as such: the plan is a part of the work, a second plan made once it has run finds the rest.
		view.Partial = &partialPlan{Limit: rebalanceLimit, Budget: kept.budget}
		if kept.budget {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "plan_partial_budget"})
		} else {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "plan_partial", Detail: strconv.Itoa(rebalanceLimit)})
		}
	}
	// What is computed (the spreads, the looser plan) is the part; what is judged (the disks, the blockers) is the cluster.
	calc := pc
	if p.scope != nil {
		calc = p.scope.reduce(pc)
		view.Scope = p.scope.view(pc)
	}
	view.Avoid = b.Avoid
	view.Refused = groupRefused(refused)
	share, _, _ := c.moves.HeldShare(ctx, b.Kind, meanBytes(list))
	view.Estimate = estimateOf(pc, list, rate, share)
	view.Capped = capped
	// Partitions picked one by one go back though they changed since their job: said, one by one.
	if p.left != nil {
		n := 0
		for _, m := range list {
			if was := p.left[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}]; !slices.Equal(m.From, was) {
				if n++; n <= shownMoves {
					view.Since = append(view.Since, movedSince{m.Topic, m.Partition, was})
				}
			}
		}
		if n > 0 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "undo_moved_since", Detail: strconv.Itoa(n)})
		}
	}
	// Said at the preview only: a plan that runs is the plan seen, and the
	// execution does not need it twice.
	if b.Kind == actRebalance && b.seen == "" && view.Bytes > 0 {
		view.Looser = looserOf(looserKey(c.Cfg.ID, b, pc), calc, b.Criteria, view)
	}
	if by := b.Criteria; len(by) > 0 || b.Kind == actRebalance {
		if len(by) == 0 {
			by = placement.DefaultCriteria
		}
		// A drain, or a relocation of brokers, empties them: the spreads are
		// those of the brokers that stay.
		var leaving []int32
		switch {
		case b.Kind == actDrain:
			leaving = []int32{*b.Broker}
		case b.Kind == actMove && b.Topic == "" && len(b.Parts) == 0:
			leaving = b.From
		}
		view.Criteria = spreadsOf(calc, list, by, leaving)
	}
	p.plan.After, p.basis = view, struct {
		Moves []placement.Move
		Rate  int64
	}{list, rate}
	p.keep = func(fingerprint string) {
		keepPlan(c.Cfg.ID, fingerprint, kept)
	}
	blockers := moveBlockers(ctx, c, topo, pc, view, refused)
	// A return that copies nothing (the same brokers in another order) shares no throttle and no bandwidth with a move that is
	// going on elsewhere: what moves under it is skipped and counted by the return itself (undo_changed), not a blocker.
	if b.Kind == actUndo && len(list) > 0 && !slices.ContainsFunc(list, func(m placement.Move) bool { return !sameSet(m.From, m.To) }) {
		blockers = slices.DeleteFunc(blockers, func(n note) bool { return n.Code == "partitions_moving" || n.Code == "throttle_in_use" })
	}
	p.plan.Blockers = append(p.plan.Blockers, blockers...)
	p.plan.Blockers = append(p.plan.Blockers, c.factorBlockers(ctx, b.Kind, p.undone, list)...)
	p.plan.Warnings = append(p.plan.Warnings, moveWarnings(topo, pc, b, view, list)...)
	p.plan.Warnings = append(p.plan.Warnings, diskOverTarget(view, c.DiskTarget())...)
	// An undo of a larger factor takes copies away, as a smaller factor does; so does a retry of one.
	if b.Kind == actUndo || b.Kind == actRetry {
		if under, at, least := againstMinISR(topo, list); under > 0 {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "replication_below_min_isr", Detail: strconv.Itoa(int(least))})
		} else if at > 0 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "no_margin", Detail: strconv.Itoa(int(least))})
		}
	}
	c.validateMoves(ctx, p, b, itemsOf(list), rate)
	// The fingerprint is that of the plan seen; what runs is judged on the ISR of now: a return "ready only" does not give
	// the leaders to a first replica that left the ISR since the preview (the guard counted it, left as not ready).
	runs := list
	if b.ReadyOnly || b.Kind == actUndo {
		isr := make(map[source.PartitionRef][]int32, len(pc.Partitions))
		for _, x := range pc.Partitions {
			isr[source.PartitionRef{Topic: x.Topic, Partition: x.ID}] = x.ISR
		}
		runs = slices.DeleteFunc(slices.Clone(list), func(m placement.Move) bool {
			now, ok := isr[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}]
			// An undo is judged on its reorderings only (the same brokers in another order); ready_only on all it gives back.
			if b.Kind == actUndo && !b.ReadyOnly && (len(m.From) != len(m.To) || slices.Equal(m.From, m.To) || !sameSet(m.From, m.To)) {
				return false
			}
			return ok && len(m.To) > 0 && !slices.Contains(now, m.To[0])
		})
	}
	if b.Kind == actUndo && len(runs) == 0 && len(list) > 0 {
		// Everything to give back is left out (the first replica to lay down left the ISR): no job of nothing is started.
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	p.run = func(ctx context.Context) (any, error) {
		id, err := c.moves.Start(ctx, store.MoveJob{Kind: b.Kind, Target: p.plan.Target, Actor: b.actor, Rate: rate, Request: requestOf(b, rate), Partial: view.Partial != nil, EstimateLow: view.Estimate.low(), EstimateHigh: view.Estimate.high()}, itemsOf(runs), topo)
		if err != nil {
			return nil, err
		}
		return map[string]any{"job": id}, nil
	}
	return p, nil
}

// planOfKind says what a request moves, and sets what depends on its kind.
func planOfKind(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody, p *prepared) (func(placement.Cluster) ([]placement.Move, []placement.Refusal), error) {
	switch b.Kind {
	case actUndo:
		job, items, err := c.moves.Moved(ctx, b.Job)
		if errors.Is(err, store.ErrNotFound) {
			return nil, api.NotFound("unknown job")
		}
		if err != nil {
			return nil, err
		}
		p.plan.Target = "job:" + strconv.FormatInt(b.Job, 10)
		p.undone = &job
		// Back as asked as the way there: what had its name typed has it again.
		if c.destructiveOrigin(ctx, job) {
			p.plan.Destructive, p.plan.Confirm = true, strconv.FormatInt(b.Job, 10)
		}
		done := make([]placement.Move, len(items))
		for i, it := range items {
			done[i] = placement.Move{Topic: it.Topic, Partition: it.Partition, From: it.Before, To: it.After}
		}
		// Some partitions of the job, picked one by one: they go back whether they changed since or not.
		chosen := len(b.Parts) > 0
		if chosen {
			// The partitions of an undo belong to the job, which bounds them: the limits of a move do not apply.
			selected, target, err := chosenParts(topo, b.Parts, len(done), len(done))
			if err != nil {
				return nil, err
			}
			ofJob := make(map[source.PartitionRef]bool, len(done))
			for _, m := range done {
				ofJob[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}] = true
			}
			for _, x := range b.Parts {
				for _, id := range x.Partitions {
					if !ofJob[source.PartitionRef{Topic: x.Topic, Partition: id}] {
						return nil, api.BadRequest(fmt.Sprintf("partition %s/%d was not moved by job %d", x.Topic, id, b.Job))
					}
				}
			}
			done = slices.DeleteFunc(done, func(m placement.Move) bool { return !selected(placement.Partition{Topic: m.Topic, ID: m.Partition}) })
			p.left = make(map[source.PartitionRef][]int32, len(done))
			for _, m := range done {
				p.left[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}] = m.To
			}
			p.plan.Target += " " + target
		}
		if err := c.guardBack(job, topo, &done, b.ReadyOnly, chosen, p); err != nil {
			return nil, err
		}
		if err := c.leaveClaimed(ctx, job, topo, &done, chosen, p); err != nil {
			return nil, err
		}
		if err := c.guardBackOpen(ctx, job, topo, done, chosen, p); err != nil {
			return nil, err
		}
		return func(pc placement.Cluster) ([]placement.Move, []placement.Refusal) {
			undo := placement.Undo
			if chosen {
				undo = placement.UndoChosen
			}
			back, skipped := undo(pc, done)
			for _, s := range []struct {
				code string
				n    int
			}{{"undo_changed", skipped.Changed}, {"undo_breaks_rule", skipped.Rule}, {"undo_broker_lost", skipped.Lost}} {
				if s.n > 0 {
					p.plan.Warnings = append(p.plan.Warnings, note{Code: s.code, Detail: strconv.Itoa(s.n)})
				}
			}
			return back, nil
		}, nil
	case actRetry:
		return planRetry(ctx, c, topo, b, p)
	case actRebalance:
		sel, err := c.scopeOf(topo, b.Within)
		if err != nil {
			return nil, err
		}
		for _, id := range b.Avoid {
			if !slices.ContainsFunc(topo.Brokers, func(x source.Broker) bool { return x.ID == id }) {
				return nil, api.BadRequest("unknown broker " + strconv.Itoa(int(id)))
			}
		}
		p.scope = sel
		p.plan.Target = c.Cfg.ID
		if sel != nil {
			p.plan.Target = sel.target()
		}
		p.plan.Destructive, p.plan.Confirm = true, c.Cfg.ID
		return func(pc placement.Cluster) ([]placement.Move, []placement.Refusal) {
			if sel != nil {
				pc = sel.reduce(pc)
			}
			moves, refused, partial := placement.RebalanceWhy(pc, rebalanceLimit, b.Criteria...)
			p.partial, p.budget = partial != "", partial == placement.PartialBudget
			return moves, refused
		}, nil
	case actDrain:
		if b.Broker == nil {
			return nil, api.BadRequest("broker is required")
		}
		id := *b.Broker
		p.plan.Target = "broker:" + strconv.Itoa(int(id))
		p.plan.Destructive, p.plan.Confirm = true, strconv.Itoa(int(id))
		return func(pc placement.Cluster) ([]placement.Move, []placement.Refusal) {
			return placement.Drain(pc, id, b.Criteria...)
		}, nil
	case actReplication:
		tp, err := existing(topo, b.Topic)
		if err != nil {
			return nil, err
		}
		if b.Replication < 1 {
			return nil, api.BadRequest("replication starts at 1")
		}
		p.plan.Target = b.Topic
		guardSize(c, p, 0, b.Replication)
		switch {
		case int32(b.Replication) < tp.MinISR:
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "replication_below_min_isr", Detail: strconv.Itoa(int(tp.MinISR))})
		case int32(b.Replication) == tp.MinISR:
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "no_margin", Detail: strconv.Itoa(int(tp.MinISR))})
		}
		return func(pc placement.Cluster) ([]placement.Move, []placement.Refusal) {
			return placement.Resize(pc, func(x placement.Partition) bool { return x.Topic == b.Topic }, int(b.Replication), b.Criteria...)
		}, nil
	}
	if len(b.From) == 0 {
		return nil, api.BadRequest("from is required: the brokers the replicas leave")
	}
	if len(b.Parts) > 0 && (b.Topic != "" || b.Partition != nil || len(b.Only) > 0) {
		return nil, api.BadRequest("parts replaces topic, partition and only: send one or the other")
	}
	if (b.Partition != nil || len(b.Only) > 0) && b.Topic == "" {
		return nil, api.BadRequest("a partition belongs to a topic")
	}
	if len(b.Brokers) == 0 {
		return nil, api.BadRequest("brokers are required: where the replicas may go")
	}
	for _, id := range b.Brokers {
		if !slices.ContainsFunc(topo.Brokers, func(x source.Broker) bool { return x.ID == id }) {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "broker_unknown", Detail: strconv.Itoa(int(id))})
		}
	}
	// A broker, or a topic and maybe some of its partitions.
	selected := func(placement.Partition) bool { return true }
	if len(b.Parts) > 0 {
		var err error
		if selected, p.plan.Target, err = chosenParts(topo, b.Parts, maxPartsTopics, maxPartsPartitions); err != nil {
			return nil, err
		}
	} else if b.Topic == "" {
		ids := make([]string, len(b.From))
		for i, id := range b.From {
			ids[i] = strconv.Itoa(int(id))
		}
		p.plan.Target = "broker:" + strings.Join(ids, ",")
	} else {
		tp, err := existing(topo, b.Topic)
		if err != nil {
			return nil, err
		}
		p.plan.Target = b.Topic
		// One partition or a list, the same way: none (only absent: checkFields refuses an empty list) is the whole topic.
		ids := slices.Clone(b.Only)
		if b.Partition != nil {
			ids = append(ids, *b.Partition)
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
		known := make(map[int32]bool, len(tp.Partitions))
		for _, x := range tp.Partitions {
			known[x.ID] = true
		}
		chosen := make(map[int32]bool, len(ids))
		for _, id := range ids {
			if !known[id] {
				return nil, api.NotFound("unknown partition")
			}
			chosen[id] = true
		}
		if len(ids) > 0 {
			p.plan.Target += "/" + ranges(ids)
		}
		selected = func(x placement.Partition) bool {
			return x.Topic == b.Topic && (len(chosen) == 0 || chosen[x.ID])
		}
	}
	return func(pc placement.Cluster) ([]placement.Move, []placement.Refusal) {
		return placement.Relocate(pc, selected, b.From, b.Brokers, b.Criteria...)
	}, nil
}

const (
	// maxPartsTopics and maxPartsPartitions bound what a move names by hand.
	maxPartsTopics     = 100
	maxPartsPartitions = 10_000
)

// chosenParts checks the partitions of several topics that a move takes, and gives
// what selects them and the target that names them all, topic by topic: t1/0-3 t2/5. It names
// at most maxTopics topics and maxPartitions partitions: those of a move, the size of the job
// for an undo.
func chosenParts(topo *source.Topology, parts []topicParts, maxTopics, maxPartitions int) (func(placement.Partition) bool, string, error) {
	if len(parts) > maxTopics {
		return nil, "", api.BadRequest("parts names more than " + strconv.Itoa(maxTopics) + " topics")
	}
	chosen := make(map[string]map[int32]bool, len(parts))
	names := make([]string, 0, len(parts))
	total := 0
	for _, x := range parts {
		tp := topo.Topic(x.Topic)
		switch {
		case tp == nil:
			return nil, "", api.BadRequest("unknown topic: " + x.Topic)
		case chosen[x.Topic] != nil:
			return nil, "", api.BadRequest("topic named twice in parts: " + x.Topic)
		case len(x.Partitions) == 0:
			return nil, "", api.BadRequest("no partition chosen for " + x.Topic)
		}
		known := make(map[int32]bool, len(tp.Partitions))
		for _, y := range tp.Partitions {
			known[y.ID] = true
		}
		set := make(map[int32]bool, len(x.Partitions))
		for _, id := range x.Partitions {
			switch {
			case !known[id]:
				return nil, "", api.BadRequest(fmt.Sprintf("unknown partition: %s/%d", x.Topic, id))
			case set[id]:
				return nil, "", api.BadRequest(fmt.Sprintf("partition named twice in parts: %s/%d", x.Topic, id))
			}
			set[id] = true
		}
		if total += len(set); total > maxPartitions {
			return nil, "", api.BadRequest("parts names more than " + strconv.Itoa(maxPartitions) + " partitions")
		}
		ids := slices.Sorted(maps.Keys(set))
		chosen[x.Topic] = set
		names = append(names, x.Topic+"/"+ranges(ids))
	}
	return func(x placement.Partition) bool { return chosen[x.Topic][x.ID] }, strings.Join(names, " "), nil
}

// movedSince is a partition that an undo takes back although it changed since its job, and where the job had left it.
type movedSince struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	Left      []int32 `json:"left"`
}

// shownRuns bounds the runs of partitions that a target names.
const shownRuns = 10

// ranges writes partitions sorted without repeats in runs, 0-5,9, and past
// the first shownRuns runs how many partitions are left: …,16,18,+11.
func ranges(ids []int32) string {
	var runs []string
	for i := 0; i < len(ids); {
		if len(runs) == shownRuns {
			runs = append(runs, "+"+strconv.Itoa(len(ids)-i))
			break
		}
		j := i
		for j+1 < len(ids) && ids[j+1] == ids[j]+1 {
			j++
		}
		if j == i {
			runs = append(runs, strconv.Itoa(int(ids[i])))
		} else {
			runs = append(runs, fmt.Sprintf("%d-%d", ids[i], ids[j]))
		}
		i = j + 1
	}
	return strings.Join(runs, ",")
}

// mibText writes a throttle in MiB/s as typed: 10, 0.5.
func mibText(mib float64) string { return strconv.FormatFloat(mib, 'f', -1, 64) }

// viewOf sums a plan up. The time is the broker that receives the most, at the
// throttle: a floor, a lot starting only when another ends.
func viewOf(pc placement.Cluster, list []placement.Move, rate int64) placementView {
	all := placement.Balance(pc, list)
	view := placementView{Partitions: len(list), Rate: rate, Moves: list[:min(len(list), shownMoves)], BetweenRacks: placement.Across(pc, list)}
	for _, m := range list {
		view.Bytes += m.Bytes
	}
	var most int64
	for _, b := range all {
		most = max(most, b.BytesIn)
	}
	view.Seconds = most / rate
	view.Brokers, view.Untouched = touchedOf(pc, all)
	return view
}

func moveBlockers(ctx context.Context, c *Cluster, topo *source.Topology, pc placement.Cluster, view placementView, refused []placement.Refusal) []note {
	var out []note
	if job, err := c.moves.Active(ctx); err != nil {
		// Without the jobs, neither a job running nor another tool at work
		// can be ruled out.
		out = append(out, note{Code: "jobs_unknown", Detail: err.Error()})
	} else if job != nil {
		out = append(out, note{Code: "move_job_running", Detail: strconv.FormatInt(job.ID, 10)})
	} else {
		// Another tool at work shares the throttle of the brokers: ours would
		// replace its rate, and take it off at the end.
		moving := 0
		for i := range pc.Partitions {
			if pc.Partitions[i].Moving {
				moving++
			}
		}
		if moving > 0 {
			out = append(out, note{Code: "partitions_moving", Detail: strconv.Itoa(moving)})
		}
	}
	if len(refused) > 0 {
		f := refused[0]
		out = append(out, note{Code: "plan_refused", Detail: fmt.Sprintf("%d: %s/%d %s", len(refused), f.Topic, f.Partition, f.Reason)})
	}
	for _, id := range placement.Overfull(view.Brokers) {
		out = append(out, note{Code: "disk_would_fill", Detail: strconv.Itoa(int(id))})
	}
	if view.Partitions == 0 && len(refused) == 0 {
		out = append(out, note{Code: "no_change"})
	}
	// A rate alone does nothing, and a broker lost during a job may keep one.
	for i := range topo.Topics {
		if slices.ContainsFunc(source.ThrottleKeys[2:], func(key string) bool { _, set := topo.Topics[i].Config[key]; return set }) {
			out = append(out, note{Code: "throttle_in_use", Detail: topo.Topics[i].Name})
			break
		}
	}
	return out
}

func moveWarnings(topo *source.Topology, pc placement.Cluster, b actionBody, view placementView, list []placement.Move) []note {
	var out []note
	if b.Kind == actDrain && topo.Quorum != nil && slices.Contains(topo.Quorum.Voters, *b.Broker) {
		out = append(out, note{Code: "broker_is_voter", Detail: strconv.Itoa(int(*b.Broker))})
	}
	if b.Kind == actMove {
		if n := mended(b.From, list); n > 0 {
			out = append(out, note{Code: "copies_put_right", Detail: strconv.Itoa(n)})
		}
	}
	sized := make(map[source.PartitionRef]bool, len(topo.ReplicaSizes))
	for _, s := range topo.ReplicaSizes {
		sized[source.PartitionRef{Topic: s.Topic, Partition: s.Partition}] = true
	}
	if slices.ContainsFunc(list, func(m placement.Move) bool {
		return !sized[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}]
	}) {
		out = append(out, note{Code: "sizes_unknown"})
	}
	var blind []string
	for _, x := range view.Brokers {
		if x.In > 0 && x.DiskPercent < 0 {
			blind = append(blind, strconv.Itoa(int(x.ID)))
		}
	}
	if len(blind) > 0 {
		out = append(out, note{Code: "disk_unknown", Detail: strings.Join(blind, ", ")})
	}
	for _, m := range list {
		if crosses(pc, m) {
			out = append(out, note{Code: "crosses_racks"})
			break
		}
	}
	return out
}

// againstMinISR counts the moves that take copies away down to, or under, the
// min.insync.replicas of their topic, and gives the highest one concerned.
func againstMinISR(topo *source.Topology, list []placement.Move) (under, at int, least int32) {
	minOf := make(map[string]int32, len(topo.Topics))
	for i := range topo.Topics {
		minOf[topo.Topics[i].Name] = topo.Topics[i].MinISR
	}
	for _, m := range list {
		n, floor := int32(len(m.To)), minOf[m.Topic]
		if len(m.To) >= len(m.From) || n > floor {
			continue
		}
		if n < floor {
			under++
		} else {
			at++
		}
		least = max(least, floor)
	}
	return under, at, least
}

// mended counts the moves of a relocation where a copy that was not asked to
// leave leaves too: a partition put right, or a copy on a lost broker.
func mended(from []int32, list []placement.Move) int {
	n := 0
	for _, m := range list {
		for i, id := range m.From {
			if i < len(m.To) && m.To[i] != id && !slices.Contains(from, id) {
				n++
				break
			}
		}
	}
	return n
}

// crosses says that a move copies from one rack to another.
func crosses(pc placement.Cluster, m placement.Move) bool {
	count := func(ids []int32) map[string]int {
		out := map[string]int{}
		for _, id := range ids {
			if i := slices.IndexFunc(pc.Brokers, func(b placement.Broker) bool { return b.ID == id }); i >= 0 {
				out[pc.Brokers[i].Rack]++
			}
		}
		return out
	}
	from, to := count(m.From), count(m.To)
	for rack, n := range to {
		if n > from[rack] {
			return true
		}
	}
	return false
}

func itemsOf(list []placement.Move) []store.MoveItem {
	items := make([]store.MoveItem, len(list))
	for i, m := range list {
		items[i] = store.MoveItem{Topic: m.Topic, Partition: m.Partition, Before: m.From, After: m.To, Bytes: m.Bytes}
	}
	return items
}

// planLeaders computes a preferred election, of a topic or of the cluster. A
// partition whose first replica is out of the ISR has nobody to give it back to.
func planLeaders(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	if b.Away != nil {
		return planDemote(ctx, c, topo, b)
	}
	pc, err := c.placementOf(ctx, topo)
	if err != nil {
		return nil, err
	}
	if b.Topic != "" {
		if _, err := existing(topo, b.Topic); err != nil {
			return nil, err
		}
	}
	p := &prepared{plan: planOut{Target: b.Topic}}
	if b.Topic == "" {
		p.plan.Target = c.Cfg.ID
	}
	if job, err := c.moves.Active(ctx); err == nil && job != nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "move_job_running", Detail: strconv.FormatInt(job.ID, 10)})
	}
	if b.Balance {
		return planBalance(c, topo, pc, b, p), nil
	}
	var elect []source.PartitionRef
	var pseudo []placement.Move
	var changed []election
	outOfISR := 0
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if b.Topic != "" && tp.Name != b.Topic {
			continue
		}
		for j := range tp.Partitions {
			x := &tp.Partitions[j]
			switch x.Away() {
			case source.AwayNone:
				continue
			case source.AwayWaiting:
				outOfISR++
				continue
			}
			elect = append(elect, source.PartitionRef{Topic: tp.Name, Partition: x.ID})
			pseudo = append(pseudo, placement.Move{Topic: tp.Name, Partition: x.ID, From: x.Replicas, To: x.Replicas})
			if len(changed) < shownMoves {
				changed = append(changed, election{Topic: tp.Name, Partition: x.ID, From: x.Leader, To: x.Replicas[0]})
			}
		}
	}
	view := placementView{Partitions: len(elect), Moves: []placement.Move{}, Elections: changed}
	view.Brokers, view.Untouched = touchedOf(pc, placement.Balance(pc, pseudo))
	p.plan.After, p.basis = view, elect
	if len(elect) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	if outOfISR > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "preferred_out_of_isr", Detail: strconv.Itoa(outOfISR)})
	}
	p.run = func(ctx context.Context) (any, error) {
		return c.elect(ctx, elect)
	}
	return p, nil
}

// planBalance reorders the replicas of the partitions, of a topic or of the
// cluster, the same brokers in each, so that the preferred leaders spread over
// the brokers alive, then elects them: a job whose moves copy nothing and which
// elects at its end, and at once the election of the partitions that keep their
// order but not their preferred leader. A partition with a copy out of the ISR
// keeps its order: its first replica could not take the lead.
func planBalance(c *Cluster, topo *source.Topology, pc placement.Cluster, b actionBody, p *prepared) *prepared {
	type state struct {
		leader int32
		isr    []int32
		whole  bool
	}
	now := map[source.PartitionRef]state{}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if b.Topic != "" && tp.Name != b.Topic {
			continue
		}
		for _, x := range tp.Partitions {
			now[source.PartitionRef{Topic: tp.Name, Partition: x.ID}] = state{x.Leader, x.ISR, len(x.ISR) >= len(x.Replicas)}
		}
	}
	scope := placement.Cluster{Brokers: pc.Brokers}
	apart := 0
	for _, x := range pc.Partitions {
		s, in := now[source.PartitionRef{Topic: x.Topic, Partition: x.ID}]
		if !in {
			continue
		}
		if !s.whole && !x.Moving && len(x.Replicas) > 1 {
			x.Moving = true
			apart++
		}
		scope.Partitions = append(scope.Partitions, x)
	}
	list := placement.Leaders(scope, func(placement.Partition) bool { return true })
	reordered := make(map[source.PartitionRef]bool, len(list))
	for _, m := range list {
		reordered[source.PartitionRef{Topic: m.Topic, Partition: m.Partition}] = true
	}
	var elect []source.PartitionRef
	var pseudo []placement.Move
	var changed []election
	for _, x := range scope.Partitions {
		ref := source.PartitionRef{Topic: x.Topic, Partition: x.ID}
		s := now[ref]
		if reordered[ref] || len(x.Replicas) == 0 || s.leader == x.Replicas[0] || !slices.Contains(s.isr, x.Replicas[0]) {
			continue
		}
		elect = append(elect, ref)
		pseudo = append(pseudo, placement.Move{Topic: x.Topic, Partition: x.ID, From: x.Replicas, To: x.Replicas})
		if len(changed) < shownMoves {
			changed = append(changed, election{Topic: x.Topic, Partition: x.ID, From: s.leader, To: x.Replicas[0]})
		}
	}
	balance := placement.Balance(scope, append(slices.Clone(list), pseudo...))
	var before, after []int
	for _, br := range balance {
		if i := slices.IndexFunc(pc.Brokers, func(x placement.Broker) bool { return x.ID == br.ID }); i >= 0 && !pc.Brokers[i].Lost {
			before, after = append(before, br.Leaders), append(after, br.LeadersTo)
		}
	}
	spread := placement.Spread(after)
	view := placementView{Partitions: len(list), Elected: len(elect), Moves: list[:min(len(list), shownMoves)], Elections: changed,
		Spread: &leaderSpread{Before: percent(placement.Spread(before)), After: percent(spread)}}
	view.Brokers, view.Untouched = touchedOf(pc, balance)
	p.plan.After = view
	p.basis = struct {
		Moves []placement.Move
		Elect []source.PartitionRef
	}{list, elect}
	if len(list)+len(elect) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	if spread > evenLeaders {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "leaders_uneven", Detail: strconv.FormatFloat(percent(spread), 'f', 0, 64)})
	}
	if apart > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "leaders_out_of_isr", Detail: strconv.Itoa(apart)})
	}
	p.run = func(ctx context.Context) (any, error) {
		out := &electOutcome{Status: "done", Refused: []cancelRefusal{}}
		if len(elect) > 0 {
			var err error
			out, err = c.elect(ctx, elect)
			var all *allRefused
			switch {
			case errors.As(err, &all) && len(list) > 0:
				// Nothing elected, but the job is wanted all the same: it ends as a job, never as a refusal.
			case err != nil || out.cut():
				// The election was cut: the job does not start, as when it failed outright.
				if out != nil {
					out.NotStarted = len(list)
				}
				return out, err
			}
		}
		// A change of order copies nothing: the job has no throttle to set.
		if len(list) > 0 {
			id, err := c.moves.Start(ctx, store.MoveJob{Kind: b.Kind, Target: p.plan.Target, Actor: b.actor}, itemsOf(list), topo)
			if err != nil {
				if out.Elected > 0 || out.Unknown > 0 {
					// Something was elected, or may have been: the result says it, with the reason of the job.
					if out.Status == "done" {
						out.Status = "partial"
					}
					out.NotStarted, out.JobError = len(list), err.Error()
					return out, nil
				}
				return out, err
			}
			out.Job = id
		}
		return out, nil
	}
	return p
}

// registerMoves adds the routes of the jobs of moves.
func registerMoves(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/load", api.Reader, h.load)
	s.Handle("GET /api/v1/clusters/{id}/moves", api.Reader, h.moveJobs)
	s.Handle("GET /api/v1/clusters/{id}/moves/outside", api.Reader, h.outside)
	s.Handle("GET /api/v1/clusters/{id}/leadership-away", api.Reader, h.leadershipAway)
	s.Handle("GET /api/v1/clusters/{id}/moves/{job}", api.Reader, h.moveJob)
	s.Handle("GET /api/v1/clusters/{id}/moves/{job}/undoable", api.Operator, h.undoable)
	s.Handle("POST /api/v1/clusters/{id}/moves/{job}/pause", api.Operator, h.moveCommand((*moves.Runner).Pause, false))
	s.Handle("POST /api/v1/clusters/{id}/moves/{job}/resume", api.Operator, h.moveCommand((*moves.Runner).Resume, false))
	s.Handle("POST /api/v1/clusters/{id}/moves/{job}/cancel", api.Operator, h.moveCommand((*moves.Runner).Cancel, true))
	s.Handle("POST /api/v1/clusters/{id}/moves/{job}/rate", api.Operator, h.moveRate)
	s.Handle("POST /api/v1/clusters/{id}/moves/{job}/concurrency", api.Operator, h.moveConcurrency)
}

// jobID reads the job of a path.
func (h *handlers) jobID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("job"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("a job is a number"))
		return 0, false
	}
	return id, true
}

func (h *handlers) moveJobs(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	jobs, err := h.s.Store().MoveJobs(r.Context(), c.Cfg.ID, jobsListed)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The job that is not over says when it should end: the estimate of the screen of the job, from the last capture.
	out := make([]moveJobOut, len(jobs))
	for i, j := range jobs {
		out[i].MoveJob = j
		if j.Active() && c.moves != nil {
			if p, _, _, err := c.moves.Progress(r.Context(), j); err == nil {
				out[i].ETA = p.ETA
			}
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []moveJobOut `json:"items"`
	}{out})
}

func (h *handlers) moveJob(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, ok := h.jobID(w, r)
	if !ok {
		return
	}
	job, err := h.s.Store().MoveJobByID(r.Context(), c.Cfg.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, api.NotFound("unknown job"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	short := q.Get("rows") == "short"
	most := store.MaxAuditPage
	if short {
		most = maxShortMoveRows
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit <= 0 || limit > most {
		limit = 200
	}
	var broker *int32
	if q.Has("broker") {
		id, err := strconv.ParseInt(q.Get("broker"), 10, 32)
		if err != nil || id < 0 {
			h.s.Fail(w, r, api.BadRequest("broker is the id of a broker"))
			return
		}
		b := int32(id)
		broker = &b
	}
	var items []store.MoveItem
	if broker != nil {
		items, err = h.s.Store().MoveItemsOfBroker(r.Context(), id, q.Get("state"), q.Get("error"), *broker, limit, max(offset, 0))
	} else {
		items, err = h.s.Store().MoveItemsFailing(r.Context(), id, q.Get("state"), q.Get("error"), limit, max(offset, 0))
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	page := struct {
		Job      store.MoveJob `json:"job"`
		Items    []moveItemOut `json:"items"`
		Progress *MoveProgress `json:"progress,omitempty"`
		Summary  *moveSummary  `json:"summary,omitempty"`
		Scope    *jobScopeOut  `json:"scope,omitempty"`
		// Failures groups the failed partitions of the job by their error.
		Failures []store.MoveFailure `json:"failures,omitempty"`
	}{Job: job, Items: make([]moveItemOut, len(items))}
	if !short && job.Counts[store.ItemFailed] > 0 {
		if broker != nil {
			page.Failures, err = h.s.Store().MoveFailuresOfBroker(r.Context(), id, *broker)
		} else {
			page.Failures, err = h.s.Store().MoveFailures(r.Context(), id)
		}
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	for i, it := range items {
		page.Items[i].MoveItem = it
	}
	if !short {
		page.Scope = c.jobScopeOf(job)
	}
	if !short && c.moves != nil {
		if page.Progress, page.Summary, err = c.moveProgress(r.Context(), job, page.Items, q.Get("series") == "1"); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	// The progress stands on the whole job; only the counts that page the list are the broker's.
	if broker != nil {
		if err := h.s.Store().CountMoveJobOfBroker(r.Context(), &page.Job, *broker); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	if !short {
		api.WriteJSON(w, http.StatusOK, page)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Job   store.MoveJob `json:"job"`
		Items []moveRow     `json:"items"`
	}{page.Job, c.moveRows(items)})
}

// moveRows cuts the lines short. The progress of the job is not worked out for them: the screen reads it apart and more
// often, and only the copied bytes of the partitions in progress come from the last capture.
func (c *Cluster) moveRows(items []store.MoveItem) []moveRow {
	var moving []store.MoveItem
	for _, it := range items {
		if it.State == store.ItemMoving {
			moving = append(moving, it)
		}
	}
	var copied map[source.PartitionRef]int64
	if c.moves != nil && len(moving) > 0 {
		var sizes []source.ReplicaSize
		if t := c.moves.Capture(); t != nil {
			sizes = t.ReplicaSizes
		}
		_, copied, _ = moves.Copied(0, moving, sizes)
	}
	out := make([]moveRow, len(items))
	for i, it := range items {
		out[i] = moveRow{Topic: it.Topic, Partition: it.Partition, Before: it.Before, After: it.After, Bytes: it.Bytes, State: it.State, Error: it.Error}
		if n, ok := copied[source.PartitionRef{Topic: it.Topic, Partition: it.Partition}]; ok && it.State == store.ItemMoving {
			out[i].Copied = &n
		}
	}
	return out
}

// maxShortMoveRows bounds a page of rows=short: a rebalance plans 5,000 partitions at most.
const maxShortMoveRows = 10_000

// moveRow is a line of a job asked with rows=short.
type moveRow struct {
	Topic     string  `json:"t"`
	Partition int32   `json:"p"`
	Before    []int32 `json:"before"`
	After     []int32 `json:"after"`
	Bytes     int64   `json:"bytes"`
	Copied    *int64  `json:"copied,omitempty"`
	State     string  `json:"state"`
	Error     string  `json:"error,omitempty"`
}

// moveCommand runs what an operator asks of a job: the job follows at once, the
// cluster at the next step. A cancel only undoes: it goes through on a cluster
// closed again to actions, or a job left there would keep its throttle on the
// brokers for good.
func (h *handlers) moveCommand(do func(m *moves.Runner, ctx context.Context, actor string, id int64) error, undo bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var c *Cluster
		var ok bool
		if undo {
			c, ok = h.cluster(w, r)
			ok = ok && h.notChanged(w, r, c)
		} else {
			c, ok = h.readyToWrite(w, r)
		}
		if !ok {
			return
		}
		id, ok := h.jobID(w, r)
		if !ok {
			return
		}
		h.moveDone(w, r, do(c.moves, r.Context(), h.s.User(r).Name, id))
	}
}

func (h *handlers) moveRate(w http.ResponseWriter, r *http.Request) {
	c, ok := h.readyToWrite(w, r)
	if !ok {
		return
	}
	id, ok := h.jobID(w, r)
	if !ok {
		return
	}
	var body struct {
		Rate int64 `json:"rate"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if body.Rate <= 0 {
		h.s.Fail(w, r, api.BadRequest("the throttle is a number of bytes per second"))
		return
	}
	// A job keeps to strict guardrails as its plan did.
	if g, mib := c.Cfg.Actions.Guardrails, float64(body.Rate)/(1<<20); g.Strict && (mib < g.MinThrottle || mib > g.MaxThrottle) {
		h.s.Fail(w, r, api.BadRequest(fmt.Sprintf("the guardrails of this cluster keep the throttle between %s and %s MiB/s", mibText(g.MinThrottle), mibText(g.MaxThrottle))))
		return
	}
	h.moveDone(w, r, c.moves.SetRate(r.Context(), h.s.User(r).Name, id, body.Rate))
}

// moveConcurrency sets how many moves a broker takes at once, from the next lot of the job.
func (h *handlers) moveConcurrency(w http.ResponseWriter, r *http.Request) {
	c, ok := h.readyToWrite(w, r)
	if !ok {
		return
	}
	id, ok := h.jobID(w, r)
	if !ok {
		return
	}
	var body struct {
		PerBroker int `json:"per_broker"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	err := c.moves.SetPerBroker(r.Context(), h.s.User(r).Name, id, body.PerBroker)
	if errors.Is(err, moves.ErrPerBroker) {
		h.s.Fail(w, r, api.BadRequest("a broker takes 1, 2, 3, 5 or 10 moves at once"))
		return
	}
	h.moveDone(w, r, err)
}

func (h *handlers) moveDone(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrNotFound):
		h.s.Fail(w, r, api.NotFound("unknown job"))
	case errors.Is(err, moves.ErrState):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "move_state", err.Error()))
	default:
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "action_failed", err.Error()))
	}
}

// undoTopic is what an undo can take back of a topic: the partitions its job moved to the
// end, and among them those that are not where the job left them.
type undoTopic struct {
	Topic      string  `json:"topic"`
	Partitions []int32 `json:"partitions"`
	Moved      []int32 `json:"moved,omitempty"`
}

// undoable says, topic by topic, the partitions of a job that an undo can take back, and which
// of them have changed since (a move under way counts): what fills the form of a partial undo
// before any plan. A partition that is gone from the cluster is not offered. For an operator, as the
// form is.
func (h *handlers) undoable(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, ok := h.jobID(w, r)
	if !ok {
		return
	}
	job, items, err := c.moves.Moved(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, api.NotFound("unknown job"))
		return
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The last reading of the collection, not a new one from the brokers: the form only marks what
	// moved, and the preview that follows reads the cluster afresh.
	topo := c.coll.Latest().Topology
	if topo == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	// A reading older than the end of the job may still show a partition where it was, or on its
	// way: that is the job itself, not a move since.
	older := job.Ended > 0 && topo.At < job.Ended
	by := map[string]*undoTopic{}
	for _, it := range items {
		tp := topo.Topic(it.Topic)
		if tp == nil {
			continue
		}
		i := slices.IndexFunc(tp.Partitions, func(x source.Partition) bool { return x.ID == it.Partition })
		if i < 0 {
			continue
		}
		x := tp.Partitions[i]
		u := by[it.Topic]
		if u == nil {
			u = &undoTopic{Topic: it.Topic}
			by[it.Topic] = u
		}
		u.Partitions = append(u.Partitions, it.Partition)
		moved := len(x.Adding)+len(x.Removing) > 0 || !slices.Equal(x.Replicas, it.After)
		if moved && older && (slices.Equal(x.Replicas, it.Before) || len(x.Adding)+len(x.Removing) > 0) {
			moved = false
		}
		if moved {
			u.Moved = append(u.Moved, it.Partition)
		}
	}
	out := make([]undoTopic, 0, len(by))
	for _, name := range slices.Sorted(maps.Keys(by)) {
		u := by[name]
		slices.Sort(u.Partitions)
		slices.Sort(u.Moved)
		out = append(out, *u)
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Topics []undoTopic `json:"topics"`
	}{out})
}
