package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func digestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), t.TempDir(), clock.NewManual(time.UnixMilli(1000)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func put(t *testing.T, st *Store, channel, cluster, id, phase string, held int, next int64) {
	t.Helper()
	p := fmt.Sprintf(`{"cluster":%q,"id":%q,"phase":%q}`, cluster, id, phase)
	if _, err := st.Meta.Exec(`INSERT INTO alert_outbox(channel, payload, next_at, held) VALUES (?,?,?,?)`, channel, p, next, held); err != nil {
		t.Fatal(err)
	}
}

func queued(t *testing.T, st *Store) string {
	t.Helper()
	rows, err := st.Meta.Query(`SELECT json_extract(payload, '$.cluster') || '/' || json_extract(payload, '$.id') || ':' || json_extract(payload, '$.phase') FROM alert_outbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func listOf(lines []Outgoing) string {
	var out []string
	for _, o := range lines {
		out = append(out, string(o.Payload))
	}
	return fmt.Sprint(len(out))
}

// The digest of a channel and a cluster takes the lines kept and what followed them, only those, and enters the
// queue in the same transaction; another cluster, another alert and a line kept for later stay.
func TestTakeCappedTakesTheLinesOfTheClusterOnly(t *testing.T) {
	ctx := context.Background()
	st := digestStore(t)
	put(t, st, "webhook", "c1", "a", "start", 1, 500)     // kept, due
	put(t, st, "webhook", "c1", "a", "comment", 0, 100)   // follows it
	put(t, st, "webhook", "c1", "a", "end", 0, 100)       // follows it
	put(t, st, "webhook", "c1", "z", "start", 0, 100)     // another alert, not kept
	put(t, st, "webhook", "c1", "late", "start", 1, 9000) // kept for a later hour
	put(t, st, "webhook", "c2", "b", "start", 1, 500)     // another cluster
	put(t, st, "mail", "c1", "m", "start", 1, 500)        // another channel
	var seen []Outgoing
	n, err := st.TakeCapped(ctx, "webhook", "c1", 1000, func(l []Outgoing) ([]byte, error) {
		seen = l
		return []byte(`{"cluster":"c1","id":"digest","phase":"digest"}`), nil
	})
	if err != nil || n != 3 || len(seen) != 3 {
		t.Fatalf("took %d %v %v", n, err, listOf(seen))
	}
	if seen[0].Payload == nil || !seen[0].Held || seen[1].Held || seen[2].Held {
		t.Fatalf("held flags: %+v", seen)
	}
	want := "c1/z:start c1/late:start c2/b:start c1/m:start c1/digest:digest"
	if got := queued(t, st); got != want {
		t.Fatalf("queue %q, want %q", got, want)
	}
	// nothing more to take at the same time
	if n, err := st.TakeCapped(ctx, "webhook", "c1", 1000, func([]Outgoing) ([]byte, error) { return []byte("{}"), nil }); err != nil || n != 0 {
		t.Fatalf("second take: %d %v", n, err)
	}
}

// A digest that cannot be built leaves every line where it was.
func TestTakeCappedLeavesTheQueueWhenTheDigestFails(t *testing.T) {
	st := digestStore(t)
	put(t, st, "webhook", "c1", "a", "start", 1, 500)
	put(t, st, "webhook", "c1", "a", "end", 0, 100)
	before := queued(t, st)
	_, err := st.TakeCapped(context.Background(), "webhook", "c1", 1000, func([]Outgoing) ([]byte, error) { return nil, errors.New("no") })
	if err == nil || queued(t, st) != before {
		t.Fatalf("%v: %q", err, queued(t, st))
	}
}
