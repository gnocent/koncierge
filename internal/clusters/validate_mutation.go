package clusters

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"koncierge/internal/security"
	"koncierge/internal/source"
)

// mutationRate is the quota of KIP-599: a creation of topics or of partitions, even a try (ValidateOnly), spends it.
const mutationRate = "controller_mutation_rate"

// mutationHold is the condition of the creation and of the addition of partitions to be tried: no try is made, and the
// plan says why (a code of not_validated), when a quota of mutations could apply to Koncierge (the entities of its
// user and of its client id, see quotaChain) or when the quotas cannot be read. "" lets the try be made.
// An identity that cannot be told (a certificate without principal key, a SASL without a name) leaves every entity that
// carries the quota in doubt. Without SASL and without a certificate (PLAINTEXT) the account is ANONYMOUS, the principal
// that Kafka gives to a connection that did not authenticate. The quotas are those of the cache of the security, up to
// securityTTL (30 seconds) old: the hold is not made on a reading of the instant.
func (c *Cluster) mutationHold(ctx context.Context) string {
	quotas := c.readQuotas(ctx)
	if quotas.err != nil {
		return "quotas_unread" // refused, in error, under way or out of date: none of it can be trusted
	}
	unknown := c.principal() == "" && (c.Cfg.ByCertificate() || c.Cfg.SASL.Mechanism != "")
	user, client := strings.TrimPrefix(c.principal(), "User:"), cmp.Or(c.Cfg.ClientID, "koncierge")
	if !unknown {
		user = cmp.Or(user, "ANONYMOUS")
	}
	chain := quotaChain(user, client)
	for _, q := range quotas.val {
		if _, ok := q.Values[mutationRate]; !ok {
			continue
		}
		e := slices.Clone(q.Entity)
		slices.SortFunc(e, security.CompareEntities)
		if unknown || slices.ContainsFunc(chain, func(c []security.QuotaEntity) bool { return slices.Equal(c, e) }) {
			return "mutation_quota"
		}
	}
	return ""
}

// tryMutation gives the plan of a creation or of an addition of partitions its try, made under mutationHold.
func (c *Cluster) tryMutation(p *prepared, what string, try func(context.Context, source.WriteValidator) error) {
	p.what, p.try, p.hold = what, try, c.mutationHold
}
