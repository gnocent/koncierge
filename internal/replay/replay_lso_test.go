package replay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// ScanCommittedTo reads as ScanCommitted does, up to the end that the caller gives (the last
// stable offset it listed): the log holds the messages of committed transactions only.
func (l *log) ScanCommittedTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(source.Record) bool) error {
	return l.Scan(ctx, topic, partition, from, func(rec source.Record) bool {
		return rec.Offset < end && fn(rec)
	})
}

// receding is a log whose last stable offset moves under the replay, as it does when the leader
// changes (KIP-207): each listing of it gives the next of lsos, the last one going on, and a
// read never gets past visible, the stable offset that the broker really has then.
type receding struct {
	*log
	mu      sync.Mutex
	lsos    []int64
	visible int64
	absent  bool // the listing gives no stable offset for the partition (OFFSET_NOT_AVAILABLE)
	// listErr is what the listing answers instead of offsets (a leader that went mute: the step
	// of the client ends on its delay), and onList is called when it does so.
	listErr error
	onList  func()
}

func (s *receding) set(visible int64, lsos ...int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.visible, s.lsos = visible, lsos
}

func (s *receding) setAbsent(absent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.absent = absent
}

func (s *receding) setListErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listErr = err
}

func (s *receding) list() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	lso := s.lsos[0]
	if len(s.lsos) > 1 {
		s.lsos = s.lsos[1:]
	}
	return lso
}

func (s *receding) StableOffsets(ctx context.Context, topic string) (map[int32]int64, map[int32]int64, error) {
	starts, _, err := s.log.StableOffsets(ctx, topic)
	s.mu.Lock()
	absent, listErr, onList := s.absent, s.listErr, s.onList
	s.mu.Unlock()
	if listErr != nil {
		if onList != nil {
			onList()
		}
		return nil, nil, listErr
	}
	if absent {
		return starts, map[int32]int64{}, err
	}
	return starts, map[int32]int64{4: s.list()}, err
}

// ScanCommitted lists the stable offset again, as the scan of a client does.
func (s *receding) ScanCommitted(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	return s.ScanCommittedTo(ctx, topic, partition, from, s.list(), fn)
}

func (s *receding) ScanCommittedTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(source.Record) bool) error {
	s.mu.Lock()
	visible := s.visible
	s.mu.Unlock()
	for o := from; o < end; o++ {
		if o >= visible || o >= int64(len(s.log.records)) {
			return kafkaclient.ErrScanIdle // the stable offset went back: nothing comes
		}
		if !fn(s.log.records[o]) {
			return nil
		}
	}
	return nil
}

type recededJob struct {
	*fixture
	src *receding
	clk *clock.Manual
}

