package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"time"

	"koncierge/internal/operations"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// aroundWait is what is added to the pace of the collection before what happened near an operation is worked out.
const aroundWait = time.Minute

// aroundBrokerLimit is the size of a page of events read for one window; aroundPages the pages read at most for one set of types.
const (
	aroundBrokerLimit = 2000
	aroundPages       = 10
)

// readPages reads all the events of the types over [from, until], page by page, at most aroundPages. whole is false when more
// remain: what was read is kept, and the caller says the rest unknown.
func readPages(ctx context.Context, h aroundHistory, from, until int64, types []string) (evs []store.Event, whole bool, err error) {
	var cur *store.EventCursor
	for range aroundPages {
		page, next, err := h.Events(ctx, from, until, types, aroundBrokerLimit, cur)
		if err != nil {
			return nil, false, err
		}
		evs = append(evs, page...)
		if next == nil {
			return evs, true, nil
		}
		cur = next
	}
	return evs, false, nil
}

// aroundBudget is the time one calculation may take; past it, the calculation is taken up later.
var aroundBudget = 5 * time.Second

// aroundHistory is what the work reads of the history of a cluster (store.History): never the cluster itself.
type aroundHistory interface {
	EventTally(ctx context.Context, from, to, until int64, bySubject []string) (store.EventTally, error)
	RebalanceCounts(ctx context.Context, from, to int64) (map[string]int, bool, error)
	Events(ctx context.Context, from, to int64, types []string, limit int, before *store.EventCursor) ([]store.Event, *store.EventCursor, error)
}

var _ aroundHistory = (*store.History)(nil)

// aroundSources is everything the work reads: the history of the cluster, the journal of audit and the jobs, all of the store, and
// never the cluster. A source that is absent is a nil interface, which newAroundSources guarantees (a nil *store.History put in an
// interface would not be nil, and would fail at the first call).
type aroundSources struct {
	Cluster string
	History aroundHistory
	Audit   GestureReader
	Jobs    JobReader
}

// newAroundSources is the only way to make aroundSources from the store: an absent history or store gives a nil interface.
func newAroundSources(cluster string, h *store.History, st *store.Store) aroundSources {
	src := aroundSources{Cluster: cluster}
	if h != nil {
		src.History = h
	}
	if st != nil {
		src.Audit, src.Jobs = st, st
	}
	return src
}

// aroundDue is the date from which the changes of the window of an operation that ended at ended have all been read: the slowest of
// the topology, the configurations as set, the advice for the configurations and the pace in force, then a minute.
func aroundDue(ended int64, topology, configSet, advice, paced time.Duration) int64 {
	return ended + max(topology, configSet, advice, paced).Milliseconds() + aroundWait.Milliseconds()
}

// aroundMargin is the tolerance between the events of one restart: at least 60 s, and the pace in force.
func aroundMargin(paced time.Duration) int64 { return max(time.Minute, paced).Milliseconds() }

// aroundDueFor is aroundDue for the collection of a cluster, with the advice of its size (topics) and its pace.
func aroundDueFor(ended int64, topology, configSet time.Duration, topics int, pacedMs int64) int64 {
	return aroundDue(ended, topology, configSet, source.ConfigAdvice(topics), time.Duration(pacedMs)*time.Millisecond)
}

// readAround works out what happened near the window [from, to] of an operation of brokers, reading the history up to the date
// the window is due (due: the end plus the slowest period, aroundDue), never to now: the cost does not grow with the age of the
// window, and what came after the date was not written for the window.
// An absent history, or one read in part (more than aroundPages pages), is said (Missing), not read as nothing; a reading that fails
// (a deadline, a passing error of the store) is an error, to be taken up later.
func readAround(ctx context.Context, src aroundSources, brokers []int32, from, to, now, due int64, paced time.Duration) (operations.Around, error) {
	if src.History == nil {
		return operations.Around{Missing: true}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, aroundBudget)
	defer cancel()
	in, err := gatherAround(ctx, src, brokers, from, to, min(now, due), paced)
	if err != nil {
		return operations.Around{}, err // a failed reading is taken up at the next pass, never kept as "no history"
	}
	return operations.BuildAround(in), nil
}

