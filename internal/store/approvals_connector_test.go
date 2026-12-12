package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The settings of a connector that a request holds, secrets in the clear, are on the disk while it
// waits and nowhere once it left "pending", the log of the writes included, by whichever way it leaves.
func TestApprovalSettingsOfAConnectorLeaveTheDisk(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"connector.create", "connector.config"} {
		for _, way := range []string{"withdraw", "reserve", "expire"} {
			t.Run(kind+" "+way, func(t *testing.T) {
				dir := t.TempDir()
				clk := clock.NewManual(t0)
				st, err := Open(ctx, dir, clk)
				if err != nil {
					t.Fatal(err)
				}
				defer st.Close()
				const secret = "c0nn3ct0r-s3cr3t-typed-in-a-form-and-kept-only-while-the-request-waits"
				neighbour := func() {
					if _, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: "topic.delete", Target: "orders", Request: []byte(`{"kind":"topic.delete","topic":"orders"}`), Author: "bruno"}); err != nil {
						t.Fatal(err)
					}
				}
				for range 3 {
					neighbour()
				}
				a, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: kind, Target: "main/sink", Author: "alice",
					Request: []byte(`{"kind":"` + kind + `","connect":"main","connector":"sink","settings":{"connection.password":"` + secret + `"}}`)})
				if err != nil {
					t.Fatal(err)
				}
				for range 3 {
					neighbour()
				}
				if !strings.Contains(rawMeta(t, dir), secret) {
					t.Fatal("the secret is not on the disk while the request waits: the test sees nothing")
				}
				switch way {
				case "withdraw":
					st.DecideApproval(ctx, a.ID, ApprovalWithdrawn, "alice", "", "")
				case "reserve":
					st.ReserveApproval(ctx, a.ID, "bruno")
					st.FinishApproval(ctx, a.ID, ApprovalExecuted, "bruno", "")
				case "expire":
					clk.Advance(ApprovalTTL + time.Second)
					st.ExpireApprovals(ctx, "prod")
				}
				if strings.Contains(rawMeta(t, dir), secret) {
					t.Error("the secret is still on the disk")
				}
			})
		}
	}
}
