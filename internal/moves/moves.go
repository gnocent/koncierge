// Package moves runs the jobs of moves of a cluster: partitions sent to Kafka
// in small lots under a throttle, followed, stopped when the cluster suffers.
//
// Kafka does the copying: a lot sent goes on without Koncierge. What is ours is
// to decide when the next lot goes, and to take the throttle off at the end.
package moves

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/twmb/franz-go/pkg/kerr"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const (
	// Every is the pace of a job: one light request.
	Every = 5 * time.Second
	// PerBroker bounds the moves at once of a broker, in each direction.
	PerBroker = 5
	// orders bounds the changes of order sent at once: they copy nothing.
	orders = 500
	// valueBytes bounds the replicas a topic names in a throttle, under the
	// 32,767 bytes Kafka takes in a value of configuration.
	valueBytes = 30_000
	// stepBudget bounds a step: an operator waits behind it to pause the job.
	stepBudget = time.Minute
	// cleanBudget bounds the clean up of a failed start, whose request may be over.
	cleanBudget = 30 * time.Second
	// staleAfter is how old a capture may be before nobody knows how the cluster
	// is: the collection may slow down to a few minutes, not stop.
	staleAfter = 5 * time.Minute
)

// Reasons of a pause.
const (
	ReasonOperator      = "operator"
	ReasonRestart       = "restart"
	ReasonBrokerLost    = "broker_lost"
	ReasonUnderMinISR   = "under_min_isr"
	ReasonHealthUnknown = "health_unknown"
	// ReasonClusterChanged is the pause of a job whose cluster now answers for another Kafka cluster id
	// than the one its history keeps: nothing more is written to it.
	ReasonClusterChanged = "cluster_changed"
)

// ReasonThrottleLeft is the reason of a job that ended with the throttle of some
// topics still on: Kafka refused to take it off, and a new try would be refused
// the same. The topics follow.
const ReasonThrottleLeft = "throttle_left"

// ReasonElectionRefused is the end of a job whose final election was refused for want of a right: it is closed, its leaders were
// not elected (election_refused).
const ReasonElectionRefused = "election_refused"

// Actor signs what a job does by itself.
const Actor = "koncierge"

// Runner runs the jobs of one cluster.
type Runner struct {
	cluster string
	src     source.Source
	st      *store.Store
	latest  func() *source.Topology
	clk     clock.Clock
	log     *slog.Logger
	// changed says that the cluster is no longer the one the job was started on; nil: it never is.
	changed func() error
	// awaiting says that the cluster has not yet been told apart from the one the jobs were started on (nothing has said
	// at start whether its address answers for the cluster of its history); nil: it never is.
	awaiting func() bool
	// measure takes the measure of a job that ends done (see MeasureEnd).
	measure func(ctx context.Context, job store.MoveJob, topo *source.Topology) any
	mu      sync.Mutex // one step at a time, operator or loop
	// sampled is the date of the sizes of the last reading written for a job (job, at_ms): the reading of a date already written
	// is not tried again. Under mu.
	sampled [2]int64
	// health is the observation of a job in pause for its health (see HealthySince): in memory, lost at a restart.
	health healthWatch
}

// New builds the runner of a cluster; latest gives the last capture, which
// tells the health of the cluster without asking it anything.
func New(cluster string, src source.Source, st *store.Store, latest func() *source.Topology, clk clock.Clock, log *slog.Logger) *Runner {
	return &Runner{cluster: cluster, src: src, st: st, latest: latest, clk: clk, log: log}
}

// GuardChange gives the runner what says that the cluster is no longer the one that the jobs were started on (its
// address answers for another Kafka cluster id): a job that runs is paused with ReasonClusterChanged before it
// writes anything more, and one that is closing waits.
func (r *Runner) GuardChange(changed func() error) { r.changed = changed }

// GuardStart gives the runner what says that the cluster is not told apart yet from the one the jobs were started on,
// which is the case from the start until the first answer of its address to the question of its id: the runner does
// nothing then, neither reads nor writes the cluster, and pauses nothing, a job that runs or closes waits for the answer.
// Once the answer is the same id the jobs go on; if it is another, GuardChange pauses them as ever.
func (r *Runner) GuardStart(awaiting func() bool) { r.awaiting = awaiting }

// MeasureEnd gives the runner what measures a job that ends done, on the cluster as it was read at that point: what it says is kept
// in the line of the audit that closes the job (details "measure"), nil says nothing. Whoever reads the job later finds what was
// measured at its end, not what the cluster has become.
func (r *Runner) MeasureEnd(measure func(ctx context.Context, job store.MoveJob, topo *source.Topology) any) {
	r.measure = measure
}

// Health is what a job watches: the brokers there, and the partitions under
// their minimum. A configuration not read counts as the usual minimum of 2,
// the partitions of a topic being watched rather than not.
func Health(t *source.Topology) (brokers []int32, low []string) {
	for _, b := range t.Brokers {
		brokers = append(brokers, b.ID)
	}
	bounded := t.MinBounded()
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			need := tp.MinISR
			if need == 0 {
				need = min(2, int32(len(p.Replicas)))
			}
			if int32(len(p.ISR)) < p.Need(need, bounded) {
				low = append(low, source.PartitionKey(tp.Name, p.ID))
			}
		}
	}
	return brokers, low
}

// Start puts the throttle on the brokers of a job, then records it: a job on
// record moves at the next step, and must have its throttle by then. A start
// that fails leaves neither, whatever became of the request.
func (r *Runner) Start(ctx context.Context, job store.MoveJob, items []store.MoveItem, t *source.Topology) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	active, err := r.st.ActiveMoveJob(ctx, r.cluster)
	if err != nil {
		return 0, err
	}
	if active != nil {
		return 0, store.ErrJobRunning
	}
	brokers := reachable(items, t)
	if err := r.src.ThrottleBrokers(ctx, brokers, job.Rate); err != nil {
		r.undoThrottle(ctx, brokers)
		return 0, fmt.Errorf("throttle: %w", err)
	}
	job.Cluster = r.cluster
	job.Brokers, job.LowISR = Health(t)
	id, err := r.st.CreateMoveJob(ctx, job, items)
	if err != nil {
		r.undoThrottle(ctx, brokers)
		return 0, err
	}
	r.audit(ctx, job.Actor, "move.started", id, map[string]any{"partitions": len(items), "rate": job.Rate})
	return id, nil
}

