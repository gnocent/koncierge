package replay

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The review of step 9: a silence is never an end, the limit is checked again, a filter that
// cannot tell fails the lot, the acknowledged part of a lot is kept, the retention is told.

// A silence of the read is no end of the partition, whatever the plan met: what it read is
// replayed, then the lots that read nothing fail, and after three the job waits for an
// operator, with the rest of the range still to do (the reverse of what it did).
func TestASilenceIsNeverTheEndOfAPartition(t *testing.T) {
	src := &log{records: messages(10), silent: true}
	f := start(t, src, store.ReplayItem{From: 0, Until: 20, Messages: 20}, store.ReplaySpec{}, nil)
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := f.item(); got.Next != 10 || got.Finished() || got.DoneMessages != 10 {
		t.Fatalf("after the messages: %+v", got)
	}
	clk := f.runner.clk.(*clock.Manual)
	// The silences are waited for (a leader that changed): no failure, no pause, however many.
	for i := range 5 {
		if worked, err := f.step(); worked || err != nil {
			t.Fatalf("the silence %d: %v %v", i, worked, err)
		}
		if got := f.state(); got.State != store.ReplayRunning || !strings.Contains(got.Reason, "silent") || !strings.Contains(got.Reason, "waiting for it") || f.runner.fails != 0 {
			t.Fatalf("job: %+v, %d failures", got, f.runner.fails)
		}
		clk.Advance(time.Minute)
	}
	// Once lsoWait is over the silence fails the lot, and after three the job waits for an operator.
	clk.Advance(lsoWait)
	for i := range 2 {
		if worked, err := f.step(); worked || err == nil || !strings.Contains(err.Error(), "silent") {
			t.Fatalf("the silence %d: %v %v", i, worked, err)
		}
		if got := f.state(); got.State != store.ReplayRunning || !strings.Contains(got.Reason, "silent") {
			t.Fatalf("job: %+v", got)
		}
	}
	if _, err := f.step(); err == nil {
		t.Fatal("no error the third time")
	}
	if got := f.state(); got.State != store.ReplayPaused || !strings.HasPrefix(got.Reason, ReasonError) || !strings.Contains(got.Reason, "silent") {
		t.Fatalf("job: %+v", got)
	}
	if got := f.item(); got.Finished() || got.Next != 10 {
		t.Errorf("the partition is taken for read: %+v", got)
	}

	// The partition answers again: the end of the range is reached by a message past it.
	src.silent = false
	src.records = messages(25)
	if err := f.runner.Resume(context.Background(), "op", f.job); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if worked, err := f.step(); err != nil || !worked {
			break
		}
	}
	if got := f.state(); got.State != store.ReplayDone || got.DoneMessages != 20 {
		t.Errorf("job: %+v", got)
	}
}

// The markers of transactions move the position: a log that ends with one needs no
// silence, and a stretch made of markers is no lot that read nothing.
func TestTheMarkersOfTransactionsMoveThePosition(t *testing.T) {
	records := messages(6)
	for _, o := range []int{3, 5} { // a commit marker after the messages 0-2 and one at the end
		records[o] = source.Record{Partition: 4, Offset: int64(o), Control: true}
	}
	src := &log{records: records}
	f := start(t, src, store.ReplayItem{From: 0, Until: 6, Messages: 4}, store.ReplaySpec{}, nil)
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := f.item(); got.Next != 6 || got.DoneMessages != 4 || !got.Finished() {
		t.Fatalf("item: %+v", got)
	}
	if got := src.lots(); len(got) != 1 || got[0] != 4 {
		t.Errorf("lots: %v (a marker is no message)", got)
	}
	// Nothing but markers up to the end of the range.
	only := make([]source.Record, 5)
	for i := range only {
		only[i] = source.Record{Partition: 4, Offset: int64(i), Control: true}
	}
	f = start(t, &log{records: only}, store.ReplayItem{From: 0, Until: 5}, store.ReplaySpec{}, nil)
	if worked, err := f.step(); !worked || err != nil || !f.item().Finished() {
		t.Errorf("markers: %v %v %+v", worked, err, f.item())
	}
}

