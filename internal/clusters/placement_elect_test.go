package clusters

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// flakyElect answers LeadersElect as a test says: refuse names partitions Kafka refuses, cutAt is the call (from 1) whose answer
// is lost, and whole is the error of the whole request.
type flakyElect struct {
	source.Source
	refuse map[source.PartitionRef]error
	cutAt  int
	whole  error
	calls  int
}

func (f *flakyElect) LeadersElect(ctx context.Context, parts []source.PartitionRef) (map[source.PartitionRef]error, error) {
	f.calls++
	if f.cutAt == f.calls {
		return nil, errors.New("connection reset")
	}
	if f.whole != nil {
		return nil, f.whole
	}
	out, err := f.Source.LeadersElect(ctx, parts)
	for ref, e := range f.refuse {
		if slices.Contains(parts, ref) {
			out[ref] = e
		}
	}
	return out, err
}

// threeTurned turns the first replica of three partitions of a topic, which then wait for an election.
func threeTurned(t *testing.T, r *rig) (string, []source.PartitionRef) {
	t.Helper()
	var refs []source.PartitionRef
	var name string
	for _, tp := range r.topology().Topics {
		if tp.Internal || len(tp.Partitions) < 3 {
			continue
		}
		name = tp.Name
		for _, x := range tp.Partitions[:3] {
			if err := r.sim.Reassign(tp.Name, x.ID, []int32{x.Replicas[1], x.Replicas[0], x.Replicas[2]}); err != nil {
				t.Fatal(err)
			}
			refs = append(refs, source.PartitionRef{Topic: tp.Name, Partition: x.ID})
		}
		break
	}
	if len(refs) != 3 {
		t.Fatal("no topic of three partitions")
	}
	r.c.coll.CollectTopology(r.ctx)
	return name, refs
}

func runElect(t *testing.T, r *rig, f *flakyElect, refs []source.PartitionRef) (*electOutcome, error) {
	t.Helper()
	f.Source = r.c.src
	r.c.src = f
	return r.c.elect(r.ctx, refs)
}

// Kafka refuses one partition: the others are elected, the result is partial and names the code of the refusal.
func TestAnElectionSaysWhatKafkaRefused(t *testing.T) {
	r := rigWith(t, openCluster)
	_, refs := threeTurned(t, r)
	text := "the preferred replica is not in sync"
	f := &flakyElect{refuse: map[source.PartitionRef]error{refs[1]: kafkaclient.NewRefusal(80, &text)}}
	out, err := runElect(t, r, f, refs)
	if err != nil || out.Status != "partial" || out.Elected != 2 || out.Failed != 1 || len(out.Refused) != 1 ||
		out.Refused[0].Code != "PREFERRED_LEADER_NOT_AVAILABLE" || out.Refused[0].Text != text || len(out.Refused[0].Objects) != 1 {
		t.Fatalf("%v %+v", err, out)
	}
	if e := out.Partial(); e == nil || e.State != "partial" || e.Warning == nil || e.Warning.Code != "partial_elect" {
		t.Errorf("%+v", e)
	}
}

// The connection is cut on the second batch: the first stays elected, the second is unknown, the third is not sent.
func TestAnElectionCutAfterABatchKeepsWhatWasElected(t *testing.T) {
	defer func(n int) { cancelBatch = n }(cancelBatch)
	cancelBatch = 1
	r := rigWith(t, openCluster)
	_, refs := threeTurned(t, r)
	out, err := runElect(t, r, &flakyElect{cutAt: 2}, refs)
	if err != nil || out.Status != "unknown" || out.Elected != 1 || out.Unknown != 1 || out.NotSent != 1 || out.Error != "connection reset" ||
		len(out.UnknownObjects) != 1 || len(out.NotSentObjects) != 1 {
		t.Fatalf("%v %+v", err, out)
	}
	if e := out.Partial(); e == nil || e.State != "unknown" {
		t.Errorf("%+v", e)
	}
}

// A passing code in the first batch, then a cut on the second: the count of what has no answer keeps both, with their names.
func TestAnElectionCutAfterAPassingCodeCountsBoth(t *testing.T) {
	defer func(n int) { cancelBatch = n }(cancelBatch)
	cancelBatch = 1
	r := rigWith(t, openCluster)
	_, refs := threeTurned(t, r)
	f := &flakyElect{cutAt: 2, refuse: map[source.PartitionRef]error{refs[0]: kafkaclient.NewRefusal(6, nil)}}
	out, err := runElect(t, r, f, refs)
	if out.Unknown != 2 || len(out.UnknownObjects) != 2 || out.NotSent != 1 || out.Elected != 0 {
		t.Fatalf("%v %+v", err, out)
	}
}

