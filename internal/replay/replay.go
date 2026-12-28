// Package replay runs the replays of a cluster: a range of messages of a topic
// read again and produced on a topic of the same cluster or of another one, in lots, followed,
// stopped by an operator, and taken up where Kafka last acknowledged.
//
// Nothing here chooses the range: the plan of the action counted it and fixed
// where each partition stops (at most the last stable offset: a replay reads only
// what a transaction committed). A lot is read from the source, filtered, produced,
// and only then does the position of the partition move in the base; a job that
// stops in between, with Koncierge or a broker, produces that lot again, except the
// first messages of it that Kafka acknowledged when only a part was.
//
// A silence of the read is never taken for the end of a partition: a lot that reads
// nothing before the end of the range (a silence, the time of the read over, no connection
// yet) holds the replay, with no failure counted, for lsoWait at most; after that it fails,
// is tried again, and after maxFailures the job waits for an operator.
package replay

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const (
	// Every is the pace of the loop when the job has nothing to do, or failed.
	Every = 2 * time.Second
	// lotMessages and lotBytes bound a lot, which is read, produced and
	// acknowledged as one: a replay never holds more in memory.
	lotMessages = 2000
	lotBytes    = 8 << 20
	// readBudget bounds the reading of a lot, a filter that keeps little being
	// able to read for long; produceBudget the wait for the acknowledgments. An
	// operator waits behind a lot to pause the job.
	readBudget    = 5 * time.Second
	produceBudget = time.Minute
	// stepBudget bounds a step as a whole.
	stepBudget = 2 * time.Minute
	// lsoWait bounds the wait for a last stable offset that went back behind the position or that
	// the broker does not give yet (a new leader), and for a listing of offsets that a leader gone
	// mute leaves without answer: the replay holds, with no failure, then fails.
	lsoWait = 5 * time.Minute
	// maxFailures is how many steps in a row may fail before the job waits for an
	// operator.
	maxFailures = 3
	// maxReason bounds the text of an error kept with a job.
	maxReason = 400
)

// HeaderName is the header that a replayed message carries, with the origin of
// the message as a compact JSON object (see Origin).
const HeaderName = "koncierge-replay"

// Origin says where a replayed message comes from, in the header HeaderName: the
// topic, the partition and the offset it was read at, and its timestamp then. A
// message that was a replay already keeps its earlier header, and gets this one
// after it. Cluster is the cluster it was read on, said only by a replay between two
// clusters: the header of a replay on the same cluster is what it always was.
type Origin struct {
	Cluster   string `json:"cluster,omitempty"`
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
	Timestamp int64  `json:"timestamp"`
}

// Reasons of a pause; an error is "error:" and its text.
const (
	ReasonOperator = "operator"
	ReasonRestart  = "restart"
	// ReasonClusterChanged: the source or the target of the job answers for another Kafka cluster id than the one
	// its history keeps; nothing more is read from it or written to it.
	ReasonClusterChanged = "cluster_changed"
	ReasonError          = "error:"
	// ReasonLimit is followed by the number of messages that the job may produce: it has
	// produced them, and what is left of the range holds more.
	ReasonLimit = "limit:"
)

// Actor signs what a job does by itself.
const Actor = "koncierge"

// ErrState refuses a command that the state of the job does not allow.
var ErrState = errors.New("the replay is not in a state that allows this")

// Filter says whether a message of the topic read goes through the filters of a
// replay, given in lower case: the cluster decodes what a filter looks at, as
// the reading of messages does. An error says that it cannot tell for now (the
// Schema Registry that decodes does not answer): the message is neither kept nor
// dropped, and the lot fails.
type Filter func(ctx context.Context, topic string, rec source.Record, key, value string) (bool, error)

// SizeOf is what a message weighs for a replay: the bytes of its key, its value
// and its headers, which the plan counts and the job adds up.
func SizeOf(rec source.Record) int64 {
	n := int64(len(rec.Key) + len(rec.Value))
	for _, h := range rec.Headers {
		n += int64(len(h.Key) + len(h.Value))
	}
	return n
}

// Produced is the message that a replay writes for one it read: the key, the
// value and the headers as they were, then the header of the replay, and no
// timestamp, which is that of the write. It goes to the partition it came from
// when keep is set, else to the one its key gives.
func Produced(topic string, rec source.Record, keep bool) source.Record {
	return ProducedFrom("", topic, rec, keep)
}