// undoThrottle takes off what a failed start may have set on some brokers.
func (r *Runner) undoThrottle(ctx context.Context, brokers []int32) {
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanBudget)
	defer cancel()
	if err := r.src.ThrottleBrokers(clean, brokers, 0); err != nil {
		r.log.Error("moves: a throttle stays after a failed start", "cluster", r.cluster, "brokers", brokers, "err", err)
	}
}

// involved lists the brokers a list of moves reads from or writes to.
func involved(items []store.MoveItem) []int32 {
	seen := map[int32]bool{}
	for _, it := range items {
		if reordered(it) {
			continue
		}
		for _, id := range it.Before {
			seen[id] = true
		}
		for _, id := range it.After {
			seen[id] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// reachable lists the brokers of some moves that can take a configuration, by a
// topology: a lost one cannot, and the rate left on it does nothing once the
// topics name no replica. A start weighs them on the topology its plan was made
// on, the rest on the last capture.
func reachable(items []store.MoveItem, t *source.Topology) []int32 {
	all := involved(items)
	if t == nil {
		return all
	}
	brokers, _ := Health(t)
	return slices.DeleteFunc(all, func(id int32) bool { return !slices.Contains(brokers, id) })
}

// reordered says that a move only changes the order of its replicas: it copies
// nothing.
func reordered(it store.MoveItem) bool {
	return sameBrokers(it.Before, it.After)
}

func sameBrokers(a, b []int32) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func refOf(it store.MoveItem) source.PartitionRef {
	return source.PartitionRef{Topic: it.Topic, Partition: it.Partition}
}

func (r *Runner) audit(ctx context.Context, actor, action string, job int64, details any) {
	if err := r.st.Audit(ctx, actor, action, fmt.Sprintf("%s/%d", r.cluster, job), details); err != nil {
		r.log.Error("moves: journal", "cluster", r.cluster, "job", job, "err", err)
	}
}

// Run steps the job of the cluster until ctx ends. A job found running was
// cut short by a stop: it waits for an operator, Kafka finishing what it has.
func (r *Runner) Run(ctx context.Context) {
	if err := r.Reopen(ctx); err != nil {
		r.log.Error("moves: reopen", "cluster", r.cluster, "err", err)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.clk.After(Every):
			r.guarded(ctx)
		}
	}
}

// guarded keeps a fault of a step to this cluster, like one in a collection.
func (r *Runner) guarded(ctx context.Context) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("moves: a step broke", "cluster", r.cluster, "panic", p)
		}
	}()
	step, cancel := context.WithTimeout(ctx, stepBudget)
	defer cancel()
	if err := r.Step(step); err != nil && ctx.Err() == nil {
		r.log.Error("moves", "cluster", r.cluster, "err", err)
	}
}

// Reopen pauses the job a stop left running.
func (r *Runner) Reopen(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	job, err := r.st.ActiveMoveJob(ctx, r.cluster)
	if err != nil || job == nil || job.State != store.MoveRunning {
		return err
	}
	return r.pause(ctx, job, ReasonRestart)
}

func (r *Runner) pause(ctx context.Context, job *store.MoveJob, reason string) error {
	return r.pauseWith(ctx, job, reason, nil)
}

// pauseWith pauses the job and keeps what caused the pause (nil: the reason says it all).
func (r *Runner) pauseWith(ctx context.Context, job *store.MoveJob, reason string, detail *PauseDetail) error {
	var raw json.RawMessage
	if detail != nil {
		raw, _ = json.Marshal(detail)
	}
	if err := r.st.SetMovePause(ctx, job.ID, store.MovePaused, reason, raw); err != nil {
		return err
	}
	r.log.Warn("moves: paused", "cluster", r.cluster, "job", job.ID, "reason", reason)
	r.audit(ctx, Actor, "move.paused", job.ID, map[string]any{"reason": reason})
	return nil
}

// Step does what the job needs now.
func (r *Runner) Step(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	job, err := r.st.ActiveMoveJob(ctx, r.cluster)
	if err != nil || job == nil {
		return err
	}
	if r.awaiting != nil && r.awaiting() {
		return nil
	}
	// Before anything is read from the cluster or written to it: what answers is not the cluster of the job, and
	// reading it would take what is not moving there for what has moved. A job that is closing cannot be
	// paused: it waits for the cluster to be the right one again.
	if r.changed != nil && r.changed() != nil {
		if job.State == store.MoveRunning {
			return r.pause(ctx, job, ReasonClusterChanged)
		}
		return nil
	}
	switch job.State {
	case store.MoveFinishing:
		return r.finish(ctx, job, store.MoveDone)
	case store.MoveCancelling:
		return r.cancelling(ctx, job)
	}
	moving, err := r.settle(ctx, job)
	if err != nil {
		return r.noted(ctx, job, err)
	}
	r.sample(ctx, job, moving)
	if job.State == store.MovePaused {
		r.watchHealth(ctx, job, moving)
		return nil
	}
	r.health.reset()
	pending, err := r.st.MoveItems(ctx, job.ID, store.ItemPending, 1<<30, 0)
	if err != nil {
		return err
	}
	if why, fresh := r.weigh(job, pending, moving); why != "" {
		return r.pauseWith(ctx, job, why, r.detailOf(ctx, job, why, fresh))
	}
	return r.next(ctx, job, pending, moving)
}

// samples bounds the readings that a job keeps once it has ended.
const samples = 300

// sample writes a reading of the job when the sizes of the replicas have been read again since the last one, paused or not (Kafka
// finishes what it was sent): one reading for each date of the sizes, which is what the speed is measured on, never two for the
// same sizes. Sizes read before the job existed say nothing of its copy and are left. A reading that cannot be written costs the
// step nothing: the job does not depend on it.
func (r *Runner) sample(ctx context.Context, job *store.MoveJob, moving []store.MoveItem) {
	t := r.latest()
	if t == nil || t.LogDirsAt == 0 || t.LogDirsAt < job.Created || r.sampled == [2]int64{job.ID, t.LogDirsAt} {
		return
	}
	done, err := r.st.DoneBytes(ctx, job.ID)
	var finished []store.MoveItem
	if err == nil {
		finished, err = r.st.MoveItems(ctx, job.ID, store.ItemDone, 1<<30, 0)
	}
	if err == nil {
		copied, _, _ := Copied(done, moving, t.ReplicaSizes)
		var brokers []store.MoveBrokerSample
		receiving := Receivers(moving)
		for id, n := range CopiedByReceiver(finished, moving, t.ReplicaSizes) {
			brokers = append(brokers, store.MoveBrokerSample{Broker: id, Copied: n, Muted: silent(t, id), Idle: !slices.Contains(receiving, id)})
		}
		err = r.st.AddMoveSample(ctx, job.ID, store.MoveSample{At: t.LogDirsAt, Copied: copied, Running: job.State == store.MoveRunning,
			Receivers: len(Receivers(moving)), Muted: len(mutedReceivers(moving, silentOf(t, receiving))), Rate: job.Rate}, brokers...)
	}
	if err != nil {
		r.log.Warn("moves: reading not written", "cluster", r.cluster, "job", job.ID, "err", err)
		return
	}
	r.sampled = [2]int64{job.ID, t.LogDirsAt}
}

