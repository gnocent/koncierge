package source

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
)

var t0 = time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)

func readable() *Quorum { return &Quorum{LeaderID: 3000, Voters: []int32{3000, 3001, 3002}} }

// run feeds the watch with n failures, one per cycle every step, from t0, and gives the verdict of each.
func run(w *quorumWatch, n int, step time.Duration, err error) []*QuorumLost {
	var out []*QuorumLost
	for i := range n {
		out = append(out, w.note(t0.Add(time.Duration(i)*step), nil, err))
	}
	return out
}

// A quorum that was read and whose reading fails for ninety seconds, in two cycles or more, is lost
// whatever the number of its cycles; before, it is not.
func TestAQuorumThatWasReadAndFailsLongEnoughIsLost(t *testing.T) {
	var w quorumWatch
	if got := w.note(t0.Add(-30*time.Second), readable(), nil); got != nil {
		t.Fatalf("a quorum that answers: %+v", got)
	}
	got := run(&w, 5, 30*time.Second, context.DeadlineExceeded)
	for i, g := range got[:3] {
		if g != nil {
			t.Errorf("failure %d (%v): lost already: %+v", i+1, time.Duration(i)*30*time.Second, g)
		}
	}
	if got[3] == nil || got[3].Cycles != 4 || got[3].Since != t0.UnixMilli() || len(got[3].Last.Voters) != 3 || got[3].Err == "" {
		t.Errorf("the fourth failure, 90 s after the first: %+v", got[3])
	}
	if got[4] == nil {
		t.Error("lost, then not")
	}
}

// The time decides, not the number of cycles: two failures ninety seconds apart are a loss (a cycle that
// takes a minute while the quorum does not answer would else push the loss to four minutes), many quick
// ones are not before ninety seconds, and one failure is none whatever its age.
func TestAQuorumLossIsAMatterOfTimeAndNotOfCycles(t *testing.T) {
	var w quorumWatch
	w.note(t0, readable(), nil)
	for i, g := range run(&w, 9, 10*time.Second, context.DeadlineExceeded) {
		if g != nil {
			t.Errorf("failure %d at %v: lost", i+1, time.Duration(i)*10*time.Second)
		}
	}
	if g := w.note(t0.Add(90*time.Second), nil, context.DeadlineExceeded); g == nil || g.Cycles != 10 {
		t.Errorf("the tenth failure at 90 s: %+v", g)
	}
	w = quorumWatch{}
	w.note(t0, readable(), nil)
	if a, b := w.note(t0, nil, context.DeadlineExceeded), w.note(t0.Add(89*time.Second), nil, context.DeadlineExceeded); a != nil || b != nil {
		t.Errorf("two failures that are 89 s apart: %+v %+v", a, b)
	}
	if g := w.note(t0.Add(90*time.Second), nil, context.DeadlineExceeded); g == nil || g.Since != t0.UnixMilli() || g.Cycles != 3 {
		t.Errorf("a third failure at 90 s: %+v", g)
	}
	w = quorumWatch{}
	w.note(t0, readable(), nil)
	if g := w.note(t0, nil, context.DeadlineExceeded); g != nil {
		t.Errorf("one failure: %+v", g)
	}
	w = quorumWatch{}
	w.note(t0, readable(), nil)
	w.note(t0, nil, context.DeadlineExceeded)
	if g := w.note(t0.Add(2*time.Minute), nil, context.DeadlineExceeded); g == nil || g.Cycles != 2 {
		t.Errorf("two failures two minutes apart: %+v", g)
	}
}

// While the reading fails and the quorum is not yet lost, the last quorum read is the state that is
// known: held gives it, and gives nothing before a failure nor after an answer.
func TestTheLastQuorumIsHeldWhileItsReadingFails(t *testing.T) {
	var w quorumWatch
	if w.held() != nil {
		t.Fatal("held before any reading")
	}
	q := readable()
	w.note(t0, q, nil)
	if w.held() != nil {
		t.Error("held while it answers")
	}
	w.note(t0.Add(time.Second), nil, context.DeadlineExceeded)
	if w.held() != q {
		t.Errorf("held %+v after one failure, want the last quorum", w.held())
	}
	w.note(t0.Add(time.Minute), nil, context.DeadlineExceeded)
	if w.held() != q {
		t.Errorf("held %+v after two failures", w.held())
	}
	w.note(t0.Add(2*time.Minute), q, nil)
	if w.held() != nil {
		t.Error("held after an answer")
	}
	// A right that is refused forgets it.
	w.note(t0.Add(3*time.Minute), nil, context.DeadlineExceeded)
	w.note(t0.Add(4*time.Minute), nil, kafkaclient.ErrNoQuorum)
	if w.held() != nil {
		t.Error("held after a refusal")
	}
}

