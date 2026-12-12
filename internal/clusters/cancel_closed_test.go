package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/moves"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// topicsDenied refuses for good every throttle on a topic, as a principal without the right to
// alter topic configurations is refused, the throttle of the brokers going through.
type topicsDenied struct{ source.Source }

func (topicsDenied) ThrottleTopics(_ context.Context, topics map[string]source.TopicThrottle) error {
	refused := &kafkaclient.TopicsRefused{Topics: map[string]error{}}
	for name := range topics {
		refused.Topics[name] = errors.New("TOPIC_AUTHORIZATION_FAILED")
	}
	return refused
}

// closing is a cluster open to actions with an operator and a reader, a replay and the drain of
// a broker started by the operator.
type closing struct {
	rr           *rolesRig
	alice, bob   *person
	c            *Cluster
	move, replay int64
}

// openAndBusy builds it; deny has the runner of the moves read its cluster through topicsDenied.
func openAndBusy(t *testing.T, deny bool) *closing {
	t.Helper()
	rr := serveRoles(t, "auth:\n  mode: local\nclusters:\n  - {id: a, sim: small, actions: {enabled: true}}\n")
	rr.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	rr.addLocal("bob", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	k := &closing{rr: rr, alice: rr.must("alice", localPassword), bob: rr.must("bob", localPassword)}
	k.c, _ = rr.reg.Get("a")
	if deny {
		c := k.c
		c.moves = moves.New("a", topicsDenied{c.src}, rr.st, func() *source.Topology { return c.coll.Latest().Topology }, c.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	apply := func(body actionBody) {
		t.Helper()
		status, out := k.alice.do("POST", "/api/v1/clusters/a/actions/plan", body)
		var p planIn
		if status != 200 || json.Unmarshal([]byte(out), &p) != nil {
			t.Fatalf("plan %s: %d %s", body.Kind, status, out)
		}
		if status, out = k.alice.do("POST", "/api/v1/clusters/a/actions/execute", executeBody{actionBody: body, Fingerprint: p.Fingerprint, Confirm: p.Confirm}); status != 200 {
			t.Fatalf("execute %s: %d %s (%+v)", body.Kind, status, out, p.Blockers)
		}
	}
	apply(actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-again"})
	apply(actionBody{Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{0}, End: "10"})
	topo, err := k.c.src.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	broker := topo.Brokers[0].ID
	apply(actionBody{Kind: actDrain, Broker: &broker})
	ctx := context.Background()
	job, err := rr.st.ActiveMoveJob(ctx, "a")
	if err != nil || job == nil {
		t.Fatalf("no job of moves: %+v %v", job, err)
	}
	rep, err := rr.st.ActiveReplayJob(ctx, "a")
	if err != nil || rep == nil {
		t.Fatalf("no replay: %+v %v", rep, err)
	}
	k.move, k.replay = job.ID, rep.ID
	return k
}

// step reads the cluster and steps its jobs of moves once, as the loop does, a minute
// passing; what fails is tried again at the next step.
func (k *closing) step() {
	ctx := context.Background()
	k.c.coll.CollectTopology(ctx)
	k.c.moves.Step(ctx)
	k.c.clk.(*clock.Manual).Advance(moves.Every)
}

// ends steps until the cluster has no job of moves left, or says which one remains.
func (k *closing) ends(t *testing.T) {
	t.Helper()
	for range 3000 {
		k.step()
		job, err := k.rr.st.ActiveMoveJob(context.Background(), "a")
		if err != nil {
			t.Fatal(err)
		}
		if job == nil {
			return
		}
		if job.State != store.MoveCancelling {
			t.Fatalf("the job is neither cancelling nor over: %+v", job)
		}
	}
	job, _ := k.rr.st.ActiveMoveJob(context.Background(), "a")
	t.Fatalf("the job does not end: %+v", job)
}

// none is the body of a command: a request without one is refused as cross-site.
var none = struct{}{}

func (k *closing) url(what string, id int64, command string) string {
	return fmt.Sprintf("/api/v1/clusters/a/%s/%d/%s", what, id, command)
}

// An operator cancels a job of moves and a replay of a cluster that was closed again to
// actions since they started: a cancel only undoes, and a job left there would keep its
// throttle on the brokers for good. The other commands stay shut, and a reader still may not
// cancel.
func TestACancellationGoesThroughOnAClusterClosedAgainToActions(t *testing.T) {
	k := openAndBusy(t, false)
	k.c.Cfg.Actions.Enabled = false
	for _, u := range []string{k.url("moves", k.move, "cancel"), k.url("replays", k.replay, "cancel")} {
		if status, out := k.bob.do("POST", u, none); status != 403 || !strings.Contains(out, `"forbidden"`) {
			t.Errorf("a reader cancels %s: %d %s", u, status, out)
		}
	}
	shut := []string{k.url("moves", k.move, "pause"), k.url("moves", k.move, "resume"), k.url("moves", k.move, "rate"), k.url("replays", k.replay, "pause"), k.url("replays", k.replay, "resume")}
	for _, u := range shut {
		if status, out := k.alice.do("POST", u, map[string]any{"rate": 1}); status != 403 || !strings.Contains(out, "actions_disabled") {
			t.Errorf("%s on a cluster closed to actions: %d %s", u, status, out)
		}
	}
	if status, out := k.alice.do("POST", k.url("moves", k.move, "cancel"), none); status != 204 {
		t.Fatalf("the cancellation of a job of moves: %d %s", status, out)
	}
	if status, out := k.alice.do("POST", k.url("replays", k.replay, "cancel"), none); status != 204 {
		t.Fatalf("the cancellation of a replay: %d %s", status, out)
	}
	k.ends(t)
	ctx := context.Background()
	if j, err := k.rr.st.MoveJobByID(ctx, "a", k.move); err != nil || j.State != store.MoveCancelled {
		t.Errorf("job of moves: %+v %v", j, err)
	}
	if j, err := k.rr.st.ReplayJobByID(ctx, "a", k.replay); err != nil || j.State != store.ReplayCancelled {
		t.Errorf("replay: %+v %v", j, err)
	}
	topo, err := k.c.src.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range topo.Brokers {
		for _, key := range source.ThrottleKeys[:2] {
			if v, set := b.Config[key]; set {
				t.Errorf("broker %d keeps %s=%s", b.ID, key, v)
			}
		}
	}
}

// The same on a cluster whose account may not alter the configuration of a topic: the throttle
// of the topics of the job was never set, so that nothing is asked to be taken off and the
// cancellation, on a cluster closed to actions, ends.
func TestACancellationOnAClosedClusterEndsWhenTheTopicsNeverTookTheirThrottle(t *testing.T) {
	k := openAndBusy(t, true)
	for range 3 { // the lot cannot go: the job says why and waits
		k.step()
	}
	ctx := context.Background()
	if j, err := k.rr.st.MoveJobByID(ctx, "a", k.move); err != nil || j.State != store.MoveRunning || j.Reason == "" {
		t.Fatalf("job before the cancellation: %+v %v", j, err)
	}
	k.c.Cfg.Actions.Enabled = false
	if status, out := k.alice.do("POST", k.url("moves", k.move, "cancel"), none); status != 204 {
		t.Fatalf("cancel: %d %s", status, out)
	}
	k.ends(t)
	if j, err := k.rr.st.MoveJobByID(ctx, "a", k.move); err != nil || j.State != store.MoveCancelled || j.Reason != "" { // nothing was set, so nothing is said to be left
		t.Errorf("job of moves: %+v %v", j, err)
	}
}
