package clusters

import (
	"context"
	"errors"
	"slices"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// ruling is a source that answers a ValidateOnly as it was told, and counts what it was asked.
type ruling struct {
	source.Source
	val     *source.Validation
	err     error
	alter   bool
	alterEr error
	asked   int
	topics  map[string]source.TopicThrottle
	brokers []int32
}

func (g *ruling) ThrottleValidate(_ context.Context, topics map[string]source.TopicThrottle, brokers []int32, _ int64) (*source.Validation, error) {
	g.asked++
	g.topics, g.brokers = topics, brokers
	return g.val, g.err
}

func (g *ruling) AlterAllowed(context.Context) (bool, error) { return g.alter, g.alterEr }

func validating(t *testing.T, g *ruling) (*rig, actionBody) {
	t.Helper()
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	g.Source = r.c.src
	r.c.src = g
	broker := r.topology().Brokers[0].ID
	return r, actionBody{Kind: actDrain, Broker: &broker}
}

func accepting() *ruling {
	return &ruling{val: &source.Validation{Topics: map[string]error{}, Brokers: map[int32]error{}}, alter: true}
}

func TestThePreviewOfAMoveSaysWhatTheClusterAccepted(t *testing.T) {
	g := accepting()
	r, body := validating(t, g)
	p := r.plan(body)
	if len(p.Blockers) != 0 || p.Validated == nil || !p.Validated.Alter || p.Validated.Throttle == nil || p.Validated.Throttle.Topics == 0 || p.Validated.Throttle.Brokers == 0 {
		t.Fatalf("blockers %+v, validated %+v", p.Blockers, p.Validated)
	}
	if !slices.Equal(p.Validated.Not, []string{"move"}) || p.warns("not_validated") {
		t.Errorf("%+v %+v", p.Validated, p.Warnings)
	}
	// The execution does not ask the cluster again, nor does it carry what the preview learned.
	asked := g.asked
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	if g.asked != asked {
		t.Errorf("the execution asked the cluster %d more times", g.asked-asked)
	}
}

func TestAThrottleThatTheClusterRefusesBlocksTheMoveWithTheTextOfKafka(t *testing.T) {
	g := accepting()
	g.val.Topics["orders.events"] = kafkaclient.NewRefusal(44, ptr("only allowed with a rate of at least 20971520"))
	r, body := validating(t, g)
	p := r.plan(body)
	var n note
	for _, b := range p.Blockers {
		if b.Code == "cluster_would_refuse" {
			n = b
		}
	}
	if n.Reason != "throttle_topics" || n.Detail != "POLICY_VIOLATION: only allowed with a rate of at least 20971520" || n.Names != namesOf([]string{"orders.events"}) {
		t.Fatalf("%+v", p.Blockers)
	}
	if p.Validated != nil {
		t.Errorf("a blocked plan is not said validated: %+v", p.Validated)
	}
}

func TestWhatCannotBeJudgedIsAWarningNeverAGreenLight(t *testing.T) {
	g := accepting()
	g.err = errors.New("the broker 7 did not answer")
	g.alterEr = errors.New("the broker does not give the operations")
	r, body := validating(t, g)
	p := r.plan(body)
	if len(p.Blockers) != 0 || !p.warns("not_validated") || p.Validated != nil {
		t.Fatalf("blockers %+v, warnings %+v, validated %+v", p.Blockers, p.Warnings, p.Validated)
	}
	// Judged on the right alone: said for the right, not for the throttle.
	g.alterEr = nil
	if p = r.plan(body); !p.warns("not_validated") || p.Validated == nil || !p.Validated.Alter || p.Validated.Throttle != nil {
		t.Errorf("warnings %+v, validated %+v", p.Warnings, p.Validated)
	}
}

func TestWithoutTheAlterRightTheMoveIsBlocked(t *testing.T) {
	g := accepting()
	g.alter = false
	r, body := validating(t, g)
	if p := r.plan(body); !p.blockedBy("cluster_would_refuse") || p.Validated != nil {
		t.Errorf("%+v %+v", p.Blockers, p.Validated)
	}
}

func TestASourceThatCannotValidateAsksNothingAndSaysNothing(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	r.c.src = struct{ source.Source }{r.c.src}
	broker := r.topology().Brokers[0].ID
	if p := r.plan(actionBody{Kind: actDrain, Broker: &broker}); p.Validated != nil || p.warns("not_validated") || len(p.Blockers) != 0 {
		t.Errorf("%+v %+v %+v", p.Validated, p.Warnings, p.Blockers)
	}
}

func TestAPlanAlreadyBlockedSendsNoTrialToTheBroker(t *testing.T) {
	g := accepting()
	r, _ := validating(t, g)
	p := &prepared{}
	p.plan.Blockers = []note{{Code: "no_change"}}
	items := []store.MoveItem{{Topic: "orders", Partition: 0, Before: []int32{1}, After: []int32{2}}}
	r.c.validateMoves(r.ctx, p, actionBody{validate: true}, items, 1<<20)
	if g.asked != 0 || p.plan.Validated != nil || len(p.plan.Warnings) != 0 || len(p.plan.Blockers) != 1 {
		t.Errorf("asked %d, validated %+v, blockers %+v", g.asked, p.plan.Validated, p.plan.Blockers)
	}
	// The same plan, not blocked, is asked: the test would not see a guard that never fires.
	q := &prepared{}
	r.c.validateMoves(r.ctx, q, actionBody{validate: true}, items, 1<<20)
	if g.asked == 0 {
		t.Error("an unblocked plan was not asked")
	}
}

func TestAPartlyJudgedPreviewNamesWhatWasNotJudged(t *testing.T) {
	g := accepting()
	g.err = errors.New("the broker 7 did not answer")
	r, body := validating(t, g)
	p := r.plan(body)
	if p.Validated == nil || !slices.Equal(p.Validated.Unjudged, []string{"throttle"}) {
		t.Fatalf("the throttle was not judged: %+v", p.Validated)
	}
	g.err = nil
	if p = r.plan(body); p.Validated == nil || len(p.Validated.Unjudged) != 0 {
		t.Errorf("all judged, nothing unjudged: %+v", p.Validated)
	}
}
