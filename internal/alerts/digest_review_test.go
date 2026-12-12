package alerts

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/store"
)

func digestLine(t *testing.T, n Notification) store.Outgoing {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return store.Outgoing{Channel: "webhook", Payload: b}
}

// The digest names the objects, tells the hour and the cap in its title, links to the cluster and sums the alerts of
// the kinds it does not name.
func TestDigestNamesObjectsHourCapAndLink(t *testing.T) {
	r := newRig(t)
	r.capRig(20)
	at := time.Date(2026, 11, 1, 12, 20, 0, 0, time.UTC).UnixMilli()
	var lines []store.Outgoing
	for i, k := range []string{"k1", "k1", "k2", "k3", "k4", "k4"} {
		lines = append(lines, digestLine(t, Notification{Cluster: "c1", ID: k + string(rune('a'+i)), Kind: k, Severity: "warn", Phase: PhaseStart,
			At: at, Items: []string{"orders-s3-sink", "b", "c", "d"}}))
	}
	n := r.e.buildDigest(context.Background(), "webhook", "c1", lines, at+3600_000)
	h := n.Headline()
	for _, want := range []string{"12:00 UTC", "cap 20 per hour"} {
		if !strings.Contains(h, want) {
			t.Fatalf("title %q lacks %q", h, want)
		}
	}
	body := n.digestBody()
	for _, want := range []string{"(orders-s3-sink, b, c)", "and 1 more kinds (1 alert)"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body %q lacks %q", body, want)
		}
	}
	if strings.Contains(body, ", d)") {
		t.Fatalf("the objects are not bounded: %q", body)
	}
	ev := r.e.buildDigest(context.Background(), "webhook", "c1", []store.Outgoing{digestLine(t, Notification{Cluster: "c1", Phase: PhaseEvent, Subject: "r1", Total: 4, At: at, Severity: "warn"})}, at)
	if h := ev.Headline(); !strings.Contains(h, "4 events kept") {
		t.Fatalf("events only: %q", h)
	}
}

// The hour of a digest is the one in which the cap kept the lines (their next_at minus an hour), not the hour of the
// creation of the oldest message, which may be the hour before.
func TestDigestHourIsTheHourOfTheRetention(t *testing.T) {
	r := newRig(t)
	r.capRig(1)
	at := time.Date(2026, 11, 1, 11, 50, 0, 0, time.UTC).UnixMilli()
	next := time.Date(2026, 11, 1, 13, 0, 0, 0, time.UTC).UnixMilli()
	l := digestLine(t, Notification{Cluster: "c1", ID: "a", Kind: "k", Severity: "warn", Phase: PhaseStart, At: at})
	l.Held, l.NextAt = true, next
	n := r.e.buildDigest(context.Background(), "webhook", "c1", []store.Outgoing{l}, next)
	if want := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC).UnixMilli(); n.Digest.Hour != want {
		t.Fatalf("hour %d, want %d", n.Digest.Hour, want)
	}
}
