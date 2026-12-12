package clusters

import (
	"testing"

	"koncierge/internal/store"
)

type episodeJSON struct {
	ID            int64  `json:"id"`
	Ref           string `json:"ref"`
	Cluster       string `json:"cluster"`
	Alert         string `json:"alert"`
	Status        string `json:"status"`
	ResolvedAlone bool   `json:"resolved_alone"`
	Closed        int64  `json:"closed"`
	ClosedBy      string `json:"closed_by"`
	Items         []string
	Taken         *struct {
		By   string `json:"by"`
		Note string `json:"note"`
	} `json:"taken"`
	Seen       []store.Seen `json:"seen"`
	Deliveries []struct {
		Channel string `json:"channel"`
		Error   string `json:"error"`
		NextTry int64  `json:"next_try"`
	} `json:"deliveries"`
	Diagnosis *store.Diagnosis `json:"diagnosis"`
	Comment   *store.Comment   `json:"comment"`
}

// openEp makes an alert and its episode in the store of the server.
func (r *rig) openEp(cluster, id string, since int64) int64 {
	r.t.Helper()
	st := r.server.Store()
	a := store.Alert{Cluster: cluster, ID: id, Kind: "machine_lost", Severity: "severe", Subject: id, Items: []string{id}, Total: 1, Since: since,
		Diagnosis: &store.Diagnosis{Summary: "the machine is lost"}}
	if err := st.PutAlert(r.ctx, a); err != nil {
		r.t.Fatal(err)
	}
	n, err := st.EnsureEpisode(r.ctx, a)
	if err != nil {
		r.t.Fatal(err)
	}
	return n
}

func TestAlertListCarriesItsEpisode(t *testing.T) {
	r := newRig(t)
	now := r.clk.Now().UnixMilli()
	id := r.openEp("demo", "p1", now-1000)
	st := r.server.Store()
	st.MarkSeen(r.ctx, id, "ann", now)
	st.Meta.Exec(`INSERT INTO alert_delivery(episode, channel, first_ms, last_ms, sent, error_class, error_ms) VALUES (?, 'webhook', 5, 6, 2, 'timeout', 7)`, id)
	var out struct {
		Items []struct {
			store.Alert
			Worse    int64        `json:"worse"`
			Silenced bool         `json:"silenced"`
			Episode  *episodeJSON `json:"episode"`
		} `json:"items"`
		Channels []string `json:"channels"`
		MinMs    *int64   `json:"min_duration_ms"`
	}
	if status := r.get("/api/v1/alerts?cluster=demo", &out); status != 200 {
		t.Fatal(status)
	}
	if len(out.Items) != 1 || out.MinMs == nil {
		t.Fatalf("%+v", out)
	}
	a := out.Items[0]
	if a.ID != "p1" || a.Kind != "machine_lost" || a.Diagnosis == nil || a.Episode == nil {
		t.Fatalf("existing fields or episode lost: %+v", a)
	}
	e := a.Episode
	if e.ID != id || e.Ref != "a-"+itoa(id) || e.Status != "seen" || len(e.Seen) != 1 || e.Seen[0].User != "ann" {
		t.Errorf("episode %+v", e)
	}
	if len(e.Deliveries) != 1 || e.Deliveries[0].Error != "timeout" {
		t.Errorf("deliveries %+v", e.Deliveries)
	}
	if len(e.Items) != 0 || e.Diagnosis != nil {
		t.Errorf("the episode of the list repeats what the alert holds: %+v", e)
	}
}