// ProducedFrom is Produced for a message read on the cluster given, which the header
// says when it is not empty (a replay onto another cluster).
func ProducedFrom(cluster, topic string, rec source.Record, keep bool) source.Record {
	origin, _ := json.Marshal(Origin{Cluster: cluster, Topic: topic, Partition: rec.Partition, Offset: rec.Offset, Timestamp: rec.Timestamp})
	out := source.Record{Partition: -1, Key: rec.Key, Value: rec.Value, Headers: make([]source.Header, 0, len(rec.Headers)+1)}
	if keep {
		out.Partition = rec.Partition
	}
	out.Headers = append(out.Headers, rec.Headers...)
	out.Headers = append(out.Headers, source.Header{Key: HeaderName, Value: origin})
	return out
}

// Targets gives the source of a cluster that a replay writes to, by its id: an error says
// why it cannot be had now (not in the configuration, not started, closed to actions).
type Targets func(cluster string) (source.Source, error)

// Runner runs the replays of one cluster.
type Runner struct {
	cluster string
	src     source.Source
	// targets gives the source of the cluster that a job writes to when it is another one;
	// nil: the runner knows no other cluster.
	targets Targets
	st      *store.Store
	filter  Filter
	// masked judges the filters of a job that is Masked, on the masked key and value.
	// Nil: such a job cannot be judged, and is not judged in the clear instead.
	masked Filter
	// changed says that a cluster (by its id) is no longer the one its history keeps; nil: none ever is.
	changed func(cluster string) error
	// awaiting says that a cluster (by its id) is not told apart yet from the one its history keeps: nothing has said at
	// start whether its address answers for it; nil: none ever is.
	awaiting func(cluster string) bool
	clk      clock.Clock
	log      *slog.Logger
	mu       sync.Mutex // one step at a time, operator or loop
	fails    int        // the steps that failed in a row
	// behindSince is when the stable offset was first found behind the position or not available,
	// in the run of lots that found it so; zero when it is not.
	behindSince time.Time
	// owed is the wait that the last lot owes to the rate of its job, and made the messages it
	// produced: both are Step's, written under mu, and the loop takes the wait between two steps.
	owed time.Duration
	made int
	// notBefore is the moment before which the job of pacedJob may not make another lot: the last lot
	// plus what its messages are worth at the rate. A pause and a resume in between do not shorten it.
	notBefore time.Time
	pacedJob  int64
	// wake ends the wait of the brake: a command or a new job sends on it, under mu, and the step
	// that sets the wait empties it, so that a command made after that step is never lost.
	wake chan struct{}
	// recent are the lots of the last rateWindow of the job of recentJob, for its speed. Its own lock: mu is held for
	// as long as a lot lasts.
	rateMu    sync.Mutex
	recent    []acked
	recentJob int64
	// window is how far back the lots of that job are kept, and owes the wait that its last one asked of the next.
	window, owes time.Duration
	// unsaved is what Kafka acknowledged and the base refused to take: nothing more is produced until it is written.
	// Under mu.
	unsaved *progress
	// haltJob and haltReason are a pause that the base refused to take, which holds in memory meanwhile. Under rateMu:
	// the screens read it during a lot.
	haltJob    int64
	haltReason string
}

// progress is the arguments of a saveProgress that did not go through.
type progress struct {
	rate              int
	job               int64
	partition         int32
	next, done, bytes int64
}

// acked is what Kafka acknowledged of one lot, and when.
type acked struct {
	at time.Time
	n  int64
}

// rateWindow is how far back the speed of a job is measured, at least: a rate that spaces the lots widens it.
const rateWindow = time.Minute

// New builds the runner of a cluster.
func New(cluster string, src source.Source, st *store.Store, filter Filter, clk clock.Clock, log *slog.Logger) *Runner {
	return &Runner{cluster: cluster, src: src, st: st, filter: filter, clk: clk, log: log, wake: make(chan struct{}, 1)}
}

// ToClusters has the runner resolve, for each job that writes to another cluster, the
// source of that cluster: at each lot, never kept, so that a cluster that went away is found
// out and the lot fails (a failure like any other, which ends in a pause).
func (r *Runner) ToClusters(t Targets) { r.targets = t }

