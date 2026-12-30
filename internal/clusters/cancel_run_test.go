package clusters

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// flakyCancel answers ReplicasCancel as a test says: refuse names partitions Kafka refuses, cutAt is the call (from 1) whose
// answer is lost, and gone cancels a partition before the request, as a tool outside would.
type flakyCancel struct {
	source.Source
	refuse   map[source.PartitionRef]error
	cutAt    int
	wholeErr error
	calls    int
	before   func()
}

func (f *flakyCancel) ReplicasCancel(ctx context.Context, parts []source.PartitionRef) (map[source.PartitionRef]error, error) {
	f.calls++
	if f.before != nil {
		f.before()
	}
	if f.cutAt == f.calls {
		return nil, errors.New("connection reset")
	}
	if f.wholeErr != nil {
		return nil, f.wholeErr
	}
	out, err := f.Source.ReplicasCancel(ctx, parts)
	for ref, e := range f.refuse {
		if slices.Contains(parts, ref) {
			out[ref] = e
		}
	}
	return out, err
}

// threeMoving starts three reassignments outside Koncierge and gives the body that names them.
func threeMoving(t *testing.T, r *rig) actionBody {
	t.Helper()
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	var tp source.Topic
	for _, x := range topo.Topics {
		if !x.Internal && len(x.Partitions) >= 3 {
			tp = x
			break
		}
	}
	named := reassignedTopic{Topic: tp.Name}
	for _, x := range tp.Partitions[:3] {
		to := slices.Clone(x.Replicas)
		for _, b := range topo.Brokers {
			if !slices.Contains(x.Replicas, b.ID) {
				to[len(to)-1] = b.ID
				break
			}
		}
		if err := r.sim.Reassign(tp.Name, x.ID, to); err != nil {
			t.Fatal(err)
		}
		named.Parts = append(named.Parts, reassignedPart{Partition: x.ID, To: to})
	}
	r.clk.Advance(time.Second)
	r.c.coll.CollectTopology(r.ctx)
	return actionBody{Kind: actCancel, Reassigned: []reassignedTopic{named}}
}

func runCancel(t *testing.T, r *rig, f *flakyCancel, b actionBody) (*cancelOutcome, error) {
	t.Helper()
	f.Source = r.c.src
	r.c.src = f
	res, err := r.c.cancelRun(b)(r.ctx)
	if res == nil {
		return nil, err
	}
	return res.(*cancelOutcome), err
}

func refusal39(text string) error {
	return kafkaclient.NewRefusal(39, &text)
}

// Kafka refuses one partition: the others are cancelled, the result is partial and groups the refusal by code.
func TestTheCancelTakenInPartSaysWhatKafkaRefused(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	one := source.PartitionRef{Topic: b.Reassigned[0].Topic, Partition: b.Reassigned[0].Parts[1].Partition}
	out, err := runCancel(t, r, &flakyCancel{refuse: map[source.PartitionRef]error{one: refusal39("would require an unclean leader election")}}, b)
	if err != nil || out.Status != "partial" || out.Cancelled != 2 || len(out.Refused) != 1 || out.Refused[0].N != 1 || out.Refused[0].Code != "INVALID_REPLICA_ASSIGNMENT" {
		t.Fatalf("%v %+v", err, out)
	}
	if e := out.Partial(); e == nil || e.State != "partial" || e.Warning == nil {
		t.Errorf("%+v", e)
	}
}

// Everything refused and nothing cancelled is an error, not a partial result.
func TestTheCancelEverythingRefusedIsAnError(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	f := &flakyCancel{refuse: map[source.PartitionRef]error{}}
	for _, p := range b.Reassigned[0].Parts {
		f.refuse[source.PartitionRef{Topic: b.Reassigned[0].Topic, Partition: p.Partition}] = refusal39("x")
	}
	if out, err := runCancel(t, r, f, b); err == nil || out == nil {
		t.Errorf("%v %+v", err, out)
	}
}

// A partition that finished between the preview and the sending is counted as finished, not as a refusal.
func TestTheCancelCountsWhatFinishedInTheMeantime(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	first := b.Reassigned[0]
	f := &flakyCancel{before: func() {
		r.sim.ReplicasCancel(r.ctx, []source.PartitionRef{{Topic: first.Topic, Partition: first.Parts[0].Partition}})
	}}
	out, err := runCancel(t, r, f, b)
	if err != nil || out.Status != "done" || out.Cancelled != 2 || out.Skipped != 1 || len(out.Refused) != 0 {
		t.Fatalf("%v %+v", err, out)
	}
}

// The connection is cut: the batch with no answer is unknown, the next ones are not sent, whichever batch it is.
func TestTheCancelCutInTheMiddleOfBatches(t *testing.T) {
	defer func(n int) { cancelBatch = n }(cancelBatch)
	cancelBatch = 1
	for cut, want := range map[int]cancelOutcome{1: {Cancelled: 0, Unknown: 1, NotSent: 2}, 2: {Cancelled: 1, Unknown: 1, NotSent: 1}} {
		r := rigWith(t, openCluster)
		b := threeMoving(t, r)
		out, err := runCancel(t, r, &flakyCancel{cutAt: cut}, b)
		if err != nil || out.Status != "unknown" || out.Cancelled != want.Cancelled || out.Unknown != want.Unknown || out.NotSent != want.NotSent || out.Error != "connection reset" {
			t.Errorf("cut %d: %v %+v", cut, err, out)
		}
		if e := out.Partial(); e == nil || e.State != "unknown" || e.Error == "" || e.kept() == "" {
			t.Errorf("cut %d: %+v", cut, e)
		}
	}
}

