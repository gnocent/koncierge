package api

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

func TestHabitOf(t *testing.T) {
	monday := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	at := func(day, hour int) int64 {
		return monday.AddDate(0, 0, day).Add(time.Duration(hour) * time.Hour).UnixMilli()
	}
	usual := func(h habit, weekend int) (hours []int) {
		for i, ok := range h.usual[weekend] {
			if ok {
				hours = append(hours, i)
			}
		}
		return
	}
	check := func(name string, got []int, want ...int) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	// Three working days at 8 h, two days at 14 h: only the first is usual. A week-end is judged apart.
	h := habitOf([]int64{at(0, 8), at(1, 8), at(2, 8), at(3, 14), at(4, 14), at(5, 22), at(6, 22), at(12, 22)}, 0)
	check("working days", usual(h, 0), 7, 8, 9)
	check("week-end", usual(h, 1), 21, 22, 23)
	if h.days != 8 {
		t.Errorf("days %d", h.days)
	}
	// The hours are those of the viewer; at half an hour, an hour of UTC lies on two of his.
	days := []int64{at(0, 9), at(1, 9), at(2, 9)}
	check("east", usual(habitOf(days, hourMs), 0), 9, 10, 11)
	check("half an hour", usual(habitOf(days, 11*hourMs/2), 0), 13, 14, 15, 16)
	check("round midnight", usual(habitOf([]int64{at(0, 0), at(1, 0), at(2, 0)}, 0), 0), 0, 1, 23)
}

func TestHabitsFollowTheReader(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	ctx := context.Background()
	// The clock of the tests only goes forward: the past of the journal is after its start.
	today := t0.Truncate(24*time.Hour).AddDate(0, 0, 41)
	// The working days of the weeks before today.
	var days []time.Time
	for d := today.AddDate(0, 0, -40); d.Before(today.AddDate(0, 0, -2)); d = d.AddDate(0, 0, 1) {
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			days = append(days, d)
		}
	}
	put := func(day time.Time, hour int, actor, cluster string) {
		e.clk.Set(day.Add(time.Duration(hour) * time.Hour))
		if err := e.st.Audit(ctx, actor, "action.topic.create", cluster+"/a", nil); err != nil {
			t.Fatal(err)
		}
	}
	for i, d := range days {
		put(d, 3, "ann", "secret")
		put(d, 9, "ann", "north")
		put(d, 9, "sam", "secret")
		if i < 4 {
			put(d, 9, "new4", "north")
		}
	}
	e.clk.Set(today)
	dana := auth.User{Name: "dana", Role: auth.RoleOperator, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	habits := func(rd AuditReader, from time.Time) *Habits {
		t.Helper()
		h, err := e.srv.Habits(ctx, rd, from.UnixMilli(), 0)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	// The next working day, at the hour given.
	day := today
	for day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		day = day.AddDate(0, 0, 1)
	}
	off := func(h *Habits, actor string, hour int, action string) string {
		got := h.Off(store.AuditEntry{Actor: actor, Action: action, Ts: day.Add(time.Duration(hour) * time.Hour).UnixMilli()})
		switch {
		case got == nil:
			return "-"
		case *got:
			return "off"
		}
		return "usual"
	}
	rd := AuditReader{me: dana, scope: auditScope(dana)}
	h := habits(rd, today)
	for name, c := range map[string]struct{ got, want string }{
		"at her hour":               {off(h, "ann", 9, "login"), "usual"},
		"an hour known of a hidden": {off(h, "ann", 3, "login"), "off"},
		"seen on a hidden only":     {off(h, "sam", 9, "login"), "off"},
		"four days":                 {off(h, "new4", 9, "login"), "-"},
		"never seen":                {off(h, "eve", 9, "login"), "off"},
		"technical":                 {off(h, "cli", 9, "user.add"), "-"},
		"a refused login":           {off(h, "eve", 9, "login.failure"), "-"},
		"young journal":             {off(habits(rd, days[10]), "ann", 9, "login"), "-"},
		"another person, in mine":   {off(habits(AuditReader{me: dana, mine: true}, today), "ann", 9, "login"), "-"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %s, want %s", name, c.got, c.want)
		}
	}
}

// The list marks what lies outside the usual hours, only when it is asked and the period has a start.
func TestAuditListsMarkTheUnusual(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	e.addWithRoles("dana", auth.RoleOperator, nil)
	ctx := context.Background()
	today := t0.Truncate(24*time.Hour).AddDate(0, 0, 41)
	for d := today.AddDate(0, 0, -20); d.Before(today); d = d.AddDate(0, 0, 1) {
		e.clk.Set(d.Add(9 * time.Hour))
		e.st.Audit(ctx, "dana", "action.topic.create", "north/a", nil)
	}
	e.clk.Set(today.Add(9 * time.Hour))
	cookie, _, _ := e.login("dana", testPassword)
	e.clk.Set(today.Add(20 * time.Hour))
	e.st.Audit(ctx, "dana", "action.topic.delete", "north/a", nil)
	from := "&from=" + strconv.FormatInt(today.UnixMilli(), 10)
	for _, path := range []string{"/api/v1/audit", "/api/v1/audit/mine"} {
		for query, want := range map[string]bool{"?habits=1" + from: true, "?habits=1": false, "?habits=0" + from: false} {
			rec := e.do(call{method: "GET", path: path + query, cookie: cookie})
			got := rec.Body.String()
			// The login at 9 h is usual, the deletion at 20 h is not.
			marked := strings.Contains(got, `"off":true`) && strings.Contains(got, `"off":false`)
			if rec.Code != 200 || marked != want || !want && strings.Contains(got, `"off"`) {
				t.Errorf("%s%s: %d %s", path, query, rec.Code, got)
			}
		}
	}
}

// While the usual hours are being prepared, a list that asks for them says so on its entries instead of a silent absence.
func TestAuditListsSayHabitsComputing(t *testing.T) {
	e := newEnv(t, authConfig(auth.ModeLocal), Options{})
	e.addWithRoles("dana", auth.RoleOperator, nil)
	ctx := context.Background()
	today := t0.Truncate(24*time.Hour).AddDate(0, 0, 41)
	e.clk.Set(today.AddDate(0, 0, -20))
	e.st.Audit(ctx, "dana", "action.topic.create", "north/a", nil)
	e.clk.Set(today.Add(9 * time.Hour))
	cookie, _, _ := e.login("dana", testPassword)
	from := "&from=" + strconv.FormatInt(today.UnixMilli(), 10)
	for _, path := range []string{"/api/v1/audit", "/api/v1/audit/mine"} {
		// Nothing prepared, and each request finds it so: the memory is emptied before, once the reading that the request before
		// began has ended (it would fill it again).
		e.srv.habits.Lock()
		for e.srv.habits.reading {
			e.srv.habits.Unlock()
			time.Sleep(time.Millisecond)
			e.srv.habits.Lock()
		}
		e.srv.habits.background, e.srv.habits.ready, e.srv.habits.kept = true, keptHours{}, nil
		e.srv.habits.Unlock()
		rec := e.do(call{method: "GET", path: path + "?habits=1" + from, cookie: cookie})
		if got := rec.Body.String(); rec.Code != 200 || !strings.Contains(got, `"habits":"computing"`) || strings.Contains(got, `"off"`) {
			t.Errorf("%s: %d %s", path, rec.Code, got)
		}
		rec = e.do(call{method: "GET", path: path + "?" + from[1:], cookie: cookie})
		if got := rec.Body.String(); strings.Contains(got, `"habits"`) {
			t.Errorf("%s not asked: %s", path, got)
		}
	}
}