// writer is the source that a job writes to: the one of its cluster, or of the cluster it
// was told to write to.
func (r *Runner) writer(job *store.ReplayJob) (source.Source, error) {
	if job.TargetCluster == "" || job.TargetCluster == r.cluster {
		return r.src, nil
	}
	if r.targets == nil {
		return nil, fmt.Errorf("the cluster %s, which the replay writes to, is not known to this one", job.TargetCluster)
	}
	dst, err := r.targets(job.TargetCluster)
	if err != nil {
		return nil, fmt.Errorf("the cluster %s, which the replay writes to: %w", job.TargetCluster, err)
	}
	if dst == nil {
		return nil, fmt.Errorf("the cluster %s, which the replay writes to, has no source", job.TargetCluster)
	}
	return dst, nil
}

// GuardChange gives the runner what says that a cluster, the one of the runner or the one a job writes to, answers
// for another Kafka cluster id than the one its history keeps: the job is then paused with ReasonClusterChanged
// before its next lot.
func (r *Runner) GuardChange(changed func(cluster string) error) { r.changed = changed }

// GuardStart gives the runner what says that a cluster, the one of the runner or the one a job writes to, is not told apart
// yet from the one its history keeps (from the start until its address has first answered to the question of its id): the
// runner does no lot of a job, and pauses nothing, until both are. Once the answer is the same id the jobs go on; if it is
// another, GuardChange pauses them as ever.
func (r *Runner) GuardStart(awaiting func(cluster string) bool) { r.awaiting = awaiting }

// waiting says whether the source or the target of the job is not told apart yet.
func (r *Runner) waiting(job *store.ReplayJob) bool {
	if r.awaiting == nil {
		return false
	}
	return r.awaiting(r.cluster) || job.TargetCluster != "" && job.TargetCluster != r.cluster && r.awaiting(job.TargetCluster)
}

// clusterChanged says whether the source or the target of the job is no longer the cluster it was started on.
func (r *Runner) clusterChanged(job *store.ReplayJob) bool {
	if r.changed == nil {
		return false
	}
	if r.changed(r.cluster) != nil {
		return true
	}
	return job.TargetCluster != "" && job.TargetCluster != r.cluster && r.changed(job.TargetCluster) != nil
}

// MaskedFilter gives the filter of the jobs that are Masked: it looks at the message as
// the masking of the cluster shows it. Only the judgement is masked, never the message.
func (r *Runner) MaskedFilter(f Filter) { r.masked = f }

// Start records a replay, which the loop takes up at once. A cluster has one at
// a time: store.ErrReplayRunning says so.
func (r *Runner) Start(ctx context.Context, job store.ReplayJob, items []store.ReplayItem) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	job.Cluster = r.cluster
	if job.TargetCluster == r.cluster {
		job.TargetCluster = ""
	}
	id, err := r.st.CreateReplayJob(ctx, job, items)
	if err != nil {
		return 0, err
	}
	r.fails = 0
	r.behindSince = time.Time{}
	r.wakeUp()
	return id, nil
}

func (r *Runner) audit(ctx context.Context, actor, action string, job int64, details any) {
	if err := r.st.Audit(ctx, actor, action, fmt.Sprintf("%s/%d", r.cluster, job), details); err != nil {
		r.log.Error("replay: journal", "cluster", r.cluster, "job", job, "err", err)
	}
}

// Run steps the job of the cluster until ctx ends. A job found running was cut
// short by a stop: it waits for an operator.
func (r *Runner) Run(ctx context.Context) {
	if err := r.Reopen(ctx); err != nil {
		r.log.Error("replay: reopen", "cluster", r.cluster, "err", err)
	}
	for {
		if r.guarded(ctx) && ctx.Err() == nil {
			// A lot after the other: no wait, but the one that the rate of the job asks for.
			if d := r.takeOwed(); d > 0 {
				select {
				case <-ctx.Done():
					return
				case <-r.clk.After(d):
				case <-r.wake: // paused, cancelled, or another job: the loop looks again
				}
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-r.clk.After(Every):
		}
	}
}

// settle sets the wait that the step owes to the rate. A command that comes after the step ends the
// wait, one that came before it is the state the step has read: the signal of the latter is emptied.
func (r *Runner) settle(owed time.Duration) {
	r.owed = owed
	select {
	case <-r.wake:
	default:
	}
}

// takeOwed gives the wait that the last step owes to the rate of its job, once.
func (r *Runner) takeOwed() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.owed
	r.owed = 0
	return d
}