// noted keeps the last error where the screen can say it, unless it would take
// the place of the reason of a pause; the next step tries again.
func (r *Runner) noted(ctx context.Context, job *store.MoveJob, err error) error {
	if ctx.Err() == nil && job.State != store.MovePaused {
		return errors.Join(err, r.st.SetMoveState(ctx, job.ID, job.State, Coded(err)))
	}
	return err
}

// settle marks what Kafka has finished and gives what is still moving.
func (r *Runner) settle(ctx context.Context, job *store.MoveJob) ([]store.MoveItem, error) {
	listed, err := r.listed(ctx)
	if err != nil {
		return nil, err
	}
	ours, err := r.st.MoveItems(ctx, job.ID, store.ItemMoving, 1<<30, 0)
	if err != nil {
		return nil, err
	}
	var finished, left []store.MoveItem
	for _, it := range ours {
		if listed[refOf(it)] {
			left = append(left, it)
		} else {
			finished = append(finished, it)
		}
	}
	return left, r.st.SetMoveItems(ctx, job.ID, finished, store.ItemDone)
}

func (r *Runner) listed(ctx context.Context) (map[source.PartitionRef]bool, error) {
	refs, err := r.src.ReplicasMoving(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[source.PartitionRef]bool, len(refs))
	for _, ref := range refs {
		out[ref] = true
	}
	return out, nil
}

// unwell says why no new lot should go: a capture too old to say, a broker
// gone that the moves left to do or going name, or partitions under their
// minimum that were not when the job started. A broker the job does not name
// may come and go: on a large cluster it would hold the job for nothing.
func (r *Runner) unwell(job *store.MoveJob, pending, moving []store.MoveItem) string {
	why, _ := r.weigh(job, pending, moving)
	return why
}

// weigh is unwell with the partitions newly under their minimum, when that is the reason, in the order of the capture.
func (r *Runner) weigh(job *store.MoveJob, pending, moving []store.MoveItem) (string, []string) {
	t := r.latest()
	if t == nil || r.clk.Now().UnixMilli()-t.At > staleAfter.Milliseconds() {
		return ReasonHealthUnknown, nil
	}
	brokers, low := Health(t)
	var mine map[int32]bool // built when a broker is missing, which is rare
	for _, id := range job.Brokers {
		if slices.Contains(brokers, id) {
			continue
		}
		if mine == nil {
			mine = concerned(pending, moving)
		}
		if mine[id] {
			return ReasonBrokerLost + ":" + strconv.Itoa(int(id)), nil
		}
	}
	before := make(map[string]bool, len(job.LowISR))
	for _, key := range job.LowISR {
		before[key] = true
	}
	var fresh []string
	for _, key := range low {
		if !before[key] {
			fresh = append(fresh, key)
		}
	}
	if len(fresh) > 0 {
		return ReasonUnderMinISR + ":" + strconv.Itoa(len(fresh)), fresh
	}
	return "", nil
}

// concerned lists the brokers that some moves read from or write to, the changes
// of order included: unlike involved, which leaves out what needs no throttle,
// it tells whose loss is the job's affair.
func concerned(lists ...[]store.MoveItem) map[int32]bool {
	seen := map[int32]bool{}
	for _, items := range lists {
		for _, it := range items {
			if it.Election() {
				// An election alone is given to its first replica: a follower that stops is not the job's affair.
				seen[it.After[0]] = true
				continue
			}
			for _, id := range it.Before {
				seen[id] = true
			}
			for _, id := range it.After {
				seen[id] = true
			}
		}
	}
	return seen
}

// next sends the lot that the limits allow, or closes the job.
func (r *Runner) next(ctx context.Context, job *store.MoveJob, pending, moving []store.MoveItem) error {
	if len(pending) == 0 && len(moving) == 0 {
		if err := r.st.SetMoveState(ctx, job.ID, store.MoveFinishing, ""); err != nil {
			return err
		}
		job.State = store.MoveFinishing
		return r.finish(ctx, job, store.MoveDone)
	}
	t := r.latest()
	if t == nil {
		return nil
	}
	ready, going, why := held(t, pending, moving)
	lot, failed := unchanged(t, pickLotFor(ready, going, job.PerBroker))
	if slices.ContainsFunc(lot, resizes) && !r.factorAllowed(ctx, job) {
		var kept []store.MoveItem
		for _, it := range lot {
			if resizes(it) {
				it.Error = ReasonFactor
				failed = append(failed, it)
			} else {
				kept = append(kept, it)
			}
		}
		lot = kept
	}
	if len(lot) > 0 {
		// The capture may be minutes old: what the lot asks is read again, not from it.
		var gone []store.MoveItem
		var err error
		if lot, gone, err = r.unchangedLive(ctx, lot); err != nil {
			return r.noted(ctx, job, err)
		}
		failed = append(failed, gone...)
	}
	// An election alone (same order before and after) is never a reassignment: it goes straight to the election, on what
	// unchangedLive has just read.
	if elected := slices.DeleteFunc(slices.Clone(lot), func(it store.MoveItem) bool { return !it.Election() }); len(elected) > 0 {
		lot = slices.DeleteFunc(lot, store.MoveItem.Election)
		waits, err := r.elect(ctx, job, elected)
		if err != nil {
			return r.noted(ctx, job, err)
		}
		if waits != nil && why == "" {
			why = Coded(waits)
		}
	}
	if len(lot) == 0 {
		err := r.st.SetMoveItems(ctx, job.ID, failed, store.ItemFailed)
		if why != job.Reason && (why != "" || strings.HasPrefix(job.Reason, ReasonBrokerLost) || strings.HasPrefix(job.Reason, CodedPrefix)) {
			err = errors.Join(err, r.st.SetMoveState(ctx, job.ID, job.State, why))
		}
		return err
	}
	if err := r.throttleTopics(ctx, job, lot, moving); err != nil {
		return r.noted(ctx, job, err)
	}
	// Noted before the request: one that dies half way may have been taken.
	if err := r.st.MarkMoveItems(ctx, job.ID, lot, store.ReachSent); err != nil {
		return err
	}
	moves := make([]source.Move, len(lot))
	for i, it := range lot {
		moves[i] = source.Move{PartitionRef: refOf(it), Replicas: it.After, FactorChange: resizes(it)}
	}
	refused, err := r.src.ReplicasMove(ctx, moves)
	if err != nil {
		return r.noted(ctx, job, err)
	}
	var sent []store.MoveItem
	names := make([]string, 0, len(lot))
	var refusals []LotRefusal
	for _, it := range lot {
		if e, ok := refused[refOf(it)]; ok {
			it.Error = Coded(e)
			refusals = tally(refusals, e)
			failed = append(failed, it)
		} else {
			sent = append(sent, it)
			names = append(names, source.PartitionKey(it.Topic, it.Partition))
		}
	}
	if err := errors.Join(r.st.SetMoveItems(ctx, job.ID, sent, store.ItemMoving), r.st.SetMoveItems(ctx, job.ID, failed, store.ItemFailed)); err != nil {
		return err
	}
	r.audit(ctx, Actor, "move.lot", job.ID, map[string]any{"sent": names, "refused": len(failed), "refusals": refusals})
	if job.Reason != why {
		return r.st.SetMoveState(ctx, job.ID, job.State, why)
	}
	return nil
}