// The job checks the limit again on what it produces: a plan that undercounted does not let
// it go past, it stops in pause with a reason that says the limit, having produced up to it.
func TestTheJobStopsAtTheLimitItWasGiven(t *testing.T) {
	src := &log{records: messages(300)}
	f := start(t, src, store.ReplayItem{From: 0, Until: 300, Messages: 40}, store.ReplaySpec{Limit: 100}, nil)
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	got, job := f.item(), f.state()
	if job.State != store.ReplayPaused || job.Reason != ReasonLimit+"100" || job.DoneMessages != 100 || got.Next != 100 || got.Finished() {
		t.Fatalf("job %+v, item %+v", job, got)
	}
	if lots := src.lots(); len(lots) != 1 || lots[0] != 100 || string(src.produced[0][99].Value) != "v99" {
		t.Errorf("lots: %v", lots)
	}
	// Resumed, it has no room: it stops again, having produced nothing more.
	if err := f.runner.Resume(context.Background(), "op", f.job); err != nil {
		t.Fatal(err)
	}
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if job = f.state(); job.State != store.ReplayPaused || job.DoneMessages != 100 || len(src.produced) != 1 {
		t.Errorf("job: %+v, %d lots", job, len(src.produced))
	}
	// A range that holds as many messages as the limit allows is done, not stopped.
	exact := &log{records: messages(100)}
	g := start(t, exact, store.ReplayItem{From: 0, Until: 100, Messages: 100}, store.ReplaySpec{Limit: 100}, nil)
	g.step()
	g.step()
	if job = g.state(); job.State != store.ReplayDone || job.DoneMessages != 100 {
		t.Errorf("exactly the limit: %+v", job)
	}
}

// A filter that cannot tell fails the lot where it stands: what came before it is
// produced and the position stops at it; the message is neither kept nor dropped.
func TestAFilterThatCannotTellFailsTheLot(t *testing.T) {
	src := &log{records: messages(10)}
	down := true
	registry := func(_ context.Context, _ string, rec source.Record, _, _ string) (bool, error) {
		if down && rec.Offset >= 4 {
			return false, errors.New("the value of the message cannot be decoded to be filtered: schema 7 cannot be had")
		}
		return true, nil
	}
	f := start(t, src, store.ReplayItem{From: 0, Until: 10, Messages: 10}, store.ReplaySpec{Value: "x"}, registry)
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := f.item(); got.Next != 4 || got.DoneMessages != 4 {
		t.Fatalf("what came before: %+v", got)
	}
	for i := range 3 {
		if worked, err := f.step(); worked || err == nil || !strings.Contains(err.Error(), "cannot be had") {
			t.Fatalf("step %d: %v %v", i, worked, err)
		}
	}
	if job := f.state(); job.State != store.ReplayPaused || !strings.HasPrefix(job.Reason, ReasonError) || job.DoneMessages != 4 {
		t.Fatalf("job: %+v", job)
	}
	down = false
	if err := f.runner.Resume(context.Background(), "op", f.job); err != nil {
		t.Fatal(err)
	}
	f.step()
	f.step()
	if job := f.state(); job.State != store.ReplayDone || job.DoneMessages != 10 || len(src.produced) != 2 {
		t.Errorf("job: %+v, %v", job, src.lots())
	}
}

// partialLog acknowledges the first records of its first batch and then fails, as a broker that
// goes away mid-lot does.
type partialLog struct {
	*log
	acked int
	spent bool
}

