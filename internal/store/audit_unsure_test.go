package store

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// A gesture that failed or was taken in part with no answer of Kafka may have been done: the two reads of the gestures keep it
// (the chronicle and the matching of the changes), and say so; one refused for good, one begun and unreadable details are left out.
func TestAuditGesturesWithoutAnAnswerAreKept(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir(), clock.NewManual(time.UnixMilli(1_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	put := func(ts int64, action, details string) {
		if _, err := st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`, ts, "alice", action, "prod/orders", details); err != nil {
			t.Fatal(err)
		}
	}
	put(100, "action.topic.delete", `{"state":"done"}`)
	put(110, "action.failed.topic.delete", `{"state":"unknown","secret":"x"}`)
	put(120, "action.failed.topic.delete", `{"state":"failed"}`)
	put(130, "action.partial.placement.leaders", `{"state":"unknown","away":[1]}`)
	put(140, "action.failed.topic.delete", `not json`)
	put(150, "action.failed.topic.delete", ``)
	put(160, "action.started.topic.delete", `{"state":"unknown"}`)

	near, err := st.AuditNearPage(ctx, []string{"prod"}, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(near) != 3 || near[0].Ts != 100 || near[1].Ts != 110 || near[2].Ts != 130 {
		t.Errorf("near: %+v", near)
	}
	got, _, err := st.AuditObjects(ctx, "prod", []string{"orders"}, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Ts != 130 || got[1].Ts != 110 || got[2].Ts != 100 {
		t.Fatalf("objects: %+v", got)
	}
	if string(got[0].Details) != `{"away":true,"unsure":true}` || string(got[1].Details) != `{"unsure":true}` || len(got[2].Details) != 0 {
		t.Errorf("details: %s %s %s", got[0].Details, got[1].Details, got[2].Details)
	}
}