// wakeUp ends the wait of the brake, if there is one (r.mu is held).
func (r *Runner) wakeUp() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// guarded keeps a fault of a step to this cluster, like one in a collection; it
// says whether the step did some work.
func (r *Runner) guarded(ctx context.Context) (worked bool) {
	defer func() {
		if p := recover(); p != nil {
			worked = false
			r.log.Error("replay: a step broke", "cluster", r.cluster, "panic", p)
		}
	}()
	step, cancel := context.WithTimeout(ctx, stepBudget)
	defer cancel()
	worked, err := r.Step(step)
	if err != nil && ctx.Err() == nil {
		r.log.Error("replay", "cluster", r.cluster, "err", err)
	}
	return worked
}

// Reopen pauses the job a stop left running.
func (r *Runner) Reopen(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	job, err := r.st.ActiveReplayJob(ctx, r.cluster)
	if err != nil || job == nil || job.State != store.ReplayRunning {
		return err
	}
	return r.pause(ctx, job, ReasonRestart)
}

func (r *Runner) pause(ctx context.Context, job *store.ReplayJob, reason string) error {
	// What the lot that led here did is in the base, not in the job as it was read.
	if fresh, err := r.st.ReplayJobByID(ctx, r.cluster, job.ID); err == nil {
		job = &fresh
	}
	if err := r.st.SetReplayState(ctx, job.ID, store.ReplayPaused, reason); err != nil {
		r.halt(job.ID, reason)
		return err
	}
	r.log.Warn("replay: paused", "cluster", r.cluster, "job", job.ID, "reason", reason)
	r.audit(ctx, Actor, "replay.paused", job.ID, map[string]any{"reason": reason, "done_messages": job.DoneMessages, "lost": job.Lost})
	return nil
}

func (r *Runner) halt(job int64, reason string) {
	r.rateMu.Lock()
	defer r.rateMu.Unlock()
	r.haltJob, r.haltReason = job, reason
}

// Show gives the job the state it has in memory when the base could not take it: paused, and why.
func (r *Runner) Show(job *store.ReplayJob) {
	r.rateMu.Lock()
	defer r.rateMu.Unlock()
	if r.haltJob == job.ID && job.Active() {
		job.State, job.Reason = store.ReplayPaused, r.haltReason
	}
}

// writeKept writes what the base refused before: the position first, then the pause it led to (r.mu is held).
func (r *Runner) writeKept(ctx context.Context) error {
	if u := r.unsaved; u != nil {
		if err := r.saveProgress(ctx, u.rate, u.job, u.partition, u.next, u.done, u.bytes); err != nil {
			return err
		}
	}
	r.rateMu.Lock()
	id, reason := r.haltJob, r.haltReason
	r.rateMu.Unlock()
	if id == 0 {
		return nil
	}
	if err := r.st.SetReplayState(ctx, id, store.ReplayPaused, reason); err != nil {
		return err
	}
	r.halt(0, "")
	r.audit(ctx, Actor, "replay.paused", id, map[string]any{"reason": reason})
	return nil
}