func (p *partialLog) ProduceBatch(_ context.Context, topic string, recs []source.Record) error {
	p.log.mu.Lock()
	defer p.log.mu.Unlock()
	if p.spent {
		p.log.produced = append(p.log.produced, recs)
		return nil
	}
	p.spent = true
	p.log.produced = append(p.log.produced, recs[:p.acked])
	return &kafkaclient.PartialWrite{Acked: p.acked, Err: fmt.Errorf("%d of %d records acknowledged: the broker went away", p.acked, len(recs))}
}

// The lot of which Kafka acknowledged the first messages is not produced again from its first
// message: the position moves up to the first that was not.
func TestTheAcknowledgedPartOfALotIsNotProducedAgain(t *testing.T) {
	inner := &log{records: messages(30)}
	src := &partialLog{log: inner, acked: 12}
	third := func(_ context.Context, _ string, rec source.Record, _, _ string) (bool, error) {
		return rec.Offset%3 != 1, nil
	}
	f := start(t, src.log, store.ReplayItem{From: 0, Until: 30, Messages: 20}, store.ReplaySpec{}, third)
	f.runner.src = src
	if worked, err := f.step(); worked || err == nil || !strings.Contains(err.Error(), "went away") {
		t.Fatalf("first step: %v %v", worked, err)
	}
	// 20 messages in the lot (the offsets that are not 1 mod 3); the first 12 are acknowledged, up to the offset 17.
	got := f.item()
	if got.DoneMessages != 12 || got.Next != 18 {
		t.Fatalf("after the failure: %+v", got)
	}
	if job := f.state(); job.State != store.ReplayRunning || job.DoneMessages != 12 {
		t.Errorf("job: %+v", job)
	}
	f.step()
	f.step()
	if job := f.state(); job.State != store.ReplayDone || job.DoneMessages != 20 {
		t.Fatalf("job: %+v", job)
	}
	// Every message once: 12, then the 8 that were left.
	seen := map[string]int{}
	for _, lot := range inner.produced {
		for _, rec := range lot {
			seen[string(rec.Value)]++
		}
	}
	if len(seen) != 20 {
		t.Errorf("%d different messages produced", len(seen))
	}
	for v, n := range seen {
		if n != 1 {
			t.Errorf("%s produced %d times", v, n)
		}
	}
}

// The retention takes the start of the log above the position: the job does not read from
// where Kafka would silently start again. It counts the offsets lost, goes on from the start
// of the log, and an item whose range is all gone is finished.
func TestTheRetentionIsToldAndTheJobGoesOnFromTheStartOfTheLog(t *testing.T) {
	src := &log{records: messages(30), start: 12}
	f := start(t, src, store.ReplayItem{From: 0, Until: 30, Messages: 30}, store.ReplaySpec{}, nil)
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := f.item(); got.Next != 12 || got.Lost != 12 || got.DoneMessages != 0 || len(src.produced) != 0 {
		t.Fatalf("after the jump: %+v", got)
	}
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := f.item(); got.Next != 30 || got.Lost != 12 || got.DoneMessages != 18 {
		t.Fatalf("after the lot: %+v", got)
	}
	f.step()
	job := f.state()
	if job.State != store.ReplayDone || job.Lost != 12 || job.DoneMessages != 18 {
		t.Fatalf("job: %+v", job)
	}

	// Everything of the range is gone.
	gone := &log{records: messages(30), start: 40}
	g := start(t, gone, store.ReplayItem{From: 0, Until: 30, Messages: 30}, store.ReplaySpec{}, nil)
	g.step()
	if got := g.item(); !got.Finished() || got.Lost != 30 {
		t.Errorf("all gone: %+v", got)
	}
	g.step()
	if job := g.state(); job.State != store.ReplayDone || job.Lost != 30 || job.DoneMessages != 0 {
		t.Errorf("job: %+v", job)
	}
}

