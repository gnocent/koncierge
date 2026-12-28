package clusters

import (
	"context"
	"testing"
	"time"
)

func TestStreamsPassPublishesAndKeepsTheLastReportOnAFault(t *testing.T) {
	r := newRig(t)
	r.run(2)
	c := r.c
	if c.streamsLast() != nil {
		t.Fatal("before the first pass the report is absent: the screens say the calculation is under way")
	}
	if !c.streamsPass(r.ctx) {
		t.Fatal("the pass of a cluster with a topology publishes")
	}
	first := c.streamsLast()
	if first == nil || first.At != r.clk.Now().UnixMilli() || first.Apps == nil {
		t.Fatalf("report: %+v", first)
	}
	c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport { panic("boom") }
	if c.streamsPass(r.ctx) {
		t.Fatal("a pass that broke publishes nothing")
	}
	if c.streamsLast() != first {
		t.Fatal("the last report is kept when a pass breaks")
	}
}

func TestStreamsRunPassesAtTheStartAndEveryTenMinutes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var n int
	r.c.streamsMemo.compute = func(_ *Cluster, _ context.Context, now time.Time) *streamsReport {
		n++
		return &streamsReport{At: now.UnixMilli()}
	}
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() { r.c.streamsRun(ctx, time.Minute); close(done) }()
	r.clk.BlockUntil(1)
	r.clk.Advance(time.Minute)
	r.clk.BlockUntil(1)
	r.clk.Advance(streamsEvery)
	r.clk.BlockUntil(1)
	cancel()
	<-done
	if n != 2 {
		t.Fatalf("passes: %d, want 2 (the start, then one after ten minutes)", n)
	}
}

// Groups seen that cannot be read: the report is not made (it would attach topics wrongly).
func TestStreamsComputeWithoutTheGroupsSeenMakesNoReport(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if r.c.streamsCompute(r.ctx, r.clk.Now()) == nil {
		t.Fatal("with the groups readable the report is made")
	}
	ctx, cancel := context.WithCancel(r.ctx)
	cancel()
	if rep := r.c.streamsCompute(ctx, r.clk.Now()); rep != nil {
		t.Fatalf("a report made without the groups seen: %+v", rep)
	}
}

// A pass published in the middle of a request does not mix two reports in its answer.
func TestStreamsARequestReadsOneReport(t *testing.T) {
	r := newRig(t)
	var n int64
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		n++
		return &streamsReport{At: n, Abandoned: map[string]bool{"old": n == 1}, Seen: []string{"g"}}
	}
	r.c.streamsPass(r.ctx)
	v := &view{Live: true}
	if !r.c.streamsAbandonedOn(v)["old"] {
		t.Fatal("first report")
	}
	r.c.streamsPass(r.ctx)
	if at := r.c.streamsPassAt(v); at != 1 || !r.c.streamsAbandonedOn(v)["old"] {
		t.Fatalf("the report of the request changed: %d", at)
	}
	if r.c.streamsPassAt(&view{Live: true}) != 2 {
		t.Fatal("the next request reads the new one")
	}
}
