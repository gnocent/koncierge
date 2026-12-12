package clusters

import (
	"context"
	"errors"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
	"koncierge/internal/source"
)

// writeRuling is a source that answers the tries of a write as it was told, and counts them.
type writeRuling struct {
	source.Source
	verdict error
	asked   int
	config  map[string]*string
	values  map[string]float64
	remove  []string
}

func (g *writeRuling) TopicCreateValidate(context.Context, string, int32, int16, map[string]*string) error {
	g.asked++
	return g.verdict
}

func (g *writeRuling) TopicAlterValidate(_ context.Context, _ string, cfg map[string]*string) error {
	g.asked++
	g.config = cfg
	return g.verdict
}

func (g *writeRuling) TopicPartitionsValidate(context.Context, string, int) error {
	g.asked++
	return g.verdict
}

func (g *writeRuling) QuotaValidate(_ context.Context, _ []security.QuotaEntity, values map[string]float64, remove []string) error {
	g.asked++
	g.values, g.remove = values, remove
	return g.verdict
}

func writing(t *testing.T, verdict error) (*rig, *writeRuling) {
	t.Helper()
	r, _ := secureRig(t, "root")
	r.c.coll.CollectTopology(r.ctx)
	wConfig.Topic = r.topology().Topics[0].Name
	g := &writeRuling{Source: r.c.src, verdict: verdict}
	r.c.src = g
	return r, g
}

var (
	wConfig = actionBody{Kind: actTopicConfig, Config: map[string]*string{"retention.ms": new("1000")}}
	wQuota  = actionBody{Kind: actQuotaSet, Entity: []security.QuotaEntity{{Type: "user", Name: "somebody"}}, Limits: map[string]float64{"producer_byte_rate": 1000}}
)

func TestTheClusterThatAcceptsAConfigurationOrAQuotaIsSaidToHaveTakenIt(t *testing.T) {
	r, g := writing(t, nil)
	if p := r.plan(wConfig); p.Validated == nil || p.Validated.What != "config" || len(p.Blockers) != 0 || p.warns("not_validated") || g.asked != 1 || g.config["retention.ms"] == nil {
		t.Errorf("config: asked %d, validated %+v, blockers %+v", g.asked, p.Validated, p.Blockers)
	}
	if p := r.plan(wQuota); p.Validated == nil || p.Validated.What != "quota" || g.asked != 2 || g.values["producer_byte_rate"] != 1000 {
		t.Errorf("quota: asked %d, validated %+v", g.asked, p.Validated)
	}
}

func TestAWriteThatTheClusterRefusesForGoodBlocksTheLineWithTheTextOfKafka(t *testing.T) {
	r, _ := writing(t, kafkaclient.NewRefusal(44, new("retention.ms below the floor")))
	p := r.plan(wConfig)
	var n note
	for _, b := range p.Blockers {
		if b.Code == "cluster_would_refuse" {
			n = b
		}
	}
	if n.Reason != "config" || n.Detail != "POLICY_VIOLATION: retention.ms below the floor" || p.Validated != nil {
		t.Fatalf("%+v %+v", p.Blockers, p.Validated)
	}
	if q := r.plan(wQuota); !q.blockedBy("cluster_would_refuse") {
		t.Errorf("quota: %+v", q.Blockers)
	}
}

func TestAWriteThatCannotBeJudgedIsAWarningNeverARefusal(t *testing.T) {
	for name, verdict := range map[string]error{
		"silent":     errors.New("the broker did not answer"),
		"controller": kafkaclient.NewRefusal(41, nil),
		"unknown":    kafkaclient.ErrValidateUnknown,
	} {
		r, _ := writing(t, verdict)
		p := r.plan(wConfig)
		if len(p.Blockers) != 0 || !p.warns("not_validated") || p.Validated != nil {
			t.Errorf("%s: blockers %+v, warnings %+v, validated %+v", name, p.Blockers, p.Warnings, p.Validated)
		}
	}
}

func TestTheThrottlingOfATryIsNotValidatedForThatReason(t *testing.T) {
	r, _ := writing(t, kafkaclient.NewRefusal(89, nil))
	p := r.plan(wQuota)
	if len(p.Blockers) != 0 || p.Validated != nil {
		t.Fatalf("%+v %+v", p.Blockers, p.Validated)
	}
	for _, w := range p.Warnings {
		if w.Code == "not_validated" && w.Reason == "throttled" {
			return
		}
	}
	t.Errorf("%+v", p.Warnings)
}

func TestNothingIsAskedOfAPlanAlreadyBlockedNorOfAPreviewWithoutTrial(t *testing.T) {
	r, g := writing(t, nil)
	blocked := wConfig
	blocked.Config = map[string]*string{"min.insync.replicas": new("99")}
	if p := r.plan(blocked); !p.blockedBy("min_isr_above_replication") || g.asked != 0 || p.Validated != nil {
		t.Errorf("blocked: asked %d, %+v", g.asked, p.Blockers)
	}
	for _, b := range []actionBody{wConfig, wQuota} {
		b.NoTry = true
		if p := r.plan(b); p.Validated != nil || g.asked != 0 || p.warns("not_validated") {
			t.Errorf("no_try %s: asked %d, validated %+v", b.Kind, g.asked, p.Validated)
		}
	}
	// A review of a request (validate not set) asks nothing either; the same plan, asked, is tried.
	p := &prepared{what: "config", try: func(ctx context.Context, w source.WriteValidator) error {
		return w.TopicAlterValidate(ctx, "orders", nil)
	}}
	r.c.validateWrite(r.ctx, p, actionBody{})
	if g.asked != 0 || p.plan.Validated != nil {
		t.Errorf("review: asked %d", g.asked)
	}
	r.c.validateWrite(r.ctx, p, actionBody{validate: true})
	if g.asked != 1 || p.plan.Validated == nil {
		t.Errorf("preview: asked %d", g.asked)
	}
	// A try is not part of the fingerprint of the plan.
	a, b := r.plan(wConfig), wConfig
	b.NoTry = true
	if c := r.plan(b); a.Fingerprint != c.Fingerprint {
		t.Error("no_try changed the fingerprint")
	}
}

// The hold (the read of the quotas) is under the same budget as the try: its context carries the deadline of validateBudget.
func TestTheHoldOfATryRunsUnderTheBudgetOfTheTry(t *testing.T) {
	r, _ := writing(t, nil)
	var bounded bool
	p := &prepared{what: "w", try: func(context.Context, source.WriteValidator) error { return nil },
		hold: func(ctx context.Context) string { _, bounded = ctx.Deadline(); return "" }}
	r.c.validateWrite(r.ctx, p, actionBody{validate: true})
	if !bounded {
		t.Error("the hold ran without the budget")
	}
}
