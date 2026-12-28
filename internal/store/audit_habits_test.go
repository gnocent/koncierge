package store

import (
	"cmp"
	"context"
	"slices"
	"testing"
	"time"
)

func TestAuditHours(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	put := func(at time.Duration, actor, action, target string) {
		clk.Set(day.Add(at))
		if err := st.Audit(ctx, actor, action, target, nil); err != nil {
			t.Fatal(err)
		}
	}
	put(-time.Minute, "alice", "login", "")                              // before the window
	put(9*time.Hour, "alice", "login", "")                               // no cluster
	put(9*time.Hour+time.Minute, "alice", "messages.read", "atelier/a")  // a cluster
	put(9*time.Hour+50*time.Minute, "alice", "note.create", "atelier/b") // the same hour
	put(10*time.Hour, "alice", "messages.read", "atelier/a")
	put(11*time.Hour, "mallory", "login.failure", "10.0.0.1")
	put(11*time.Hour, "mallory", "login.ldap_unavailable", "10.0.0.1")
	put(11*time.Hour, "bob", "alert.message", "")
	put(11*time.Hour, "bob", "alert.message_export", "")
	put(24*time.Hour, "alice", "login", "") // the start of the period: not part of what precedes it

	got, err := st.AuditHours(ctx, day.UnixMilli(), day.Add(24*time.Hour).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got, func(a, b AuditHour) int {
		return cmp.Or(cmp.Compare(a.Actor, b.Actor), cmp.Compare(a.Cluster, b.Cluster), cmp.Compare(a.At, b.At))
	})
	h := func(n int) int64 { return day.Add(time.Duration(n) * time.Hour).UnixMilli() }
	want := []AuditHour{{"alice", "", h(9)}, {"alice", "atelier", h(9)}, {"alice", "atelier", h(10)}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A recheck of the rights written with the bare name of its cluster counts on that cluster, not outside any.
func TestAuditHoursBareClusterTarget(t *testing.T) {
	st, _ := open(t)
	if err := st.Audit(context.Background(), "zed", "koncierge.rights.refresh", "secret", nil); err != nil {
		t.Fatal(err)
	}
	got, err := st.AuditHours(context.Background(), 0, time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli())
	if err != nil || len(got) != 1 || got[0].Cluster != "secret" {
		t.Errorf("%v %v", got, err)
	}
}
