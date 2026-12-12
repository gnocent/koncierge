package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestApprovalsAreDecidedOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	add := func(kind, author string) Approval {
		t.Helper()
		a, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: kind, Target: "orders", Request: []byte(`{"kind":"` + kind + `","value":"s3cret"}`), Author: author})
		if err != nil || a.ID == 0 || a.State != ApprovalPending || a.Expires != a.Created+(24*time.Hour).Milliseconds() {
			t.Fatalf("added: %+v %v", a, err)
		}
		return a
	}
	del, produce := add("topic.delete", "alice"), add("message.produce", "alice")
	add("topic.delete", "bruno")

	if _, err := st.Approval(ctx, "other", del.ID); err != ErrNotFound {
		t.Errorf("a request of another cluster: %v", err)
	}
	if n, _ := st.PendingApprovals(ctx, "prod", "alice"); n != 1 {
		t.Errorf("alice can decide %d, want the one of bruno", n)
	}

	// One decision, the second one finds nothing to take.
	if ok, err := st.DecideApproval(ctx, del.ID, ApprovalWithdrawn, "alice", "", ""); !ok || err != nil {
		t.Fatalf("withdraw: %v %v", ok, err)
	}
	if ok, _ := st.DecideApproval(ctx, del.ID, ApprovalExecuted, "bruno", "", ""); ok {
		t.Error("a withdrawn request was decided again")
	}
	got, _ := st.Approval(ctx, "prod", del.ID)
	if got.State != ApprovalWithdrawn || got.DecidedBy != "alice" || got.Decided != t0.UnixMilli() || !strings.Contains(string(got.Request), "s3cret") {
		t.Errorf("withdrawn: %+v", got)
	}
	// What a content request carried goes with the wait.
	if ok, _ := st.DecideApproval(ctx, produce.ID, ApprovalRefused, "bruno", "no", ""); !ok {
		t.Fatal("refuse")
	}
	if got, _ := st.Approval(ctx, "prod", produce.ID); string(got.Request) != "{}" || got.DecisionReason != "no" {
		t.Errorf("refused: %s %q", got.Request, got.DecisionReason)
	}

	// Past its date a request reads as expired and is not taken.
	clk.Advance(ApprovalTTL + time.Second)
	if ok, _ := st.DecideApproval(ctx, 3, ApprovalExecuted, "alice", "", ""); ok {
		t.Error("an expired request was decided")
	}
	if got, _ := st.Approval(ctx, "prod", 3); got.State != ApprovalExpired {
		t.Errorf("state %s", got.State)
	}
	if n, _ := st.PendingApprovals(ctx, "prod", "alice"); n != 0 {
		t.Errorf("expired and pending: %d", n)
	}
	for state, want := range map[string]int{"": 3, ApprovalPending: 0, ApprovalExpired: 1, ApprovalWithdrawn: 1, ApprovalExecuted: 0} {
		if list, err := st.Approvals(ctx, "prod", state, 0, 0); err != nil || len(list) != want {
			t.Errorf("state %q: %d requests, want %d (%v)", state, len(list), want, err)
		}
	}
	counts, _ := st.ApprovalCounts(ctx, "prod")
	if counts[ApprovalExpired] != 1 || counts[ApprovalWithdrawn] != 1 || counts[ApprovalRefused] != 1 || counts[ApprovalPending] != 0 {
		t.Errorf("counts: %v", counts)
	}
	// The latest first, and paged by number.
	page, _ := st.Approvals(ctx, "prod", "", 2, 0)
	if len(page) != 2 || page[0].ID != 3 || page[1].ID != 2 {
		t.Fatalf("page: %+v", page)
	}
	if next, _ := st.Approvals(ctx, "prod", "", 2, page[1].ID); len(next) != 1 || next[0].ID != 1 {
		t.Errorf("next page: %+v", next)
	}
}