// elect gives the leader to the first replica of the elections alone of a lot: done when it leads (or is given the lead), failed
// with the answer of Kafka otherwise. A partition that Kafka makes wait too long (REQUEST_TIMED_OUT, NOT_CONTROLLER) is neither:
// it stays pending, waits says why, and the next step tries again (the live read then tells if it was elected). The failures are
// written here, at once: the rest of the lot may fail as a whole (the same missing right) and leave without writing them, and the
// elections would start again at every step.
func (r *Runner) elect(ctx context.Context, job *store.MoveJob, items []store.MoveItem) (waits error, err error) {
	refs := make([]source.PartitionRef, len(items))
	for i, it := range items {
		refs[i] = refOf(it)
	}
	refused, err := r.src.LeadersElect(ctx, refs)
	if errors.Is(err, kerr.ClusterAuthorizationFailed) || errors.Is(err, kerr.TopicAuthorizationFailed) {
		// A right that is missing does not come back by trying again every few seconds: the items fail with its code.
		var bad []store.MoveItem
		for _, it := range items {
			it.Error = Coded(err)
			bad = append(bad, it)
		}
		r.audit(ctx, Actor, "move.elected", job.ID, map[string]any{"elected": 0, "failed": len(items)})
		return nil, r.st.SetMoveItems(ctx, job.ID, bad, store.ItemFailed)
	}
	if err != nil {
		return nil, err
	}
	var done, bad []store.MoveItem
	for _, it := range items {
		if e, ok := refused[refOf(it)]; ok {
			if errors.Is(e, kerr.RequestTimedOut) || errors.Is(e, kerr.NotController) {
				waits = e
				continue
			}
			it.Error = Coded(e)
			bad = append(bad, it)
		} else {
			done = append(done, it)
		}
	}
	if len(done)+len(bad) > 0 {
		r.audit(ctx, Actor, "move.elected", job.ID, map[string]any{"elected": len(done), "failed": len(bad)})
	}
	return waits, errors.Join(r.st.SetMoveItems(ctx, job.ID, done, store.ItemDone), r.st.SetMoveItems(ctx, job.ID, bad, store.ItemFailed))
}

// held sets apart the moves whose target names a broker the capture does not
// list: Kafka takes an assignment to a broker registered but down, and the move
// would never end. Those not sent wait for it, those sent hold no slot of their
// brokers, and why names the brokers, until they are back or the job cancelled.
func held(t *source.Topology, pending, moving []store.MoveItem) (ready, going []store.MoveItem, why string) {
	there := make(map[int32]bool, len(t.Brokers))
	for _, b := range t.Brokers {
		there[b.ID] = true
	}
	lost := map[int32]bool{}
	away := func(it store.MoveItem) bool {
		gone := false
		names := it.After
		if it.Election() {
			// An election alone is given to its first replica: a follower that is down does not hold it.
			names = it.After[:1]
		}
		for _, id := range names {
			if !there[id] {
				lost[id], gone = true, true
			}
		}
		return gone
	}
	ready = slices.DeleteFunc(slices.Clone(pending), away)
	going = slices.DeleteFunc(slices.Clone(moving), away)
	if len(lost) == 0 {
		return ready, going, ""
	}
	ids := make([]string, 0, len(lost))
	for _, id := range slices.Sorted(maps.Keys(lost)) {
		ids = append(ids, strconv.Itoa(int(id)))
	}
	return ready, going, ReasonBrokerLost + ":" + strings.Join(ids, ",")
}

// pickLot takes what fits in the limits of the brokers, the smallest first so
// that a lot of empty partitions clears quickly, and no more of a topic than its
// throttle can name (see valueBytes). A change of order copies nothing and has
// no limit but its number.
func pickLot(pending, moving []store.MoveItem) []store.MoveItem {
	return pickLotFor(pending, moving, PerBroker)
}

// pickLotFor is pickLot with the number of moves at once of a broker that the job chose (0: PerBroker).
func pickLotFor(pending, moving []store.MoveItem, per int) []store.MoveItem {
	if per <= 0 {
		per = PerBroker
	}
	in, out := map[int32]int{}, map[int32]int{}
	named := map[string][2]int{} // bytes of the throttle of a topic, leader and follower side
	count := func(it store.MoveItem) {
		n, add := named[it.Topic], throttleBytes(it)
		named[it.Topic] = [2]int{n[0] + add[0], n[1] + add[1]}
		for _, id := range it.After {
			if !slices.Contains(it.Before, id) {
				in[id]++
			}
		}
		for _, id := range it.Before {
			if !slices.Contains(it.After, id) {
				out[id]++
			}
		}
	}
	for _, it := range moving {
		count(it)
	}
	order := slices.Clone(pending)
	slices.SortStableFunc(order, func(a, b store.MoveItem) int { return int(min(max(a.Bytes-b.Bytes, -1), 1)) })
	var lot []store.MoveItem
	copied := 0
	for _, it := range order {
		if reordered(it) {
			if copied < orders {
				lot = append(lot, it)
				copied++
			}
			continue
		}
		free := true
		for _, id := range it.After {
			free = free && (slices.Contains(it.Before, id) || in[id] < per)
		}
		for _, id := range it.Before {
			free = free && (slices.Contains(it.After, id) || out[id] < per)
		}
		n, add := named[it.Topic], throttleBytes(it)
		free = free && n[0]+add[0] <= valueBytes && n[1]+add[1] <= valueBytes
		if free {
			count(it)
			lot = append(lot, it)
		}
	}
	return lot
}

