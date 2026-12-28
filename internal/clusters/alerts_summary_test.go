package clusters

import (
	"encoding/json"
	"reflect"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func alertFor(id, kind, severity string, opened int64) alertView {
	a := alertView{Alert: store.Alert{Cluster: "demo", ID: id, Kind: kind, Severity: severity}}
	if opened != 0 {
		a.Episode = &alertEpisodeOut{Opened: opened}
	}
	return a
}

func TestSummaryOfTheAlertsGoingOn(t *testing.T) {
	taken := alertFor("taken", diag.KindDiskFull, diag.Severe, 10)
	taken.Episode.Taken = &takenOut{By: "ann"}
	silenced := alertFor("silenced", diag.KindDiskFull, diag.Severe, 11)
	silenced.Silenced, silenced.Silence = true, &alerts.Cover{}
	expected := alertFor("expected", diag.KindOffline, diag.Severe, 12)
	expected.Expected = &alerts.Expectation{}
	late := alertFor("late", diag.KindGrowingLag, "warn", 13)
	older := alertFor("older", diag.KindGrowingLag, "warn", 9)
	late.Follows, older.Follows = &followsOut{Episode: 1}, &followsOut{Episode: 2}
	taken.Follows = &followsOut{Episode: 2}
	waiting := alertFor("waiting", diag.KindDiskFull, diag.Severe, 0)
	gone := alertFor("gone", diag.KindDiskFull, diag.Severe, 8)
	gone.Gone, gone.Follows = 100, &followsOut{Episode: 1}
	open := []alertEpisodeOut{{Seen: []store.Seen{{User: "me"}}}, {Seen: []store.Seen{{User: "other"}}}, {}}
	roots := []store.Episode{
		{ID: 1, Kind: diag.KindBrokerLost, Subject: "7", Items: []string{"7"}, Total: 1, Opened: 5, Closed: 50, TakenBy: "ann"},
		{ID: 2, Kind: diag.KindRackLost, Subject: "dc-b", Total: 1, Opened: 6},
	}
	got := summarizeNow(&Cluster{}, []alertView{taken, silenced, expected, late, older, waiting, gone}, open, "me", roots, lastReads{})
	want := &alertsNow{Open: 5, Severe: 3, Untaken: 2, Unseen: 2, Silenced: 1, Waiting: 1, Closing: 1, First: "older",
		Causes: []nowCause{
			{causeOut{Episode: 2, Kind: diag.KindRackLost, Object: alertObject{Kind: "rack", Name: "dc-b", N: 1}, At: 6, Followers: 2}, false},
			{causeOut{Episode: 1, Kind: diag.KindBrokerLost, Object: objectOf(&Cluster{}, roots[0]), At: 5, End: 50, Followers: 1}, true},
		}}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("summary:\n got %s\nwant %s", g, w)
	}
	if got := summarizeNow(&Cluster{}, []alertView{waiting, taken}, nil, "me", nil, lastReads{}); got.First != "taken" || got.Untaken != 0 {
		t.Errorf("all taken: %+v", got)
	}
	if got := summarizeNow(&Cluster{}, []alertView{waiting, gone}, nil, "me", nil, lastReads{}); got.First != "" || got.Open != 0 || got.Frozen != nil {
		t.Errorf("nothing open: %+v", got)
	}
}

// The history that takes no write comes first, episode or not; then what says that the cluster is not read, which
// freezes what is shown.
func TestSummaryFirstAndFrozen(t *testing.T) {
	severe := alertFor("severe", diag.KindOffline, diag.Severe, 1)
	failed := alertFor(diag.KindCollectionFailed, diag.KindCollectionFailed, diag.Severe, 20)
	positions := alertFor(diag.KindCollectionFailed+":offsets", diag.KindCollectionFailed, diag.Severe, 20)
	changed := alertFor(diag.KindClusterChanged, diag.KindClusterChanged, diag.Severe, 20)
	storage := alertFor(diag.KindStorageFailed, diag.KindStorageFailed, diag.Severe, 0)
	reads := lastReads{all: 100, groups: 200}
	for name, c := range map[string]struct {
		list   []alertView
		first  string
		frozen *frozenOut
	}{
		"storage":    {[]alertView{severe, failed, storage}, storage.ID, &frozenOut{100, "all"}},
		"collection": {[]alertView{severe, failed}, failed.ID, &frozenOut{100, "all"}},
		"changed":    {[]alertView{severe, changed}, changed.ID, &frozenOut{100, "all"}},
		"positions":  {[]alertView{severe, positions}, positions.ID, &frozenOut{200, "groups"}},
		"both":       {[]alertView{failed, positions}, failed.ID, &frozenOut{100, "all"}},
		"waiting":    {[]alertView{severe, alertFor(diag.KindCollectionFailed, diag.KindCollectionFailed, diag.Severe, 0)}, severe.ID, &frozenOut{100, "all"}},
		"calm":       {[]alertView{severe}, severe.ID, nil},
	} {
		got := summarizeNow(&Cluster{}, c.list, nil, "me", nil, reads)
		if got.First != c.first || !reflect.DeepEqual(got.Frozen, c.frozen) {
			t.Errorf("%s: first %q frozen %+v", name, got.First, got.Frozen)
		}
	}
}

