package clusters

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/moves"
	"koncierge/internal/store"
)

// The moves at once of a broker are set by a route for an operator: 5 numbers, the others refused, an ended job refused.
func TestJobConcurrencyRoute(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actDrain, Broker: &broker})
	path := fmt.Sprintf("/api/v1/clusters/demo/moves/%d/concurrency", id)
	if status, out := r.post(path, map[string]int{"per_broker": 2}); status != 204 {
		t.Fatalf("2: %d %s", status, out)
	}
	if status, _ := r.post(path, map[string]int{"per_broker": 7}); status != 400 {
		t.Errorf("7: %d", status)
	}
	var got struct {
		Job store.MoveJob `json:"job"`
	}
	r.get(fmt.Sprintf("/api/v1/clusters/demo/moves/%d", id), &got)
	if got.Job.PerBroker != 2 {
		t.Errorf("per broker %d", got.Job.PerBroker)
	}
	if status, _ := r.post(fmt.Sprintf("/api/v1/clusters/demo/moves/%d/cancel", id), nil); status != 204 {
		t.Fatal("cancel")
	}
	r.finish(id)
	if status, _ := r.post(path, map[string]int{"per_broker": 3}); status != 409 {
		t.Errorf("ended: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/demo/moves/99/concurrency", map[string]int{"per_broker": 3}); status != 404 {
		t.Errorf("unknown: %d", status)
	}
}

// The page of a running job carries what each broker has still to receive and to send; the one that is over carries none.
func TestJobPageCarriesTheLoadsOfTheBrokers(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actDrain, Broker: &broker})
	path := fmt.Sprintf("/api/v1/clusters/demo/moves/%d", id)
	var got struct {
		Progress MoveProgress `json:"progress"`
	}
	r.get(path, &got)
	if len(got.Progress.Brokers) == 0 {
		t.Fatalf("no broker: %+v", got.Progress)
	}
	gave := 0
	for _, l := range got.Progress.Brokers {
		if l.Broker == broker {
			gave++
			if l.ReceiveBytes != 0 {
				t.Errorf("the drained broker receives: %+v", l)
			}
		}
	}
	if gave != 1 {
		t.Errorf("the drained broker is listed %d times", gave)
	}
	if status, _ := r.post(path+"/cancel", nil); status != 204 {
		t.Fatal("cancel")
	}
	r.finish(id)
	var over struct {
		Progress MoveProgress `json:"progress"`
	}
	r.get(path, &over)
	if len(over.Progress.Brokers) != 0 {
		t.Errorf("a job that is over: %+v", over.Progress.Brokers)
	}
}

// The page of a job in pause for its health says what caused it, from the last capture, and asks nothing of the cluster; the pause of
// the operator says nothing of the kind.
func TestJobPageSaysWhatCausedThePause(t *testing.T) {
	r := rigWith(t, openCluster)
	asked := r.watched()
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actDrain, Broker: &broker})
	topo := r.c.coll.Latest().Topology
	tp := topo.Topics[0]
	for _, x := range topo.Topics {
		if !x.Internal && len(x.Partitions) > 0 {
			tp = x
			break
		}
	}
	detail, _ := json.Marshal(moves.PauseDetail{Total: 262, Partitions: []moves.PausePartition{{Topic: tp.Name, Partition: tp.Partitions[0].ID}, {Topic: "gone", Partition: 3}}})
	if err := r.server.Store().SetMovePause(r.ctx, id, store.MovePaused, "under_min_isr:262", detail); err != nil {
		t.Fatal(err)
	}
	asked.Store(0)
	path := fmt.Sprintf("/api/v1/clusters/demo/moves/%d", id)
	var got struct {
		Progress MoveProgress `json:"progress"`
	}
	r.get(path, &got)
	p := got.Progress.Pause
	if p == nil || p.Total != 262 || len(p.Partitions) != 2 || p.Partitions[1].Known || !p.Partitions[0].Known || p.ReadAt == 0 {
		t.Fatalf("pause: %+v", p)
	}
	if p.HealthySince != 0 {
		t.Errorf("said back at once: %d", p.HealthySince)
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the page asked the cluster %d times", n)
	}
	if err := r.server.Store().SetMovePause(r.ctx, id, store.MovePaused, moves.ReasonOperator, nil); err != nil {
		t.Fatal(err)
	}
	var again struct {
		Progress MoveProgress `json:"progress"`
	}
	r.get(path, &again)
	if again.Progress.Pause != nil {
		t.Errorf("a pause of the operator: %+v", again.Progress.Pause)
	}
}

// Down to the page: a job in pause for its health, the cluster healthy for 10 minutes, steps every 5 s: the page says since when
// and the job is still in pause. Once the steps stop (the cluster no longer answers) the page no longer says it, and says why.
func TestJobPageSaysTheHealthBackAndNothingResumes(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actDrain, Broker: &broker})
	if err := r.server.Store().SetMovePause(r.ctx, id, store.MovePaused, "under_min_isr:1", nil); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/clusters/demo/moves/%d", id)
	page := func() (store.MoveJob, *MovePause) {
		var got struct {
			Job      store.MoveJob `json:"job"`
			Progress MoveProgress  `json:"progress"`
		}
		r.get(path, &got)
		return got.Job, got.Progress.Pause
	}
	for elapsed := time.Duration(0); elapsed < 9*time.Minute; elapsed += moves.Every {
		r.c.coll.CollectTopology(r.ctx)
		if err := r.c.moves.Step(r.ctx); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(moves.Every)
	}
	if _, p := page(); p == nil || p.HealthySince != 0 || p.Now != "" {
		t.Fatalf("after 9 minutes: %+v", p)
	}
	for elapsed := time.Duration(0); elapsed < 2*time.Minute; elapsed += moves.Every {
		r.c.coll.CollectTopology(r.ctx)
		if err := r.c.moves.Step(r.ctx); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(moves.Every)
	}
	job, p := page()
	if p == nil || p.HealthySince == 0 {
		t.Fatalf("after 11 minutes: %+v", p)
	}
	if job.State != store.MovePaused {
		t.Errorf("the page resumed the job: %s", job.State)
	}
	r.clk.Advance(30 * time.Second) // the steps stop: the cluster no longer answers
	if _, p := page(); p == nil || p.HealthySince != 0 || p.Now != moves.ReasonHealthUnknown {
		t.Errorf("said back with no reading: %+v", p)
	}
}