// throttleBytes gives what a move adds to the throttle of its topic, on the
// leader side and on the follower side, a comma included.
func throttleBytes(it store.MoveItem) [2]int {
	var n [2]int
	if reordered(it) {
		return n
	}
	p := len(strconv.Itoa(int(it.Partition))) + 2
	for _, id := range it.Before {
		n[0] += p + len(strconv.Itoa(int(id)))
	}
	for _, id := range it.After {
		if !slices.Contains(it.Before, id) {
			n[1] += p + len(strconv.Itoa(int(id)))
		}
	}
	return n
}

// unchanged keeps of a lot the moves whose partition, in the last capture, has
// the replicas the move was planned on with nothing of it moving, or already
// goes where the move sends it, a lot whose answer was lost. The others fail:
// the cluster changed since the plan, during a pause above all, and a change
// of order sent on other replicas would be a copy without a throttle.
func unchanged(t *source.Topology, lot []store.MoveItem) (kept, failed []store.MoveItem) {
	for _, it := range lot {
		p := partitionOf(t, it)
		if p == nil {
			it.Error = "topic_gone"
			failed = append(failed, it)
			continue
		}
		planned := len(p.Adding)+len(p.Removing) == 0 && sameBrokers(p.Replicas, it.Before)
		if planned || slices.Equal(target(p), it.After) {
			kept = append(kept, it)
			continue
		}
		it.Error = "replicas_differ"
		failed = append(failed, it)
	}
	return kept, failed
}

// unchangedLive is unchanged on the cluster itself: a capture is up to staleAfter
// old, and a reassignment by someone else, begun and ended since, is not in it.
// The topics of the lot are read one by one, a lot being a few dozens at most.
// Kafka answers with the replicas in place, those that leave and those that
// arrive together while a move is going, and does not say which is which: the
// replicas must be those of the plan or those it sends to. Both together are ours
// only for a partition already sent once, whose answer was lost and which is on
// its way; for one never sent they are a move by someone else (1,2,3 to 4,2,3
// while the plan goes to 1,2,4 reads 1,2,3,4). Any other set is a move by someone
// else too. A topic that cannot be read fails the whole step: nothing is sent.
func (r *Runner) unchangedLive(ctx context.Context, lot []store.MoveItem) (kept, failed []store.MoveItem, err error) {
	read := map[string]*source.Topic{}
	for _, it := range lot {
		if _, ok := read[it.Topic]; ok {
			continue
		}
		tp, err := r.src.Topic(ctx, it.Topic)
		if err != nil {
			return nil, nil, err
		}
		read[it.Topic] = tp
	}
	for _, it := range lot {
		var p *source.Partition
		if tp := read[it.Topic]; tp != nil {
			if i := slices.IndexFunc(tp.Partitions, func(p source.Partition) bool { return p.ID == it.Partition }); i >= 0 {
				p = &tp.Partitions[i]
			}
		}
		switch {
		case p == nil:
			it.Error = "topic_gone"
			failed = append(failed, it)
		case it.Election():
			// An election alone is given on the replicas of the plan, and a first replica in sync, read now.
			switch {
			case !slices.Equal(p.Replicas, it.Before):
				it.Error = "replicas_differ"
				failed = append(failed, it)
			case !slices.Contains(p.ISR, it.After[0]):
				it.Error = "first_not_in_sync"
				failed = append(failed, it)
			default:
				kept = append(kept, it)
			}
		case reordered(it):
			// A change of order is checked to the letter: the order of the plan to lay (or
			// already laid), and a first replica in sync, read now, not hours ago.
			switch {
			case slices.Equal(p.Replicas, it.After):
				kept = append(kept, it)
			case !slices.Equal(p.Replicas, it.Before):
				it.Error = "replicas_differ"
				failed = append(failed, it)
			case len(it.After) > 0 && it.After[0] != it.Before[0] && !slices.Contains(p.ISR, it.After[0]):
				it.Error = "first_not_in_sync"
				failed = append(failed, it)
			default:
				kept = append(kept, it)
			}
		case sameBrokers(p.Replicas, it.Before), sameBrokers(p.Replicas, it.After),
			sentOnce(it) && sameBrokers(p.Replicas, slices.Concat(it.Before, slices.DeleteFunc(slices.Clone(it.After), func(id int32) bool { return slices.Contains(it.Before, id) }))):
			kept = append(kept, it)
		default:
			it.Error = "replicas_differ"
			failed = append(failed, it)
		}
	}
	return kept, failed, nil
}

// target gives where a partition goes: its replicas without those leaving.
func target(p *source.Partition) []int32 {
	return slices.DeleteFunc(slices.Clone(p.Replicas), func(id int32) bool { return slices.Contains(p.Removing, id) })
}

// throttleTopics names on their topics the replicas of what is moving: on the
// leader side the replicas in place, on the follower side those that arrive, as
// kafka-reassign-partitions.sh does. A write replaces the former value, and only
// what moves is named, a value being limited to 32,767 bytes. The topics written
// are noted on the partitions of the lot, before the request and taken back for
// those Kafka refuses for good: the end takes off the throttle of those only.
func (r *Runner) throttleTopics(ctx context.Context, job *store.MoveJob, lot, moving []store.MoveItem) error {
	topics := map[string]bool{}
	var touched []store.MoveItem
	for _, it := range lot {
		if !reordered(it) {
			topics[it.Topic] = true
			if it.Reached < store.ReachThrottled {
				touched = append(touched, it)
			}
		}
	}
	if len(topics) == 0 {
		return nil
	}
	if err := r.st.MarkMoveItems(ctx, job.ID, touched, store.ReachThrottled); err != nil {
		return err
	}
	err := r.src.ThrottleTopics(ctx, throttled(slices.DeleteFunc(slices.Concat(moving, lot), func(it store.MoveItem) bool { return !topics[it.Topic] })))
	var refused *kafkaclient.TopicsRefused
	if errors.As(err, &refused) {
		touched = slices.DeleteFunc(touched, func(it store.MoveItem) bool { _, back := refused.Topics[it.Topic]; return !back })
		err = errors.Join(err, r.st.MarkMoveItems(ctx, job.ID, touched, store.ReachNone))
	}
	return err
}