// Step does the next lot of the job, if it runs, and says whether it did some
// work, so that the loop does not wait before the next one.
func (r *Runner) Step(ctx context.Context) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.owed, r.made = 0, 0
	if err := r.writeKept(ctx); err != nil {
		// Nothing is produced meanwhile: a lot whose position is not written would be produced again.
		job, jerr := r.st.ActiveReplayJob(ctx, r.cluster)
		if jerr != nil || job == nil || job.State != store.ReplayRunning {
			return false, errors.Join(err, jerr)
		}
		if r.Show(job); job.State != store.ReplayRunning {
			return false, err
		}
		return false, r.failed(ctx, job, err)
	}
	job, err := r.st.ActiveReplayJob(ctx, r.cluster)
	if err != nil || job == nil || job.State != store.ReplayRunning {
		return false, err
	}
	if r.waiting(job) {
		return false, nil
	}
	if r.clusterChanged(job) {
		return false, r.pause(ctx, job, ReasonClusterChanged)
	}
	items, err := r.st.ReplayItems(ctx, job.ID, 1<<30, 0)
	if err != nil {
		return false, err
	}
	var it *store.ReplayItem
	for i := range items {
		if !items[i].Finished() {
			it = &items[i]
			break
		}
	}
	if it == nil {
		return true, r.finish(ctx, job)
	}
	began := r.clk.Now()
	if job.ID == r.pacedJob && began.Before(r.notBefore) {
		// Resumed during the wait that the rate asked for: what is left of it, from the last lot.
		r.settle(r.notBefore.Sub(began))
		return true, nil
	}
	if err := r.lot(ctx, job, it); err != nil {
		var capped *limitReached
		if errors.As(err, &capped) {
			r.fails = 0
			return true, r.pause(ctx, job, ReasonLimit+strconv.Itoa(capped.limit))
		}
		var behind *stableBehind
		if errors.As(err, &behind) {
			// A hold, not a failure: nothing is counted, the screen says what is waited for.
			if job.Reason == behind.Error() {
				return false, nil
			}
			return false, r.st.SetReplayState(ctx, job.ID, job.State, behind.Error())
		}
		return false, r.failed(ctx, job, err)
	}
	r.fails = 0
	// What the rate owes for the messages of the lot, less the time the lot took; a command that comes
	// after this step ends the wait, one that came before it is the state this step has read.
	end := r.clk.Now()
	r.settle(pace(r.made, job.Spec.Rate, end.Sub(began)))
	r.pacedJob, r.notBefore = job.ID, end.Add(r.owed)
	if job.Reason != "" {
		return true, r.st.SetReplayState(ctx, job.ID, job.State, "")
	}
	return true, nil
}

// failed keeps the error where the screen can say it. The job goes on at the next
// step, and waits for an operator after maxFailures in a row.
func (r *Runner) failed(ctx context.Context, job *store.ReplayJob, err error) error {
	if ctx.Err() != nil {
		return err // a stop, not a failure
	}
	text := err.Error()
	if len(text) > maxReason {
		text = text[:maxReason] + "…"
	}
	if r.fails++; r.fails >= maxFailures {
		r.fails = 0
		return errors.Join(err, r.pause(ctx, job, ReasonError+text))
	}
	return errors.Join(err, r.st.SetReplayState(ctx, job.ID, job.State, text))
}

// limitReached is what a lot says when the job has produced as many messages as it
// may, and what is left of its range holds more: the job waits for an operator.
type limitReached struct{ limit int }

func (e *limitReached) Error() string {
	return fmt.Sprintf("the replay has produced the %d messages that are allowed", e.limit)
}

// stableBehind is what a lot says when the last stable offset of the partition is behind the
// position or not given at all, as it is after a change of leader (KIP-207), or when the
// listing of the offsets did not answer within its step (a leader gone mute, which the client
// still asks until the cluster has elected another): the replay waits for it to come back.
type stableBehind struct{ text string }

func (e *stableBehind) Error() string { return e.text }

// hold holds the replay for at most lsoWait, counted from the first lot that found the stable
// offset behind the position or not available, the listing of the offsets without answer, or a
// read that gave nothing (silence, time over, no connection); after that the lot fails.
func (r *Runner) hold(what string) error {
	now := r.clk.Now()
	if r.behindSince.IsZero() {
		r.behindSince = now
	}
	if now.Sub(r.behindSince) >= lsoWait {
		return fmt.Errorf("%s, and did not come back within %s", what, lsoWait)
	}
	return &stableBehind{what + ": waiting for it"}
}