// One failure that is followed by an answer starts over.
func TestAQuorumThatAnswersAgainIsNoLongerLost(t *testing.T) {
	var w quorumWatch
	w.note(t0, readable(), nil)
	if g := run(&w, 5, 30*time.Second, context.DeadlineExceeded)[4]; g == nil {
		t.Fatal("not lost")
	}
	if g := w.note(t0.Add(3*time.Minute), readable(), nil); g != nil {
		t.Errorf("answered: %+v", g)
	}
	if g := w.note(t0.Add(3*time.Minute+30*time.Second), nil, context.DeadlineExceeded); g != nil {
		t.Errorf("one failure after an answer: %+v", g)
	}
}

// A quorum never read says nothing, and neither does a right that is refused, which starts over; a
// reading that asked no broker is no word of the quorum.
func TestAQuorumNeverReadOrRefusedIsNoLoss(t *testing.T) {
	var w quorumWatch
	for _, g := range run(&w, 8, 30*time.Second, context.DeadlineExceeded) {
		if g != nil {
			t.Fatalf("a quorum never read: %+v", g)
		}
	}
	w.note(t0, readable(), nil)
	run(&w, 3, 30*time.Second, context.DeadlineExceeded)
	if g := w.note(t0.Add(2*time.Minute), nil, kafkaclient.ErrNoQuorum); g != nil {
		t.Errorf("a right refused: %+v", g)
	}
	for _, g := range run(&w, 8, 30*time.Second, context.DeadlineExceeded) {
		if g != nil {
			t.Fatalf("after a refusal, the quorum is unknown again: %+v", g)
		}
	}
	w.note(t0, readable(), nil)
	run(&w, 2, 60*time.Second, context.DeadlineExceeded)
	if g := w.note(t0.Add(3*time.Minute), nil, kafkaclient.ErrNoBroker); g != nil {
		t.Errorf("no broker asked: %+v", g)
	}
	if g := w.note(t0.Add(3*time.Minute), nil, errors.New("quorum: boom")); g == nil {
		t.Error("another error of the quorum on the third cycle: not lost")
	}
}

// A quorum that is not read (a connection refused, a handshake or an authentication that fails, a broker
// out of reach) is not a quorum that holds the request: however long it lasts, it is never lost, and it
// starts the count over, as a reading that says nothing of the quorum.
func TestAQuorumThatIsNotReadIsNeverLost(t *testing.T) {
	var w quorumWatch
	w.note(t0.Add(-30*time.Second), readable(), nil)
	unread := fmt.Errorf("%w: unable to dial: tls: bad certificate", kafkaclient.ErrQuorumUnread)
	for i, g := range run(&w, 40, 30*time.Second, unread) {
		if g != nil {
			t.Fatalf("failure %d: lost: %+v", i+1, g)
		}
	}
	if h := w.held(); h != nil {
		t.Errorf("a quorum that is not read is held: %+v", h)
	}
	// A reading that fails because the request is held counts from its own first failure, not before.
	held := fmt.Errorf("%w: context deadline exceeded", kafkaclient.ErrQuorumHeld)
	at := t0.Add(time.Hour)
	if g := w.note(at, nil, held); g != nil {
		t.Errorf("first held reading: %+v", g)
	}
	if g := w.note(at.Add(60*time.Second), nil, unread); g != nil {
		t.Errorf("unread reading: %+v", g)
	}
	if g := w.note(at.Add(100*time.Second), nil, held); g != nil {
		t.Errorf("held reading 100 s after the first, with an unread one between: %+v", g)
	}
	if g := w.note(at.Add(190*time.Second), nil, held); g == nil || g.Since != at.Add(100*time.Second).UnixMilli() {
		t.Errorf("held readings 90 s apart: %+v", g)
	}
}