func gatherAround(ctx context.Context, src aroundSources, brokers []int32, from, to, until int64, paced time.Duration) (operations.AroundInput, error) {
	h := src.History
	in := operations.AroundInput{Brokers: brokers, Margin: aroundMargin(paced)}
	tally, err := h.EventTally(ctx, from, to, max(until, to), nil)
	if err != nil {
		return in, err
	}
	in.Counts = tally.ByType
	// The rebalances are counted by the one rule of the product (store.CountsAsRebalance), not by their number of events.
	byGroup, _, err := h.RebalanceCounts(ctx, from, to)
	if err != nil {
		return in, err
	}
	in.Rebalanced = rebalancedOf(byGroup)
	in.Counts["group_rebalanced"] = in.Rebalanced.Times
	types := []string{"broker_left", "broker_joined", "broker_restarted", "broker_log_dirs_changed", "collection_gap", "capture_failed"}
	evs, whole, err := readPages(ctx, h, from, max(until, to), types)
	if err != nil {
		return in, err
	}
	in.Missing = in.Missing || !whole
	for _, e := range evs {
		late := false
		if lo := e.TsLo; lo > to || (lo == 0 && e.TsHi > to) {
			if e.Type != "broker_joined" {
				continue // the span of the event does not meet the window
			}
			late = true // a return after the window still pairs a departure of the window
		}
		switch e.Type {
		case "collection_gap", "capture_failed":
			in.Gaps = append(in.Gaps, operations.Gap{Type: e.Type, From: max(e.TsLo, from), To: min(e.TsHi, to)})
		default:
			id, err := strconv.ParseInt(e.Subject, 10, 32)
			if err != nil {
				continue
			}
			be := operations.BrokerEvent{Type: e.Type, Broker: int32(id), Ts: e.TsHi, Late: late}
			var d struct {
				DownMs int64 `json:"down_ms"`
			}
			if e.Type == "broker_restarted" && json.Unmarshal(e.Details, &d) == nil {
				be.DownMs = d.DownMs
			}
			if e.Type == "broker_restarted" {
				be.Ts = restartAt(e) // dated by details.at when the event is written at the bounds of a capture
			}
			in.BrokerEvents = append(in.BrokerEvents, be)
		}
	}
	if in.Authors, err = authorsOf(ctx, src, &in, from, to, until, paced); err != nil {
		return in, err
	}
	if err := jobsOf(ctx, src, &in, from, to, until, paced); err != nil {
		return in, err
	}
	slices.SortFunc(in.Gaps, func(a, b operations.Gap) int { return int(a.From - b.From) })
	return in, nil
}

// authoredTypes are the types of change whose author the page says.
var authoredTypes = []string{
	store.EvACLAdded, store.EvACLRemoved, store.EvTopicConfigChanged, store.EvBrokerConfigChanged, store.EvTopicCreated,
	store.EvTopicDeleted, store.EvPartitionsAdded, store.EvGroupDeleted, store.EvOffsetsRewound, store.EvOffsetsRemoved,
}

// authorsOf says who made the changes of the window, by type: the gesture of Koncierge that explains it (the entry of the
// journal, tied by MatchGestures), "outside Koncierge" when the collection said so, or "unknown" when nothing says. A correlation,
// not a proof. Without the journal of audit, nothing is tied.
func authorsOf(ctx context.Context, src aroundSources, in *operations.AroundInput, from, to, until int64, paced time.Duration) (map[string]operations.Authorship, error) {
	evs, whole, err := readPages(ctx, src.History, from, max(until, to), authoredTypes)
	if err != nil {
		return nil, err
	}
	var changes []Change
	for i, e := range evs {
		if lo := e.TsLo; lo > to || (lo == 0 && e.TsHi > to) {
			continue
		}
		changes = append(changes, Change{ID: strconv.Itoa(i), Cluster: src.Cluster, Event: e})
	}
	tied := map[string]int64{}
	if src.Audit != nil && len(changes) > 0 {
		if tied, err = MatchGestures(ctx, src.Audit, changes, func(string) time.Duration { return paced }); err != nil {
			return nil, err
		}
	}
	jobs := map[string]store.MoveJob{}
	if src.Jobs != nil {
		if jobs, err = MatchMoveJobs(ctx, src.Jobs, changes, func(string) time.Duration { return paced }); err != nil {
			return nil, err
		}
	}
	out := map[string]operations.Authorship{}
	for _, c := range changes {
		a := out[c.Type]
		var d struct {
			By    string `json:"by"`
			Actor string `json:"actor"`
		}
		json.Unmarshal(c.Details, &d)
		if d.Actor != "" && !slices.Contains(a.Actors, d.Actor) {
			a.Actors = append(a.Actors, d.Actor) // what the event says of itself, as Events gives it to a reader
		}
		_, moved := jobs[c.ID] // the throttle of a job of Koncierge: neither outside nor unknown
		switch id, ok := tied[c.ID]; {
		case moved:
		case ok:
			if !slices.Contains(a.Via, id) {
				a.Via = append(a.Via, id)
			}
		case d.By != "" && d.By != "koncierge":
			a.Outside++
		default:
			a.Unknown++
		}
		out[c.Type] = a
	}
	for t, a := range out {
		slices.Sort(a.Via)
		slices.Sort(a.Actors)
		out[t] = a
	}
	in.Missing = in.Missing || !whole
	return out, nil
}