// The secret of a request goes with the wait, whichever way the request leaves it.
func TestApprovalSecretIsErasedOnEveryExit(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	add := func() Approval {
		a, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: "scram.upsert", Target: "svc", Request: []byte(`{}`), Author: "alice", Secret: `{"salted_password":"c2VjcmV0"}`})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := st.ApprovalSecret(ctx, "prod", a.ID); got == "" {
			t.Fatal("nothing held")
		}
		return a
	}
	held := func(a Approval) string { s, _ := st.ApprovalSecret(ctx, "prod", a.ID); return s }
	withdrawn, executed, failed, expired := add(), add(), add(), add()
	st.DecideApproval(ctx, withdrawn.ID, ApprovalWithdrawn, "alice", "", "")
	// An approval leaves "pending" when it is reserved, which is where the secret goes.
	for _, a := range []Approval{executed, failed} {
		if ok, err := st.ReserveApproval(ctx, a.ID, "bruno"); !ok || err != nil {
			t.Fatalf("reserve: %v %v", ok, err)
		}
		if got := held(a); got != "" {
			t.Errorf("running: still held %q", got)
		}
	}
	st.FinishApproval(ctx, executed.ID, ApprovalExecuted, "bruno", "")
	st.FinishApproval(ctx, failed.ID, ApprovalFailed, "bruno", "refused")
	clk.Advance(ApprovalTTL + time.Second)
	if list, err := st.ExpireApprovals(ctx, "prod"); err != nil || len(list) != 1 || list[0].ID != expired.ID {
		t.Fatalf("expired: %+v %v", list, err)
	}
	for name, a := range map[string]Approval{"withdrawn": withdrawn, "executed": executed, "failed": failed, "expired": expired} {
		if got := held(a); got != "" {
			t.Errorf("%s: still held %q", name, got)
		}
	}
	// Never in what the API lists.
	if list, _ := st.Approvals(ctx, "prod", "", 0, 0); len(list) != 4 || list[0].Secret != "" {
		t.Errorf("list: %+v", list)
	}
}

