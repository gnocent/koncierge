package alerts

import (
	"encoding/json"
	"testing"
)

// An approval whose result is unknown keeps it in what the audit keeps of the message given up; a known one says nothing of it.
func TestGivenUpApprovalKeepsAnUnknownResult(t *testing.T) {
	for _, unknown := range []bool{true, false} {
		r := newRig(t)
		r.code = 400
		r.e.NotifyApproval(r.ctx, "c", ApprovalInfo{ID: 7, State: ApprovalFailed, Kind: "topic.delete", Target: "orders", Author: "ann", DecidedBy: "bob", Unknown: unknown}, "")
		r.e.Deliver(r.ctx)
		entries, err := r.st.AuditsOf(r.ctx, "c/", 20, 0)
		if err != nil || len(entries) != 1 {
			t.Fatalf("%+v %v", entries, err)
		}
		var d struct {
			Approval map[string]any `json:"approval"`
		}
		if err := json.Unmarshal(entries[0].Details, &d); err != nil || d.Approval == nil {
			t.Fatalf("%s %v", entries[0].Details, err)
		}
		if _, has := d.Approval["unknown"]; has != unknown {
			t.Errorf("unknown %v: %s", unknown, entries[0].Details)
		}
	}
}
