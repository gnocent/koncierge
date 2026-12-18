package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// queueOn puts one message due now in the queue of a channel.
func (r *rig) queueOn(channel, id string) {
	r.t.Helper()
	b, err := json.Marshal(Notification{Cluster: "c", ID: id, Kind: "k", Severity: "warn", Phase: PhaseStart, At: r.clk.Now().UnixMilli()})
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.st.Enqueue(r.ctx, []string{channel}, b, r.clk.Now().UnixMilli()); err != nil {
		r.t.Fatal(err)
	}
}

// A channel down with 150 lines due does not keep another channel from sending: the page is read by channel.
func TestChannelDownWithManyLinesDoesNotStopAnother(t *testing.T) {
	r := newRig(t)
	var tried, sent atomic.Int64
	r.e.send["down"] = func(context.Context, Notification) error { tried.Add(1); return context.DeadlineExceeded }
	r.e.send["fine"] = func(context.Context, Notification) error { sent.Add(1); return nil }
	for i := range 150 {
		r.queueOn("down", fmt.Sprintf("d%d", i))
	}
	r.queueOn("fine", "f")
	r.e.Deliver(r.ctx)
	if sent.Load() != 1 {
		t.Fatalf("the other channel sent %d, want 1", sent.Load())
	}
	if tried.Load() != 1 { // a failure holds the channel for the round
		t.Fatalf("the channel down was tried %d times in the round, want 1", tried.Load())
	}
}

// A channel that does not answer holds only itself: another one sends while it waits.
func TestChannelBlockedDoesNotStopAnother(t *testing.T) {
	r := newRig(t)
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	r.e.send["slow"] = func(context.Context, Notification) error { entered <- struct{}{}; <-release; return nil }
	sentFine := make(chan struct{}, 1)
	r.e.send["fine"] = func(context.Context, Notification) error { sentFine <- struct{}{}; return nil }
	r.queueOn("slow", "s")
	r.queueOn("fine", "f")
	done := make(chan struct{})
	go func() { r.e.Deliver(r.ctx); close(done) }()
	<-entered
	select {
	case <-sentFine: // it went while the other one waits
	case <-done:
		t.Fatal("Deliver returned before the blocked channel answered")
	}
	close(release)
	<-done
}

// A channel sends for a budget by round; the rest of its lines waits for the next one, the others are not cut.
func TestChannelBudgetLeavesTheRestForTheNextRound(t *testing.T) {
	r := newRig(t)
	var slow, other atomic.Int64
	otherDone := make(chan struct{})
	r.e.send["slow"] = func(context.Context, Notification) error {
		select { // the other channel has sent all its lines before the clock jumps
		case <-otherDone:
		case <-time.After(30 * time.Second): // a guard against a hang, not a measure
			t.Error("the other channel did not send its 3 lines: the channels are not sent side by side")
		}
		slow.Add(1)
		r.clk.Advance(channelBudget + time.Second) // the first send used all the budget
		return nil
	}
	r.e.send["other"] = func(context.Context, Notification) error {
		if other.Add(1) == 3 {
			close(otherDone)
		}
		return nil
	}
	for _, id := range []string{"a", "b", "c"} {
		r.queueOn("slow", id)
		r.queueOn("other", id)
	}
	r.e.Deliver(r.ctx)
	if slow.Load() != 1 || other.Load() != 3 {
		t.Fatalf("slow %d, other %d, want 1 and 3", slow.Load(), other.Load())
	}
	left, _ := r.st.Due(r.ctx, r.clk.Now().UnixMilli(), 10)
	slowLeft, otherLeft := 0, 0
	for _, o := range left {
		switch o.Channel {
		case "slow":
			slowLeft++
		case "other":
			otherLeft++
		}
	}
	if slowLeft != 2 || otherLeft != 0 {
		t.Fatalf("slow has %d lines left, other %d, want 2 and 0", slowLeft, otherLeft)
	}
	r.e.Deliver(r.ctx)
	if slow.Load() != 2 {
		t.Fatalf("the next round did not go on: %d", slow.Load())
	}
}

// A send that went just before the stop is marked sent: the line is not sent again at the next start.
func TestSentLineIsMarkedWhenTheStopFollowsTheSend(t *testing.T) {
	r := newRig(t)
	ctx, stop := context.WithCancel(r.ctx)
	defer stop()
	r.e.send["fine"] = func(context.Context, Notification) error { stop(); return nil }
	r.queueOn("fine", "f")
	r.e.Deliver(ctx)
	left, _ := r.st.Due(r.ctx, r.clk.Now().UnixMilli(), 10)
	if len(left) != 0 {
		t.Fatalf("%d lines still due after a send that went", len(left))
	}
}
