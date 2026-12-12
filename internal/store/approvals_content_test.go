package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The content of a request to produce messages goes with the wait, by every way out of it, the expiry
// included: a request past its date reads as expired with no content before the sweep writes it (the
// lazy expiry of the reads), and once the sweep has run the content is no longer on the disk, the log of
// the writes included.
func TestApprovalContentIsErasedAtExpiryLazilyAndBySweep(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(t0)
	st, err := Open(ctx, dir, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const content = "s3cr3t-content-of-a-message-that-waits-for-its-approval-and-then-for-nothing"
	add := func() Approval {
		a, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: "message.produce", Target: "orders", Author: "alice",
			Request: []byte(`{"kind":"message.produce","topic":"orders","messages":[{"key":"k","value":"` + content + `"}]}`)})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	waiting, expired := add(), add()
	if !strings.Contains(rawMeta(t, dir), content) {
		t.Fatal("the content is not on the disk while the request waits: the test sees nothing")
	}
	if got, _ := st.Approval(ctx, "prod", waiting.ID); !strings.Contains(string(got.Request), content) {
		t.Fatalf("a request that waits lost its content: %s", got.Request)
	}
	clk.Advance(ApprovalTTL + time.Second)
	// Before the sweep: expired for whoever reads it, and its content is not given.
	for _, a := range []Approval{mustApproval(t, st, expired.ID)} {
		if a.State != ApprovalExpired || strings.Contains(string(a.Request), content) {
			t.Errorf("lazily expired: %s %s", a.State, a.Request)
		}
	}
	list, _ := st.Approvals(ctx, "prod", "", 0, 0)
	for _, a := range list {
		if strings.Contains(string(a.Request), content) {
			t.Errorf("the list gives the content of a request that expired: %s", a.Request)
		}
	}
	// The sweep erases it for good, the log included.
	if swept, err := st.ExpireApprovals(ctx, "prod"); err != nil || len(swept) != 2 {
		t.Fatalf("sweep: %+v %v", swept, err)
	}
	for _, id := range []int64{waiting.ID, expired.ID} {
		if got := mustApproval(t, st, id); string(got.Request) != "{}" {
			t.Errorf("after the sweep: %s", got.Request)
		}
	}
	if strings.Contains(rawMeta(t, dir), content) {
		t.Error("the content is still on the disk after the sweep")
	}
}

func mustApproval(t *testing.T, st *Store, id int64) Approval {
	t.Helper()
	a, err := st.Approval(context.Background(), "prod", id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// The sweep visits the clusters that have a request waiting or running, whatever the configuration lists.
func TestApprovalClustersAreThoseWithARequestToSweep(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	add := func(cluster string) Approval {
		a, err := st.AddApproval(ctx, Approval{Cluster: cluster, Kind: "message.produce", Target: "t", Author: "alice", Request: []byte(`{"value":"v"}`)})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	add("b")
	done := add("a")
	add("b")
	if _, err := st.DecideApproval(ctx, done.ID, ApprovalRefused, "carol", "no", ""); err != nil {
		t.Fatal(err)
	}
	got, err := st.ApprovalClusters(ctx)
	if err != nil || len(got) != 1 || got[0] != "b" {
		t.Errorf("clusters: %v %v", got, err)
	}
}
