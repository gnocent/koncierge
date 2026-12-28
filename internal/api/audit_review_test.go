package api

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// An account that worked on days enough, at no hour often enough, has no habit: nothing of it is out of its hours.
func TestOffWithoutAUsualHour(t *testing.T) {
	var hours []int64
	for d := range habitMinDays {
		hours = append(hours, t0.AddDate(0, 0, d-10).Add(time.Duration(3*d)*time.Hour).UnixMilli())
	}
	h := &Habits{known: habitDays, accounts: map[string][]int64{"ann": hours}, judged: map[string]habit{}}
	if got := h.Off(store.AuditEntry{Actor: "ann", Action: "login", Ts: t0.UnixMilli()}); got != nil {
		t.Errorf("no usual hour: off %v", *got)
	}
	if got := h.Off(store.AuditEntry{Actor: "eve", Action: "login", Ts: t0.UnixMilli()}); got == nil || !*got {
		t.Error("never served: not off")
	}
}

// The hours of a named zone follow its changes of time.
func TestHabitsAcrossAChangeOfTime(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	e.addWithRoles("dana", auth.RoleOperator, nil)
	ctx := context.Background()
	// 8 h in Paris in winter, the working days of March 2027; the clocks move on the 28th.
	for d := time.Date(2027, 3, 1, 7, 0, 0, 0, time.UTC); d.Day() < 27; d = d.AddDate(0, 0, 1) {
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			e.clk.Set(d)
			e.st.Audit(ctx, "dana", "action.topic.create", "north/a", nil)
		}
	}
	day := time.Date(2027, 4, 5, 0, 0, 0, 0, time.UTC)
	e.clk.Set(day.Add(5*time.Hour + 50*time.Minute)) // 7 h 50 in Paris
	e.st.Audit(ctx, "dana", "action.topic.delete", "north/a", nil)
	e.clk.Set(day.Add(9 * time.Hour))
	cookie, _, _ := e.login("dana", testPassword)
	query := "/api/v1/audit?habits=1&tz=120&from=" + strconv.FormatInt(day.UnixMilli(), 10)
	rec := e.do(call{method: "GET", path: query + "&zone=Europe/Paris", cookie: cookie})
	var got []AuditItem
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err, rec.Body.String())
	}
	found := false
	for _, it := range got {
		if it.Action == "action.topic.delete" {
			found = true
			if it.Off == nil || *it.Off {
				t.Errorf("at 7 h 50: off %v", it.Off)
			}
		}
	}
	if !found {
		t.Error("no deletion listed")
	}
	if rec := e.do(call{method: "GET", path: query + "&zone=Mars/Base", cookie: cookie}); rec.Code != 400 {
		t.Errorf("unknown zone: %d %s", rec.Code, rec.Body)
	}
}

// The age of the journal is that of the scope of the reader, whatever cluster is filtered.
func TestHabitsKnownDaysIgnoreTheFilter(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	ctx := context.Background()
	today := t0.Truncate(24*time.Hour).AddDate(0, 0, 41)
	for _, x := range []struct {
		ago     int
		cluster string
	}{{40, "south"}, {10, "north"}} {
		e.clk.Set(today.AddDate(0, 0, -x.ago))
		e.st.Audit(ctx, "ann", "action.topic.create", x.cluster+"/a", nil)
	}
	e.clk.Set(today)
	for _, c := range []struct {
		me   auth.User
		want int
	}{
		{auth.User{Name: "dana", Role: auth.RoleOperator}, 40},
		{auth.User{Name: "olga", Role: auth.RoleNone, Clusters: map[string]auth.Role{"north": auth.RoleOperator}}, 10},
	} {
		rd := AuditReader{me: c.me, scope: auditScope(c.me)}
		rd.scope.Prefix = "north/"
		h, err := e.srv.Habits(ctx, rd, today.UnixMilli(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if h.Known() != c.want {
			t.Errorf("%s: %d days, want %d", c.me.Name, h.Known(), c.want)
		}
	}
}

// An hour of UTC that lies over midnight for the viewer is one day of activity, not two.
func TestHabitDaysCountedOnce(t *testing.T) {
	var hours []int64
	for d := range 3 {
		hours = append(hours, time.Date(2026, 3, 2+d, 18, 0, 0, 0, time.UTC).UnixMilli())
	}
	if h := habitOf(hours, 11*hourMs/2); h.days != 3 {
		t.Errorf("days %d, want 3", h.days)
	}
}

// The list of clusters of a composed message is pruned like the roles by cluster.
func TestCleanPrunesListsOfClusters(t *testing.T) {
	entry := store.AuditEntry{Action: "alert.message", Details: json.RawMessage(`{"clusters":["north","vault"]}`)}
	for _, c := range []struct {
		me    auth.User
		vault bool
	}{
		{auth.User{Name: "dana", Role: auth.RoleOperator}, true},
		{auth.User{Name: "dana", Role: auth.RoleOperator, Clusters: map[string]auth.Role{"vault": auth.RoleNone}}, false},
	} {
		got := string(AuditReader{me: c.me, mine: true}.Clean(entry).Details)
		if !strings.Contains(got, "north") || strings.Contains(got, "vault") != c.vault {
			t.Errorf("vault %v: %s", c.vault, got)
		}
	}
}
