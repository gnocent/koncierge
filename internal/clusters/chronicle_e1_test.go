package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// A departure keeps its own way (no job changes it) while a running job stands before it; it is told with its own details, and names only part of many consumer groups.
func TestChronicleMomentOfACrash(t *testing.T) {
	r := notesRig(t)
	bob := r.must("bob", ldaptest.BobPassword)
	now := r.clk.Now().UnixMilli()
	const min = int64(60_000)
	ctx := context.Background()
	if _, err := r.st.CreateMoveJob(ctx, store.MoveJob{Cluster: "b", Kind: actMove, Actor: "carol", Brokers: []int32{1, 2}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.Meta.Exec(`UPDATE move_job SET created = ?`, now-60*min); err != nil {
		t.Fatal(err)
	}
	c, _ := r.reg.Get("b")
	weeks, _ := filepath.Glob(filepath.Join(c.History().Dir(), "20*.db"))
	week := weekDB(t, weeks[0])
	add := func(at int64, typ, subject, details string) {
		if _, err := week.Exec(`INSERT INTO event(ts_lo, ts_hi, type, severity, subject, details_json) VALUES (?, ?, ?, 'warn', ?, ?)`, at, at, typ, subject, details); err != nil {
			t.Fatal(err)
		}
	}
	add(now-200*min, store.EvBrokerLeft, "2", `{"how":"clean","how_by":"controller"}`)
	add(now-190*min, store.EvBrokerJoined, "2", `{}`)
	add(now-50*min, store.EvBrokerLeft, "2", `{"how":"crash","how_by":"fetch"}`)
	for i := range momentGroups + 5 {
		add(now-49*min, store.EvGroupRebalanced, fmt.Sprintf("g%02d", i), `{}`)
	}
	status, out := bob.do("GET", "/api/v1/clusters/b/chronicle/lanes?at="+strconv.FormatInt(now-50*min, 10), nil)
	var a lanesAnswer
	if err := json.Unmarshal([]byte(out), &a); err != nil || status != 200 || a.Moment == nil {
		t.Fatalf("%d %s", status, out)
	}
	if a.Moment.Explained != "operation" {
		t.Errorf("a job that was running before the fault: %q", a.Moment.Explained)
	}
	if m := a.Moment; m.How != "crash" || m.HowBy != "fetch" {
		t.Errorf("how of another departure: %q %q", m.How, m.HowBy)
	}
	if m := a.Moment; len(m.Groups) != momentGroups || m.GroupsTotal != momentGroups+5 {
		t.Errorf("groups: %d of %d", len(m.Groups), m.GroupsTotal)
	}
}

// Only a gesture on the leaders closes an alert on them, and a kind that is not followed says so.
func TestChronicleGestureTiesNothingByTheHour(t *testing.T) {
	r := sharedRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	now := r.clk.Now().UnixMilli()
	if _, err := r.st.Meta.Exec(`INSERT INTO alert_episode(cluster, alert, kind, severity, subject, items, total, total_peak, opened_ms, closed_ms) VALUES ('e', 'x', ?, 'info', '', '["1"]', 1, 1, ?, ?)`,
		diag.KindLeadersNotPreferred, now-5000, now-500); err != nil {
		t.Fatal(err)
	}
	get := func(action, details string) string {
		res, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?, 'carol', ?, 'e/orders', ?)`, now-1000, action, details)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		status, out := alice.do("GET", "/api/v1/clusters/e/chronicle/gestures/"+strconv.FormatInt(id, 10), nil)
		if status != 200 {
			t.Fatalf("%d %s", status, out)
		}
		return out
	}
	if out := get("action.topic.config", `{}`); strings.Contains(out, `"closed"`) {
		t.Errorf("closed by a configuration: %s", out)
	}
	if out := get("action.quota.set", `{}`); strings.Contains(out, `"effects":`) || !strings.Contains(out, `"effects_why":"not_followed"`) {
		t.Errorf("not followed: %s", out)
	}
	out := get("action.failed.offsets.reset", `{"written":["g1"],"changes":[{"group":"g1","topic":"orders","partition":0,"old":5,"new":1},{"group":"g2","topic":"orders","partition":0,"old":5,"new":1}]}`)
	if !strings.Contains(out, `"result":"partial"`) || !strings.Contains(out, "g1 orders/0") || strings.Contains(out, "g2 orders/0") {
		t.Errorf("written in part: %s", out)
	}
	// The entries of this test came by no way that via keeps.
	status, rows := alice.do("GET", "/api/v1/clusters/e/chronicle/gestures?via=assistant", nil)
	if status != 200 || !strings.Contains(rows, `"total":0`) || strings.Contains(rows, "carol") {
		t.Errorf("via: %d %s", status, rows)
	}
	if status, _ := alice.do("GET", "/api/v1/clusters/e/chronicle/gestures?via=phone", nil); status != 400 {
		t.Errorf("unknown via: %d", status)
	}
}