// lot reads the next lot of a partition from where Kafka last acknowledged,
// produces it, and moves the position once every message of it is acknowledged.
//
// Nothing here takes a silence for an end: a read that went quiet gives the lot what it
// read, and a lot that read nothing before the end of the range holds, then fails. The log may start
// above the position, the retention having taken what was there: that is told (and counted)
// before anything is read, and the job goes on from the start of the log. A last stable offset
// that is not given for the partition (the new leader answers OFFSET_NOT_AVAILABLE until its high
// watermark has caught up, KIP-207) or that is behind the position puts the job on hold, with no
// failure counted, until it comes back or lsoWait is over. So does a listing of the offsets that
// ends on the delay of its step while the job runs: the leader the client still asks has gone mute,
// the same passing silence. Any other error of it (a refusal of Kafka, a stop of the job) is a
// failure, or a stop, as ever.
func (r *Runner) lot(ctx context.Context, job *store.ReplayJob, it *store.ReplayItem) error {
	// Before anything is read: a target that cannot be had fails the lot.
	dst, err := r.writer(job)
	if err != nil {
		return err
	}
	starts, stable, err := r.src.StableOffsets(ctx, job.Source)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return r.hold(fmt.Sprintf("the offsets of %s did not answer within the step", job.Source))
		}
		return fmt.Errorf("start of %s: %w", job.Source, err)
	}
	if low, ok := starts[it.Partition]; ok && it.Next < low {
		to := min(low, it.Until)
		r.log.Warn("replay: the retention took offsets that were not read", "cluster", r.cluster, "job", job.ID,
			"topic", job.Source, "partition", it.Partition, "from", it.Next, "to", to)
		return r.st.SetReplayLost(ctx, job.ID, it.Partition, to, to-it.Next)
	}
	// The stable offset is listed once for the lot: the read goes up to it, and the position
	// moves to it only when the read ended on it. One that is not given (OFFSET_NOT_AVAILABLE
	// from a new leader) or that is behind the position holds the replay, for lsoWait at most.
	end, ok := stable[it.Partition]
	if !ok {
		return r.hold(fmt.Sprintf("the last stable offset of %s/%d is not available yet", job.Source, it.Partition))
	}
	if end < it.Next {
		return r.hold(fmt.Sprintf("the last stable offset of %s/%d (%d) went back behind the position (%d)", job.Source, it.Partition, end, it.Next))
	}

	var (
		recs  []source.Record
		offs  []int64 // the offset in the source of each message of recs
		sizes []int64
		bytes int64
	)
	next, reached, full := it.Next, false, false
	var undecided error
	// The header says the cluster of the source only when the replay goes to another cluster.
	origin := ""
	if job.TargetCluster != "" && job.TargetCluster != r.cluster {
		origin = r.cluster
	}
	// room is how many messages the job may still produce; -1 when nothing bounds it.
	room := -1
	if job.Spec.Limit > 0 {
		room = max(job.Spec.Limit-int(job.DoneMessages), 0)
	}
	filter := r.filter
	if job.Spec.Masked {
		if r.masked == nil { // never judged in the clear instead
			return fmt.Errorf("replay %d: its filters are judged on the masked messages and this runner has no masking", job.ID)
		}
		filter = r.masked
	}
	scan, cancel := context.WithTimeout(ctx, readBudget)
	err = r.src.ScanCommittedTo(scan, job.Source, it.Partition, it.Next, end, func(rec source.Record) bool {
		if rec.Offset >= it.Until {
			reached = true
			return false
		}
		if rec.Control {
			next = rec.Offset + 1 // a marker of a transaction: the position moves over it
			return true
		}
		pass, err := filter(scan, job.Source, rec, job.Spec.Key, job.Spec.Value)
		if err != nil {
			undecided = err // neither kept nor dropped: the lot ends before it
			return false
		}
		next = rec.Offset + 1
		if !pass {
			return true
		}
		recs = append(recs, ProducedFrom(origin, job.Source, rec, job.Spec.Keep))
		offs = append(offs, rec.Offset)
		sizes = append(sizes, SizeOf(rec))
		bytes += SizeOf(rec)
		// One more than may be produced shows that the limit is passed.
		full = !(len(recs) < lotSize(job.Spec.Rate) && bytes < lotBytes && (room < 0 || len(recs) <= room))
		return !full
	})
	cancel()
	idle := false
	switch {
	case err == nil:
		// The read ended on its own: it was read to the stable offset it was given, as
		// Kafka said (a silence is an error, never this). The messages of an aborted
		// transaction that it ends on give no record to move the position over, so it moves
		// to that stable offset, the range permitting; what lies beyond it is not read yet.
		// The jump is made only when the read ended on that very offset: the one it was
		// given, not another listed since, which a stable offset that goes back would make
		// lower, and the position would skip what is between.
		if !reached && !full && undecided == nil {
			next = max(next, min(it.Until, end))
		}
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		// The time of the read is over: what it got is a lot; a mute leader that got nothing
		// holds the replay, as a silence does.
		idle = true
	case errors.Is(err, kafkaclient.ErrScanIdle), errors.Is(err, kafkaclient.ErrConnecting):
		idle = true
	default:
		return fmt.Errorf("read %s/%d: %w", job.Source, it.Partition, err)
	}
	capped := room >= 0 && len(recs) > room
	if capped {
		// The limit is not passed: the lot is cut where it is reached, and the position
		// stops before the first message that is not produced.
		next = offs[room]
		recs, bytes = recs[:room], sumOf(sizes[:room])
		offs, sizes = offs[:room], sizes[:room]
	}
	if reached {
		next = it.Until
	}
	if len(recs) == 0 && next == it.Next && !capped {
		why := "the read made no progress"
		switch {
		case undecided != nil:
			why = undecided.Error()
		case idle:
			// A silence before the end that was given, as a leader that changed and does not
			// answer yet: the replay waits, as for a stable offset that is not there, and
			// fails only when the silence has lasted lsoWait.
			return r.hold(fmt.Sprintf("the read of %s/%d from %d went silent (or gave nothing: time over, no connection) before the stable offset %d", job.Source, it.Partition, it.Next, end))
		}
		return fmt.Errorf("read %s/%d from %d: %s", job.Source, it.Partition, it.Next, why)
	}
	r.behindSince = time.Time{} // the read gave something: no silence, no wait
	if len(recs) > 0 {
		produce, cancel := context.WithTimeout(ctx, produceBudget)
		err := dst.ProduceBatch(produce, job.Target, recs)
		cancel()
		if err != nil {
			// Kafka acknowledged the first messages, in order: they are not produced again.
			var part *kafkaclient.PartialWrite
			if errors.As(err, &part) && part.Acked > 0 {
				done := min(part.Acked, len(recs))
				if perr := r.saveProgress(ctx, job.Spec.Rate, job.ID, it.Partition, offs[done-1]+1, int64(done), sumOf(sizes[:done])); perr != nil {
					err = errors.Join(err, perr)
				}
			}
			if job.TargetCluster != "" {
				return fmt.Errorf("produce to %s on %s: %w", job.Target, job.TargetCluster, err)
			}
			return fmt.Errorf("produce to %s: %w", job.Target, err)
		}
	}
	if err := r.saveProgress(ctx, job.Spec.Rate, job.ID, it.Partition, next, int64(len(recs)), bytes); err != nil {
		return err
	}
	r.made = len(recs)
	if capped {
		return &limitReached{job.Spec.Limit}
	}
	return nil
}