// A cut on the first batch, through the gesture: nothing is known, the answer says so and the journal too.
func TestAnElectionCutOnTheFirstBatchIsUnknown(t *testing.T) {
	r := rigWith(t, openCluster)
	name, _ := threeTurned(t, r)
	body := actionBody{Kind: actLeaders, Topic: name}
	p := r.plan(body)
	r.c.src = &flakyElect{Source: r.c.src, cutAt: 1}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != http.StatusBadGateway || !strings.Contains(string(out), `"action_result_unknown"`) {
		t.Fatalf("answer: %d %s", status, out)
	}
	if a := r.lastAudit(); !strings.Contains(string(a.Details), `"state":"unknown"`) {
		t.Errorf("audit: %s %s", a.Action, a.Details)
	}
}

// Everything refused: the answer is a 200 that carries the groups, the journal says the gesture failed.
func TestAnElectionEverythingRefusedKeepsItsGroups(t *testing.T) {
	r := rigWith(t, openCluster)
	name, refs := threeTurned(t, r)
	f := &flakyElect{refuse: map[source.PartitionRef]error{}}
	for _, ref := range refs {
		f.refuse[ref] = kafkaclient.NewRefusal(80, nil)
	}
	body := actionBody{Kind: actLeaders, Topic: name}
	p := r.plan(body)
	f.Source = r.c.src
	r.c.src = f
	status, out := r.execute(body, p.Fingerprint, "")
	if status != http.StatusOK || !strings.Contains(string(out), `"PREFERRED_LEADER_NOT_AVAILABLE"`) || !strings.Contains(string(out), `"failed":3`) {
		t.Fatalf("answer: %d %s", status, out)
	}
	if a := r.lastAudit(); a.Action != "action.failed."+actLeaders {
		t.Errorf("audit: %s %s", a.Action, a.Details)
	}
	// A refusal of the whole request that is final refuses every partition.
	r = rigWith(t, openCluster)
	_, refs = threeTurned(t, r)
	out2, err := runElect(t, r, &flakyElect{whole: kafkaclient.NewRefusal(31, nil)}, refs)
	var all *allRefused
	if !errors.As(err, &all) || out2.Failed != 3 {
		t.Errorf("%v %+v", err, out2)
	}
}

// A passing code of one partition does not say that nothing was elected; one that kerr calls passing but that says
// "not elected" is a refusal.
func TestAnElectionPassingCodes(t *testing.T) {
	r := rigWith(t, openCluster)
	_, refs := threeTurned(t, r)
	f := &flakyElect{refuse: map[source.PartitionRef]error{
		refs[0]: kafkaclient.NewRefusal(6, nil),  // NOT_LEADER_OR_FOLLOWER
		refs[1]: kafkaclient.NewRefusal(3, nil),  // UNKNOWN_TOPIC_OR_PARTITION
		refs[2]: kafkaclient.NewRefusal(83, nil), // ELIGIBLE_LEADERS_NOT_AVAILABLE
	}}
	out, err := runElect(t, r, f, refs)
	if err != nil || out.Status != "unknown" || out.Unknown != 1 || out.Failed != 2 || out.Elected != 0 {
		t.Fatalf("%v %+v", err, out)
	}
}

// An even-out of the leaders whose election is cut starts no job.
func TestABalanceWithACutElectionStartsNoJob(t *testing.T) {
	r := rigWith(t, openCluster)
	name, _ := threeTurned(t, r)
	body := actionBody{Kind: actLeaders, Topic: name, Balance: true}
	p := r.plan(body)
	if len(p.Blockers) != 0 {
		t.Fatalf("nothing to elect in this balance: %+v", p.Blockers)
	}
	f := &flakyElect{Source: r.c.src, cutAt: 1}
	r.c.src = f
	status, out := r.execute(body, p.Fingerprint, "")
	if f.calls != 1 {
		t.Fatalf("%d elections asked, want 1: the balance has to elect for this test to say something", f.calls)
	}
	jobs, _ := r.server.Store().MoveJobs(r.ctx, "demo", 10)
	if status != http.StatusBadGateway || !strings.Contains(string(out), `"action_result_unknown"`) || len(jobs) != 0 {
		t.Errorf("answer %d %s, jobs %+v", status, out, jobs)
	}
}

// A passing code on one partition with no cut is not a cut: the result is unknown, nothing is "not sent".
func TestAPassingCodeAloneIsNotACut(t *testing.T) {
	r := rigWith(t, openCluster)
	_, refs := threeTurned(t, r)
	out, err := runElect(t, r, &flakyElect{refuse: map[source.PartitionRef]error{refs[0]: kafkaclient.NewRefusal(6, nil)}}, refs)
	if err != nil || out.cut() || out.Status != "unknown" || out.Unknown != 1 || out.Elected != 2 {
		t.Errorf("%v %+v", err, out)
	}
}
