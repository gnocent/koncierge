package clusters

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/moves"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// validateBudget bounds what the cluster is asked, without writing, at a preview: an operator waits behind it.
var validateBudget = 5 * time.Second

// validated says what the cluster accepted of a plan without writing it, and what Kafka does not validate.
type validated struct {
	At time.Time `json:"at"`
	// Throttle counts what the brokers accepted of the first lot's throttle (ValidateOnly).
	Throttle *validatedThrottle `json:"throttle,omitempty"`
	// Alter says that the account may Alter the cluster, which a reassignment asks.
	Alter bool `json:"alter,omitempty"`
	// What names the write that the cluster accepted without making it: "config", "quota", "create" or "partitions".
	What string `json:"what,omitempty"`
	// Not names what Kafka does not validate: the move itself.
	Not []string `json:"not,omitempty"`
	// Unjudged names what the cluster could not judge ("alter", "throttle"): then nothing is a green light.
	Unjudged []string `json:"unjudged,omitempty"`
}

type validatedThrottle struct {
	Brokers int `json:"brokers"`
	Topics  int `json:"topics"`
}

// validateMoves asks the cluster, at the preview and at the approval only (b.validate), whether it would take what the
// plan starts with: the throttle of the first lot and the right to reassign. A refusal for good is a blocker
// (cluster_would_refuse); what could not be judged is a warning (not_validated) and is named in Unjudged, never a green light.
// A source that cannot validate, or a plan already blocked, is not asked.
func (c *Cluster) validateMoves(ctx context.Context, p *prepared, b actionBody, items []store.MoveItem, rate int64) {
	v, ok := c.src.(source.Validator)
	if !b.validate || !ok || len(items) == 0 || len(p.plan.Blockers) > 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, validateBudget)
	defer cancel()
	topics, brokers := moves.FirstThrottle(items, 0)
	out := &validated{At: c.clk.Now(), Not: []string{"move"}}
	var unjudged []error

	allowed, err := v.AlterAllowed(ctx)
	switch {
	case err != nil:
		unjudged = append(unjudged, err)
		out.Unjudged = append(out.Unjudged, "alter")
	case !allowed:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "cluster_would_refuse", Reason: "alter"})
	default:
		out.Alter = true
	}

	if len(topics) > 0 || len(brokers) > 0 {
		val, err := v.ThrottleValidate(ctx, topics, brokers, rate)
		if err != nil {
			unjudged = append(unjudged, err)
			out.Unjudged = append(out.Unjudged, "throttle")
		}
		if val != nil && val.Refused() {
			p.plan.Blockers = append(p.plan.Blockers, refusalNotes(val)...)
		} else if err == nil && val != nil {
			out.Throttle = &validatedThrottle{Brokers: len(brokers), Topics: len(topics)}
		}
	}

	if len(unjudged) > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "not_validated", Detail: errors.Join(unjudged...).Error()})
	}
	if len(p.plan.Blockers) == 0 && (out.Alter || out.Throttle != nil) {
		p.plan.Validated = out
	}
}

// refusalNotes makes the blockers of what the cluster refuses: one for the topics, one for the brokers, with the
// text of the first refusal as Kafka wrote it.
func refusalNotes(v *source.Validation) []note {
	var out []note
	if len(v.Topics) > 0 {
		names := slices.Sorted(maps.Keys(v.Topics))
		out = append(out, note{Code: "cluster_would_refuse", Reason: "throttle_topics", Detail: originOf(v.Topics[names[0]]), Names: namesOf(names)})
	}
	if len(v.Brokers) > 0 {
		ids := slices.Sorted(maps.Keys(v.Brokers))
		names := make([]string, len(ids))
		for i, id := range ids {
			names[i] = strconv.Itoa(int(id))
		}
		out = append(out, note{Code: "cluster_would_refuse", Reason: "throttle_brokers", Detail: originOf(v.Brokers[ids[0]]), Names: namesOf(names)})
	}
	return out
}

// originOf gives the refusal of Kafka as it said it: CODE: text.
func originOf(err error) string {
	var r *kafkaclient.Refusal
	if errors.As(err, &r) && r.Code != "" {
		if r.Text != "" {
			return r.Code + ": " + r.Text
		}
		return r.Code
	}
	return strings.TrimSpace(err.Error())
}