// throttled gives the throttle of the topics of some moves.
func throttled(items []store.MoveItem) map[string]source.TopicThrottle {
	lists := map[string][2][]string{}
	for _, it := range items {
		if reordered(it) {
			continue
		}
		l := lists[it.Topic]
		for _, id := range it.Before {
			l[0] = append(l[0], fmt.Sprintf("%d:%d", it.Partition, id))
		}
		for _, id := range it.After {
			if !slices.Contains(it.Before, id) {
				l[1] = append(l[1], fmt.Sprintf("%d:%d", it.Partition, id))
			}
		}
		lists[it.Topic] = l
	}
	out := make(map[string]source.TopicThrottle, len(lists))
	for topic, l := range lists {
		out[topic] = source.TopicThrottle{Leader: strings.Join(l[0], ","), Follower: strings.Join(l[1], ",")}
	}
	return out
}

// cancelling stops everything of the job that Kafka is moving, whatever was
// noted of it: an answer may have been lost either way. Once nothing of it moves,
// what is in place says what happened.
func (r *Runner) cancelling(ctx context.Context, job *store.MoveJob) error {
	listed, err := r.listed(ctx)
	if err != nil {
		return r.noted(ctx, job, err)
	}
	all, err := r.st.MoveItems(ctx, job.ID, "", 1<<30, 0)
	if err != nil {
		return err
	}
	// Ours are the moves sent, and those sent without the answer being noted that
	// go where the job sends them, a lot whose answer was lost: a move of another
	// tool on a partition the job did not reach is not the job's to stop, even
	// when it goes where the job meant to send it.
	var ours []source.PartitionRef
	var lost []store.MoveItem
	for _, it := range all {
		if !listed[refOf(it)] {
			continue
		}
		switch {
		case it.State == store.ItemMoving:
			ours = append(ours, refOf(it))
		case it.State == store.ItemPending && sentOnce(it):
			lost = append(lost, it)
		}
	}
	var t *source.Topology
	if len(lost) > 0 {
		if t, err = r.src.Topology(ctx); err != nil {
			return r.noted(ctx, job, err)
		}
		unclear := false
		for _, it := range lost {
			if p := partitionOf(t, it); p != nil && slices.Equal(target(p), it.After) {
				ours = append(ours, refOf(it))
			} else {
				unclear = true
			}
		}
		// A reading in part lost may hold the replicas leaving of an older
		// one: a move of the job would pass for another's, and the job end
		// with its throttle taken off while Kafka still copies. The next step
		// asks again.
		if unclear && len(t.Errors) > 0 {
			return nil
		}
	}
	if len(ours) > 0 {
		refused, err := r.src.ReplicasCancel(ctx, ours)
		for _, e := range refused {
			err = cmp.Or(err, e)
		}
		if err != nil {
			return r.noted(ctx, job, err)
		}
		return nil
	}
	if t == nil {
		if t, err = r.src.Topology(ctx); err != nil {
			return r.noted(ctx, job, err)
		}
	}
	if err := r.reconcile(ctx, job, all, t); err != nil {
		return err
	}
	return r.finish(ctx, job, store.MoveCancelled)
}

// sentOnce says that a partition not noted as moving may have been sent to Kafka:
// its request was made, and its answer lost.
func sentOnce(it store.MoveItem) bool { return it.Reached >= store.ReachSent }

// reconcile sorts the partitions of a job cancelled by what Kafka holds, and
// puts back the order of those cancelled: Kafka gives them their replicas again
// with the one that was leaving last, which changes their preferred leader.
// Nothing is copied, and a failure costs that order only. A partition the job
// never sent is as someone else left it: it is cancelled whatever it holds, its
// order is not touched, and it is not the job's work, done.
func (r *Runner) reconcile(ctx context.Context, job *store.MoveJob, all []store.MoveItem, t *source.Topology) error {
	var done, cancelled, ordered, wrong []store.MoveItem // ordered: cancelled, once their order is put back
	var back []source.Move
	for _, it := range all {
		// What is done stays as it is, whatever order another tool laid on it since.
		if it.State == store.ItemFailed || it.State == store.ItemDone || it.State == store.ItemCancelled {
			continue
		}
		p := partitionOf(t, it)
		never := it.State == store.ItemPending && !sentOnce(it)
		switch {
		case p == nil:
			it.Error = "topic_gone"
			cancelled = append(cancelled, it)
		case never && (slices.Equal(p.Replicas, it.After) || sameBrokers(p.Replicas, it.Before)):
			cancelled = append(cancelled, it)
		case slices.Equal(p.Replicas, it.After):
			done = append(done, it)
		case sameBrokers(p.Replicas, it.Before):
			if slices.Equal(p.Replicas, it.Before) {
				cancelled = append(cancelled, it)
			} else {
				ordered = append(ordered, it)
				back = append(back, source.Move{PartitionRef: refOf(it), Replicas: it.Before})
			}
		default:
			it.Error = "replicas_differ"
			wrong = append(wrong, it)
		}
	}
	if err := errors.Join(r.st.SetMoveItems(ctx, job.ID, done, store.ItemDone), r.st.SetMoveItems(ctx, job.ID, cancelled, store.ItemCancelled), r.st.SetMoveItems(ctx, job.ID, wrong, store.ItemFailed)); err != nil {
		return err
	}
	if len(back) == 0 {
		return nil
	}
	refused, err := r.src.ReplicasMove(ctx, back)
	// A refusal is read, not fatal: it costs that order only, and it is not retried (Kafka would refuse it again, and the job
	// would never end).
	var refusedParts []string
	for _, m := range back {
		if e, ok := refused[m.PartitionRef]; ok {
			r.log.Warn("moves: order refused", "cluster", r.cluster, "job", job.ID, "topic", m.Topic, "partition", m.Partition, "err", e)
			refusedParts = append(refusedParts, source.PartitionKey(m.Topic, m.Partition))
		}
	}
	if err != nil {
		// The order did not leave: nothing is counted, and the items keep the state that lets the next step do it again.
		r.log.Warn("moves: order not restored", "cluster", r.cluster, "job", job.ID, "err", err)
		if job.Reason != Coded(err) {
			// Journaled once per error, not at every step that tries again (every 5 s while the cluster refuses).
			r.audit(ctx, Actor, "move.reordered", job.ID, map[string]any{"partitions": 0, "error": err.Error()})
		}
		return r.noted(ctx, job, err)
	}
	details := map[string]any{"partitions": len(back) - len(refusedParts)}
	if len(refusedParts) > 0 {
		details["refused"] = refusedParts
	}
	r.audit(ctx, Actor, "move.reordered", job.ID, details)
	return r.st.SetMoveItems(ctx, job.ID, ordered, store.ItemCancelled)
}

