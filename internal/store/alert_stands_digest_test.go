package store

import (
	"context"
	"testing"
)

// The start of a root kept by the cap stands in the digest that took it, as long as the digest is queued: its
// linked alerts are not released before it is sent; given up, it stands no more.
func TestStartStandsInAQueuedDigest(t *testing.T) {
	ctx := context.Background()
	st := digestStore(t)
	if _, err := st.Meta.Exec(`INSERT INTO alert_episode(id, cluster, alert, kind, severity, opened_ms) VALUES (7, 'c1', 'root', 'k', 'warn', 1)`); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.StartStands(ctx, 7, "webhook"); err != nil || ok {
		t.Fatalf("nothing queued: %v %v", ok, err)
	}
	res, err := st.Meta.Exec(`INSERT INTO alert_outbox(channel, payload, next_at) VALUES ('webhook', '{"cluster":"c1","id":"digest","phase":"digest","digest":{"list":[{"episode":3,"id":"x"},{"episode":7,"id":"root"}]}}', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.StartStands(ctx, 7, "webhook"); err != nil || !ok {
		t.Fatalf("queued digest: %v %v", ok, err)
	}
	if ok, _ := st.StartStands(ctx, 7, "other"); ok {
		t.Fatal("another channel")
	}
	if ok, _ := st.StartStands(ctx, 9, "webhook"); ok {
		t.Fatal("an episode that the digest does not name")
	}
	id, _ := res.LastInsertId()
	if err := st.Sent(ctx, id); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.StartStands(ctx, 7, "webhook"); ok {
		t.Fatal("the digest was given up")
	}
}
