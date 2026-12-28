package clusters

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

type groupsAnswer struct {
	Items []struct {
		Type     string `json:"type"`
		Severity string `json:"severity"`
		Count    int    `json:"count"`
		Objects  int    `json:"objects"`
		By       string `json:"by"`
		Level    string `json:"level"`
		Expected int    `json:"expected"`
	} `json:"items"`
	Next    int64 `json:"next"`
	Partial bool  `json:"partial"`
}

func TestEventGroupsSayTheirObjectsAndAuthor(t *testing.T) {
	r := notesRig(t)
	bob := r.must("bob", ldaptest.BobPassword)
	c, _ := r.reg.Get("b")
	now := r.clk.Now().UnixMilli()
	record := func(typ, subject string, at int64, details string) {
		if ok, err := c.History().RecordEvent(context.Background(), typ, store.SevInfo, subject, at, json.RawMessage(details)); err != nil || !ok {
			t.Fatalf("record %s: %v %v", subject, ok, err)
		}
	}
	// One second, one group a type: the events carry their own date.
	at := now - now%1000 - 5000
	record(store.EvACLAdded, "one", at, `{"by":"koncierge","actor":"carol","audit_id":1}`)
	record(store.EvACLAdded, "two", at+1, `{"by":"koncierge","actor":"carol"}`)
	record(store.EvACLRemoved, "one", at, `{"by":"outside"}`)
	record(store.EvACLRemoved, "two", at+1, `{"by":"koncierge","actor":"carol"}`)
	record(store.EvTopicCreated, "one", at, `{}`)
	record(store.EvTopicDeleted, "one", at, `{"by":"unknown"}`)
	record(store.EvTopicConfigChanged, "one", at, `{"by":"koncierge_unsure","actor":"carol"}`)
	record(store.EvConnectorFailed, "c/x", at, `{"by":"outside"}`)
	record(store.EvConnectorFailed, "c/x", at+1, `{"by":"outside"}`)
	status, out := bob.do("GET", "/api/v1/clusters/b/events/groups", nil)
	var page groupsAnswer
	if err := json.Unmarshal([]byte(out), &page); err != nil || status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	want := map[string][2]any{store.EvACLAdded: {2, "carol"}, store.EvACLRemoved: {2, ""}, store.EvTopicCreated: {1, ""},
		store.EvTopicDeleted: {1, ""}, store.EvTopicConfigChanged: {1, ""}, store.EvConnectorFailed: {1, "outside"}}
	for _, g := range page.Items {
		w, ok := want[g.Type]
		if !ok {
			continue
		}
		delete(want, g.Type)
		if g.Objects != w[0] || g.By != w[1] {
			t.Errorf("%s: objects %d by %q, want %v", g.Type, g.Objects, g.By, w)
		}
	}
	if len(want) > 0 {
		t.Errorf("lines missing: %v in %s", want, out)
	}
}

