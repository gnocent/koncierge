package clusters

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The alerts of one object are looked for among all those an alert names, not among those an answer or its record keeps.
func TestAlertsOfAnObjectAreLookedForBeforeAnyCut(t *testing.T) {
	r, _ := retardRig(t)
	r.reg.FillFleet(r.ctx)
	var objects []string
	for _, is := range r.c.fleetNow().Issues {
		if is.Kind == diag.KindGrowingLag {
			objects = is.Objects
			if len(objects) != is.Total || is.Total == 0 {
				t.Fatalf("the live problem keeps the names of all its objects: %v of %d", objects, is.Total)
			}
		}
	}
	if objects == nil {
		t.Fatal("no growing lag")
	}
	// The record of the alert keeps none of them, as for an object past its cut.
	alert := store.Alert{Cluster: "demo", ID: diag.KindGrowingLag, Kind: diag.KindGrowingLag, Severity: "warn", Total: len(objects), Since: 1}
	if err := r.server.Store().PutAlert(r.ctx, alert); err != nil {
		t.Fatal(err)
	}
	past := store.Alert{Cluster: "demo", ID: "past", Kind: diag.KindStoppedWithLag, Severity: "warn", Total: 15, Since: 1}
	for i := range 15 {
		past.Items = append(past.Items, fmt.Sprintf("g%02d", i))
	}
	if _, err := r.server.Store().EnsureEpisode(r.ctx, past); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		Items []string `json:"items"`
		About []string `json:"about"`
	}
	var now struct{ Items []answer }
	want := []string{"group:" + objects[0]}
	if s := r.get("/api/v1/alerts?cluster=demo&on=group:"+objects[0]+",group:nobody", &now); s != 200 || len(now.Items) != 1 || !slices.Equal(now.Items[0].About, want) {
		t.Errorf("the alerts going on: %d %+v, want %v", s, now.Items, want)
	}
	var history struct{ Episodes []answer }
	url := "/api/v1/alerts/history?cluster=demo&on=group:g12" // the last 24 hours
	if s := r.get(url, &history); s != 200 || len(history.Episodes) != 1 || len(history.Episodes[0].Items) != historyItems || !slices.Equal(history.Episodes[0].About, []string{"group:g12"}) {
		t.Errorf("the history: %d %+v", s, history.Episodes)
	}
	for _, url := range []string{"/api/v1/alerts?on=orders", "/api/v1/alerts/history?on=cluster:demo"} {
		if s := r.get(url, nil); s != 400 {
			t.Errorf("%s: %d, want 400", url, s)
		}
	}
}

// A lost machine or rack is named alone: the alerts of each of its brokers count it, those of another broker do not.
func TestAlertsOfABrokerCountItsMachineAndItsRack(t *testing.T) {
	r := newRig(t)
	r.run(25)
	r.sim.MachineDown("kafka-b")
	r.run(3)
	in, ok := r.c.operationInput(r.ctx)
	if !ok {
		t.Fatal("no capture")
	}
	domains := diag.BrokerDomains(in)
	lost, other := int32(-1), int32(-1)
	for id, d := range domains {
		if d.Machine == "kafka-b" {
			lost = id
		}
	}
	for id, d := range domains {
		if d.Machine != "kafka-b" && d.Rack != domains[lost].Rack {
			other = id
		}
	}
	if lost < 0 || other < 0 || domains[lost].Rack == "" {
		t.Fatalf("brokers: %+v", domains)
	}
	for _, a := range []store.Alert{
		{ID: "machine", Kind: diag.KindMachineLost, Subject: "kafka-b"},
		{ID: "rack", Kind: diag.KindRackLost, Subject: domains[lost].Rack},
	} {
		a.Cluster, a.Severity, a.Total, a.Since = "demo", "severe", 1, 1
		if err := r.server.Store().PutAlert(r.ctx, a); err != nil {
			t.Fatal(err)
		}
		if _, err := r.server.Store().EnsureEpisode(r.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	type answer struct {
		Kind  string   `json:"kind"`
		About []string `json:"about"`
	}
	on := fmt.Sprintf("broker:%d,broker:%d", lost, other)
	want := []string{fmt.Sprintf("broker:%d", lost)}
	var now struct {
		Items   []answer
		Summary alertsNow
	}
	var history struct {
		Episodes []answer
		Summary  alertsPast
	}
	if s := r.get("/api/v1/alerts?cluster=demo&on="+on, &now); s != 200 {
		t.Fatal(s)
	}
	if s := r.get("/api/v1/alerts/history?cluster=demo&on="+on, &history); s != 200 {
		t.Fatal(s)
	}
	for _, list := range [][]answer{now.Items, history.Episodes} {
		seen := 0
		for _, a := range list {
			if a.Kind == diag.KindMachineLost || a.Kind == diag.KindRackLost {
				seen++
				if !slices.Equal(a.About, want) {
					t.Errorf("%s is about %v, want %v", a.Kind, a.About, want)
				}
			}
		}
		if seen != 2 {
			t.Errorf("the two losses: %+v", list)
		}
	}
	// The figures are those of the alerts about the objects asked for.
	about := func(list []answer) int {
		return len(slices.DeleteFunc(slices.Clone(list), func(a answer) bool { return len(a.About) == 0 }))
	}
	if n := about(now.Items); n < 2 || now.Summary.Open+now.Summary.Waiting+now.Summary.Closing != n {
		t.Errorf("the summary of the alerts going on: %+v, for %d", now.Summary, n)
	}
	if n := about(history.Episodes); n < 2 || history.Summary.Total != n {
		t.Errorf("the summary of the history: %+v, for %d", history.Summary, n)
	}
	for _, asked := range []string{fmt.Sprintf("broker:%d", other), "topic:nobody"} {
		var got struct {
			Items   []answer
			Summary alertsNow
		}
		code, n := r.get("/api/v1/alerts?cluster=demo&on="+asked, &got), about(got.Items)
		if sum := got.Summary; code != 200 || sum.Open+sum.Waiting+sum.Closing != n || (n == 0 && sum.First != "") {
			t.Errorf("the alerts about %s: %d %+v, for %d", asked, code, sum, n)
		}
	}
}
