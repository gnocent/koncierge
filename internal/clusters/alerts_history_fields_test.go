package clusters

import (
	"fmt"
	"reflect"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// An episode of the history, and one episode alone, say their object, the root they follow and the silences that
// covered them by themselves while they lasted.
func TestAlertHistorySaysObjectFollowsSilences(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	now := r.clk.Now().UnixMilli()
	const hour = 3_600_000
	root := r.openEp("demo", "rack_lost:dc-b", now-10*hour)
	child := r.openEp("demo", "p1", now-10*hour+60_000)
	gone := r.openEp("demo", "p2", now-20*hour)
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET kind = ?, subject = 'dc-b' WHERE id = ?`, diag.KindRackLost, root); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET kind = ?, subject = '', root = ? WHERE id = ?`, diag.KindGrowingLag, root, child); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = ? WHERE id = ?`, now-19*hour, gone); err != nil {
		t.Fatal(err)
	}
	for _, object := range []string{diag.KindGrowingLag, "p2"} { // p2 is over before the silence is made
		if _, err := st.AddSilence(r.ctx, store.Silence{Cluster: "demo", Object: object, Until: now + hour, Author: "ann", Reason: "known"}); err != nil {
			t.Fatal(err)
		}
	}
	type row struct {
		ID       int64               `json:"id"`
		Object   *alertObject        `json:"object"`
		Follows  *followsOut         `json:"follows"`
		Silences []episodeSilenceOut `json:"silences"`
	}
	var out struct {
		Episodes []row `json:"episodes"`
	}
	if s := r.get(fmt.Sprintf("/api/v1/alerts/history?cluster=demo&from=%d", now-48*hour), &out); s != 200 {
		t.Fatal(s)
	}
	by := map[int64]row{}
	for _, e := range out.Episodes {
		by[e.ID] = e
	}
	want := []episodeSilenceOut{{From: now, Until: now + hour, By: "ann", Reason: "known"}}
	if c := by[child]; c.Object == nil || c.Object.N != 1 || c.Follows == nil || *c.Follows != (followsOut{root, "established"}) || !reflect.DeepEqual(c.Silences, want) {
		t.Errorf("child: %+v", c)
	}
	if o := by[root]; o.Object == nil || o.Object.Kind != "rack" || o.Object.Name != "dc-b" || o.Follows != nil || o.Silences != nil {
		t.Errorf("root: %+v", o)
	}
	if by[gone].Silences != nil {
		t.Errorf("an episode over before the silence: %+v", by[gone].Silences)
	}
	var one row
	if s := r.get(fmt.Sprintf("/api/v1/alerts/episodes/%d?cluster=demo", child), &one); s != 200 {
		t.Fatal(s)
	}
	if !reflect.DeepEqual(one, by[child]) {
		t.Errorf("one episode: %+v, in the history %+v", one, by[child])
	}
}

// The history of a past date gives the status of then: what was closed, taken or opened later is not said.
func TestAlertHistoryGivesTheStatusAtTheEndOfThePeriod(t *testing.T) {
	r := newRig(t)
	st := r.server.Store()
	now := r.clk.Now().UnixMilli()
	const hour = 3_600_000
	closed := r.openEp("demo", "p1", now-10*hour)
	seen := r.openEp("demo", "p2", now-10*hour)
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = ?, taken_by = 'ann', taken_ms = ? WHERE id = ?`, now-hour, now-2*hour, closed); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = ? WHERE id = ?`, now-hour, seen); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MarkSeen(r.ctx, seen, "ann", now-6*hour); err != nil {
		t.Fatal(err)
	}
	for to, want := range map[int64]map[int64]string{
		now - 5*hour: {closed: "not_seen false", seen: "seen false"},
		now:          {closed: "closed false", seen: "closed true"},
	} {
		var out struct {
			Episodes []alertEpisodeOut `json:"episodes"`
		}
		if s := r.get(fmt.Sprintf("/api/v1/alerts/history?cluster=demo&from=%d&to=%d", now-48*hour, to), &out); s != 200 {
			t.Fatal(s)
		}
		got := map[int64]string{}
		for _, e := range out.Episodes {
			got[e.ID] = fmt.Sprintf("%s %v", e.Status, e.ResolvedAlone)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("at %d: %v, want %v", to, got, want)
		}
	}
}