func partitionOf(t *source.Topology, it store.MoveItem) *source.Partition {
	tp := t.Topic(it.Topic)
	if tp == nil {
		return nil
	}
	i := slices.IndexFunc(tp.Partitions, func(p source.Partition) bool { return p.ID == it.Partition })
	if i < 0 {
		return nil
	}
	return &tp.Partitions[i]
}

// finish takes the throttle off, checks the result, elects the preferred
// leaders and closes the job. What fails is tried again at the next step, a
// throttle left behind being the one thing a job must not do; a topic deleted
// meanwhile is no failure. The throttle taken off the topics is that of those
// the job wrote it on: a topic it never throttled, refused or not reached, has
// nothing to take off.
//
// The one exception to the new tries is a topic that Kafka refuses for good: the
// throttle of the brokers is off by then, and the replicas a topic names are
// throttled by no rate, so the job would wait for nothing, a cluster having a
// single job at a time. It ends, and says which topics keep theirs, in its reason
// and in its end.
func (r *Runner) finish(ctx context.Context, job *store.MoveJob, end string) error {
	all, err := r.st.MoveItems(ctx, job.ID, "", 1<<30, 0)
	if err != nil {
		return err
	}
	// The throttle comes off the brokers there are now, not those of the last
	// reading: one back since then would keep it. A broker not there takes no
	// request, so it is not asked.
	live, err := r.src.Topology(ctx)
	if err != nil {
		return r.noted(ctx, job, err)
	}
	if err := r.src.ThrottleBrokers(ctx, reachable(all, live), 0); err != nil {
		return r.noted(ctx, job, err)
	}
	topics := map[string]source.TopicThrottle{}
	for _, it := range all {
		if !reordered(it) && it.Reached >= store.ReachThrottled {
			topics[it.Topic] = source.TopicThrottle{}
		}
	}
	var left []string
	if len(topics) > 0 {
		if err := r.src.ThrottleTopics(ctx, topics); err != nil {
			var refused *kafkaclient.TopicsRefused
			if !errors.As(err, &refused) || err != error(refused) {
				return r.noted(ctx, job, err)
			}
			left = slices.Sorted(maps.Keys(refused.Topics))
			r.log.Error("moves: a throttle stays on some topics", "cluster", r.cluster, "job", job.ID, "topics", len(left), "err", err)
		}
	}
	var read *source.Topology
	reason := leftReason(left)
	if end == store.MoveDone {
		t, err := r.src.Topology(ctx)
		if err != nil {
			return r.noted(ctx, job, err)
		}
		refused, err := r.verify(ctx, job, all, t)
		if err != nil {
			return r.noted(ctx, job, err)
		}
		if refused != "" {
			// The job is closed, and says that its leaders were not elected (its items say which).
			reason = strings.TrimSuffix(refused+"; "+reason, "; ")
		}
		read = t
	}
	if err := r.st.SetMoveState(ctx, job.ID, end, reason); err != nil {
		return err
	}
	if err := r.st.CompactMoveSamples(ctx, job.ID, samples); err != nil {
		r.log.Warn("moves: readings not reduced", "cluster", r.cluster, "job", job.ID, "err", err)
	}
	closed, err := r.st.MoveJobByID(ctx, r.cluster, job.ID)
	if err != nil {
		return err
	}
	details := map[string]any{"partitions": closed.Counts}
	if len(closed.Elections) > 0 {
		// Apart: "partitions" counts the failed elections but not the done ones.
		details["elections"] = closed.Elections
	}
	if read != nil && r.measure != nil {
		if m := r.measure(ctx, closed, read); m != nil {
			details["measure"] = m
		}
	}
	if len(left) > 0 {
		details["throttle_left"], details["throttle_left_total"] = left[:min(len(left), leftListed)], len(left)
	}
	r.audit(ctx, Actor, "move."+end, job.ID, details)
	return nil
}

// leftListed bounds the topics named in the end of a job.
const leftListed = 100

// leftReason says which topics keep a throttle: the first few, and how many more.
func leftReason(left []string) string {
	if len(left) == 0 {
		return ""
	}
	shown := left[:min(len(left), 5)]
	reason := ReasonThrottleLeft + ":" + strings.Join(shown, ",")
	if more := len(left) - len(shown); more > 0 {
		reason += fmt.Sprintf(" (+%d)", more)
	}
	return reason
}

// verify compares the partitions with what the job asked, and gives the
// preferred leaders their partitions.
func (r *Runner) verify(ctx context.Context, job *store.MoveJob, all []store.MoveItem, t *source.Topology) (string, error) {
	var wrong []store.MoveItem
	var elect []source.PartitionRef
	var electItems []store.MoveItem
	for _, it := range all {
		if it.State != store.ItemDone {
			continue
		}
		p := partitionOf(t, it)
		switch {
		case p == nil:
			it.Error = "topic_gone"
			wrong = append(wrong, it)
		case !slices.Equal(p.Replicas, it.After):
			it.Error = "replicas_differ"
			wrong = append(wrong, it)
		case p.Leader != it.After[0]:
			elect = append(elect, refOf(it))
			if it.Election() {
				electItems = append(electItems, it) // a replacement or a reordering did what it had to: its order is laid, and stays to give back
			}
		}
	}
	if err := r.st.SetMoveItems(ctx, job.ID, wrong, store.ItemFailed); err != nil {
		return "", err
	}
	if len(elect) > 0 {
		refused, err := r.src.LeadersElect(ctx, elect)
		if errors.Is(err, kerr.ClusterAuthorizationFailed) || errors.Is(err, kerr.TopicAuthorizationFailed) {
			// A right that is missing does not come back by waiting in "finishing" (no cancel, no pause): the failure is audited
			// and the job closes, its leaders are the operator's to elect: the elections concerned are failed and the job says
			// why (reason), for an ordinary job as for a return.
			r.audit(ctx, Actor, "move.elected", job.ID, map[string]any{"elected": 0, "failed": len(elect), "error": Coded(err)})
			for i := range electItems {
				electItems[i].Error = Coded(err)
			}
			if err := r.st.SetMoveItems(ctx, job.ID, electItems, store.ItemFailed); err != nil {
				return "", err
			}
			return ReasonElectionRefused, nil
		}
		if err != nil {
			return "", err
		}
		r.audit(ctx, Actor, "move.elected", job.ID, map[string]any{"elected": len(elect) - len(refused), "failed": len(refused)})
	}
	return "", nil
}

