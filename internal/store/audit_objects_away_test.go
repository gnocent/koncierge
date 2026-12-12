package store

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The chronicle reads no details, but a removal of leaders says that it names brokers: nothing else of the entry leaves the store.
func TestAuditObjectsSaysOnlyThatBrokersWereNamed(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir(), clock.NewManual(time.UnixMilli(1_000_000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	put := func(ts int64, details string) {
		if _, err := st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?,?,?,?,?)`, ts, "alice", "action.placement.leaders", "prod/prod", details); err != nil {
			t.Fatal(err)
		}
	}
	put(100, `{"away":[1,2],"secret":"x"}`)
	put(110, `{"away":[]}`)
	put(120, `not json`)
	put(130, ``)
	got, _, err := st.AuditObjects(ctx, "prod", []string{"prod"}, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("entries = %d, want 4", len(got))
	}
	for _, e := range got {
		named := e.Ts == 100
		if (len(e.Details) > 0) != named {
			t.Errorf("ts %d: details %q, named %v", e.Ts, e.Details, named)
		}
		if named && string(e.Details) != `{"away":true}` {
			t.Errorf("details = %s", e.Details)
		}
	}
}