// A run is entered once, through the reservation, and left through its outcome.
func TestApprovalIsReservedBeforeItRuns(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	add := func() Approval {
		a, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: "topic.delete", Target: "orders", Request: []byte(`{}`), Author: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	req := add()
	if ok, err := st.FinishApproval(ctx, req.ID, ApprovalExecuted, "bruno", ""); ok || err != nil {
		t.Errorf("an outcome was written for a request that did not run: %v %v", ok, err)
	}
	if ok, err := st.ReserveApproval(ctx, req.ID, "bruno"); !ok || err != nil {
		t.Fatalf("reserve: %v %v", ok, err)
	}
	// Reserved once: no second approval, no decision, no expiry takes it.
	if ok, _ := st.ReserveApproval(ctx, req.ID, "carol"); ok {
		t.Error("a request was reserved twice")
	}
	if ok, _ := st.DecideApproval(ctx, req.ID, ApprovalWithdrawn, "alice", "", ""); ok {
		t.Error("a running request was withdrawn")
	}
	clk.Advance(ApprovalTTL + time.Second)
	if list, _ := st.ExpireApprovals(ctx, "prod"); len(list) != 0 {
		t.Errorf("a running request expired: %+v", list)
	}
	got, _ := st.Approval(ctx, "prod", req.ID)
	if got.State != ApprovalRunning || got.DecidedBy != "bruno" || got.Decided != 0 {
		t.Errorf("running: %+v", got)
	}
	if n, _ := st.PendingApprovals(ctx, "prod", "carol"); n != 0 {
		t.Errorf("a running request counts as waiting: %d", n)
	}
	if list, _ := st.Approvals(ctx, "prod", ApprovalRunning, 0, 0); len(list) != 1 {
		t.Errorf("running list: %+v", list)
	}
	if ok, err := st.FinishApproval(ctx, req.ID, ApprovalExecuted, "bruno", "done"); !ok || err != nil {
		t.Fatalf("finish: %v %v", ok, err)
	}
	if ok, _ := st.FinishApproval(ctx, req.ID, ApprovalFailed, "bruno", "again"); ok {
		t.Error("an outcome was written twice")
	}
	if got, _ := st.Approval(ctx, "prod", req.ID); got.State != ApprovalExecuted || got.Result != "done" || got.Decided == 0 {
		t.Errorf("executed: %+v", got)
	}

	// An expired request is not reserved.
	late := add()
	clk.Advance(ApprovalTTL + time.Second)
	if ok, _ := st.ReserveApproval(ctx, late.ID, "bruno"); ok {
		t.Error("an expired request was reserved")
	}
}

// What a stop left running fails, once, and says so.
func TestApprovalLeftRunningFails(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	add := func(cluster string) Approval {
		a, err := st.AddApproval(ctx, Approval{Cluster: cluster, Kind: "topic.delete", Target: "orders", Request: []byte(`{}`), Author: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	running, waiting, other := add("prod"), add("prod"), add("test")
	st.ReserveApproval(ctx, running.ID, "bruno")
	st.ReserveApproval(ctx, other.ID, "bruno")
	list, err := st.FailInterrupted(ctx, "prod")
	if err != nil || len(list) != 1 || list[0].ID != running.ID || list[0].DecidedBy != "bruno" || list[0].Author != "alice" {
		t.Fatalf("interrupted: %+v %v", list, err)
	}
	got, _ := st.Approval(ctx, "prod", running.ID)
	if got.State != ApprovalFailed || got.Result != InterruptedResult || got.Decided == 0 {
		t.Errorf("failed: %+v", got)
	}
	if got, _ := st.Approval(ctx, "prod", waiting.ID); got.State != ApprovalPending {
		t.Errorf("a waiting request was touched: %+v", got)
	}
	if got, _ := st.Approval(ctx, "test", other.ID); got.State != ApprovalRunning {
		t.Errorf("the request of another cluster was touched: %+v", got)
	}
	if list, _ := st.FailInterrupted(ctx, "prod"); len(list) != 0 {
		t.Errorf("failed twice: %+v", list)
	}
}

// What the file of the meta database holds, the log of its writes included, as read from the disk:
// nothing here checkpoints, the way production does not.
func rawMeta(t *testing.T, dir string) string {
	t.Helper()
	var all []byte
	for _, name := range []string{"meta.db", "meta.db-wal"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		all = append(all, b...)
	}
	return string(all)
}

// The secret of a request is on the disk while it waits and nowhere once it left "pending",
// the log of the writes included, by whichever way it leaves.
func TestApprovalSecretLeavesTheDisk(t *testing.T) {
	ctx := context.Background()
	for _, way := range []string{"withdraw", "reserve", "expire"} {
		t.Run(way, func(t *testing.T) {
			dir := t.TempDir()
			clk := clock.NewManual(t0)
			st, err := Open(ctx, dir, clk)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			// As long as a salted password of SCRAM-SHA-512 and its salt, in the form that is kept.
			const secret = "c2VjcmV0LXNhbHRlZC1wYXNzd29yZC1vZi1hbi1hY2NvdW50LXNjcmFtLXNoYS01MTItc2VjcmV0LXNhbHRlZC1wYXNz"
			// Other requests around it, as a live base has: the page of the secret is shared.
			neighbour := func() {
				if _, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: "topic.delete", Target: "orders", Request: []byte(`{"kind":"topic.delete","topic":"orders"}`), Author: "bruno"}); err != nil {
					t.Fatal(err)
				}
			}
			for range 3 {
				neighbour()
			}
			a, err := st.AddApproval(ctx, Approval{Cluster: "prod", Kind: "scram.upsert", Target: "svc", Request: []byte(`{"kind":"scram.upsert"}`), Author: "alice", Secret: `{"salted_password":"` + secret + `","salt":"c2FsdC1vZi10aGUtYWNjb3VudC0zMi1ieXRlcy1sb25n","iterations":4096,"mechanism":"SCRAM-SHA-512"}`})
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
