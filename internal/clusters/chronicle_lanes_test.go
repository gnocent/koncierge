package clusters

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func TestChronicleLanesRoute(t *testing.T) {
	r := notesRig(t)
	bob := r.must("bob", ldaptest.BobPassword)
	c, _ := r.reg.Get("b")
	now := r.clk.Now().UnixMilli() // the date of the last capture, which dates what is recorded
	for _, e := range []struct{ typ, sev, subject string }{
		{store.EvISRShrunk, store.SevWarn, "orders/0"},
		{store.EvISRShrunk, store.SevWarn, "other/0"},
		{store.EvTopicCreated, store.SevInfo, "fresh"},
		{store.EvCaptureFailed, store.SevWarn, "b"},
	} {
		if ok, err := c.History().RecordEvent(context.Background(), e.typ, e.sev, e.subject, now-1000, nil); err != nil || !ok {
			t.Fatalf("record: %v %v", ok, err)
		}
	}
	if _, err := r.st.Meta.Exec(`INSERT INTO alert_episode(cluster, alert, kind, severity, subject, items, total, total_peak, opened_ms, closed_ms) VALUES ('b', ?, ?, 'severe', '', '["orders"]', 1, 1, ?, ?)`,
		diag.KindUnderMinISR, diag.KindUnderMinISR, now+60_000, now+120_000); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(2 * time.Minute)
	get := func(query string) lanesAnswer {
		status, out := bob.do("GET", "/api/v1/clusters/b/chronicle/lanes"+query, nil)
		var a lanesAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", query, status, out)
		}
		return a
	}
	line := func(a lanesAnswer, kind string) lanesKind {
		for _, k := range a.Events.Kinds {
			if k.Kind == kind {
				return k
			}
		}
		return lanesKind{}
	}
	a := get("")
	if a.StepMs != 6*60_000 || a.Events.Total != 3 || fmt.Sprint(a.Events.Severities) != "map[expected:0 info:1 severe:1 warn:1]" || len(a.Events.Kinds) != 5 {
		t.Errorf("all: %+v", a)
	}
	if a.Events.Objects != 3 {
		t.Errorf("objects: %d, want orders, other and fresh", a.Events.Objects)
	}
	// The failed capture is a hole: told apart, in no total.
	if a.Events.Holes[store.SevWarn] != 1 || len(a.Events.Holes) != 1 {
		t.Errorf("holes: %+v", a.Events.Holes)
	}
	// The alert is the moment: its column is in the frame.
	if k := line(a, "partitions"); k.Total != 2 || a.Focus == nil || len(k.Inner) != 1 || k.Inner[0][1] != 2 || k.Inner[0][3] != 1 || k.Inner[0][4] != 1 || (k.Inner[0][0]-a.Focus.From)%a.Focus.StepMs != 0 {
		t.Errorf("partitions: %+v", k)
	}
	a = get("?sev=severe&cols=60")
	if a.Events.Total != 1 || a.Events.Severities[store.SevWarn] != 1 || line(a, "partitions").Total != 1 {
		t.Errorf("severe: %+v", a)
	}
	if a = get("?q=fresh"); a.Events.Total != 1 || line(a, "topics").Total != 1 {
		t.Errorf("q: %+v", a)
	}
	if status, _ := bob.do("GET", "/api/v1/clusters/b/chronicle/lanes?sev=bad", nil); status != 400 {
		t.Errorf("bad sev: %d", status)
	}
	if status, _ := bob.do("GET", "/api/v1/clusters/a/chronicle/lanes", nil); status != 404 {
		t.Errorf("no role: %d", status)
	}
}

// weekDB opens a file of the history, to date rows as no capture of a test would.
func weekDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// After a restart in front of a cluster that does not answer, the history still says when it was last read.
func TestLastReadAtOfTheHistory(t *testing.T) {
	r := notesRig(t)
	c, _ := r.reg.Get("b")
	now := r.clk.Now().UnixMilli()
	want := c.latestCaptureAt()
	restarted := &Cluster{hist: c.History(), coll: &collector.Cluster{}}
	if got := restarted.lastReadAt(context.Background(), now); want == 0 || got != want {
		t.Errorf("last read: %d, want %d", got, want)
	}
}

