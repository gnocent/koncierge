package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// By the name of a zone, a day starts at the midnight of that date: the night the clock goes back, the 25th has 25 hours, and what
// is sent on both sides of the change is counted on the right days. An unknown name is refused.
func TestOutgoingDaysByZone(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	at := func(s string) int64 {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v.UnixMilli()
	}
	// Paris: 24 October 23:00 (CEST), 25 October 00:30 (CEST), 25 October 23:30 (CET), 26 October 00:30 (CET).
	for _, s := range []string{"2026-10-24T21:00:00Z", "2026-10-24T22:30:00Z", "2026-10-25T22:30:00Z", "2026-10-25T23:30:00Z"} {
		if err := r.st.RecordSent(ctx, "webhook", "a", at(s)); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(zone string) (int, [][2]int64) {
		t.Helper()
		q := fmt.Sprintf("?from=%d&to=%d&zone=%s", at("2026-10-24T00:00:00Z"), at("2026-10-27T00:00:00Z"), zone)
		status, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing"+q, nil)
		var got struct {
			Channels []struct {
				ID   string
				Days [][2]int64
			}
		}
		json.Unmarshal([]byte(body), &got)
		for _, c := range got.Channels {
			if c.ID == "webhook" {
				return status, c.Days
			}
		}
		return status, nil
	}
	status, days := ask("Europe/Paris")
	want := [][2]int64{{at("2026-10-23T22:00:00Z"), 1}, {at("2026-10-24T22:00:00Z"), 2}, {at("2026-10-25T23:00:00Z"), 1}}
	if status != 200 || fmt.Sprint(days) != fmt.Sprint(want) {
		t.Fatalf("Paris: %d %v, want %v", status, days, want)
	}
	if status, days = ask("UTC"); status != 200 || len(days) != 2 || days[0][0] != at("2026-10-24T00:00:00Z") || days[0][1] != 2 || days[1][1] != 2 {
		t.Fatalf("UTC: %d %v", status, days)
	}
	for _, bad := range []string{"x", "Local"} {
		if status, _ := ask(bad); status != 400 {
			t.Errorf("zone=%s: %d", bad, status)
		}
	}
}

// In a zone whose midnight does not exist on the day of the change, what is sent that day is counted on the day that starts at
// 1 o'clock (what the screen reads back), and the read ends.
func TestOutgoingDaysInAZoneWithoutMidnight(t *testing.T) {
	ctx := context.Background()
	r := serveRoles(t, localClusters)
	r.addLocal("alice", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	at := func(s string) int64 {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v.UnixMilli()
	}
	for _, s := range []string{"2026-09-05T10:00:00Z", "2026-09-06T10:00:00Z", "2026-09-06T20:00:00Z"} {
		if err := r.st.RecordSent(ctx, "webhook", "a", at(s)); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan [][2]int64, 1)
	go func() {
		q := fmt.Sprintf("?from=%d&to=%d&zone=America/Santiago", at("2026-09-03T00:00:00Z"), at("2026-09-13T00:00:00Z"))
		_, body := r.must("alice", localPassword).do("GET", "/api/v1/messages/outgoing"+q, nil)
		var got struct {
			Channels []struct {
				ID   string
				Days [][2]int64
			}
		}
		json.Unmarshal([]byte(body), &got)
		for _, c := range got.Channels {
			if c.ID == "webhook" {
				done <- c.Days
				return
			}
		}
		done <- nil
	}()
	select {
	case days := <-done:
		want := [][2]int64{{at("2026-09-05T04:00:00Z"), 1}, {at("2026-09-06T04:00:00Z"), 2}}
		if fmt.Sprint(days) != fmt.Sprint(want) {
			t.Fatalf("days %v, want %v", days, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the read does not end")
	}
}
