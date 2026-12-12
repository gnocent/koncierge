package clusters

import (
	"context"
	"errors"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// validateWrite asks the cluster, at the preview and at the approval only (b.validate), whether it would take the
// write of a plan (p.try, ValidateOnly), once. A refusal for good is a blocker (cluster_would_refuse, the text of Kafka
// in Detail); what could not be judged is a warning (not_validated), never a refusal and never a green light. Nothing is
// asked of a source that cannot try, of a plan that has no try, of a plan already blocked, or of a preview that says
// no_try (the panel asks one without a click).
func (c *Cluster) validateWrite(ctx context.Context, p *prepared, b actionBody) {
	w, ok := c.src.(source.WriteValidator)
	if !b.validate || !ok || p.try == nil || len(p.plan.Blockers) > 0 {
		return
	}
	// The one budget covers the hold (the quotas may be read) and the try: nothing outlives it.
	ctx, cancel := context.WithTimeout(ctx, validateBudget)
	defer cancel()
	if why := p.hold; why != nil {
		if code := why(ctx); code != "" {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "not_validated", Reason: code})
			return
		}
	}
	err := p.try(ctx, w)
	switch {
	case err == nil:
		p.plan.Validated = &validated{At: c.clk.Now(), What: p.what}
	case isRefusedForGood(err):
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "cluster_would_refuse", Reason: p.what, Detail: originOf(err)})
	default:
		n := note{Code: "not_validated", Detail: err.Error()}
		var r *kafkaclient.Refusal
		if errors.As(err, &r) && r.Code == "THROTTLING_QUOTA_EXCEEDED" {
			n.Reason = "throttled"
		}
		p.plan.Warnings = append(p.plan.Warnings, n)
	}
}

func isRefusedForGood(err error) bool {
	_, ok := source.RefusedForGood(err)
	return ok
}
