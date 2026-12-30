package clusters

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// A request whose gesture Kafka did not answer keeps "unknown: " in front of its result; one refused or failed outright does not.
func TestApprovalEndMarksWhatKafkaDidNotAnswer(t *testing.T) {
	_, state, kept, err := approvalEnd(nil, &uncertainWrite{context.DeadlineExceeded})
	if err == nil || state != store.ApprovalFailed || !strings.HasPrefix(kept, store.UnknownResult) {
		t.Errorf("lost: %v %s %q", err, state, kept)
	}
	if _, _, kept, _ := approvalEnd(nil, context.DeadlineExceeded); strings.HasPrefix(kept, store.UnknownResult) {
		t.Errorf("a bare error is no unknown write: %q", kept)
	}
	out := &electOutcome{Status: "unknown", Unknown: 2, Refused: []cancelRefusal{}, Error: "cut"}
	if _, state, kept, _ := approvalEnd(out, nil); state != store.ApprovalFailed || !strings.HasPrefix(kept, store.UnknownResult) {
		t.Errorf("partial unknown: %s %q", state, kept)
	}
	part := &electOutcome{Status: "partial", Failed: 1, Elected: 1, Refused: []cancelRefusal{}}
	if _, state, kept, _ := approvalEnd(part, nil); state != store.ApprovalFailed || strings.HasPrefix(kept, store.UnknownResult) {
		t.Errorf("partial refused: %s %q", state, kept)
	}
}

// An even-out whose job started stays executed, whatever the election said: what was asked is running.
func TestApprovalEndKeepsAnEvenOutThatStarted(t *testing.T) {
	out := &electOutcome{Status: "unknown", Unknown: 2, Refused: []cancelRefusal{}, Job: 7}
	res, state, kept, err := approvalEnd(out, nil)
	if err != nil || res != out || state != store.ApprovalExecuted || !strings.Contains(kept, `"job":7`) {
		t.Errorf("%v %s %q", err, state, kept)
	}
}