// jobsOf splits the changes of replicas of the window: those a job of Koncierge explains (MatchMoveJobs, by number of job) and
// the others, made outside Koncierge, which are told as bars. The tally counts them all; Counts keeps only the others.
func jobsOf(ctx context.Context, src aroundSources, in *operations.AroundInput, from, to, until int64, paced time.Duration) error {
	if in.Counts == nil {
		in.Counts = map[string]int{}
	}
	delete(in.Counts, store.EvReplicasChanged)
	evs, whole, err := readPages(ctx, src.History, from, max(until, to), []string{store.EvReplicasChanged})
	if err != nil {
		return err
	}
	in.Missing = in.Missing || !whole
	if src.Jobs == nil && len(evs) > 0 {
		in.Missing = true // the moves cannot be told from the jobs
		return nil
	}
	var changes []Change
	for i, e := range evs {
		if lo := e.TsLo; lo > to || (lo == 0 && e.TsHi > to) {
			continue
		}
		changes = append(changes, Change{ID: strconv.Itoa(i), Cluster: src.Cluster, Event: e})
	}
	if len(changes) == 0 {
		return nil
	}
	tied, err := MatchMoveJobs(ctx, src.Jobs, changes, func(string) time.Duration { return paced })
	if err != nil {
		return err
	}
	var at []int64
	seen := map[int64]bool{}
	for _, c := range changes {
		if j, ok := tied[c.ID]; ok {
			if !seen[j.ID] {
				seen[j.ID] = true
				in.Jobs = append(in.Jobs, j.ID)
			}
			continue
		}
		at = append(at, c.TsHi)
	}
	slices.Sort(in.Jobs)
	in.Counts[store.EvReplicasChanged] = len(at)
	in.Bars = len(joinOutside(at))
	return nil
}

// rebalancedOf sums up the rebalances by group: how many groups, how many times, the three that rebalanced most.
func rebalancedOf(byGroup map[string]int) operations.Rebalanced {
	r := operations.Rebalanced{Groups: len(byGroup)}
	names := make([]string, 0, len(byGroup))
	for g, n := range byGroup {
		r.Times += n
		names = append(names, g)
	}
	sort.Slice(names, func(i, j int) bool {
		if byGroup[names[i]] != byGroup[names[j]] {
			return byGroup[names[i]] > byGroup[names[j]]
		}
		return names[i] < names[j]
	})
	r.Names = names[:min(3, len(names))]
	return r
}

// aroundDueAt is the date from which what happened near an operation that ended is worked out, and the pace in force.
func (c *Cluster) aroundDueAt(op store.Operation) (due, paced int64) {
	var topics int
	topology, configSet := c.Cfg.Collect.TopologyInterval, c.Cfg.Collect.ConfigInterval
	if t := c.coll.Latest().Topology; t != nil {
		topics = len(t.Topics)
		if configSet == 0 {
			configSet = time.Duration(t.Config.EveryMs) * time.Millisecond
		}
	}
	if topology == 0 {
		topology = 30 * time.Second
	}
	paced = c.coll.Health().PacedMs
	return aroundDueFor(op.Ended, topology, configSet, topics, paced), paced
}

// aroundOf gives the runner what it needs to work out what happened near an operation that ended: ready only once everything
// the window can hold has been read (the slowest of the periods in force), then the history read up to now.
func (c *Cluster) aroundOf(st *store.Store) func(ctx context.Context, op store.Operation, now int64) (operations.Around, bool, error) {
	return func(ctx context.Context, op store.Operation, now int64) (operations.Around, bool, error) {
		var scope operations.Scope
		_ = json.Unmarshal(op.Scope, &scope)
		due, paced := c.aroundDueAt(op)
		if now < due {
			return operations.Around{}, false, nil
		}
		a, err := readAround(ctx, newAroundSources(c.Cfg.ID, c.hist, st), scope.Brokers, op.Started, op.Ended, now, due, time.Duration(paced)*time.Millisecond)
		return a, err == nil, err
	}
}
