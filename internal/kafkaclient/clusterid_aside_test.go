package kafkaclient

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// idClient is a client of two brokers that know each other, of which broker 0 takes the request for the id and never
// answers it, like a broker that is stuck; asked counts the requests for the id that reached it.
func idClient(t *testing.T) (cl *Client, asked *atomic.Int32) {
	t.Helper()
	fc, cl := opinionClient(t, 2)
	if _, err := cl.Metadata(context.Background()); err != nil { // the client knows its brokers, which a cycle asks by ID
		t.Fatal(err)
	}
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	asked = new(atomic.Int32)
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if m := req.(*kmsg.MetadataRequest); m.Topics != nil && len(m.Topics) == 0 && fc.CurrentNode() == 0 {
			asked.Add(1)
			fc.SleepControl(func() { <-release })
			return nil, context.DeadlineExceeded, true
		}
		return nil, nil, false
	})
	return cl, asked
}

// idWithin reads the id with ctx, which a request that is held by a broker cannot outlast.
func idWithin(t *testing.T, cl *Client, ctx context.Context, within time.Duration) (string, error, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	start := time.Now()
	id, err := cl.ClusterID(ctx)
	return id, err, time.Since(start)
}

// The request for the id that follows a reading does not go to a broker that the cycle set aside, whether the context is
// the one a cycle is given (CycleWithout) or the context of the guard that carries the set of the cycle that has read
// (InCycleOf): the broker that holds it would cost a step more (15 s) to a request that is then refused.
func TestClusterIDLeavesOutTheBrokerSetAside(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		ctx  func() context.Context
	}{
		{"a cycle made with the broker set aside", func() context.Context { return CycleWithout(context.Background(), []int32{0}) }},
		{"the set of a cycle that has read", func() context.Context {
			cycle := Cycle(context.Background())
			setAside(cycle, 0, context.DeadlineExceeded) // the reading heard nothing of it
			return InCycleOf(context.Background(), cycle)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cl, asked := idClient(t)
			id, err, took := idWithin(t, cl, tc.ctx(), 5*time.Second)
			if err != nil || id == "" {
				t.Fatalf("the id: %q, %v", id, err)
			}
			if n := asked.Load(); n != 0 {
				t.Errorf("the broker set aside was asked %d times", n)
			}
			if took > 3*time.Second {
				t.Errorf("the request took %s", took.Round(time.Millisecond))
			}
		})
	}
}

// InCycleOf takes the set of the cycle, not its end, and shares it: what the cycle sets aside after the context was made
// is left out, and a cycle that ends (or is cancelled) after its reading does not end the request that follows it.
func TestInCycleOfSharesTheSetAndKeepsItsOwnEnd(t *testing.T) {
	t.Parallel()
	cl, asked := idClient(t)
	read, endRead := context.WithCancel(context.Background())
	cycle := Cycle(read)
	guard := InCycleOf(context.Background(), cycle)
	setAside(cycle, 0, context.DeadlineExceeded) // after the context of the guard was made
	endRead()                                    // the reading is over
	id, err, _ := idWithin(t, cl, guard, 5*time.Second)
	if err != nil || id == "" {
		t.Fatalf("the id: %q, %v", id, err)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the broker set aside after the context was made was asked %d times", n)
	}
	if got := Mute(guard); len(got) != 1 || got[0] != 0 {
		t.Errorf("the set of the guard: %v, want [0]", got)
	}
}

// A cycle that has no set gives none: the context is the one it was.
func TestInCycleOfAContextOutOfACycleChangesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), struct{}{}, "kept")
	if got := InCycleOf(ctx, context.Background()); got != ctx || InCycle(got) {
		t.Errorf("the context was changed: %v, in a cycle: %v", got, InCycle(got))
	}
	if got := Mute(CycleWithout(context.Background(), []int32{2, 1})); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("the brokers set aside at the start of a cycle: %v, want [1 2]", got)
	}
}

// What the fix is about, seen from the side of the defect: a cycle that has not set the broker aside asks it first (the
// brokers of a cycle go by ID), and outside a cycle the client picks any broker, the one that holds the request too. The
// request waits for the delay it is given. Without the set of the cycle, it is what the guard did.
func TestClusterIDWithoutTheSetGoesToTheBrokerThatHoldsIt(t *testing.T) {
	t.Parallel()
	t.Run("a cycle that has not set it aside", func(t *testing.T) {
		t.Parallel()
		cl, asked := idClient(t)
		if _, err, _ := idWithin(t, cl, Cycle(context.Background()), 500*time.Millisecond); err == nil || asked.Load() != 1 {
			t.Errorf("held by broker 0: err %v, %d requests", err, asked.Load())
		}
	})
	t.Run("out of a cycle", func(t *testing.T) {
		t.Parallel()
		cl, asked := idClient(t)
		for range 40 { // the client picks at random: it takes the broker that holds the request in the first few
			idWithin(t, cl, context.Background(), 300*time.Millisecond)
			if asked.Load() > 0 {
				return
			}
		}
		t.Error("in 40 requests out of a cycle, none went to the broker that holds the request")
	})
}
