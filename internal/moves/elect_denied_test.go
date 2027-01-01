package moves

import (
	"context"
	"koncierge/internal/kafkaclient"
	"slices"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

type noElect struct{ source.Source }

func (noElect) LeadersElect(context.Context, []source.PartitionRef) (map[source.PartitionRef]error, error) {
	return nil, kerr.ClusterAuthorizationFailed
}

// F3a review 2, N6: a refused authorization on the elections fails their items; the job ends instead of trying again forever.
func TestElectionsRefusedForTheRightFailTheirItems(t *testing.T) {
	k := newRig(t, busy)
	items := k.electing("t", 2)
	k.r.src = noElect{k.c}
	id := k.start(items)
	j := k.run(id)
	failed, err := k.st.MoveItems(k.ctx, id, store.ItemFailed, 1000, 0)
	if j.State != store.MoveDone || err != nil || len(failed) != len(items) {
		t.Fatalf("%s: %d failed items of %d: %v", j.State, len(failed), len(items), err)
	}
}

// slowElect makes Kafka answer REQUEST_TIMED_OUT for its partitions the first times, then lets the election through.
type slowElect struct {
	source.Source
	late  int
	asked int
}

func (s *slowElect) LeadersElect(ctx context.Context, refs []source.PartitionRef) (map[source.PartitionRef]error, error) {
	s.asked++
	if s.asked <= s.late {
		out := map[source.PartitionRef]error{}
		for _, r := range refs {
			out[r] = kafkaclient.NewRefusal(7, nil)
		}
		return out, nil
	}
	return s.Source.LeadersElect(ctx, refs)
}

func TestAnElectionThatTimesOutWaitsAndIsTriedAgain(t *testing.T) {
	k := newRig(t, busy)
	items := k.electing("t", 1)
	slow := &slowElect{Source: k.c, late: 2}
	k.r.src = slow
	id := k.start(items)
	k.step()
	if bad, _ := k.st.MoveItems(k.ctx, id, store.ItemFailed, 1000, 0); len(bad) != 0 {
		t.Fatalf("%d failed after the first step", len(bad))
	}
	if pend, _ := k.st.MoveItems(k.ctx, id, store.ItemPending, 1000, 0); len(pend) != 1 {
		t.Fatalf("%d pending after the first step", len(pend))
	}
	if j := k.job(id); j.Reason != "kafka:REQUEST_TIMED_OUT" {
		t.Fatalf("reason %q", j.Reason)
	}
	j := k.run(id)
	if j.State != store.MoveDone || j.Reason != "" || slow.asked != 3 {
		t.Fatalf("%s, reason %q, %d elections asked", j.State, j.Reason, slow.asked)
	}
	if done, _ := k.st.MoveItems(k.ctx, id, store.ItemDone, 1000, 0); len(done) != 1 {
		t.Errorf("%d done", len(done))
	}
}

func TestAnElectionThatTimesOutDoesNotHoldTheMoves(t *testing.T) {
	k := newRig(t, busy)
	elections := k.electing("t", 2)
	all := k.items("t")
	items := slices.Concat(elections, all[2:])
	rec := &recording{Source: &slowElect{Source: k.c, late: 1 << 30}}
	k.r.src = rec
	id := k.start(items)
	k.step()
	if len(rec.sent) == 0 {
		t.Fatal("the moves wait for the elections")
	}
	if n := k.audited("move.elected"); n != 0 {
		t.Errorf("%d lines written for a step where the elections only wait", n)
	}
	if bad, _ := k.st.MoveItems(k.ctx, id, store.ItemFailed, 1000, 0); len(bad) != 0 {
		t.Errorf("%d failed", len(bad))
	}
}
