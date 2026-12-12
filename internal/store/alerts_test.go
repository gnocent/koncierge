package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// An alert notified by an older version holds as told what it showed then: the
// update must not ring for what was already sent.
func TestToldOfAnOlderAlert(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:2]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alert(cluster, id, kind, severity, items, total, since, notified) VALUES
		('c', 'heard', 'k', 'warn', '["a","b"]', 2, 1, 2), ('c', 'none', 'k', 'warn', 'null', 0, 1, 2), ('c', 'waiting', 'k', 'warn', '["a"]', 1, 1, 0)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(3)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	alerts, err := st.Alerts(ctx, "c")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Told{"heard": {Severity: "warn", Total: 2, Items: []string{"a", "b"}}, "none": {Severity: "warn"}, "waiting": {}}
	for _, a := range alerts {
		if !reflect.DeepEqual(a.Told, want[a.ID]) {
			t.Errorf("%s: %+v", a.ID, a.Told)
		}
	}
}

// The kinds that called the rack a datacenter, written by an older version,
// read under their new name: the alerts and their ids, the silences and the
// notifications waiting. The rest stays, the audit trail above all.
func TestRackKindsOfAnOlderVersion(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:4]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
INSERT INTO alert(cluster, id, kind, severity, subject, items, total, since) VALUES
  ('c', 'datacenter_lost:dc-a', 'datacenter_lost', 'severe', 'dc-a', '["t"]', 1, 1),
  ('c', 'exposed_datacenter', 'exposed_datacenter', 'warn', '', '["t"]', 1, 1),
  ('c', 'machine_lost:kafka-a', 'machine_lost', 'severe', 'kafka-a', '["t"]', 1, 1);
INSERT INTO alert_silence(cluster, object, until, author, created) VALUES
  ('c', 'datacenter_lost', 10, 'alice', 1), ('c', 'exposed_datacenter', 10, 'alice', 1), ('c', 'dc-a', 10, 'alice', 1);
INSERT INTO alert_outbox(channel, payload, next_at) VALUES
  ('webhook', '{"cluster":"c","id":"datacenter_lost:dc-a","kind":"datacenter_lost","severity":"severe","subject":"dc-a","phase":"start","since":1,"at":1,"total":1}', 1),
  ('webhook', '{"cluster":"c","id":"exposed_datacenter","kind":"exposed_datacenter","severity":"warn","phase":"start","since":1,"at":1,"total":1}', 2);
INSERT INTO audit(ts, actor, action, target, details) VALUES
  (1, 'system', 'alert.sent', 'c/datacenter_lost:dc-a', '{"channel":"webhook","kind":"datacenter_lost","phase":"start","severity":"severe"}'),
  (2, 'system', 'alert.failed', 'c/exposed_datacenter', '{"channel":"mail","kind":"exposed_datacenter","phase":"start","severity":"warn"}'),
  (3, 'alice', 'alert.silence', 'c/datacenter_lost', '{"reason":"","until":10}'),
  (4, 'alice', 'alert.silence', 'c/dc-a', '{"reason":"","until":10}')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(5)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	alerts, err := st.Alerts(ctx, "c")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, a := range alerts {
		kinds[a.ID] = a.Kind + " " + a.Subject
	}
	if want := map[string]string{"rack_lost:dc-a": "rack_lost dc-a", "exposed_rack": "exposed_rack ", "machine_lost:kafka-a": "machine_lost kafka-a"}; !reflect.DeepEqual(kinds, want) {
		t.Errorf("alerts: %v", kinds)
	}

	silences, err := st.Silences(ctx, "c", 5)
	if err != nil {
		t.Fatal(err)
	}
	var objects []string
	for _, s := range silences {
		objects = append(objects, s.Object)
	}
	slices.Sort(objects)
	if want := []string{"dc-a", "exposed_rack", "rack_lost"}; !slices.Equal(objects, want) {
		t.Errorf("silences: %v", objects)
	}

	due, err := st.Due(ctx, 5, 10)
	if err != nil {
		t.Fatal(err)
	}
	var sent []string
	for _, o := range due {
		var n struct{ ID, Kind, Subject, Phase string }
		if err := json.Unmarshal(o.Payload, &n); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, n.ID+" "+n.Kind+" "+n.Subject+" "+n.Phase)
	}
	if want := []string{"rack_lost:dc-a rack_lost dc-a start", "exposed_rack exposed_rack  start"}; !slices.Equal(sent, want) {
		t.Errorf("outbox: %q", sent)
	}

	entries, err := st.Audits(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var journal []string
	for _, e := range entries {
		var d struct{ Kind string }
		if err := json.Unmarshal(e.Details, &d); err != nil {
			t.Fatal(err)
		}
		journal = append(journal, e.Action+" "+e.Target+" "+d.Kind)
	}
	want := []string{"alert.silence c/dc-a ", "alert.silence c/datacenter_lost ", "alert.failed c/exposed_datacenter exposed_datacenter", "alert.sent c/datacenter_lost:dc-a datacenter_lost"}
	if !slices.Equal(journal, want) {
		t.Errorf("journal: %q", journal)
	}
}

// The notifications held by an earlier one of their alert are found through
// the index, not by reading the outbox whole for each one.
func TestDueSearchesTheOutboxByAlert(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir(), clock.NewManual(time.UnixMilli(1)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var plan []string
	err = queryRows(ctx, st.rdb, `EXPLAIN QUERY PLAN `+dueQuery, []any{1, 1, 10}, func(r *sql.Rows) error {
		var id, parent, unused int
		var detail string
		if err := r.Scan(&id, &parent, &unused, &detail); err != nil {
			return err
		}
		plan = append(plan, detail)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The three columns of the alert are keys of the search, not filters.
	want := "SEARCH w USING INDEX alert_outbox_alert (channel=? AND <expr>=? AND <expr>=?"
	if !slices.ContainsFunc(plan, func(s string) bool { return strings.HasPrefix(s, want) }) {
		t.Errorf("plan: %q", plan)
	}
}
