package alerts

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A message that no alert keeps the failure of says what was lost when it is given up, and not before: a first
// failure that is tried again is already counted as waiting.
func TestGivenUpApprovalSaysWhatWasLost(t *testing.T) {
	r := newRig(t)
	r.code = 503
	r.e.NotifyApproval(r.ctx, "c", ApprovalInfo{ID: 7, State: ApprovalExecuted, Kind: "topic.delete", Target: "orders", Author: "ann", DecidedBy: "bob"}, "")
	r.e.Deliver(r.ctx)
	entries, err := r.st.AuditsOf(r.ctx, "c/", 20, 0)
	if err != nil || len(entries) != 1 || strings.Contains(string(entries[0].Details), `"lost"`) {
		t.Fatalf("a first failure that is tried again says nothing is lost: %+v %v", entries, err)
	}

	r.code = 400 // the webhook refuses it for good
	r.clk.Advance(5 * time.Minute)
	r.e.Deliver(r.ctx)
	entries, _ = r.st.AuditsOf(r.ctx, "c/", 20, 0)
	var lost map[string]any
	for _, e := range entries {
		var d map[string]any
		json.Unmarshal(e.Details, &d)
		if d["lost"] != nil {
			lost = d
		}
	}
	if lost == nil || lost["lost"] != "approval" || lost["channel"] != "webhook" || lost["reason"] != ReasonStatus ||
		lost["title"] != "Approved by bob and executed: topic.delete orders (requested by ann)" {
		t.Errorf("what was lost: %+v", lost)
	}
}

// An event and an alert that is given up: the event says what was lost, the alert does not (its delivery keeps it).
func TestLostIsAboutMessagesWithoutAlert(t *testing.T) {
	event := Notification{Cluster: "c", Phase: PhaseEvent, Total: 1, Items: []string{"orders"}, EventTypes: []string{"topic.create"}, Since: 1_000, Last: 1_000}
	if kind, title := event.lost(); kind != "event" || strings.HasPrefix(title, "[c]") || title == "" {
		t.Errorf("event: %q %q", kind, title)
	}
	digest := Notification{Cluster: "c", Phase: PhaseDigest, Severity: "warn", Total: 0, Digest: &Digest{Events: []DigestEvent{{N: 2}}}}
	if kind, title := digest.lost(); kind != "event" || strings.HasPrefix(title, "[") || title == "" {
		t.Errorf("digest of events: %q %q", kind, title)
	}
	alert := Notification{Cluster: "c", Phase: "start", Episode: 3, Kind: "topic_offline", Severity: "severe"}
	if kind, _ := alert.lost(); kind != "" {
		t.Errorf("an alert is not a message lost: %q", kind)
	}
	if kind, _ := (Notification{Cluster: "c", Phase: PhaseTrial}).lost(); kind != "" {
		t.Errorf("a trial is not a message lost: %q", kind)
	}
}

// The abandon of an approval message names its request (its number, its state, its action and its object), so that the screen can open it;
// an event names none.
func TestGivenUpApprovalKeepsItsRequest(t *testing.T) {
	r := newRig(t)
	r.code = 400 // the webhook refuses it for good
	r.e.NotifyApproval(r.ctx, "c", ApprovalInfo{ID: 7, State: ApprovalExecuted, Kind: "topic.delete", Target: "orders", Author: "ann", DecidedBy: "bob"}, "")
	r.e.Deliver(r.ctx)
	entries, err := r.st.AuditsOf(r.ctx, "c/", 20, 0)
	if err != nil || len(entries) != 1 {
		t.Fatalf("%+v %v", entries, err)
	}
	var d struct {
		Approval *LostApproval `json:"approval"`
	}
	if err := json.Unmarshal(entries[0].Details, &d); err != nil || d.Approval == nil || *d.Approval != (LostApproval{ID: 7, State: "executed", Kind: "topic.delete", Target: "orders"}) {
		t.Errorf("approval: %s", entries[0].Details)
	}
	if (Notification{Cluster: "c", Phase: PhaseEvent, Total: 1}).lostApproval() != nil {
		t.Error("an event has no request")
	}
	if (Notification{Cluster: "c", Phase: PhaseApproval, Episode: 3, Approval: &ApprovalInfo{ID: 1}}).lostApproval() != nil {
		t.Error("a message that an alert keeps has no request lost")
	}
}
