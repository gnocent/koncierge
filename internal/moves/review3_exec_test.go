package moves

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// noRights refuses the elections and the reassignments for the same missing right.
type noRights struct{ source.Source }

func (noRights) LeadersElect(context.Context, []source.PartitionRef) (map[source.PartitionRef]error, error) {
	return nil, kerr.ClusterAuthorizationFailed
}

func (noRights) ReplicasMove(context.Context, []source.Move) (map[source.PartitionRef]error, error) {
	return nil, kerr.ClusterAuthorizationFailed
}

// F3a review 3, 2: in a lot with moves, the elections refused are written failed as soon as elect returns, even when the
// reassignments of the same lot fail as a whole afterwards (they would start again at every step, an audit line each time).
func TestRefusedElectionsOfAMixedLotAreWrittenFailedEvenWhenTheMovesFail(t *testing.T) {
	k := newRig(t, busy)
	elections := k.electing("t", 2)
	all := k.items("t")
	k.r.src = noRights{k.c}
	id := k.start(slices.Concat(elections, all[2:]))
	_ = k.r.Step(k.ctx)
	failed, err := k.st.MoveItems(k.ctx, id, store.ItemFailed, 1000, 0)
	if err != nil || len(failed) != len(elections) {
		t.Fatalf("%d elections failed of %d: %v", len(failed), len(elections), err)
	}
}

// electOnce does not elect on its first call (done, yet the leader is not the first replica) and refuses the right after.
type electOnce struct {
	source.Source
	calls int
}

func (e *electOnce) LeadersElect(context.Context, []source.PartitionRef) (map[source.PartitionRef]error, error) {
	e.calls++
	if e.calls == 1 {
		return map[source.PartitionRef]error{}, nil
	}
	return nil, kerr.ClusterAuthorizationFailed
}

// F3a review 3, 3: a right refused at the final election closes the job (failure audited) instead of keeping it in finishing.
func TestARightRefusedAtTheFinalElectionClosesTheJob(t *testing.T) {
	k := newRig(t, busy)
	items := k.electing("t", 2)
	k.r.src = &electOnce{Source: k.c}
	id := k.start(items)
	for range 30 {
		_ = k.r.Step(k.ctx)
		if !k.job(id).Active() {
			break
		}
		k.clk.Advance(Every)
		k.read()
	}
	if j := k.job(id); j.State != store.MoveDone {
		t.Fatalf("the job stays %s", j.State)
	}
	if n := k.audited("move.elected"); n != 2 {
		t.Errorf("%d elections audited, want 2 (the lot, the final one)", n)
	}
	// F3a review 4, 5: the refusal leaves a trace on the job and on its elections, visible to the API.
	j := k.job(id)
	if j.Reason != ReasonElectionRefused {
		t.Errorf("reason %q, want %q", j.Reason, ReasonElectionRefused)
	}
	if j.Elections[store.ItemFailed] != 2 || j.Elections[store.ItemDone] != 0 {
		t.Errorf("elections %v, want 2 failed", j.Elections)
	}
}

// F3a review 3, 11: of an election alone, only the first replica is the job's affair: a follower that stops does not pause it.
func TestConcernedKeepsOnlyTheFirstOfAnElection(t *testing.T) {
	elect := store.MoveItem{Before: []int32{2, 1, 3}, After: []int32{2, 1, 3}}
	if got := concerned([]store.MoveItem{elect}); len(got) != 1 || !got[2] {
		t.Errorf("an election: %v", got)
	}
	reorder := store.MoveItem{Before: []int32{1, 2, 3}, After: []int32{2, 1, 3}}
	if got := concerned([]store.MoveItem{reorder}); len(got) != 3 {
		t.Errorf("a reordering names all its replicas: %v", got)
	}
}

// F3a review 3, 12: the end of a job says its elections apart (done and failed), not only the failed ones among its partitions.
func TestTheEndOfAJobSaysItsElectionsApart(t *testing.T) {
	k := newRig(t, busy)
	items := k.electing("t", 2)
	id := k.start(items)
	if j := k.run(id); j.State != store.MoveDone || j.Elections[store.ItemDone] != 2 {
		t.Fatalf("%s: %v", j.State, j.Elections)
	}
	list, err := k.st.Audits(k.ctx, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	said := false
	for _, e := range list {
		said = said || (e.Action == "move.done" && strings.Contains(string(e.Details), `"elections":{"done":2}`))
	}
	if !said {
		t.Error("the audit of the end does not say the elections done")
	}
}

// electNever refuses every election for want of a right.
type electNever struct{ source.Source }

func (electNever) LeadersElect(context.Context, []source.PartitionRef) (map[source.PartitionRef]error, error) {
	return nil, kerr.ClusterAuthorizationFailed
}

// F3a review 5: a reordering that was laid stays done when the final election is refused: its order is there to give back (the
// demotion stays open, the undo takes it), only an election alone is failed.
func TestARightRefusedAtTheFinalElectionKeepsTheReorderingsDone(t *testing.T) {
	k := newRig(t, busy)
	p := k.read().Topic("t").Partitions[0]
	order := []int32{p.Replicas[1], p.Replicas[0]}
	order = append(order, p.Replicas[2:]...)
	k.r.src = electNever{k.c}
	id := k.start([]store.MoveItem{{Topic: "t", Partition: p.ID, Before: slices.Clone(p.Replicas), After: order}})
	for range 30 {
		_ = k.r.Step(k.ctx)
		if !k.job(id).Active() {
			break
		}
		k.clk.Advance(Every)
		k.read()
	}
	j := k.job(id)
	if j.State != store.MoveDone || j.Reason != ReasonElectionRefused {
		t.Fatalf("the job is %s (%q), want done with %q", j.State, j.Reason, ReasonElectionRefused)
	}
	if j.Counts[store.ItemDone] != 1 || j.Counts[store.ItemFailed] != 0 {
		t.Errorf("counts %v, want the reordering done", j.Counts)
	}
}