// Through the gesture: the execution answers with the result and its warning.
func TestTheCancelRunsThroughTheGesture(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	res := r.execDone(b)
	if res["status"] != "done" || res["cancelled"] != float64(3) {
		t.Errorf("%v", res)
	}
}

// A refusal of the whole request that is final (rights) is a refusal, not an unknown: an error when nothing was taken.
func TestTheCancelRefusedForGoodIsRefusedNotUnknown(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	f := &flakyCancel{wholeErr: kafkaclient.NewRefusal(31, nil)} // CLUSTER_AUTHORIZATION_FAILED
	if out, err := runCancel(t, r, f, b); err == nil || out == nil {
		t.Errorf("%v %+v", err, out)
	}
	// A passing code of the whole request, or of a partition, is not known to be refused.
	for name, f := range map[string]*flakyCancel{
		"whole": {wholeErr: kafkaclient.NewRefusal(7, nil)}, // REQUEST_TIMED_OUT
	} {
		r := rigWith(t, openCluster)
		out, err := runCancel(t, r, f, threeMoving(t, r))
		if err != nil || out.Status != "unknown" || len(out.Refused) != 0 {
			t.Errorf("%s: %v %+v", name, err, out)
		}
	}
	r = rigWith(t, openCluster)
	b = threeMoving(t, r)
	one := source.PartitionRef{Topic: b.Reassigned[0].Topic, Partition: b.Reassigned[0].Parts[0].Partition}
	out, err := runCancel(t, r, &flakyCancel{refuse: map[source.PartitionRef]error{one: kafkaclient.NewRefusal(6, nil)}}, b) // NOT_LEADER_OR_FOLLOWER
	if err != nil || out.Unknown != 1 || len(out.Refused) != 0 || out.Cancelled != 2 {
		t.Errorf("%v %+v", err, out)
	}
}

// topoStale answers a reading of the cluster whose reassignments are unread, or were read before the reading asked.
type topoStale struct {
	source.Source
	unread bool
	at     int64
}

func (s topoStale) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	t.MovesUnread, t.MovesAt = s.unread, s.at
	return t, nil
}

// The sending of the cancel reads the reassignments again and writes nothing on a state that Kafka did not give just now.
func TestTheCancelWritesNothingOnReassignmentsThatWereNotReadJustNow(t *testing.T) {
	for name, st := range map[string]topoStale{"unread": {unread: true}, "read before": {at: 1}} {
		r := rigWith(t, openCluster)
		b := threeMoving(t, r)
		f := &flakyCancel{}
		st.Source = r.c.src
		f.Source = st
		r.c.src = f
		out, err := r.c.cancelRun(b)(r.ctx)
		if err == nil || out != nil || f.calls != 0 {
			t.Errorf("%s: %v %v calls %d", name, out, err, f.calls)
		}
	}
}

// A gesture that skipped an object (finished or clean) is not one of which Kafka refused everything: it is partial, not an error.
func TestASkippedObjectIsNotAnAllRefusedGesture(t *testing.T) {
	ref := []cancelRefusal{{N: 1}}
	if !(&cancelOutcome{Refused: ref}).nothingDone() {
		t.Error("cancel: only refusals is all refused")
	}
	if (&cancelOutcome{Refused: ref, Skipped: 1}).nothingDone() {
		t.Error("cancel: a skipped partition makes it partial")
	}
	if _, err := (&unthrottleOutcome{Status: "done", Refused: ref}).finish(); err == nil {
		t.Error("unthrottle: only refusals is all refused")
	}
	o := &unthrottleOutcome{Status: "done", Refused: ref, Skipped: 1}
	if _, err := o.finish(); err != nil || o.Status != "partial" {
		t.Errorf("unthrottle: a skipped object makes it partial: %v %s", err, o.Status)
	}
}

// A passing code on one partition without any cut: the result is unknown, and every batch's partitions with no answer are named.
func TestTheCancelWithAPassingCodeIsUnknownAndNamesEveryBatch(t *testing.T) {
	defer func(n int) { cancelBatch = n }(cancelBatch)
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	one := source.PartitionRef{Topic: b.Reassigned[0].Topic, Partition: b.Reassigned[0].Parts[0].Partition}
	out, err := runCancel(t, r, &flakyCancel{refuse: map[source.PartitionRef]error{one: kafkaclient.NewRefusal(6, nil)}}, b)
	if err != nil || out.Status != "unknown" || out.Unknown != 1 || len(out.UnknownObjects) != 1 || out.Error != "" {
		t.Errorf("%v %+v", err, out)
	}
	// A passing code in the first batch, then a cut in the second: both are named.
	cancelBatch = 1
	r = rigWith(t, openCluster)
	b = threeMoving(t, r)
	first := source.PartitionRef{Topic: b.Reassigned[0].Topic, Partition: b.Reassigned[0].Parts[0].Partition}
	out, err = runCancel(t, r, &flakyCancel{cutAt: 2, refuse: map[source.PartitionRef]error{first: kafkaclient.NewRefusal(6, nil)}}, b)
	if err != nil || out.Unknown != 2 || len(out.UnknownObjects) != 2 {
		t.Errorf("%v %+v", err, out)
	}
}