// saveProgress writes what Kafka acknowledged under a context that a stop does not cancel: a lot
// that is produced but not written down would be produced again at the restart.
func (r *Runner) saveProgress(ctx context.Context, rate int, job int64, partition int32, next, done, bytes int64) error {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := r.st.SetReplayProgress(c, job, partition, next, done, bytes); err != nil {
		r.unsaved = &progress{rate, job, partition, next, done, bytes}
		return fmt.Errorf("write the position of the replay: %w", err)
	}
	r.unsaved = nil
	r.rateMu.Lock()
	defer r.rateMu.Unlock()
	if r.recentJob != job {
		r.recent, r.recentJob = nil, job
	}
	now := r.clk.Now()
	r.window = max(rateWindow, 3*pace(lotSize(rate), rate, 0))
	r.owes = pace(int(done), rate, 0)
	r.recent = append(lastLots(r.recent, now, r.window), acked{now, done})
	return nil
}

// lastLots drops the lots older than the window.
func lastLots(lots []acked, now time.Time, window time.Duration) []acked {
	for len(lots) > 0 && now.Sub(lots[0].at) > window {
		lots = lots[1:]
	}
	return lots
}

// Rate is the messages per second that the job produced over the lots of its window; false when it cannot be told: fewer
// than two lots in it (after a start, a resume or a restart), or nothing produced since the first of them.
func (r *Runner) Rate(job int64) (float64, bool) {
	r.rateMu.Lock()
	defer r.rateMu.Unlock()
	if r.recentJob != job {
		return 0, false
	}
	now := r.clk.Now()
	r.recent = lastLots(r.recent, now, r.window)
	if len(r.recent) < 2 {
		return 0, false
	}
	// The first lot only starts the clock: its messages were produced before it.
	var n int64
	for _, l := range r.recent[1:] {
		n += l.n
	}
	// Under a brake, while the next lot is not late, the speed is that from the first lot to the last: the wait that
	// runs is not a slowdown.
	end := now
	if last := r.recent[len(r.recent)-1].at; r.owes > 0 && now.Sub(last) <= r.owes+Every {
		end = last
	}
	d := end.Sub(r.recent[0].at).Seconds()
	if d <= 0 {
		return 0, false
	}
	return float64(n) / d, n > 0
}