func TestEventGroupsLevels(t *testing.T) {
	r := notesRig(t)
	bob := r.must("bob", ldaptest.BobPassword)
	c, _ := r.reg.Get("b")
	weeks, _ := filepath.Glob(filepath.Join(c.History().Dir(), "20*.db"))
	if len(weeks) != 1 {
		t.Fatalf("weeks: %v", weeks)
	}
	week := weekDB(t, weeks[0])
	now := r.clk.Now().UnixMilli() / 1000 * 1000
	insert := func(at int64, typ, sev, subject string) {
		if _, err := week.Exec(`INSERT INTO event(ts_lo, ts_hi, type, severity, subject) VALUES (?, ?, ?, ?, ?)`, at, at, typ, sev, subject); err != nil {
			t.Fatal(err)
		}
	}
	// 210 severe dates, each followed by a date for information, older than the broker that left.
	for i := range int64(210) {
		insert(now-20_000-i*2000, store.EvPartitionOffline, store.SevSevere, "orders/0")
		insert(now-21_000-i*2000, store.EvTopicCreated, store.SevInfo, "fresh")
	}
	insert(now-10_000, store.EvBrokerLeft, store.SevWarn, "3")
	if _, err := r.st.Meta.Exec(`INSERT INTO alert_episode(cluster, alert, kind, severity, subject, items, total, total_peak, opened_ms, closed_ms) VALUES ('b', ?, ?, 'severe', '3', '[]', 1, 1, ?, ?)`,
		diag.KindBrokerLost, diag.KindBrokerLost, now-9000, now); err != nil {
		t.Fatal(err)
	}
	get := func(query string) groupsAnswer {
		status, out := bob.do("GET", "/api/v1/clusters/b/events/groups"+query, nil)
		var page groupsAnswer
		if err := json.Unmarshal([]byte(out), &page); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", query, status, out)
		}
		return page
	}
	page := get("?sev=severe")
	if len(page.Items) != 200 || page.Next == 0 || page.Partial {
		t.Fatalf("severe: %d lines, next %d", len(page.Items), page.Next)
	}
	if g := page.Items[0]; g.Type != store.EvBrokerLeft || g.Severity != store.SevWarn || g.Level != store.SevSevere {
		t.Errorf("raised: %+v", g)
	}
	for _, g := range page.Items {
		if g.Level != store.SevSevere {
			t.Fatalf("line: %+v", g)
		}
	}
	if page = get("?sev=warn"); len(page.Items) != 0 {
		t.Errorf("warn: %+v", page.Items)
	}
	if g := get("?severities=warn").Items; len(g) != 1 || g[0].Level != store.SevSevere {
		t.Errorf("raw severity: %+v", g)
	}
	if g := get("?sev=info").Items; len(g) != 200 || g[0].Level != store.SevInfo {
		t.Errorf("info: %d", len(g))
	}
	for _, bad := range []string{"?sev=bad", "?sev=severe&severities=warn"} {
		if status, _ := bob.do("GET", "/api/v1/clusters/b/events/groups"+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
	// The events of a line are filtered by the same levels.
	if _, err := week.Exec(`UPDATE event SET details_json = '{}'`); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{"?types=broker_left&sev=severe": 1, "?types=broker_left&sev=warn": 0} {
		status, out := bob.do("GET", "/api/v1/clusters/b/events"+query, nil)
		var got struct{ Items []store.Event }
		if err := json.Unmarshal([]byte(out), &got); err != nil || status != 200 || len(got.Items) != want {
			t.Errorf("%s: %d %s", query, status, out)
		}
	}
	if status, _ := bob.do("GET", "/api/v1/clusters/b/events?sev=bad", nil); status != 400 {
		t.Errorf("bad level: %d", status)
	}
}

func TestLevelGroups(t *testing.T) {
	line := func(count, severe, warn int) eventGroupOut {
		return eventGroupOut{EventGroup: store.EventGroup{TsLo: 4000, TsHi: 5000, Type: store.EvISRShrunk, Count: count, Severe: severe, Warn: warn, Week: "w"}}
	}
	moved := func(week, to string) Moved {
		return Moved{EventRef: store.EventRef{Week: week}, At: 5000, Type: store.EvISRShrunk, From: store.SevWarn, To: to}
	}
	for _, c := range []struct {
		name     string
		row      eventGroupOut
		shift    Shift
		level    string
		expected int
	}{
		{"all expected", line(2, 0, 2), Shift{moved("w", LevelExpected), moved("w", LevelExpected)}, LevelExpected, 2},
		{"one left", line(2, 0, 2), Shift{moved("w", LevelExpected)}, store.SevWarn, 1},
		{"expected over information", line(2, 0, 1), Shift{moved("w", LevelExpected)}, LevelExpected, 1},
		{"another week", line(1, 0, 1), Shift{moved("other", store.SevSevere)}, store.SevWarn, 0},
	} {
		rows := []eventGroupOut{c.row}
		levelGroups(rows, c.shift, nil, nil)
		if rows[0].Level != c.level || rows[0].Expected != c.expected {
			t.Errorf("%s: %s, %d expected", c.name, rows[0].Level, rows[0].Expected)
		}
	}
}
