package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// PhaseApproval is the message about a request of approval: its asking, then its decision.
const PhaseApproval = "approval"

// KindApproval is the kind of that message, which is about no alert.
const KindApproval = "approval"

// Approval states a message tells: pending is the request, the others its decision.
const (
	ApprovalAsked    = "pending"
	ApprovalExecuted = "executed"
	ApprovalFailed   = "failed"
	ApprovalRefused  = "refused"
)

// ApprovalInfo is what a message says of a request. It holds what a person typed to ask or decide (the
// reasons), never the request itself, which may hold the content of a message or a secret.
type ApprovalInfo struct {
	ID             int64  `json:"id"`
	State          string `json:"state"`
	Kind           string `json:"kind"` // the action, such as topic.delete
	Target         string `json:"target"`
	Author         string `json:"author"`
	Reason         string `json:"reason,omitempty"`
	DecidedBy      string `json:"decided_by,omitempty"`
	DecisionReason string `json:"decision_reason,omitempty"`
	// Unknown: approved and run, but Kafka did not answer: it may have run.
	Unknown bool `json:"unknown,omitempty"`
	// Gesture is the gesture the clear text names when the kind alone says another one (placement.leadersAway for a removal of
	// leaders, which is a placement.leaders). It is stored with the message and left out of the generic body (see rendered).
	Gesture string `json:"gesture,omitempty"`
}

func (a ApprovalInfo) line() string {
	what := a.Kind
	if a.Target != "" {
		what += " " + a.Target
	}
	switch a.State {
	case ApprovalAsked:
		return fmt.Sprintf("Approval requested by %s: %s", a.Author, what)
	case ApprovalExecuted:
		return fmt.Sprintf("Approved by %s and executed: %s (requested by %s)", a.DecidedBy, what, a.Author)
	case ApprovalFailed:
		if a.Unknown {
			return fmt.Sprintf("Approved by %s, and Kafka did not answer: it may have run, check the cluster: %s (requested by %s)", a.DecidedBy, what, a.Author)
		}
		return fmt.Sprintf("Approved by %s, and it failed: %s (requested by %s)", a.DecidedBy, what, a.Author)
	}
	return fmt.Sprintf("Refused by %s: %s (requested by %s)", a.DecidedBy, what, a.Author)
}

// approvalText is the text of an approval message.
func (n Notification) approvalText() string {
	if n.Approval == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(n.Approval.line())
	if r := n.Approval.Reason; r != "" {
		b.WriteString("\nReason: " + r)
	}
	if r := n.Approval.DecisionReason; r != "" {
		b.WriteString("\nDecision: " + r)
	}
	return b.String()
}

// NotifyApproval queues the message of a request of approval, on the channels of the alerts: the global
// ones, and those of the team that owns the object the request is about, when it is a topic or a group.
// At best: it only fills the outbox (no trace in the journal of the alerts, no audit), and what goes wrong
// is logged, never returned, so that a gesture is never held by it. An interruption, a withdrawal and an
// expiry are not told. object is "topic" or "group" for a team to hear it, empty otherwise.
func (e *Engine) NotifyApproval(ctx context.Context, cluster string, info ApprovalInfo, object string) {
	now := e.clk.Now().UnixMilli()
	n := Notification{Cluster: cluster, ID: fmt.Sprintf("approval:%d", info.ID), Kind: KindApproval, Severity: "info", Subject: info.Kind + " " + info.Target,
		Phase: PhaseApproval, Since: now, At: now, Approval: &info, Lang: e.lang, gate: "severe"} // no least severity applies: it is not a severity
	if info.State == ApprovalFailed {
		n.Severity = "warn"
	}
	var heard []string
	if ts := e.teamsNow(); ts.teams != nil {
		switch object {
		case "topic":
			heard = []string{ts.teams.Topic(info.Target)}
		case "group":
			heard = []string{ts.teams.Group(info.Target)}
		}
	}
	n.Link = e.linkOf(n)
	payload, err := json.Marshal(n)
	if err != nil {
		e.log.Error("alerts: approval", "err", err)
		return
	}
	if err := e.st.Enqueue(ctx, e.channelsFor(n, heard), payload, now); err != nil {
		e.log.Error("alerts: approval", "cluster", cluster, "approval", info.ID, "err", err)
	}
}

// approvalLink is the page of a request: the list at its asking, the list of its state after its decision.
func approvalLink(base, cluster string, info *ApprovalInfo) string {
	page := base + "/c/" + url.PathEscape(cluster) + "/approvals"
	if info != nil && info.State != ApprovalAsked {
		page += "?state=" + url.QueryEscape(info.State)
	}
	return page
}