func TestChronicleLanesFocusGapsAndTold(t *testing.T) {
	r := notesRig(t)
	bob := r.must("bob", ldaptest.BobPassword)
	c, _ := r.reg.Get("b")
	hist := c.History()
	now := r.clk.Now().UnixMilli()
	weeks, _ := filepath.Glob(filepath.Join(hist.Dir(), "20*.db"))
	if len(weeks) != 1 {
		t.Fatalf("one week: %v", weeks)
	}
	week := weekDB(t, weeks[0])
	const min = int64(60_000)
	now = now / min * min
	from, to := now-600*min, now+5*min
	focusFrom, focusTo := now-120*min, now-60*min
	add := func(lo, hi int64, typ, sev, subject string) {
		if _, err := week.Exec(`INSERT INTO event(ts_lo, ts_hi, type, severity, subject) VALUES (?, ?, ?, ?, ?)`, lo, hi, typ, sev, subject); err != nil {
			t.Fatal(err)
		}
	}
	// One on each side of each edge of the frame.
	for _, at := range []int64{focusFrom - 1, focusFrom, focusTo - 1, focusTo} {
		add(at, at, store.EvTopicCreated, store.SevInfo, "t")
	}
	for i := range int64(3) {
		add(now-300*min+i*1000, now-300*min+i*1000, store.EvGroupRebalanced, store.SevWarn, "billing")
	}
	add(focusFrom+min, focusFrom+min, store.EvGroupRebalanced, store.SevSevere, "inside")
	add(now-500*min, now-480*min, store.EvCollectionGap, store.SevWarn, "b")
	add(now-481*min, now-470*min, store.EvCaptureFailed, store.SevWarn, "b")
	r.clk.Advance(10 * time.Minute)
	get := func(from, to int64, query string) lanesAnswer {
		status, out := bob.do("GET", fmt.Sprintf("/api/v1/clusters/b/chronicle/lanes?from=%s&to=%s%s", iso(from), iso(to), query), nil)
		var a lanesAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", query, status, out)
		}
		return a
	}
	focus := fmt.Sprintf("&focus_from=%s&focus_to=%s", iso(focusFrom), iso(focusTo))
	a := get(from, to, focus)
	if a.Focus == nil || a.Focus.From != focusFrom || a.Focus.To != focusTo || a.Focus.StepMs != 60*min/160 {
		t.Fatalf("focus: %+v", a.Focus)
	}
	var topics lanesKind
	for _, k := range a.Events.Kinds {
		if k.Kind == "topics" {
			topics = k
		}
	}
	sum := func(cells []lanesCell) (n int64) {
		for _, c := range cells {
			n += c[1]
		}
		return n
	}
	if topics.Total != 4 || sum(topics.Cells) != 2 || sum(topics.Inner) != 2 {
		t.Errorf("topics: %+v", topics)
	}
	for _, c := range topics.Cells {
		if c[0] >= focusFrom && c[0] < focusTo {
			t.Errorf("a column in the frame: %+v", c)
		}
	}
	for _, c := range topics.Inner {
		if c[0] < focusFrom || c[0] >= focusTo {
			t.Errorf("a column of the frame outside it: %+v", c)
		}
	}
	if len(a.Events.Told) != 1 || a.Events.Told[0] != (lanesTold{Ts: now - 300*min, Type: store.EvGroupRebalanced, Level: store.SevWarn, Subject: "billing", Count: 3}) {
		t.Errorf("told: %+v", a.Events.Told)
	}
	if len(a.Gaps) != 2 || a.Gaps[0] != (lanesGap{From: now - 500*min, To: now - 470*min}) || !a.Gaps[1].Ongoing || a.Gaps[1].To != to {
		t.Errorf("gaps: %+v", a.Gaps)
	}
	// A hole begun before the period, then another going on: the true start of the first is kept.
	if g := get(now-475*min, to, "").Gaps; len(g) < 1 || g[0].Ongoing || g[0].Since != 0 {
		t.Errorf("a closed hole has no since: %+v", g)
	}
	add(now-20*min, now+9*min, store.EvCaptureFailed, store.SevWarn, "b")
	if g := get(now-5*min, to, "").Gaps; len(g) != 1 || !g[0].Ongoing || g[0].Since != now-20*min {
		t.Errorf("a cut hole and the one going on: %+v", g)
	}
	// More than 40 % of the period: no frame.
	if a = get(focusFrom, to, focus); a.Focus != nil {
		t.Errorf("a wide focus: %+v", a.Focus)
	}
	if status, _ := bob.do("GET", "/api/v1/clusters/b/chronicle/lanes?focus_from="+iso(focusFrom), nil); status != 400 {
		t.Errorf("half a focus: %d", status)
	}
	// An event kept in the archive is older than the weeks: the partitions are not kept before them.
	if a.PartitionsFrom != 0 {
		t.Errorf("all kept: %d", a.PartitionsFrom)
	}
	first := hist.Weeks()[0].FromMs
	if _, err := weekDB(t, filepath.Join(hist.Dir(), "marks.db")).Exec(`INSERT INTO event_archive(week, id, ts_lo, ts_hi, type, severity, subject) VALUES ('2000-W01', 1, ?, ?, 'topic_created', 'info', 'old')`,
		first-1000, first-1000); err != nil {
		t.Fatal(err)
	}
	status, out := bob.do("GET", fmt.Sprintf("/api/v1/clusters/b/chronicle/lanes?from=%s&to=%s", iso(first-10_000), iso(first-500)), nil)
	if status != 200 || !strings.Contains(out, fmt.Sprintf(`"partitions_from":%d`, first)) || !strings.Contains(out, `"kind":"partitions","cells":[],"total":null`) {
		t.Errorf("before the weeks: %d %s", status, out)
	}
}

