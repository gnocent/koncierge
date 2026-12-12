package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func episodeStore(t *testing.T) (*Store, *clock.Manual) {
	t.Helper()
	clk := clock.NewManual(time.UnixMilli(1000))
	st, err := Open(context.Background(), t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func countRows(t *testing.T, st *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.Meta.QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Ensuring an episode twice makes one; the worst severity and the biggest count stay.
func TestEpisodeEnsureOnce(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	a := Alert{Cluster: "c", ID: "p1", Kind: "k", Severity: "warn", Items: []string{"a"}, Total: 1, Since: 500}
	id1, err := st.EnsureEpisode(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	a.Severity, a.Total = "severe", 3
	id2, err := st.EnsureEpisode(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	a.Severity, a.Total = "info", 2
	id3, err := st.EnsureEpisode(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if id1 == 0 || id1 != id2 || id1 != id3 {
		t.Fatalf("ids %d %d %d", id1, id2, id3)
	}
	var sev string
	var peak int
	var opened int64
	if err := st.Meta.QueryRowContext(ctx, `SELECT severity, total_peak, opened_ms FROM alert_episode WHERE id = ?`, id1).Scan(&sev, &peak, &opened); err != nil {
		t.Fatal(err)
	}
	if sev != "severe" || peak != 3 || opened != 500 {
		t.Errorf("got %s %d %d", sev, peak, opened)
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert_episode`); n != 1 {
		t.Errorf("%d episodes", n)
	}
}

// The close keeps the objects, the count, the diagnosis and the comment, and a new opening is a new episode.
func TestEpisodeCloseKeepsWhatTheAlertHeld(t *testing.T) {
	ctx := context.Background()
	st, clk := episodeStore(t)
	a := Alert{Cluster: "c", ID: "p1", Kind: "k", Severity: "warn", Items: []string{"a", "b"}, Total: 2, Since: 500, Diagnosis: &Diagnosis{Summary: "why"}}
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	first, err := st.EnsureEpisode(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.SetComment(ctx, "c", "p1", 500, &Comment{Text: "said", Model: "m"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := st.NotifyAlert(ctx, a, nil, []byte(`{}`), 900); err != nil {
		t.Fatal(err)
	}
	clk.Set(time.UnixMilli(5000))
	if err := st.NotifyEnd(ctx, "c", "p1", nil, []byte(`{}`), 5000); err != nil {
		t.Fatal(err)
	}
	var items, diagnosis, comment string
	var total int
	var notified, closed int64
	if err := st.Meta.QueryRowContext(ctx, `SELECT items, diagnosis, comment, total, notified_ms, closed_ms FROM alert_episode WHERE id = ?`, first).Scan(&items, &diagnosis, &comment, &total, &notified, &closed); err != nil {
		t.Fatal(err)
	}
	if items != `["a","b"]` || total != 2 || notified != 900 || closed != 5000 {
		t.Errorf("got %s %d %d %d", items, total, notified, closed)
	}
	if diagnosis == "" || comment == "" {
		t.Errorf("diagnosis %q comment %q", diagnosis, comment)
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert`); n != 0 {
		t.Errorf("%d alerts left", n)
	}
	// The problem comes back: a second episode.
	a.Since = 6000
	second, err := st.EnsureEpisode(ctx, a)
	if err != nil || second == first {
		t.Fatal(second, first, err)
	}
}

// An alert that nobody heard of is deleted: an episode it had (under a silence) closes with it.
func TestEpisodeCloseOfASilencedAlert(t *testing.T) {
	ctx := context.Background()
	st, clk := episodeStore(t)
	a := Alert{Cluster: "c", ID: "p1", Kind: "k", Severity: "warn", Since: 500, Gone: 700}
	st.PutAlert(ctx, a)
	id, _ := st.EnsureEpisode(ctx, a)
	clk.Set(time.UnixMilli(9000))
	if err := st.DeleteAlert(ctx, "c", "p1"); err != nil {
		t.Fatal(err)
	}
	var closed, notified int64
	st.Meta.QueryRowContext(ctx, `SELECT closed_ms, notified_ms FROM alert_episode WHERE id = ?`, id).Scan(&closed, &notified)
	if closed != 700 || notified != 0 {
		t.Errorf("closed %d notified %d", closed, notified)
	}
}

// A base of before the step opens and migrates: the three tables exist and hold nothing.
func TestSchemaEpisodeStepOnAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alert(cluster, id, kind, severity, since) VALUES ('c','p','k','warn',1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(3)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, tb := range []string{"alert_episode", "alert_seen", "alert_delivery"} {
		if n := countRows(t, st, `SELECT count(*) FROM `+tb); n != 0 {
			t.Errorf("%s: %d", tb, n)
		}
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert`); n != 1 {
		t.Errorf("alert lost")
	}
}

func TestEpisodeReadOpenAndBetween(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	live := Alert{Cluster: "c", ID: "live", Kind: "k", Severity: "warn", Items: []string{"x"}, Total: 1, Since: 100, Diagnosis: &Diagnosis{Summary: "now"}}
	st.PutAlert(ctx, live)
	st.EnsureEpisode(ctx, live)
	live.Items, live.Total = []string{"x", "y"}, 2
	st.PutAlert(ctx, live) // the live row moves on, the episode reads it
	for i, id := range []string{"old1", "old2"} {
		a := Alert{Cluster: "c", ID: id, Kind: "k", Severity: "severe", Items: []string{id}, Total: 1, Since: int64(10 + i)}
		st.PutAlert(ctx, a)
		st.EnsureEpisode(ctx, a)
		st.NotifyEnd(ctx, "c", id, nil, []byte(`{}`), int64(200+i*400))
	}
	other := Alert{Cluster: "d", ID: "o", Kind: "k", Severity: "info", Since: 50}
	st.PutAlert(ctx, other)
	st.EnsureEpisode(ctx, other)

	open, err := st.OpenEpisodes(ctx, []string{"c"})
	if err != nil || len(open) != 1 || open[0].Alert != "live" || open[0].Total != 2 || len(open[0].Items) != 2 || open[0].Diagnosis == nil {
		t.Fatalf("%+v %v", open, err)
	}
	if all, _ := st.OpenEpisodes(ctx, nil); len(all) != 2 {
		t.Errorf("all: %d", len(all))
	}
	// old1 closed at 200, old2 at 600: a period from 300 holds old2 and the ones still open.
	got, err := st.EpisodesBetween(ctx, []string{"c"}, 300, 1000)
	if err != nil || len(got) != 2 || got[0].Alert != "live" || got[1].Alert != "old2" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := st.EpisodesBetween(ctx, []string{"c"}, 0, 50); len(got) != 2 { // old1 and old2 opened before 50
		t.Errorf("early: %d", len(got))
	}
	e, err := st.EpisodeByID(ctx, got[1].ID)
	if err != nil || e.Closed != 600 || len(e.Items) != 1 {
		t.Fatalf("%+v %v", e, err)
	}
	if _, err := st.EpisodeByID(ctx, 9999); err != ErrNotFound {
		t.Errorf("err %v", err)
	}
}

func TestEpisodePrune(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	var ids []int64
	for i, id := range []string{"a", "b", "c"} {
		a := Alert{Cluster: "c", ID: id, Kind: "k", Severity: "warn", Since: 1}
		st.PutAlert(ctx, a)
		n, _ := st.EnsureEpisode(ctx, a)
		ids = append(ids, n)
		st.Meta.Exec(`INSERT INTO alert_seen VALUES (?, 'u', 1)`, n)
		st.Meta.Exec(`INSERT INTO alert_delivery(episode, channel) VALUES (?, 'webhook')`, n)
		if i < 2 {
			st.NotifyEnd(ctx, "c", id, nil, []byte(`{}`), int64(100*(i+1)))
		}
	}
	n, err := st.PruneEpisodes(ctx, 150)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if c := countRows(t, st, `SELECT count(*) FROM alert_episode`); c != 2 {
		t.Errorf("episodes %d", c)
	}
	// The one that went took its views and its deliveries; the others kept theirs, the open one too.
	if c := countRows(t, st, `SELECT count(*) FROM alert_seen`); c != 2 {
		t.Errorf("seen %d", c)
	}
	if c := countRows(t, st, `SELECT count(*) FROM alert_delivery WHERE episode = ?`, ids[0]); c != 0 {
		t.Errorf("deliveries of the pruned %d", c)
	}
	if n, _ := st.PruneEpisodes(ctx, 1<<40); n != 1 { // the open one never goes
		t.Errorf("second prune %d", n)
	}
}

func openEpisode(t *testing.T, st *Store, cluster, id string) int64 {
	t.Helper()
	a := Alert{Cluster: cluster, ID: id, Kind: "k", Severity: "warn", Since: 1}
	if err := st.PutAlert(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	n, err := st.EnsureEpisode(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeenIsNotedOncePerPerson(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	id := openEpisode(t, st, "c", "p")
	if first, err := st.MarkSeen(ctx, id, "ann", 10); err != nil || !first {
		t.Fatal(first, err)
	}
	if first, err := st.MarkSeen(ctx, id, "ann", 20); err != nil || first {
		t.Fatal("second view counted", first, err)
	}
	st.MarkSeen(ctx, id, "bob", 15)
	if _, err := st.MarkSeen(ctx, 777, "ann", 10); err != ErrNotFound {
		t.Errorf("unknown episode: %v", err)
	}
	got, err := st.SeenBy(ctx, []int64{id})
	if err != nil || len(got[id]) != 2 || got[id][0] != (Seen{"ann", 10}) || got[id][1].User != "bob" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestTakeRefusesAllForAnotherClusterOrAClosedOne(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	a := openEpisode(t, st, "A", "p1")
	a2 := openEpisode(t, st, "A", "p2")
	b := openEpisode(t, st, "B", "p1")
	closed := openEpisode(t, st, "A", "p3")
	st.NotifyEnd(ctx, "A", "p3", nil, []byte(`{}`), 5)

	for name, ids := range map[string][]int64{"another cluster": {a, b}, "closed": {a, closed}, "unknown": {a, 999}} {
		if _, err := st.TakeEpisodes(ctx, "A", ids, "ann", "mine", 10); err != ErrNotTakeable {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert_episode WHERE taken_by != ''`); n != 0 {
		t.Fatalf("something was taken: %d", n)
	}
	n, err := st.TakeEpisodes(ctx, "A", []int64{a, a2, a}, "ann", "on it", 10)
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	// Another person takes over.
	if _, err := st.TakeEpisodes(ctx, "A", []int64{a}, "bob", "me now", 20); err != nil {
		t.Fatal(err)
	}
	e, _ := st.EpisodeByID(ctx, a)
	if e.TakenBy != "bob" || e.TakenNote != "me now" || e.Taken != 20 {
		t.Errorf("%+v", e)
	}
	if c, err := st.EpisodeCluster(ctx, b); err != nil || c != "B" {
		t.Errorf("%s %v", c, err)
	}
}
