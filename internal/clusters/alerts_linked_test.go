package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// A linked alert says its root, a root lists what is linked to it; an alert with no link has neither field.
func TestAlertListSaysTheLinks(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	put := func(a store.Alert) {
		a.Cluster, a.Severity, a.Since = "demo", "warn", 1
		if err := st.PutAlert(r.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	put(store.Alert{ID: "rack_lost:dc-b", Kind: diag.KindRackLost, Subject: "dc-b", Total: 1, Link: store.AlertLink{Opened: 600000, Brokers: []int32{5, 6}, Channels: []string{"webhook"}}})
	put(store.Alert{ID: "growing_lag", Kind: diag.KindGrowingLag, Total: 3, Link: store.AlertLink{Root: "rack_lost:dc-b", Episode: 4, Touch: 3, Of: 3, Held: []string{"webhook"}}})
	put(store.Alert{ID: "disk_full:x", Kind: diag.KindDiskFull, Subject: "x", Total: 1})
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if s := r.get("/api/v1/alerts?cluster=demo", &out); s != 200 {
		t.Fatal(s)
	}
	by := map[string]map[string]any{}
	for _, a := range out.Items {
		by[a["id"].(string)] = a
	}
	l, _ := by["growing_lag"]["link"].(map[string]any)
	if l["root"] != "rack_lost:dc-b" || l["root_kind"] != diag.KindRackLost || l["root_subject"] != "dc-b" || l["touch"] != 3.0 || l["ended"] != false {
		t.Errorf("link: %+v", l)
	}
	if h, _ := l["held"].([]any); len(h) != 1 || h[0] != "webhook" {
		t.Errorf("held: %+v", l["held"])
	}
	if ls, _ := by["rack_lost:dc-b"]["linked"].([]any); len(ls) != 1 || ls[0].(map[string]any)["alert"] != "growing_lag" {
		t.Errorf("linked: %+v", by["rack_lost:dc-b"]["linked"])
	}
	// A root says its brokers, the window of its links (2 minutes before to 30 after its opening) and the channels its start went to.
	ri, _ := by["rack_lost:dc-b"]["root_info"].(map[string]any)
	if b, _ := ri["brokers"].([]any); len(b) != 2 || b[0] != 5.0 || ri["from"] != 480000.0 || ri["to"] != 2400000.0 {
		t.Errorf("root_info: %+v", ri)
	}
	if c, _ := ri["channels"].([]any); len(c) != 1 || c[0] != "webhook" {
		t.Errorf("root_info channels: %+v", ri)
	}
	if _, ok := by["growing_lag"]["root_info"]; ok {
		t.Error("a linked alert has no root_info")
	}
	for _, k := range []string{"link", "linked", "root_info"} {
		if _, ok := by["disk_full:x"][k]; ok {
			t.Errorf("an alert with no link has %s", k)
		}
	}
	if _, ok := by["rack_lost:dc-b"]["link"]; ok {
		t.Error("a root has no link of its own")
	}
}

// An episode says its root and, on a root, lists what is linked to it; the history says the root; an episode with no link has no field.
func TestAlertEpisodeSaysItsLinks(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	root := r.openEp("demo", "rack_lost:dc-b", 1)
	a := store.Alert{Cluster: "demo", ID: "growing_lag", Kind: diag.KindGrowingLag, Severity: "warn", Total: 3, Since: 2,
		Link: store.AlertLink{Root: "rack_lost:dc-b", Episode: root, Touch: 2, Of: 3, Held: []string{"webhook"}}}
	if err := st.PutAlert(r.ctx, a); err != nil {
		t.Fatal(err)
	}
	child, err := st.EnsureEpisode(r.ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	alone := r.openEp("demo", "disk_full:x", 3)
	get := func(id int64) map[string]any {
		var m map[string]any
		if s := r.get(fmt.Sprintf("/api/v1/alerts/episodes/%d?cluster=demo", id), &m); s != 200 {
			t.Fatal(s)
		}
		return m
	}
	if c := get(child); c["root"] != float64(root) || c["root_touch"] != 2.0 || c["root_of"] != 3.0 {
		t.Errorf("linked episode: %+v", c)
	}
	rt := get(root)
	if ls, _ := rt["linked"].([]any); len(ls) != 1 || ls[0].(map[string]any)["episode"] != float64(child) || ls[0].(map[string]any)["touch"] != 2.0 {
		t.Errorf("root: %+v", rt["linked"])
	}
	al := get(alone)
	for _, k := range []string{"root", "root_touch", "root_of", "linked"} {
		if _, ok := al[k]; ok {
			t.Errorf("an episode with no link has %s", k)
		}
	}
	var hist struct {
		Episodes []map[string]any `json:"episodes"`
	}
	if s := r.get("/api/v1/alerts/history?cluster=demo", &hist); s != 200 {
		t.Fatal(s)
	}
	for _, e := range hist.Episodes {
		if _, has := e["root"]; has != (e["alert"] == "growing_lag") {
			t.Errorf("history root of %v: %v", e["alert"], e["root"])
		}
		if _, ok := e["linked"]; ok {
			t.Error("the history does not list the linked")
		}
	}
}

// A linked alert whose root is gone says when the episode of the root closed (root_ended); while the root goes on it says nothing.
func TestAlertListSaysWhenTheRootEnded(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	st := r.server.Store()
	root := r.openEp("demo", "rack_lost:dc-b", 1)
	if err := st.PutAlert(r.ctx, store.Alert{Cluster: "demo", ID: "growing_lag", Kind: diag.KindGrowingLag, Severity: "warn", Total: 3, Since: 2,
		Link: store.AlertLink{Root: "rack_lost:dc-b", Episode: root, Touch: 1, Of: 1}}); err != nil {
		t.Fatal(err)
	}
	link := func() map[string]any {
		var out struct {
			Items []map[string]any `json:"items"`
		}
		if s := r.get("/api/v1/alerts?cluster=demo", &out); s != 200 {
			t.Fatal(s)
		}
		for _, a := range out.Items {
			if a["id"] == "growing_lag" {
				l, _ := a["link"].(map[string]any)
				return l
			}
		}
		t.Fatal("growing_lag not listed")
		return nil
	}
	if l := link(); l["ended"] != false || l["root_ended"] != nil {
		t.Errorf("root going on: %+v", l)
	}
	if err := st.DeleteAlert(r.ctx, "demo", "rack_lost:dc-b"); err != nil {
		t.Fatal(err)
	}
	ep, err := st.EpisodeByID(r.ctx, root)
	if err != nil || ep.Closed == 0 {
		t.Fatalf("episode of the root: %+v, %v", ep, err)
	}
	if l := link(); l["ended"] != true || l["root_ended"] != float64(ep.Closed) {
		t.Errorf("root ended: %+v, closed %d", l, ep.Closed)
	}
}