func iso(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano) }

// The weight and the time of an answer, over a day: go test -run '^$' -bench ChronicleLanes.
func BenchmarkChronicleLanes(b *testing.B) {
	for _, n := range []int{3000, 30000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			r := notesRig(&testing.T{})
			c, _ := r.reg.Get("b")
			weeks, _ := filepath.Glob(filepath.Join(c.History().Dir(), "20*.db"))
			db, err := sql.Open("sqlite", weeks[0])
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			now := r.clk.Now().UnixMilli()
			types := []string{store.EvBrokerLeft, store.EvLeaderChanged, store.EvISRShrunk, store.EvGroupRebalanced, store.EvTopicCreated, store.EvACLAdded}
			tx, err := db.Begin()
			if err != nil {
				b.Fatal(err)
			}
			for i := range n {
				at := now - int64(i)*(24*3600_000/int64(n))
				sev := []string{store.SevInfo, store.SevWarn, store.SevSevere}[i%3]
				if _, err := tx.Exec(`INSERT INTO event(ts_lo, ts_hi, type, severity, subject) VALUES (?, ?, ?, ?, ?)`, at, at, types[i%len(types)], sev, fmt.Sprintf("%d/%d", i%96, i%50)); err != nil {
					b.Fatal(err)
				}
			}
			if err := tx.Commit(); err != nil {
				b.Fatal(err)
			}
			h := &handlers{s: r.server, reg: r.reg}
			focus := &lanesSpan{From: now - 7*3600_000, To: now - 5*3600_000}
			var size int
			for b.Loop() {
				ans, err := h.lanes(context.Background(), c, now-24*3600_000, now+1, 240, focus, -1, store.EventFilter{}, nil)
				if err != nil {
					b.Fatal(err)
				}
				out, _ := json.Marshal(ans)
				size = len(out)
			}
			b.ReportMetric(float64(size)/1024, "KiB")
		})
	}
}