func sumOf(n []int64) (total int64) {
	for _, v := range n {
		total += v
	}
	return total
}

// finish closes a job whose partitions are all read.
func (r *Runner) finish(ctx context.Context, job *store.ReplayJob) error {
	if err := r.st.SetReplayState(ctx, job.ID, store.ReplayDone, ""); err != nil {
		return err
	}
	r.audit(ctx, Actor, "replay.done", job.ID, counts(*job))
	return nil
}

func counts(j store.ReplayJob) map[string]any {
	return map[string]any{"messages": j.DoneMessages, "bytes": j.DoneBytes, "planned": j.Messages, "partitions": j.Partitions, "lost": j.Lost}
}

// Pause holds the next lots; the lot in flight, if any, is finished first.
func (r *Runner) Pause(ctx context.Context, actor string, id int64) error {
	return r.command(ctx, actor, id, "replay.pause", func(j *store.ReplayJob) (any, error) {
		if j.State != store.ReplayRunning {
			return nil, ErrState
		}
		return nil, r.st.SetReplayState(ctx, j.ID, store.ReplayPaused, ReasonOperator)
	})
}

// Resume goes on from the last offset Kafka acknowledged.
func (r *Runner) Resume(ctx context.Context, actor string, id int64) error {
	return r.command(ctx, actor, id, "replay.resume", func(j *store.ReplayJob) (any, error) {
		if j.State != store.ReplayPaused {
			return nil, ErrState
		}
		r.fails, r.behindSince = 0, time.Time{}
		// The pause is not part of the speed.
		r.rateMu.Lock()
		r.recent = nil
		r.rateMu.Unlock()
		return nil, r.st.SetReplayState(ctx, j.ID, store.ReplayRunning, "")
	})
}

// Cancel stops the job for good: what was produced stays, nothing more is.
func (r *Runner) Cancel(ctx context.Context, actor string, id int64) error {
	return r.command(ctx, actor, id, "replay.cancelled", func(j *store.ReplayJob) (any, error) {
		if err := r.st.SetReplayState(ctx, j.ID, store.ReplayCancelled, ""); err != nil {
			return nil, err
		}
		return counts(*j), nil
	})
}

// Active gives the replay of the cluster, running or in pause, if it has one.
func (r *Runner) Active(ctx context.Context) (*store.ReplayJob, error) {
	job, err := r.st.ActiveReplayJob(ctx, r.cluster)
	if job != nil {
		r.Show(job)
	}
	return job, err
}

// command runs what an operator asks of a job, after the lot in flight.
func (r *Runner) command(ctx context.Context, actor string, id int64, action string, do func(*store.ReplayJob) (any, error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.writeKept(ctx); err != nil {
		return err
	}
	job, err := r.st.ReplayJobByID(ctx, r.cluster, id)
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
	r.wakeUp()
	r.audit(ctx, cmp.Or(actor, Actor), action, id, details)
	return nil
}

// minLot is the fewest messages of a lot that a rate cuts it down to: under it a lot would be more
// of the cost of a step than of messages, and at one message per second the wait grows, not the number of lots.
const minLot = 100

// lotSize is the most messages of a lot at a rate (messages per second, 0 for none): the messages of
// a second, so that the brake paces the flow lot by lot, between minLot and lotMessages.
func lotSize(rate int) int {
	if rate <= 0 {
		return lotMessages
	}
	return min(max(rate, minLot), lotMessages)
}

// pace is what a lot of n messages owes of waiting at that rate once spent has gone by: the time
// the messages are worth at that rate (nothing for no rate).
func pace(n, rate int, spent time.Duration) time.Duration {
	if rate <= 0 || n <= 0 {
		return 0
	}
	return max(time.Duration(n)*time.Second/time.Duration(rate)-spent, 0)
}
