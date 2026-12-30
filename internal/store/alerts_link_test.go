package store

import (
	"context"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The migration of the link is found by its content, not by its place: other lots add steps after it.
func linkStep(t *testing.T) int {
	t.Helper()
	for i, step := range metaSchema {
		if strings.Contains(step, "ALTER TABLE alert ADD COLUMN link") {
			return i
		}
	}
	t.Fatal("the migration of the link is not in the schema")
	return 0
}

// A base of before the link opens and migrates: its alerts and episodes read with no link and no root.
func TestSchemaLinkStepOnAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:linkStep(t)]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alert(cluster, id, kind, severity, since) VALUES ('c','p','k','warn',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alert_episode(cluster, alert, kind, severity, opened_ms) VALUES ('c','p','k','warn',1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(3)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	as, err := st.Alerts(ctx, "c")
	if err != nil || len(as) != 1 || !as[0].Link.IsZero() {
		t.Fatalf("%+v %v", as, err)
	}
	eps, err := st.OpenEpisodes(ctx, nil)
	if err != nil || len(eps) != 1 || eps[0].Root != 0 || eps[0].RootOf != 0 {
		t.Fatalf("%+v %v", eps, err)
	}
}

// The link is read as it was written, also after a restart; an alert with no link writes none.
func TestAlertLinkRoundTrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(1000)))
	if err != nil {
		t.Fatal(err)
	}
	link := AlertLink{Brokers: []int32{4, 5}, Channels: []string{"hook"}, Opened: 7, Root: "rack_lost:dc-b", Episode: 3, Touch: 2, Of: 3, At: 9,
		Held: []string{"mail"}, HeldMore: []string{"hook"}}
	st.PutAlert(ctx, Alert{Cluster: "c", ID: "a", Kind: "k", Severity: "warn", Since: 1, Link: link})
	st.PutAlert(ctx, Alert{Cluster: "c", ID: "b", Kind: "k", Severity: "warn", Since: 2})
	st.Close()
	st, err = Open(ctx, dir, clock.NewManual(time.UnixMilli(2000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	as, _ := st.Alerts(ctx, "c")
	if len(as) != 2 || !reflect.DeepEqual(as[0].Link, link) || !as[1].Link.IsZero() {
		t.Fatalf("%+v", as)
	}
	var raw string
	st.Meta.QueryRowContext(ctx, `SELECT link FROM alert WHERE id = 'b'`).Scan(&raw)
	if raw != "" {
		t.Errorf("link written for an alert with none: %q", raw)
	}
}

// The episode carries the root of the alert, keeps it when the alert stops saying it, and keeps it closed.
func TestEpisodeCarriesItsRoot(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	a := Alert{Cluster: "c", ID: "lag", Kind: "growing_lag", Severity: "warn", Since: 500, Link: AlertLink{Root: "r", Episode: 12, Touch: 3, Of: 4}}
	id, err := st.EnsureEpisode(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	a.Link = AlertLink{}
	if id2, _ := st.EnsureEpisode(ctx, a); id2 != id {
		t.Fatalf("ids %d %d", id, id2)
	}
	st.PutAlert(ctx, a)
	st.NotifyEnd(ctx, "c", "lag", nil, []byte(`{}`), 900)
	e, err := st.EpisodeByID(ctx, id)
	if err != nil || e.Root != 12 || e.RootTouch != 3 || e.RootOf != 4 || e.Closed == 0 {
		t.Fatalf("%+v %v", e, err)
	}
}

func start(cluster, id string, episode int64) []byte {
	return []byte(`{"cluster":"` + cluster + `","id":"` + id + `","phase":"start","episode":` + epnum(episode) + `}`)
}

func epnum(n int64) string { return strconv.FormatInt(n, 10) }

func epochOf(t *testing.T, st *Store, id int64) (notified int64) {
	t.Helper()
	st.Meta.QueryRowContext(context.Background(), `SELECT notified_ms FROM alert_episode WHERE id = ?`, id).Scan(&notified)
	return
}

// Everything held: the start is in the journal once, the episode has no date; the release dates it, adds nothing
// to the journal and queues the start.
func TestReleaseDatesTheFirstMessage(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	a := Alert{Cluster: "c", ID: "lag", Kind: "growing_lag", Severity: "warn", Since: 500, Notified: 600,
		Link: AlertLink{Root: "r", Episode: 1, Touch: 1, Of: 1, Held: []string{"hook"}}}
	id, _ := st.EnsureEpisode(ctx, a)
	if err := st.NotifyAlert(ctx, a, nil, start("c", "lag", id), 600); err != nil {
		t.Fatal(err)
	}
	if n := epochOf(t, st, id); n != 0 {
		t.Fatalf("notified %d while everything is held", n)
	}
	if ok, _ := st.StartStands(ctx, id, "hook"); ok {
		t.Fatal("a held start stands")
	}
	a.Link.Held = nil
	if err := st.ReleaseAlert(ctx, a, []string{"hook"}, start("c", "lag", id), 900); err != nil {
		t.Fatal(err)
	}
	if n := epochOf(t, st, id); n != 900 {
		t.Errorf("notified %d", n)
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert_event`); n != 1 {
		t.Errorf("%d journal lines", n)
	}
	if n := countRows(t, st, `SELECT count(*) FROM alert_outbox`); n != 1 {
		t.Errorf("%d queued", n)
	}
	if ok, _ := st.StartStands(ctx, id, "hook"); !ok {
		t.Error("a queued start does not stand")
	}
	if ok, _ := st.StartStands(ctx, id, "mail"); ok {
		t.Error("stands on another channel")
	}
}

// With a channel served, or with no channel configured, the first start dates the episode as before.
func TestNotifiedIsDatedUnlessAllIsHeld(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	served := Alert{Cluster: "c", ID: "s", Kind: "k", Severity: "warn", Since: 1, Link: AlertLink{Root: "r", Held: []string{"mail"}}}
	none := Alert{Cluster: "c", ID: "n", Kind: "k", Severity: "warn", Since: 1}
	ids := map[string]int64{}
	for _, a := range []Alert{served, none} {
		ids[a.ID], _ = st.EnsureEpisode(ctx, a)
	}
	st.NotifyAlert(ctx, served, []string{"hook"}, start("c", "s", ids["s"]), 700)
	st.NotifyAlert(ctx, none, nil, start("c", "n", ids["n"]), 710)
	if epochOf(t, st, ids["s"]) != 700 || epochOf(t, st, ids["n"]) != 710 {
		t.Errorf("%d %d", epochOf(t, st, ids["s"]), epochOf(t, st, ids["n"]))
	}
}

// A start received stands; one given up (its line gone from the queue, nothing received) does not.
func TestStartStandsReceivedOrQueued(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	a := Alert{Cluster: "c", ID: "root", Kind: "rack_lost", Severity: "severe", Since: 1}
	id, _ := st.EnsureEpisode(ctx, a)
	st.NotifyAlert(ctx, a, []string{"hook", "mail"}, start("c", "root", id), 10)
	out, _ := st.Due(ctx, 10, 10)
	for _, o := range out {
		if o.Channel == "hook" {
			st.RecordDelivery(ctx, id, "hook", 20, "")
		}
		st.Sent(ctx, o.ID)
	}
	if ok, _ := st.StartStands(ctx, id, "hook"); !ok {
		t.Error("a received start does not stand")
	}
	if ok, _ := st.StartStands(ctx, id, "mail"); ok {
		t.Error("an abandoned start stands")
	}
	if ok, _ := st.StartStands(ctx, id+99, "hook"); ok {
		t.Error("stands for an unknown episode")
	}
}

// The measures that an alert lost are part of its link: none of them alone is an empty link.
func TestAlertLinkWithOnlyItsMeasuresIsNotEmpty(t *testing.T) {
	for _, l := range []AlertLink{{Mute: 1}, {MuteAll: true}, {MuteAt: 5}} {
		if l.IsZero() {
			t.Errorf("%+v", l)
		}
	}
	if !(AlertLink{}).IsZero() {
		t.Error("an empty link")
	}
}