func TestChronicleLanesAlertsAndOperations(t *testing.T) {
	r := notesRig(t)
	bob := r.must("bob", ldaptest.BobPassword)
	now := r.clk.Now().UnixMilli()
	const min = int64(60_000)
	ctx := context.Background()
	episode := func(kind, subject string, opened int64) {
		if _, err := r.st.Meta.Exec(`INSERT INTO alert_episode(cluster, alert, kind, severity, subject, items, total, total_peak, opened_ms) VALUES ('b', ?, ?, 'severe', ?, '[]', 1, 1, ?)`,
			kind, kind, subject, opened); err != nil {
			t.Fatal(err)
		}
	}
	episode(diag.KindBrokerLost, "2", now-50*min)
	episode(diag.KindOffline, "", now-49*min)
	episode(diag.KindDiskFull, "1", now-48*min)
	for _, x := range []store.SeenRestart{{Cluster: "b", Broker: 2, Down: now - 50*min, Back: now - 40*min, State: "done"}} {
		if err := r.st.PutSeenRestart(ctx, x); err != nil {
			t.Fatal(err)
		}
	}
	c, _ := r.reg.Get("b")
	weeks, _ := filepath.Glob(filepath.Join(c.History().Dir(), "20*.db"))
	week := weekDB(t, weeks[0])
	for _, e := range []struct {
		at                    int64
		typ, subject, details string
	}{
		{now - 50*min, store.EvBrokerLeft, "2", `{"host":"h2","port":9092,"rack":"r1","how":"crash","how_by":"fetch"}`},
		{now - 50*min + 1000, store.EvISRShrunk, "orders/0", `{"removed":[2],"isr":[1]}`},
		{now - 50*min + 1000, store.EvLeaderChanged, "orders/0", `{"from":2,"to":1}`},
		{now - 49*min, store.EvGroupRebalanced, "billing", `{}`},
		{now - 40*min, store.EvBrokerJoined, "2", `{}`},
		{now - 39*min, store.EvISRExpanded, "orders/0", `{"added":[2],"isr":[1,2]}`},
	} {
		if _, err := week.Exec(`INSERT INTO event(ts_lo, ts_hi, type, severity, subject, details_json) VALUES (?, ?, ?, 'warn', ?, ?)`, e.at, e.at, e.typ, e.subject, e.details); err != nil {
			t.Fatal(err)
		}
	}
	status, out := bob.do("GET", "/api/v1/clusters/b/chronicle/lanes", nil)
	var a lanesAnswer
	if err := json.Unmarshal([]byte(out), &a); err != nil || status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	m := a.Moment
	if m == nil || m.Kind != "brokers" || m.At != now-50*min || m.End != now-40*min || m.How != "crash" || m.HowBy != "fetch" ||
		len(m.Episodes) != 1 || m.Episodes[0] != a.Alerts[0].ID || m.Alerts != 1 || m.StillOpen != 2 {
		t.Fatalf("moment: %+v %s", m, out)
	}
	if *m.Partitions != 1 || *m.Leaders != 1 || *m.Offline != 0 || fmt.Sprint(m.Groups) != "[billing]" || len(m.ISR) == 0 || len(m.ISR) > 150 {
		t.Errorf("effects: %+v", m)
	}
	if a.Focus == nil || a.Focus.From != m.From || a.Focus.To != m.To {
		t.Errorf("the frame: %+v", a.Focus)
	}
	if len(a.Alerts) != 3 || a.Alerts[0].Follows != nil || a.Alerts[1].Follows == nil || *a.Alerts[1].Follows != (lanesFollows{a.Alerts[0].ID, "time"}) || a.Alerts[2].Follows != nil {
		t.Errorf("alerts: %+v", a.Alerts)
	}
	if len(a.Operations) != 1 || a.Operations[0].ID != fmt.Sprintf("s2-%d", now-50*min) || a.Operations[0].Source != "seen" {
		t.Errorf("operations: %+v", a.Operations)
	}
}

// A topic, its partitions and its settings are one object; a consumer group of the same name is another.
func TestTheObjectsOfTheEventsAreCountedByNature(t *testing.T) {
	r := notesRig(t)
	bob := r.must("bob", ldaptest.BobPassword)
	c, _ := r.reg.Get("b")
	at := r.clk.Now().UnixMilli() - 1000
	for typ, subject := range map[string]string{"isr_shrunk": "orders/0", "topic_config_changed": "orders", "group_created": "orders", "broker_restarted": "1"} {
		if ok, err := c.History().RecordEvent(context.Background(), typ, store.SevWarn, subject, at, nil); err != nil || !ok {
			t.Fatalf("record %s: %v %v", typ, ok, err)
		}
	}
	r.clk.Advance(2 * time.Minute)
	for query, want := range map[string]int{"": 3, "?types=group_created": 1, "?types=isr_shrunk,topic_config_changed": 1} {
		status, out := bob.do("GET", "/api/v1/clusters/b/chronicle/lanes"+query, nil)
		var a lanesAnswer
		if err := json.Unmarshal([]byte(out), &a); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", query, status, out)
		}
		if a.Events.Objects != want {
			t.Errorf("%q: %d objects, want %d", query, a.Events.Objects, want)
		}
	}
}
