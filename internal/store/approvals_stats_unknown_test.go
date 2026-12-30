package store

import (
	"context"
	"testing"
)

// A request interrupted or with no answer from Kafka is decided, but it is not counted as a failure: it is to check.
func TestApprovalStatsLeaveOutTheInterruptedAndTheUnknown(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for _, res := range []string{"boom", InterruptedResult, UnknownResult + "no answer", "{}"} {
		a, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: "topic.delete", Target: "orders", Request: []byte(`{}`), Author: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := st.ReserveApproval(ctx, a.ID, "bruno"); err != nil || !ok {
			t.Fatal(ok, err)
		}
		state := ApprovalFailed
		if res == "{}" {
			state = ApprovalExecuted
		}
		if ok, err := st.FinishApproval(ctx, a.ID, state, "bruno", res); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	decided, failed, _, err := st.ApprovalStats(ctx, "prod", 0)
	if err != nil || decided != 4 || failed != 1 {
		t.Errorf("decided %d failed %d: %v", decided, failed, err)
	}
}
