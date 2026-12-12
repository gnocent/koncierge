package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// A base of before the step opens and migrates: its episodes read as closed in the usual way, and a new
// one reads its way of closing.
func TestSchemaRetireStepOnAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alert_episode(cluster, alert, kind, severity, opened_ms, closed_ms) VALUES ('c','p','k','warn',1,9)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(3000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	eps, err := st.EpisodesBetween(ctx, nil, 0, 100)
	if err != nil || len(eps) != 1 || eps[0].Closed != 9 || eps[0].ClosedBy != "" {
		t.Fatalf("%+v %v", eps, err)
	}
}

// A retired alert is forgotten and its episode closes as cut, with nothing put in the outbox of any channel;
// a usual end closes it with an empty closed_by.
func TestRetireAlertClosesTheEpisodeAsCutAndSendsNothing(t *testing.T) {
	ctx := context.Background()
	st, clk := episodeStore(t)
	a := Alert{Cluster: "c", ID: "rule_crossed:late", Kind: "rule_crossed", Severity: "warn", Items: []string{"g1"}, Total: 1, Since: 500, Notified: 900}
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	id, err := st.EnsureEpisode(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	outbox := countRows(t, st, `SELECT count(*) FROM alert_outbox`)
	clk.Set(time.UnixMilli(7000))
	had, err := st.RetireAlert(ctx, "c", a.ID)
	if err != nil || !had {
		t.Fatal(had, err)
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert`); n != 0 {
		t.Errorf("%d alerts left", n)
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert_outbox`); n != outbox {
		t.Errorf("%d messages queued by the retreat", n-outbox)
	}
	e, err := st.EpisodeByID(ctx, id)
	if err != nil || e.Closed != 7000 || e.ClosedBy != ClosedByRuleCut || len(e.Items) != 1 || e.Total != 1 {
		t.Fatalf("%+v %v", e, err)
	}
	// Nothing to retire: no error, and it says so.
	if had, err := st.RetireAlert(ctx, "c", a.ID); err != nil || had {
		t.Errorf("a second time: %v %v", had, err)
	}
	// The usual end of an alert closes with an empty closed_by.
	b := Alert{Cluster: "c", ID: "p2", Kind: "k", Severity: "warn", Since: 800}
	if err := st.PutAlert(ctx, b); err != nil {
		t.Fatal(err)
	}
	id2, _ := st.EnsureEpisode(ctx, b)
	if err := st.NotifyEnd(ctx, "c", "p2", nil, []byte(`{}`), 8000); err != nil {
		t.Fatal(err)
	}
	if e, err := st.EpisodeByID(ctx, id2); err != nil || e.Closed == 0 || e.ClosedBy != "" {
		t.Errorf("%+v %v", e, err)
	}
}

// The episodes that opened each day of a period, by kind: the oldest day first, a line of zeros for a kind with none,
// nothing of another cluster, nothing outside the period.
func TestEpisodeDaysCountsOpeningsByDayAndKind(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	const day = int64(24 * 3600 * 1000)
	from := 10 * day
	put := func(cluster, id, kind string, at int64) {
		t.Helper()
		a := Alert{Cluster: cluster, ID: id, Kind: kind, Severity: "warn", Since: at}
		if err := st.PutAlert(ctx, a); err != nil {
			t.Fatal(err)
		}
		if _, err := st.EnsureEpisode(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	put("c", "a", "disk_full", from+1)
	put("c", "b", "disk_full", from+2*day+5)
	put("c", "x", "disk_full", from+2*day+9)
	put("c", "d", "no_reader", from+4*day)
	put("c", "old", "disk_full", from-1)
	put("c", "late", "disk_full", from+5*day)
	put("other", "o", "disk_full", from+1)
	got, err := st.EpisodeDays(ctx, "c", []string{"disk_full", "no_reader", "quiet"}, from, 5)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]int{"disk_full": {1, 0, 2, 0, 0}, "no_reader": {0, 0, 0, 0, 1}, "quiet": {0, 0, 0, 0, 0}}
	for k, w := range want {
		if len(got[k]) != 5 {
			t.Fatalf("%s: %v", k, got[k])
		}
		for i := range w {
			if got[k][i] != w[i] {
				t.Errorf("%s: %v, want %v", k, got[k], w)
				break
			}
		}
	}
}