// startReceding records a replay of the first 10 messages of the partition 4.
func startReceding(t *testing.T) *recededJob {
	t.Helper()
	ctx := context.Background()
	src := &receding{log: &log{records: messages(10)}}
	src.set(10, 10)
	clk := clock.NewManual(time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	filter := func(context.Context, string, source.Record, string, string) (bool, error) { return true, nil }
	r := New("c", src, st, filter, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	id, err := r.Start(ctx, store.ReplayJob{Actor: "someone", Source: "in", Target: "out"}, []store.ReplayItem{{Partition: 4, From: 0, Until: 10, Messages: 10}})
	if err != nil {
		t.Fatal(err)
	}
	return &recededJob{fixture: &fixture{t: t, st: st, src: src.log, runner: r, job: id}, src: src, clk: clk}
}

// values are the messages produced so far, in order.
func (j *recededJob) values() (out []string) {
	for _, lot := range j.src.log.produced {
		for _, rec := range lot {
			out = append(out, string(rec.Value))
		}
	}
	return out
}

func (j *recededJob) waits() { j.t.Helper(); j.waitsOn("stable offset") }

// waitsOn is a step that waits, with a reason that says what it waits for.
func (j *recededJob) waitsOn(what string) {
	j.t.Helper()
	if worked, err := j.step(); worked || err != nil {
		j.t.Fatalf("a replay that waits does no work and fails nothing: %v %v", worked, err)
	}
	if got := j.state(); got.State != store.ReplayRunning || !strings.Contains(got.Reason, what) {
		j.t.Fatalf("job: %+v", got)
	}
	if j.runner.fails != 0 {
		j.t.Fatalf("%d failures counted", j.runner.fails)
	}
}

// The stable offset the lot listed is the end of its read: one that went back under the read is
// no end, so the position does not jump to the offset listed first, and what the read could
// not give is read when it comes back, once.
func TestAStableOffsetThatGoesBackDuringALotIsNotTheEnd(t *testing.T) {
	j := startReceding(t)
	j.src.set(6, 10, 6) // listed at 10, then taken back to 6 (the scan of a client lists it again)
	if worked, err := j.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := j.item(); got.Next != 6 || got.Finished() || got.DoneMessages != 6 {
		t.Fatalf("item: %+v", got)
	}
	j.src.set(10, 10)
	if worked, err := j.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := j.item(); got.Next != 10 || !got.Finished() || got.DoneMessages != 10 {
		t.Fatalf("item: %+v", got)
	}
	want := make([]string, 10)
	for i := range want {
		want[i] = string(messages(10)[i].Value)
	}
	if got := j.values(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("produced %v, want each message once, in order", got)
	}
}

// A stable offset behind the position puts the replay on hold without a failure, for lsoWait
// at most; then it fails like any lot, with a message that says so, and after three failures
// the job waits for an operator. Nothing is produced meanwhile.
func TestAStableOffsetBehindThePositionIsWaitedForThenFails(t *testing.T) {
	j := startReceding(t)
	j.src.set(6, 6)
	if worked, err := j.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := j.item(); got.Next != 6 {
		t.Fatalf("item: %+v", got)
	}

	j.src.set(4, 4) // taken back below the position
	j.waits()
	j.clk.Advance(lsoWait - time.Second)
	j.waits()
	j.waits()
	if got := j.item(); got.Next != 6 || got.DoneMessages != 6 || len(j.values()) != 6 {
		t.Errorf("the wait read or produced: %+v, %d produced", got, len(j.values()))
	}

	j.clk.Advance(time.Second)
	for i := range 2 {
		worked, err := j.step()
		if worked || err == nil || !strings.Contains(err.Error(), "went back") {
			t.Fatalf("failure %d: %v %v", i, worked, err)
		}
		if got := j.state(); got.State != store.ReplayRunning || !strings.Contains(got.Reason, "went back") {
			t.Fatalf("job: %+v", got)
		}
	}
	if _, err := j.step(); err == nil {
		t.Fatal("no error the third time")
	}
	if got := j.state(); got.State != store.ReplayPaused || !strings.HasPrefix(got.Reason, ReasonError) || !strings.Contains(got.Reason, "went back") {
		t.Fatalf("job: %+v", got)
	}

	// An operator who resumes it gets a new wait, not the one that is over.
	j.src.set(4, 4)
	if err := j.runner.Resume(context.Background(), "op", j.job); err != nil {
		t.Fatal(err)
	}
	j.waits()
}

// A stable offset that comes back during the wait lets the replay go on from where it was,
// with no failure kept; a later one starts a wait of its own.
func TestAStableOffsetThatComesBackEndsTheWait(t *testing.T) {
	j := startReceding(t)
	j.src.set(6, 6)
	if _, err := j.step(); err != nil {
		t.Fatal(err)
	}
	j.src.set(4, 4)
	j.waits()
	j.clk.Advance(lsoWait - time.Minute)
	j.waits()

	j.src.set(8, 8)
	if worked, err := j.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := j.item(); got.Next != 8 || got.DoneMessages != 8 {
		t.Fatalf("item: %+v", got)
	}
	if got := j.state(); got.Reason != "" || j.runner.fails != 0 {
		t.Fatalf("the wait left a trace: %+v, %d failures", got, j.runner.fails)
	}

	j.src.set(3, 3)
	j.waits()
	j.clk.Advance(2 * time.Minute) // more than what is left of the first wait
	j.waits()

	j.src.set(10, 10)
	if _, err := j.step(); err != nil {
		t.Fatal(err)
	}
	if got := j.item(); !got.Finished() || got.DoneMessages != 10 || len(j.values()) != 10 {
		t.Errorf("item: %+v, %d produced", got, len(j.values()))
	}
}

// A partition whose stable offset the listing does not give (OFFSET_NOT_AVAILABLE, which the new
// leader answers until its high watermark has caught up, KIP-207) is waited for as a stable
// offset behind the position is: no failure counted, no pause, nothing lost or produced twice.
func TestAStableOffsetNotAvailableIsWaitedFor(t *testing.T) {
	j := startReceding(t)
	j.src.set(6, 6)
	if worked, err := j.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	j.src.setAbsent(true)
	for range 5 { // more than the three failures that pause a job
		j.waits()
		j.clk.Advance(30 * time.Second)
	}
	if got := j.state(); !strings.Contains(got.Reason, "not available") {
		t.Errorf("the screen does not say what is waited for: %+v", got)
	}
	if got := j.item(); got.Next != 6 || got.DoneMessages != 6 || len(j.values()) != 6 {
		t.Errorf("the wait read or produced: %+v, %d produced", got, len(j.values()))
	}

	j.src.setAbsent(false)
	j.src.set(10, 10)
	if worked, err := j.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := j.state(); got.Reason != "" || j.runner.fails != 0 {
		t.Fatalf("the wait left a trace: %+v, %d failures", got, j.runner.fails)
	}
	if worked, err := j.step(); !worked || err != nil { // the last step closes the job
		t.Fatal(worked, err)
	}
	if got := j.state(); got.State != store.ReplayDone {
		t.Fatalf("job: %+v", got)
	}
	want := make([]string, 10)
	for i := range want {
		want[i] = string(messages(10)[i].Value)
	}
	if got := j.values(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("produced %v, want each message once, in order", got)
	}
}

// A stable offset that stays unavailable for lsoWait fails the lot, with a message that says so.
func TestAStableOffsetNotAvailableForTooLongFails(t *testing.T) {
	j := startReceding(t)
	j.src.setAbsent(true)
	j.waits()
	j.clk.Advance(lsoWait - time.Second)
	j.waits()
	j.clk.Advance(time.Second)
	worked, err := j.step()
	if worked || err == nil || !strings.Contains(err.Error(), "not available") || !strings.Contains(err.Error(), "did not come back within 5m0s") {
		t.Fatalf("%v %v", worked, err)
	}
	if got := j.state(); got.State != store.ReplayRunning || !strings.Contains(got.Reason, "did not come back") {
		t.Fatalf("job: %+v", got)
	}
}

// timedOut is what the source gives when the client asked a leader that went mute (a broker
// frozen, its ISR not reduced yet) and the step ended on its delay, as kadm tells it.
var timedOut = fmt.Errorf("request ListOffsets has 1 separate shard errors, first: %w", context.DeadlineExceeded)

// An offsets listing that ends on the delay of its step is the passing silence of a leader, as
// OFFSET_NOT_AVAILABLE is: the replay waits, with no failure counted and no pause, however
// many steps it takes, and goes on to the exact end when the listing answers again.
func TestAnOffsetsListingThatTimesOutIsWaitedFor(t *testing.T) {
	j := startReceding(t)
	j.src.set(6, 6)
	if worked, err := j.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	j.src.setListErr(timedOut)
	for range 5 { // more than the three failures that pause a job
		j.waitsOn("did not answer within the step")
		j.clk.Advance(30 * time.Second)
	}
	if got := j.state(); !strings.Contains(got.Reason, "waiting for it") {
		t.Errorf("the screen does not say what is waited for: %+v", got)
	}
	if got := j.item(); got.Next != 6 || got.DoneMessages != 6 || len(j.values()) != 6 {
		t.Errorf("the wait read or produced: %+v, %d produced", got, len(j.values()))
	}

	j.src.setListErr(nil)
	j.src.set(10, 10)
	if worked, err := j.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := j.state(); got.Reason != "" || j.runner.fails != 0 {
		t.Fatalf("the wait left a trace: %+v, %d failures", got, j.runner.fails)
	}
	if worked, err := j.step(); !worked || err != nil { // the last step closes the job
		t.Fatal(worked, err)
	}
	if got := j.state(); got.State != store.ReplayDone {
		t.Fatalf("job: %+v", got)
	}
	want := make([]string, 10)
	for i := range want {
		want[i] = string(messages(10)[i].Value)
	}
	if got := j.values(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("produced %v, want each message once, in order", got)
	}
}

// A listing that keeps timing out for lsoWait fails the lot, with a message that says what did
// not answer.
func TestAnOffsetsListingThatTimesOutForTooLongFails(t *testing.T) {
	j := startReceding(t)
	j.src.setListErr(timedOut)
	j.waitsOn("did not answer within the step")
	j.clk.Advance(lsoWait - time.Second)
	j.waitsOn("did not answer within the step")
	j.clk.Advance(time.Second)
	worked, err := j.step()
	if worked || err == nil || !strings.Contains(err.Error(), "did not answer within the step") || !strings.Contains(err.Error(), "did not come back within 5m0s") {
		t.Fatalf("%v %v", worked, err)
	}
	if got := j.state(); got.State != store.ReplayRunning || !strings.Contains(got.Reason, "did not come back") {
		t.Fatalf("job: %+v", got)
	}
}

// A delay that is the job's own (its context ended: a stop, the server going down) is no wait:
// nothing is held, nothing is counted, and the error goes up as it is.
func TestAnOffsetsListingEndedByTheStopOfTheJobIsNoWait(t *testing.T) {
	j := startReceding(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	j.src.onList = cancel
	j.src.setListErr(timedOut)
	worked, err := j.runner.Step(ctx)
	if worked || err == nil {
		t.Fatalf("%v %v", worked, err)
	}
	if got := j.state(); got.Reason != "" || j.runner.fails != 0 || !j.runner.behindSince.IsZero() {
		t.Fatalf("the stop left a trace: %+v, %d failures, wait since %v", got, j.runner.fails, j.runner.behindSince)
	}
}

// An error of Kafka that is not a delay (the listing refused) is a failure, as before.
func TestAnOffsetsListingRefusedIsAFailure(t *testing.T) {
	j := startReceding(t)
	j.src.setListErr(errors.New("request ListOffsets: TOPIC_AUTHORIZATION_FAILED"))
	worked, err := j.step()
	if worked || err == nil || !strings.Contains(err.Error(), "TOPIC_AUTHORIZATION_FAILED") {
		t.Fatalf("%v %v", worked, err)
	}
	if j.runner.fails != 1 || !j.runner.behindSince.IsZero() {
		t.Fatalf("%d failures, wait since %v", j.runner.fails, j.runner.behindSince)
	}
}
