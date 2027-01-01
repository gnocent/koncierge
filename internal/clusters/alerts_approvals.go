package clusters

import (
	"context"
	"strings"

	"koncierge/internal/alerts"
	"koncierge/internal/store"
)

// tellApproval has the channels of the alerts hear of a request of approval: its asking (state pending), or
// its decision (executed or failed once approved, or refused). At best and never held up: the message only
// goes to the outbox, and a failure is logged by the engine. Withdrawals, expiries and interruptions are not
// told. The message holds the kind of the action, its target and the reasons that people typed, never the
// request, which can hold the content of a message. kept is the result kept for it: one that begins with store.UnknownResult says
// that Kafka did not answer, so the message does not say that it failed.
func (h *handlers) tellApproval(ctx context.Context, a store.Approval, state, decidedBy, decisionReason, kept string) {
	if h.reg.alerts == nil {
		return
	}
	object := ""
	switch {
	case strings.HasPrefix(a.Kind, "topic."), strings.HasPrefix(a.Kind, "message."):
		object = "topic"
	case strings.HasPrefix(a.Kind, "offsets."):
		object = "group"
	}
	gesture := leadersGesture(a.Kind, a.Request) // a placement.leaders that is not the election of the preferred leaders
	h.reg.alerts.NotifyApproval(context.WithoutCancel(ctx), a.Cluster, alerts.ApprovalInfo{ID: a.ID, State: state, Kind: a.Kind, Target: a.Target,
		Author: a.Author, Reason: a.Reason, DecidedBy: decidedBy, DecisionReason: decisionReason,
		Unknown: state == store.ApprovalFailed && strings.HasPrefix(kept, store.UnknownResult), Gesture: gesture}, object)
}