// A silence that ends (the new leader answers) is waited for, then the replay goes on to the
// end of its range: no failure is counted and the job is done.
func TestASilenceThatEndsIsWaitedFor(t *testing.T) {
	src := &log{records: messages(10), silent: true}
	f := start(t, src, store.ReplayItem{From: 0, Until: 20, Messages: 20}, store.ReplaySpec{}, nil)
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	clk := f.runner.clk.(*clock.Manual)
	for range 4 { // more than the three failures that pause a job
		if worked, err := f.step(); worked || err != nil {
			t.Fatal(worked, err)
		}
		clk.Advance(30 * time.Second)
	}
	src.mu.Lock()
	src.silent = false
	src.records = messages(25)
	src.mu.Unlock()
	for range 5 {
		if worked, err := f.step(); err != nil || !worked {
			break
		}
	}
	if got := f.state(); got.State != store.ReplayDone || got.DoneMessages != 20 || got.Reason != "" || f.runner.fails != 0 {
		t.Errorf("job: %+v, %d failures", got, f.runner.fails)
	}
}

// failing is a log whose read ends on err, once its messages are given.
type failing struct {
	*log
	err error
}

func (l *failing) ScanCommittedTo(ctx context.Context, topic string, partition int32, from, end int64, fn func(source.Record) bool) error {
	if err := l.log.Scan(ctx, topic, partition, from, func(rec source.Record) bool { return rec.Offset < end && fn(rec) }); err != nil {
		return err
	}
	return l.err
}

// A leader that is mute (the time of the read over) or not connected yet gives no message: as
// a silence it is waited for, with no failure counted, and the replay ends when it answers.
func TestAMuteLeaderOrNoConnectionIsWaitedFor(t *testing.T) {
	for name, cause := range map[string]error{
		"time over":     context.DeadlineExceeded,
		"no connection": fmt.Errorf("scan: %w", kafkaclient.ErrConnecting),
	} {
		t.Run(name, func(t *testing.T) {
			src := &failing{log: &log{records: messages(10)}, err: cause}
			f := start(t, src.log, store.ReplayItem{From: 0, Until: 20, Messages: 20}, store.ReplaySpec{}, nil)
			f.runner.src = src
			if worked, err := f.step(); !worked || err != nil {
				t.Fatal(worked, err)
			}
			clk := f.runner.clk.(*clock.Manual)
			for range 4 {
				if worked, err := f.step(); worked || err != nil {
					t.Fatal(worked, err)
				}
				if got := f.state(); got.State != store.ReplayRunning || !strings.Contains(got.Reason, "waiting for it") || f.runner.fails != 0 {
					t.Fatalf("job: %+v, %d failures", got, f.runner.fails)
				}
				clk.Advance(30 * time.Second)
			}
			src.err = nil
			src.log.mu.Lock()
			src.log.records = messages(25)
			src.log.mu.Unlock()
			for range 5 {
				if worked, err := f.step(); err != nil || !worked {
					break
				}
			}
			if got := f.state(); got.State != store.ReplayDone || got.DoneMessages != 20 || got.Reason != "" || f.runner.fails != 0 {
				t.Errorf("job: %+v, %d failures", got, f.runner.fails)
			}
		})
	}
}

// cancelingLog cancels the context of the step while it produces, as a stop does, and succeeds.
type cancelingLog struct {
	*log
	cancel context.CancelFunc
}

func (c *cancelingLog) ProduceBatch(ctx context.Context, topic string, recs []source.Record) error {
	err := c.log.ProduceBatch(ctx, topic, recs)
	c.cancel()
	return err
}

// What Kafka acknowledged is written down even if the stop cancelled the context of the step:
// otherwise the lot would be produced again at the restart.
func TestTheProgressIsWrittenEvenIfTheStepWasCancelled(t *testing.T) {
	inner := &log{records: messages(10)}
	f := start(t, inner, store.ReplayItem{From: 0, Until: 10, Messages: 10}, store.ReplaySpec{}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.runner.src = &cancelingLog{log: inner, cancel: cancel}
	if _, err := f.runner.Step(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.item(); got.Next != 10 || got.DoneMessages != 10 {
		t.Fatalf("progress lost: %+v", got)
	}
}