// Pause holds the next lots; what Kafka has goes on.
func (r *Runner) Pause(ctx context.Context, actor string, id int64) error {
	return r.command(ctx, actor, id, "move.pause", func(j *store.MoveJob) (any, error) {
		if j.State != store.MoveRunning {
			return nil, ErrState
		}
		return nil, r.st.SetMoveState(ctx, j.ID, store.MovePaused, ReasonOperator)
	})
}

// Resume goes on, the operator accepting the cluster as it stands.
func (r *Runner) Resume(ctx context.Context, actor string, id int64) error {
	return r.command(ctx, actor, id, "move.resume", func(j *store.MoveJob) (any, error) {
		if j.State != store.MovePaused {
			return nil, ErrState
		}
		if t := r.latest(); t != nil {
			brokers, low := Health(t)
			if err := r.st.SetMoveHealth(ctx, j.ID, brokers, low); err != nil {
				return nil, err
			}
		}
		return nil, r.st.SetMoveState(ctx, j.ID, store.MoveRunning, "")
	})
}

// Cancel stops the job: what is moving comes back, what has moved stays.
func (r *Runner) Cancel(ctx context.Context, actor string, id int64) error {
	return r.command(ctx, actor, id, "move.cancel", func(j *store.MoveJob) (any, error) {
		if j.State != store.MoveRunning && j.State != store.MovePaused {
			return nil, ErrState
		}
		return nil, r.st.SetMoveState(ctx, j.ID, store.MoveCancelling, "")
	})
}

// SetRate changes the throttle of the brokers of a job at once.
func (r *Runner) SetRate(ctx context.Context, actor string, id, rate int64) error {
	return r.command(ctx, actor, id, "move.rate", func(j *store.MoveJob) (any, error) {
		if j.State != store.MoveRunning && j.State != store.MovePaused {
			return nil, ErrState
		}
		all, err := r.st.MoveItems(ctx, j.ID, "", 1<<30, 0)
		if err != nil {
			return nil, err
		}
		if err := r.src.ThrottleBrokers(ctx, reachable(all, r.latest()), rate); err != nil {
			return nil, err
		}
		return map[string]any{"from": j.Rate, "to": rate}, r.st.SetMoveRate(ctx, j.ID, rate)
	})
}

// PerBrokerChoices are the numbers of moves at once of a broker that a job may be set to.
var PerBrokerChoices = []int{1, 2, 3, 5, 10}

// ErrPerBroker refuses a number of moves at once that is not one of PerBrokerChoices.
var ErrPerBroker = errors.New("not a number of moves at once that can be chosen")

// SetPerBroker changes how many moves a broker takes at once, in each direction, from the next lot: what was sent goes on and
// the cluster is not touched. Allowed while the job runs or is paused.
func (r *Runner) SetPerBroker(ctx context.Context, actor string, id int64, per int) error {
	if !slices.Contains(PerBrokerChoices, per) {
		return ErrPerBroker
	}
	return r.command(ctx, actor, id, "move.concurrency", func(j *store.MoveJob) (any, error) {
		if j.State != store.MoveRunning && j.State != store.MovePaused {
			return nil, ErrState
		}
		from := j.PerBroker
		if from <= 0 {
			from = PerBroker
		}
		return map[string]any{"from": from, "to": per}, r.st.SetMovePerBroker(ctx, j.ID, per)
	})
}

// Active gives the job of the cluster, if it has one.
func (r *Runner) Active(ctx context.Context) (*store.MoveJob, error) {
	return r.st.ActiveMoveJob(ctx, r.cluster)
}

// Moved gives a job of the cluster and the partitions it moved to the end:
// what an undo takes back.
func (r *Runner) Moved(ctx context.Context, id int64) (store.MoveJob, []store.MoveItem, error) {
	job, err := r.st.MoveJobByID(ctx, r.cluster, id)
	if err != nil {
		return job, nil, err
	}
	items, err := r.st.MoveItems(ctx, id, store.ItemDone, 1<<30, 0)
	// An election alone moved nothing: an undo writes nothing for it.
	return job, slices.DeleteFunc(items, store.MoveItem.Election), err
}

// Failed gives a job and the partitions it left in failure, for a retry.
func (r *Runner) Failed(ctx context.Context, id int64) (store.MoveJob, []store.MoveItem, error) {
	job, err := r.st.MoveJobByID(ctx, r.cluster, id)
	if err != nil {
		return job, nil, err
	}
	items, err := r.st.MoveItems(ctx, id, store.ItemFailed, 1<<30, 0)
	return job, items, err
}

// Waiting gives the job that needs an operator, if any: in pause, or that keeps
// failing at something or holds moves into a lost broker (see held), and says
// what.
func (r *Runner) Waiting(ctx context.Context) (*store.MoveJob, error) {
	job, err := r.st.ActiveMoveJob(ctx, r.cluster)
	if err != nil || job == nil || (job.State != store.MovePaused && job.Reason == "") {
		return nil, err
	}
	return job, nil
}

// ErrState refuses a command that the state of the job does not allow.
var ErrState = errors.New("the job is not in a state that allows this")

func (r *Runner) command(ctx context.Context, actor string, id int64, action string, do func(*store.MoveJob) (any, error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	job, err := r.st.MoveJobByID(ctx, r.cluster, id)
	if err != nil {
		return err
	}
	if !job.Active() {
		return ErrState
	}
	details, err := do(&job)
	if err != nil {
		return err
	}
	r.audit(ctx, actor, action, id, details)
	return nil
}
