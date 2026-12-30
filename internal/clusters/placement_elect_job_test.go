package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/moves"
	"koncierge/internal/source"
)

// passFirst answers the first partition of every election with a passing code (NOT_LEADER_OR_FOLLOWER) and elects the others.
type passFirst struct {
	source.Source
	calls int
}

func (f *passFirst) LeadersElect(ctx context.Context, parts []source.PartitionRef) (map[source.PartitionRef]error, error) {
	f.calls++
	out, err := f.Source.LeadersElect(ctx, parts)
	if len(parts) > 0 {
		out[parts[0]] = kafkaclient.NewRefusal(6, nil)
	}
	return out, err
}

// noThrottle is a source that cannot set the throttle: the job of an even-out does not start.
type noThrottle struct{ source.Source }

func (noThrottle) ThrottleBrokers(context.Context, []int32, int64) error {
	return errors.New("throttle: broker unreachable")
}

// balanceWithAJob turns three partitions and gives the body of an even-out of the cluster that elects and reorders.
func balanceWithAJob(t *testing.T, r *rig) (actionBody, planIn) {
	t.Helper()
	threeTurned(t, r)
	body := actionBody{Kind: actLeaders, Balance: true}
	p := r.plan(body)
	v := p.view(t)
	if len(p.Blockers) != 0 || v.Elected == 0 || v.Partitions == 0 {
		t.Fatalf("the test needs a balance that elects (%d) and reorders (%d): %+v", v.Elected, v.Partitions, p.Blockers)
	}
	return body, p
}

func resultOf(t *testing.T, out []byte) electOutcome {
	t.Helper()
	var a struct {
		Result electOutcome `json:"result"`
	}
	if err := json.Unmarshal(out, &a); err != nil {
		t.Fatal(err)
	}
	return a.Result
}

// One passing code on one partition does not stop the even-out: the job starts, the state stays unknown.
func TestAPassingCodeOnOnePartitionDoesNotStopTheJob(t *testing.T) {
	r := rigWith(t, openCluster)
	body, p := balanceWithAJob(t, r)
	f := &passFirst{Source: r.c.src}
	r.c.src = f
	status, out := r.execute(body, p.Fingerprint, "")
	res := resultOf(t, out)
	if status != http.StatusOK || f.calls != 1 || res.Status != "unknown" || res.Unknown != 1 || res.Elected == 0 || res.Job == 0 || res.NotStarted != 0 {
		t.Errorf("%d %s", status, out)
	}
}

// A cut election: nothing of the job starts and the result says how many partitions were left.
func TestACutElectionSaysHowManyPartitionsDidNotStart(t *testing.T) {
	defer func(n int) { cancelBatch = n }(cancelBatch)
	cancelBatch = 1
	r := rigWith(t, openCluster)
	body, p := balanceWithAJob(t, r)
	if p.view(t).Elected < 2 {
		t.Skip("the demo elects too few partitions to cut after a batch")
	}
	r.c.src = &flakyElect{Source: r.c.src, cutAt: 2}
	status, out := r.execute(body, p.Fingerprint, "")
	res := resultOf(t, out)
	jobs, _ := r.server.Store().MoveJobs(r.ctx, "demo", 10)
	if status != http.StatusOK || res.Status != "unknown" || res.NotStarted != p.view(t).Partitions || len(jobs) != 0 {
		t.Errorf("%d %s, jobs %+v", status, out, jobs)
	}
	o := &electOutcome{Status: "unknown", Error: "connection reset", NotStarted: 3}
	if e := o.Partial(); e == nil || e.Warning == nil || !strings.Contains(e.Warning.Detail, "the job of 3 partitions did not start") {
		t.Errorf("%+v", e)
	}
}

// The job fails to start after an election: 200, partial, with the reason and the count.
func TestAJobThatFailsToStartAfterAnElectionIsPartial(t *testing.T) {
	r := rigWith(t, openCluster)
	body, p := balanceWithAJob(t, r)
	r.c.moves = moves.New("demo", noThrottle{r.c.src}, r.server.Store(), func() *source.Topology { return r.c.coll.Latest().Topology }, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	status, out := r.execute(body, p.Fingerprint, "")
	res := resultOf(t, out)
	if status != http.StatusOK || res.Status != "partial" || res.Elected == 0 || res.NotStarted == 0 || res.JobError == "" || res.Job != 0 {
		t.Errorf("%d %s", status, out)
	}
}

// Nothing to elect and the job fails to start: the error, as before.
func TestAJobThatFailsToStartWithNothingElectedIsAnError(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	body := actionBody{Kind: actLeaders, Balance: true}
	p := r.plan(body)
	if p.view(t).Partitions == 0 || p.view(t).Elected != 0 {
		t.Skipf("the demo needs reordering without election: %d, %d", p.view(t).Partitions, p.view(t).Elected)
	}
	r.c.moves = moves.New("demo", noThrottle{r.c.src}, r.server.Store(), func() *source.Topology { return r.c.coll.Latest().Topology }, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if status, out := r.execute(body, p.Fingerprint, ""); status != http.StatusBadGateway {
		t.Errorf("%d %s", status, out)
	}
}