// The summary is that of one cluster: without one, there is none.
func TestAlertListGivesTheSummaryOfOneCluster(t *testing.T) {
	r := newRig(t)
	root := r.openEp("demo", "rack_lost:dc-b", 1000)
	child := r.openEp("demo", "p1", 2000)
	st := r.server.Store()
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET kind = ? WHERE id = ?`, diag.KindRackLost, root); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Meta.Exec(`UPDATE alert SET kind = ? WHERE id = 'rack_lost:dc-b'`, diag.KindRackLost); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET root = ?, kind = ? WHERE id = ?`, root, diag.KindGrowingLag, child); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Summary *alertsNow `json:"summary"`
	}
	if s := r.get("/api/v1/alerts?cluster=demo", &out); s != 200 || out.Summary == nil {
		t.Fatal(s, out.Summary)
	}
	if m := out.Summary; m.Open != 2 || m.Unseen != 2 || len(m.Causes) != 1 || m.Causes[0].Episode != root || m.Causes[0].Followers != 1 {
		t.Errorf("summary: %+v", m)
	}
	out.Summary = nil
	if s := r.get("/api/v1/alerts", &out); s != 200 || out.Summary != nil {
		t.Errorf("no cluster: %d %+v", s, out.Summary)
	}
}

// The history is judged at the end of its period: what closed, was taken or seen later is not said.
func TestSummaryOfTheHistory(t *testing.T) {
	const to = int64(1000)
	object := &alertObject{Kind: "topic", Name: "t", N: 1}
	ep := func(alert string, closed int64) alertEpisodeOut {
		return alertEpisodeOut{Alert: alert, Kind: diag.KindDiskFull, Severity: "warn", Object: object, Closed: closed}
	}
	open := ep("a", 0)
	open.Severity, open.Follows = diag.Severe, &followsOut{Episode: 1}
	later := ep("a", 2000) // closed after to: going on at to
	later.ResolvedAlone, later.Follows = true, &followsOut{Episode: 1}
	alone := ep("a", 500)
	alone.ResolvedAlone, alone.Seen = true, []store.Seen{{User: "ann", At: 1500}}
	seen := ep("b", 600)
	seen.Seen = []store.Seen{{User: "ann", At: 550}}
	seen.Silences = []episodeSilenceOut{{From: 400, Until: 700}}
	twice := ep("b", 700)
	twice.Silences = []episodeSilenceOut{{From: 1200, Until: 1300}}
	sent := ep("c", 800) // told, then silenced: something left
	sent.Notified, sent.Silences = 450, []episodeSilenceOut{{From: 500, Until: 900}}
	roots := []store.Episode{{ID: 1, Kind: diag.KindRackLost, Subject: "dc-b", Total: 1, Opened: 5, Closed: 3000}}
	if got := summarizePast(&Cluster{}, []alertEpisodeOut{sent}, nil, to); got.Silenced != 0 {
		t.Errorf("an episode sent before its silence is counted silenced: %d", got.Silenced)
	}
	got := summarizePast(&Cluster{}, []alertEpisodeOut{open, later, alone, seen, twice}, roots, to)
	want := &alertsPast{Total: 5, Open: 2, OpenSevere: 1, Closed: 3, ClosedUnseen: 2, Alone: 1, Silenced: 1,
		Cause:     &causeOut{Episode: 1, Kind: diag.KindRackLost, Object: alertObject{Kind: "rack", Name: "dc-b", N: 1}, At: 5, Followers: 2},
		Recurring: &recurring{Alert: "a", Kind: diag.KindDiskFull, Object: *object, N: 3, Alone: 1}}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("summary:\n got %s\nwant %s", g, w)
	}
	if got := summarizePast(&Cluster{}, []alertEpisodeOut{seen, twice}, nil, to); got.Recurring != nil || got.Cause != nil {
		t.Errorf("twice is not recurring: %+v", got)
	}
}

func TestAlertHistoryGivesTheSummaryOfOneCluster(t *testing.T) {
	r := newRig(t)
	now := r.clk.Now().UnixMilli()
	r.openEp("demo", "p1", now-1000)
	var out struct {
		Summary *alertsPast `json:"summary"`
	}
	if s := r.get("/api/v1/alerts/history?cluster=demo", &out); s != 200 || out.Summary == nil {
		t.Fatal(s, out.Summary)
	}
	if m := out.Summary; m.Total != 1 || m.Open != 1 || m.OpenSevere != 1 {
		t.Errorf("summary: %+v", m)
	}
	out.Summary = nil
	if s := r.get("/api/v1/alerts/history", &out); s != 200 || out.Summary != nil {
		t.Errorf("no cluster: %d %+v", s, out.Summary)
	}
}
