package clusters

import (
	"context"
	"errors"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
)

// quotaSource is a source whose quotas are the ones told, and which counts the tries of its writes.
type quotaSource struct {
	*writeRuling
	quotas []security.Quota
	err    error
}

func (q *quotaSource) Quotas(context.Context) ([]security.Quota, error) { return q.quotas, q.err }

func mutQuota(rate string, entity ...security.QuotaEntity) security.Quota {
	return security.Quota{Entity: entity, Values: map[string]float64{rate: 5}}
}

func user(n string) security.QuotaEntity {
	return security.QuotaEntity{Type: security.QuotaUser, Name: n}
}
func client(n string) security.QuotaEntity {
	return security.QuotaEntity{Type: security.QuotaClientID, Name: n}
}

// mutating is a rig whose account is "root" and whose client id is "koncierge", with the quotas told.
func mutating(t *testing.T, verdict error, err error, quotas ...security.Quota) (*rig, *quotaSource, []actionBody) {
	t.Helper()
	r, g := writing(t, verdict)
	qs := &quotaSource{writeRuling: g, quotas: quotas, err: err}
	r.c.src = qs
	r.c.sec.invalidate(r.c.clk.Now())
	n := int32(len(r.topology().Topics[0].Partitions))
	return r, qs, []actionBody{
		{Kind: actTopicCreate, Topic: "brand.new", Partitions: 1, Replication: 1},
		{Kind: actTopicPartitions, Topic: g.topicName(), Partitions: n + 2},
	}
}

func (g *writeRuling) topicName() string { return wConfig.Topic }

func notValidatedFor(p planIn, reason string) bool {
	for _, w := range p.Warnings {
		if w.Code == "not_validated" && w.Reason == reason {
			return true
		}
	}
	return false
}

func TestMutationQuotaThatReachesKonciergeKeepsTheTryAndSaysWhy(t *testing.T) {
	for name, q := range map[string]security.Quota{
		"user":           mutQuota(mutationRate, user("root")),
		"client id":      mutQuota(mutationRate, client("koncierge")),
		"pair":           mutQuota(mutationRate, user("root"), client("koncierge")),
		"default user":   mutQuota(mutationRate, user("")),
		"default client": mutQuota(mutationRate, client("")),
	} {
		r, g, bodies := mutating(t, nil, nil, q)
		for _, b := range bodies {
			r.c.sec.invalidate(r.c.clk.Now())
			if p := r.plan(b); g.asked != 0 || p.Validated != nil || !notValidatedFor(p, "mutation_quota") || len(p.Blockers) != 0 {
				t.Errorf("%s %s: asked %d, validated %+v, warnings %+v", name, b.Kind, g.asked, p.Validated, p.Warnings)
			}
		}
	}
}

func TestMutationQuotaOfAnotherAccountOrOfAnotherKindDoesNotStopTheTry(t *testing.T) {
	for name, q := range map[string]security.Quota{
		"another user":      mutQuota(mutationRate, user("somebody")),
		"another client id": mutQuota(mutationRate, client("other")),
		"bytes only":        mutQuota("producer_byte_rate", user("root")),
	} {
		r, g, bodies := mutating(t, nil, nil, q)
		for i, b := range bodies {
			r.c.sec.invalidate(r.c.clk.Now())
			p := r.plan(b)
			if g.asked != i+1 || p.Validated == nil || p.Validated.What != map[string]string{actTopicCreate: "create", actTopicPartitions: "partitions"}[b.Kind] {
				t.Errorf("%s %s: asked %d, validated %+v, warnings %+v", name, b.Kind, g.asked, p.Validated, p.Warnings)
			}
		}
	}
}

func TestMutationQuotasThatCannotBeReadKeepTheTry(t *testing.T) {
	r, g, bodies := mutating(t, nil, errors.New("not authorized"))
	for _, b := range bodies {
		r.c.sec.invalidate(r.c.clk.Now())
		if p := r.plan(b); g.asked != 0 || !notValidatedFor(p, "quotas_unread") || len(p.Blockers) != 0 {
			t.Errorf("%s: asked %d, warnings %+v", b.Kind, g.asked, p.Warnings)
		}
	}
}

func TestMutationAnIdentityThatIsUnknownLeavesEveryMutationQuotaInDoubt(t *testing.T) {
	r, g, bodies := mutating(t, nil, nil, mutQuota(mutationRate, user("somebody")))
	r.c.Cfg.SASL.Username, r.c.Cfg.Principal = "", ""
	for _, b := range bodies {
		r.c.sec.invalidate(r.c.clk.Now())
		if p := r.plan(b); g.asked != 0 || !notValidatedFor(p, "mutation_quota") {
			t.Errorf("%s: asked %d, warnings %+v", b.Kind, g.asked, p.Warnings)
		}
	}
	// Without the quota of mutations on any entity, the identity does not matter.
	g.quotas = []security.Quota{mutQuota("producer_byte_rate", user("somebody"))}
	r.c.sec.invalidate(r.c.clk.Now())
	if p := r.plan(bodies[0]); g.asked != 1 || p.Validated == nil {
		t.Errorf("no mutation quota: asked %d, %+v", g.asked, p.Warnings)
	}
}

func TestMutationThrottlingIsNeverARefusalAndAForbiddenOneBlocks(t *testing.T) {
	r, g, bodies := mutating(t, kafkaclient.NewRefusal(89, nil), nil)
	for _, b := range bodies {
		if p := r.plan(b); len(p.Blockers) != 0 || p.Validated != nil || !notValidatedFor(p, "throttled") {
			t.Errorf("%s: %+v %+v", b.Kind, p.Blockers, p.Warnings)
		}
	}
	g.verdict = kafkaclient.NewRefusal(44, new("policy"))
	for _, b := range bodies {
		if p := r.plan(b); !p.blockedBy("cluster_would_refuse") {
			t.Errorf("%s: %+v", b.Kind, p.Blockers)
		}
	}
}

func TestMutationOneTryPerPreviewAndNoneWithoutTrial(t *testing.T) {
	r, g, bodies := mutating(t, nil, nil)
	for _, b := range bodies {
		before := g.asked
		r.plan(b)
		if g.asked != before+1 {
			t.Errorf("%s: %d tries", b.Kind, g.asked-before)
		}
		b.NoTry = true
		if p := r.plan(b); g.asked != before+1 || p.Validated != nil || p.warns("not_validated") {
			t.Errorf("no_try %s: asked %d", b.Kind, g.asked)
		}
	}
}

// Without SASL and without a certificate (PLAINTEXT), the account is ANONYMOUS: its quota of mutations keeps the try, the
// default user's too, and the quota of another account does not.
func TestMutationAPlaintextConnectionIsTheAnonymousUser(t *testing.T) {
	r, g, bodies := mutating(t, nil, nil, mutQuota(mutationRate, user("ANONYMOUS")))
	r.c.Cfg.SASL, r.c.Cfg.Principal = config.SASL{}, ""
	for _, b := range bodies {
		r.c.sec.invalidate(r.c.clk.Now())
		if p := r.plan(b); g.asked != 0 || !notValidatedFor(p, "mutation_quota") {
			t.Errorf("%s: asked %d, warnings %+v", b.Kind, g.asked, p.Warnings)
		}
	}
	g.quotas = []security.Quota{mutQuota(mutationRate, user("somebody"))}
	r.c.sec.invalidate(r.c.clk.Now())
	if p := r.plan(bodies[0]); g.asked != 1 || p.Validated == nil {
		t.Errorf("another account: asked %d, %+v", g.asked, p.Warnings)
	}
}