func TestAlertHistoryAndEpisode(t *testing.T) {
	r := newRig(t)
	now := r.clk.Now().UnixMilli()
	st := r.server.Store()
	alone := r.openEp("demo", "alone", now-7_200_000)
	taken := r.openEp("demo", "taken", now-7_200_000)
	r.openEp("demo", "live", now-3_600_000)
	st.SetComment(r.ctx, "demo", "alone", now-7_200_000, &store.Comment{Text: "it passed", Model: "m"})
	if _, err := st.TakeEpisodes(r.ctx, "demo", []int64{taken}, "ann", "on it", now-6_000_000); err != nil {
		t.Fatal(err)
	}
	st.NotifyEnd(r.ctx, "demo", "alone", nil, []byte(`{}`), now-3_000_000)
	st.NotifyEnd(r.ctx, "demo", "taken", nil, []byte(`{}`), now-2_000_000)

	var out struct {
		Episodes  []episodeJSON `json:"episodes"`
		Truncated bool          `json:"truncated"`
	}
	if status := r.get("/api/v1/alerts/history?cluster=demo", &out); status != 200 {
		t.Fatal(status)
	}
	by := map[string]episodeJSON{}
	for _, e := range out.Episodes {
		by[e.Alert] = e
	}
	if len(by) != 3 || out.Truncated {
		t.Fatalf("%+v", out)
	}
	if e := by["alone"]; e.Status != "closed" || !e.ResolvedAlone || e.Closed == 0 {
		t.Errorf("alone: %+v", e)
	}
	if e := by["taken"]; e.Status != "closed" || e.ResolvedAlone || e.Taken == nil || e.Taken.By != "ann" {
		t.Errorf("taken: %+v", e)
	}
	if e := by["live"]; e.Status != "not_seen" || e.Closed != 0 {
		t.Errorf("live: %+v", e)
	}
	// A period after everything closed holds only what still goes on.
	var late struct{ Episodes []episodeJSON }
	r.get("/api/v1/alerts/history?cluster=demo&from="+itoa(now-1000), &late)
	if len(late.Episodes) != 1 || late.Episodes[0].Alert != "live" {
		t.Errorf("late: %+v", late.Episodes)
	}
	for _, bad := range []string{"from=10&to=5", "from=x", "from=0&to=" + itoa(now), "cluster=nope"} {
		if status := r.get("/api/v1/alerts/history?"+bad, nil); status != 400 && status != 404 {
			t.Errorf("%s: %d", bad, status)
		}
	}

	// A closed episode gives its diagnosis and its comment.
	var one episodeJSON
	if status := r.get("/api/v1/alerts/episodes/"+itoa(alone)+"?cluster=demo", &one); status != 200 {
		t.Fatal(status)
	}
	if one.Diagnosis == nil || one.Diagnosis.Summary != "the machine is lost" || one.Comment == nil || one.Comment.Text != "it passed" || len(one.Items) != 1 {
		t.Errorf("%+v", one)
	}
	if status := r.get("/api/v1/alerts/episodes/"+itoa(alone), nil); status != 400 {
		t.Errorf("without a cluster: %d", status)
	}
	if status := r.get("/api/v1/alerts/episodes/9999?cluster=demo", nil); status != 404 {
		t.Errorf("unknown: %d", status)
	}
}

// The history tells an episode that closed because its rule was cut.
func TestAlertHistoryTellsAnEpisodeClosedByARuleCut(t *testing.T) {
	r := newRig(t)
	now := r.clk.Now().UnixMilli()
	st := r.server.Store()
	r.openEp("demo", "cut", now-7_200_000)
	r.openEp("demo", "over", now-7_200_000)
	if _, err := st.RetireAlert(r.ctx, "demo", "cut"); err != nil {
		t.Fatal(err)
	}
	st.NotifyEnd(r.ctx, "demo", "over", nil, []byte(`{}`), now-3_000_000)
	var out struct {
		Episodes []episodeJSON `json:"episodes"`
	}
	if status := r.get("/api/v1/alerts/history?cluster=demo", &out); status != 200 {
		t.Fatal(status)
	}
	by := map[string]episodeJSON{}
	for _, e := range out.Episodes {
		by[e.Alert] = e
	}
	if e := by["cut"]; e.Status != "closed" || e.ClosedBy != "rule_cut" || e.Closed == 0 || e.ResolvedAlone {
		t.Errorf("cut (never resolved by itself): %+v", e)
	}
	if e := by["over"]; e.ClosedBy != "" || !e.ResolvedAlone {
		t.Errorf("over: %+v", e)
	}
}
