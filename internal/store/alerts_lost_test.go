package store

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The messages given up come from the audit trail: only a failure that says it lost something, in the period and for
// the clusters asked; the last first, cut at the limit, and counted by channel whatever the cut.
func TestLostMessagesAndCounts(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC))
	st, err := Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, x := range []struct{ target, channel, lost, title string }{
		{"a/approval:1", "webhook", "approval", "first"}, {"a/event:2", "mail", "event", "second"}, {"a/approval:3", "webhook", "", ""},
		{"b/approval:4", "webhook", "approval", "other cluster"}, {"a/approval:5", "webhook", "approval", "third"},
	} {
		clk.Advance(time.Second)
		d := map[string]any{"channel": x.channel, "reason": "status", "tries": 1}
		if x.lost != "" {
			d["lost"], d["title"] = x.lost, x.title
		}
		if err := st.Audit(ctx, "system", "alert.failed", x.target, d); err != nil {
			t.Fatal(err)
		}
	}
	now := clk.Now().UnixMilli()
	list, err := st.LostMessages(ctx, []string{"a"}, 0, now+1, 2)
	if err != nil || len(list) != 2 || list[0].Title != "third" || list[1].Title != "second" || list[1].Kind != "event" || list[1].Channel != "mail" {
		t.Fatalf("list: %+v %v", list, err)
	}
	by, err := st.LostByChannel(ctx, []string{"a"}, 0, now+1)
	if err != nil || len(by) != 2 || by["webhook"].N != 2 || by["webhook"].Title != "third" || by["mail"].N != 1 {
		t.Fatalf("by channel: %+v %v", by, err)
	}
	if list, _ := st.LostMessages(ctx, []string{"a"}, now+1, now+2, 10); len(list) != 0 {
		t.Errorf("outside the period: %+v", list)
	}
	if list, _ := st.LostMessages(ctx, nil, 0, now+1, 10); len(list) != 0 {
		t.Errorf("no cluster: %+v", list)
	}
}
