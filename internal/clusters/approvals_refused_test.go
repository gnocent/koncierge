package clusters

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// A request whose gesture Kafka refused wholly fails, keeps the same groups as the execution answers (JSON, the text intact) and
// answers without an error: no 502.
func TestAnApprovedGestureThatKafkaRefusedKeepsTheGroups(t *testing.T) {
	out := &cancelOutcome{Status: "partial", Refused: []cancelRefusal{{Code: "INVALID_REPLICA_ASSIGNMENT", Text: "a; b: c", N: 1, Objects: []string{"t/0"}}}}
	res, state, kept, err := approvalEnd(nil, &allRefused{Gesture: "cancel", Refused: out.Refused, Result: out})
	if err != nil || res != out || state != store.ApprovalFailed {
		t.Fatalf("%v %v %s", res, err, state)
	}
	var back cancelOutcome
	if json.Unmarshal([]byte(kept), &back) != nil || len(back.Refused) != 1 || back.Refused[0].Text != "a; b: c" {
		t.Errorf("%s", kept)
	}
	// A plain failure keeps its text and an error; a result that went through, its JSON.
	if _, state, kept, err := approvalEnd(nil, errors.New("boom")); err == nil || state != store.ApprovalFailed || kept != "boom" {
		t.Errorf("%v %s %s", err, state, kept)
	}
	if _, state, _, err := approvalEnd(&cancelOutcome{Status: "done", Refused: []cancelRefusal{}}, nil); err != nil || state != store.ApprovalExecuted {
		t.Errorf("%v %s", err, state)
	}
}

// Many groups of refusals (long texts of the broker) overrun 2 KiB: the request still keeps them as JSON, for a cancel and for the
// removal of throttles, not the English line of the error.
func TestAnApprovedGestureWithManyRefusalGroupsKeepsThemAsJSON(t *testing.T) {
	var groups []cancelRefusal
	for i := range 30 {
		groups = append(groups, cancelRefusal{Code: fmt.Sprintf("CODE_%02d", i), Text: strings.Repeat("x", 100), N: 1, Objects: []string{"t/0"}})
	}
	for name, out := range map[string]any{"cancel": &cancelOutcome{Status: "partial", Refused: groups}, "unthrottle": &unthrottleOutcome{Status: "partial", Refused: groups}} {
		_, state, kept, _ := approvalEnd(nil, &allRefused{Gesture: name, Refused: groups, Result: out})
		var back struct {
			Refused []cancelRefusal `json:"refused"`
		}
		if state != store.ApprovalFailed || json.Unmarshal([]byte(kept), &back) != nil || len(back.Refused) != 30 {
			t.Errorf("%s: %d bytes kept: %.80s", name, len(kept), kept)
		}
	}
}
