package clusters

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

func TestEffectsOf(t *testing.T) {
	at := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC).UnixMilli()
	change := func(id, typ, subject, details string) Change {
		return Change{ID: id, Cluster: "e", Event: store.Event{TsLo: at, TsHi: at + 30_000, Type: typ, Subject: subject, Details: json.RawMessage(details)}}
	}
	entry := func(id int64, ts int64, action string) store.AuditEntry {
		return store.AuditEntry{ID: id, Ts: ts, Action: action, Target: "e/orders"}
	}
	changes := []Change{
		change("config", store.EvTopicConfigChanged, "orders", `{}`),
		change("elsewhere", store.EvTopicConfigChanged, "billing", `{}`),
		change("outside", store.EvTopicConfigChanged, "orders", `{"by":"outside"}`),
		change("numbered", "acl_added", "User:bob", `{"audit_id":7}`),
		change("deleted", store.EvTopicDeleted, "orders", `{}`),
	}
	interval := func(string) time.Duration { return 30 * time.Second }
	ids := func(src GestureReader, e store.AuditEntry) string {
		got, err := EffectsOf(context.Background(), src, e, changes, interval)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range got {
			out = append(out, c.ID)
		}
		return strings.Join(out, " ")
	}
	// A write of which the answer was lost: MatchGestures does not read it, its effect is told all the same.
	if got := ids(fakeAudit{}, entry(7, at+1000, "action.failed.topic.config")); got != "config numbered" {
		t.Errorf("unknown outcome: %q", got)
	}
	// A later gesture that went through explains the change: it is not told twice.
	other := fakeAudit{entries: []store.AuditEntry{entry(9, at+20_000, "action.topic.config")}}
	if got := ids(other, entry(7, at+1000, "action.failed.topic.config")); got != "numbered" {
		t.Errorf("given to another: %q", got)
	}
}

func TestChronicleGestureRoute(t *testing.T) {
	r := sharedRolesRig(t)
	alice, bob := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword)
	now := r.clk.Now().UnixMilli()
	add := func(action, target, details string) string {
		res, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?, 'carol', ?, ?, ?)`, now-1000, action, target, details)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return "/api/v1/clusters/e/chronicle/gestures/" + strconv.FormatInt(id, 10)
	}
	done := add("action.topic.config", "e/orders", `{"before":[{"key":"retention.ms","before":"1","after":"2"}]}`)
	refused := add("auth.denied", "e/orders", `{}`)
	lost := add("action.failed.topic.config", "e/orders", `{"state":"unknown","before":[{"key":"retention.ms","before":"1","after":"2"}]}`)
	elsewhere := add("action.topic.config", "elsewhere/orders", `{}`)
	for _, c := range []struct {
		path string
		want []string
		not  string
	}{
		{done, []string{`"result":"done"`, `"of":"config"`, `"target":"orders"`}, "details"},
		{refused, []string{`"result":"denied"`}, `"effects"`},
		{lost, []string{`"result":"unknown"`, `"of":"config"`}, "details"},
	} {
		status, out := alice.do("GET", c.path, nil)
		if status != 200 {
			t.Fatalf("%s: %d %s", c.path, status, out)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("misses %s: %s", w, out)
			}
		}
		if strings.Contains(out, c.not) {
			t.Errorf("holds %s: %s", c.not, out)
		}
	}
	if status, _ := alice.do("GET", elsewhere, nil); status != 404 {
		t.Errorf("another cluster: %d", status)
	}
	if status, _ := bob.do("GET", done, nil); status != 403 {
		t.Errorf("reader: %d", status)
	}
}

func TestChronicleGestureSaysItsEffectsCut(t *testing.T) {
	r := sharedRolesRig(t)
	alice := r.must("alice", ldaptest.AlicePassword)
	c, _ := r.reg.Get("e")
	now := r.clk.Now().UnixMilli()
	res, err := r.st.Meta.Exec(`INSERT INTO audit(ts, actor, action, target, details) VALUES (?, 'carol', 'action.topic.config', 'e/orders', '{}')`, now-1000)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	for _, subject := range []string{"orders", "other"} {
		details := json.RawMessage(`{"audit_id":` + strconv.FormatInt(id, 10) + `}`)
		if ok, err := c.History().RecordEvent(context.Background(), store.EvTopicConfigChanged, store.SevInfo, subject, now-500, details); err != nil || !ok {
			t.Fatalf("record: %v %v", ok, err)
		}
	}
	path := "/api/v1/clusters/e/chronicle/gestures/" + strconv.FormatInt(id, 10)
	if status, out := alice.do("GET", path, nil); status != 200 || strings.Contains(out, `"partial"`) {
		t.Errorf("whole: %d %s", status, out)
	}
	defer func(n int) { effectsRead = n }(effectsRead)
	effectsRead = 1
	if status, out := alice.do("GET", path, nil); status != 200 || !strings.Contains(out, `"partial":true`) {
		t.Errorf("cut: %d %s", status, out)
	}
}
