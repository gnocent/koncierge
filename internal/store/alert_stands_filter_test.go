package store

import (
	"context"
	"testing"
)

// A queued digest makes a start stand only for its own channel, its own cluster, and only as a digest: the same
// episode named in the list of another cluster's digest, or in a line that is not the digest, does not count.
func TestStartStandsFiltersTheQueuedDigest(t *testing.T) {
	ctx := context.Background()
	st := digestStore(t)
	if _, err := st.Meta.Exec(`INSERT INTO alert_episode(id, cluster, alert, kind, severity, opened_ms) VALUES (7, 'c1', 'root', 'k', 'warn', 1)`); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{
		`{"cluster":"c2","id":"digest","phase":"digest","digest":{"list":[{"episode":7,"id":"root"}]}}`,
		`{"cluster":"c1","id":"other","phase":"digest","digest":{"list":[{"episode":7,"id":"root"}]}}`,
	} {
		if _, err := st.Meta.Exec(`INSERT INTO alert_outbox(channel, payload, next_at) VALUES ('webhook', ?, 1)`, payload); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := st.StartStands(ctx, 7, "webhook"); err != nil || ok {
		t.Fatalf("a digest of another cluster or another id: %v %v", ok, err)
	}
}
