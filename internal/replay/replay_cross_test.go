package replay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// crossFixture is a replay of the partition 4 of "in", on the cluster "c", to "out" on the
// cluster named target, whose source the resolver gives (or its error).
func crossFixture(t *testing.T, src *log, target string, resolve Targets) *fixture {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC))
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	all := func(context.Context, string, source.Record, string, string) (bool, error) { return true, nil }
	r := New("c", src, st, all, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if resolve != nil {
		r.ToClusters(resolve)
	}
	n := int64(len(src.records))
	id, err := r.Start(ctx, store.ReplayJob{Actor: "someone", Source: "in", Target: "out", TargetCluster: target},
		[]store.ReplayItem{{Partition: 4, From: 0, Until: n, Messages: n}})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, st: st, src: src, runner: r, job: id}
}

// A replay to another cluster reads the source and writes to the target, whose source the
// runner resolves for the job; the header of origin says the cluster it was read on.
func TestAReplayToAnotherClusterWritesThere(t *testing.T) {
	src, dst := &log{records: messages(30)}, &log{}
	f := crossFixture(t, src, "d", func(id string) (source.Source, error) {
		if id != "d" {
			t.Errorf("resolved %q", id)
		}
		return dst, nil
	})
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if len(src.produced) != 0 || len(dst.produced) != 1 || len(dst.produced[0]) != 30 {
		t.Fatalf("source %v, target %v", src.lots(), dst.lots())
	}
	first := dst.produced[0][0]
	if string(first.Headers[0].Value) != `{"cluster":"c","topic":"in","partition":4,"offset":0,"timestamp":1000}` {
		t.Errorf("header: %s", first.Headers[0].Value)
	}
	if job := f.state(); job.TargetCluster != "d" || job.Cluster != "c" {
		t.Errorf("job: %+v", job)
	}
}

// A target that is the cluster itself is no other cluster: the header is what it always was.
func TestATargetClusterThatIsTheSourceIsTheSameCluster(t *testing.T) {
	src := &log{records: messages(5)}
	f := crossFixture(t, src, "c", func(string) (source.Source, error) {
		t.Error("resolved for the same cluster")
		return nil, errors.New("no")
	})
	if job := f.state(); job.TargetCluster != "" {
		t.Errorf("job: %+v", job)
	}
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if got := string(src.produced[0][0].Headers[0].Value); got != `{"topic":"in","partition":4,"offset":0,"timestamp":1000}` {
		t.Errorf("header: %s", got)
	}
}

// A target that is gone from the configuration, or not started, fails the lot, says so, reads
// nothing, and after three failures the job waits for an operator; never a panic.
func TestATargetThatCannotBeHadFailsThenPauses(t *testing.T) {
	for name, resolve := range map[string]Targets{
		"no resolver": nil,
		"resolver":    func(string) (source.Source, error) { return nil, errors.New("it is not started") },
		"no source":   func(string) (source.Source, error) { return nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			src := &log{records: messages(30)}
			f := crossFixture(t, src, "d", resolve)
			for i := range 3 {
				if worked, err := f.step(); worked || err == nil || !strings.Contains(err.Error(), "cluster d") {
					t.Fatalf("step %d: %v %v", i, worked, err)
				}
				job := f.state()
				if i < 2 && (job.State != store.ReplayRunning || !strings.Contains(job.Reason, "cluster d")) {
					t.Fatalf("step %d: %+v", i, job)
				}
			}
			if job := f.state(); job.State != store.ReplayPaused || !strings.HasPrefix(job.Reason, ReasonError) {
				t.Fatalf("job: %+v", job)
			}
			if got := f.item(); got.Next != 0 || got.DoneMessages != 0 {
				t.Errorf("item: %+v", got)
			}
			if len(src.produced) != 0 {
				t.Errorf("produced on the source: %v", src.lots())
			}
		})
	}
}

// A target that falls in the middle: what was acknowledged stays, the lot goes again once the
// operator resumes and the target is back.
func TestATargetThatFallsInTheMiddleIsTakenUpAgain(t *testing.T) {
	src, dst := &log{records: messages(4500)}, &log{}
	up := true
	f := crossFixture(t, src, "d", func(string) (source.Source, error) {
		if !up {
			return nil, errors.New("it is not started")
		}
		return dst, nil
	})
	if worked, err := f.step(); !worked || err != nil {
		t.Fatal(worked, err)
	}
	up = false
	for range 3 {
		if _, err := f.step(); err == nil {
			t.Fatal("no error with the target gone")
		}
	}
	if job := f.state(); job.State != store.ReplayPaused || f.item().Next != 2000 {
		t.Fatalf("job: %+v, item %+v", job, f.item())
	}
	up = true
	if err := f.runner.Resume(context.Background(), "x", f.job); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, err := f.step(); err != nil {
			t.Fatal(err)
		}
	}
	if job := f.state(); job.State != store.ReplayDone || job.DoneMessages != 4500 {
		t.Errorf("job: %+v", job)
	}
	if got := dst.lots(); len(got) != 3 || got[0] != 2000 || got[2] != 500 {
		t.Errorf("lots: %v", got)
	}
}
