package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/streams"
)

// streamsListIn is the answer of the list of the applications.
type streamsListIn struct {
	At    int64 `json:"at"`
	Live  bool  `json:"live"`
	Items []struct {
		Name          string             `json:"name"`
		Confidence    streams.Confidence `json:"confidence"`
		Basis         string             `json:"basis"`
		State         string             `json:"state"`
		Members       int                `json:"members"`
		Subtopologies int                `json:"subtopologies"`
		Stores        int                `json:"stores"`
		Sources       []string           `json:"sources"`
		WrittenSeen   bool               `json:"written_seen"`
		Lag           int64              `json:"lag"`
		LagKnown      bool               `json:"lag_known"`
		Anomalies     []streams.Anomaly  `json:"anomalies"`
	} `json:"items"`
}

// streamsAppIn is the answer for one application.
type streamsAppIn struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	streams.Application
}

func streamsRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: streams\n")
	r.run(40)
	return r
}

// The applications of the preset streams, live: the list, then the topology of one.
func TestStreamsRoutesLive(t *testing.T) {
	r := streamsRig(t)
	var list streamsListIn
	if status := r.get("/api/v1/clusters/demo/streams", &list); status != 200 || !list.Live || len(list.Items) != 3 {
		t.Fatalf("list: %d %+v", status, list)
	}
	names := []string{}
	for _, it := range list.Items {
		names = append(names, it.Name)
	}
	if !slices.Equal(names, []string{"fraud-scoring-stream", "legacy-billing-sync", "orders-enricher"}) {
		t.Errorf("names = %v", names)
	}
	var o streamsAppIn
	if status := r.get("/api/v1/clusters/demo/streams/orders-enricher", &o); status != 200 || !o.Live {
		t.Fatalf("orders-enricher: %d %+v", status, o)
	}
	if o.Confidence != streams.Certain || len(o.Subtopologies) != 2 || len(o.Repartitions) != 1 || len(o.Stores) != 3 || len(o.Sources) != 3 || !o.LagKnown || o.Lag <= 0 {
		t.Errorf("orders-enricher = %+v", o.Application)
	}
	if len(o.Anomalies) != 1 || o.Anomalies[0].Group != "orders-enricher-canary" {
		t.Errorf("anomalies = %+v", o.Anomalies)
	}
	for _, it := range list.Items {
		switch it.Name {
		case "orders-enricher":
			if it.Subtopologies != 2 || it.Stores != 3 || len(it.Sources) != 3 || len(it.Anomalies) != 1 || it.Lag != o.Lag {
				t.Errorf("list item orders-enricher = %+v (detail lag %d)", it, o.Lag)
			}
		case "legacy-billing-sync":
			if it.Confidence != streams.Probable || it.State != "Empty" || it.Members != 0 {
				t.Errorf("list item legacy-billing-sync = %+v", it)
			}
		}
	}
	if status := r.get("/api/v1/clusters/demo/streams/orders-enricher-canary", nil); status != 404 {
		t.Errorf("a group that is not an application: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/streams/nope", nil); status != 404 {
		t.Errorf("unknown application: %d", status)
	}
}

// At a date, the same applications are deduced from what is stored: the topology, and the
// positions that the lags say.
func TestStreamsRoutesAtADate(t *testing.T) {
	r := streamsRig(t)
	at := r.clk.Now().Add(-5 * time.Minute).UnixMilli()
	var list streamsListIn
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/streams?at=%d", at), &list); status != 200 || list.Live || len(list.Items) != 3 {
		t.Fatalf("list at a date: %d %+v", status, list)
	}
	var o streamsAppIn
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/streams/orders-enricher?at=%d", at), &o); status != 200 || o.Live {
		t.Fatalf("orders-enricher at a date: %d %+v", status, o)
	}
	if o.Confidence != streams.Certain || len(o.Subtopologies) != 2 || len(o.Stores) != 3 || len(o.Sources) != 3 || !o.LagKnown {
		t.Errorf("orders-enricher at a date = %+v", o.Application)
	}
	if len(o.Anomalies) != 1 {
		t.Errorf("anomalies at a date = %+v", o.Anomalies)
	}
	// Before the first reading, nothing to say.
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/streams?at=%d", t0.Add(-24*time.Hour).UnixMilli()), nil); status != 404 {
		t.Errorf("before the first reading: %d", status)
	}
}

// A cluster without any application says so with an empty list, not an error.
func TestStreamsRoutesWithoutApplication(t *testing.T) {
	r := newRig(t)
	r.run(4)
	var list streamsListIn
	if status := r.get("/api/v1/clusters/demo/streams", &list); status != 200 || list.Items == nil || len(list.Items) != 0 {
		t.Errorf("list: %d %+v", status, list)
	}
}

// The page of a group says whether it is an application, by the same deduction as the route of the applications:
// the interface asks for a topology only then, and no group is asked about to be told 404. The field is left out
// for a group that is not one (the answer of the other groups is what it was).
func TestThePageOfAGroupSaysWhetherItIsAStreamsApplication(t *testing.T) {
	r := streamsRig(t)
	var list streamsListIn
	if status := r.get("/api/v1/clusters/demo/streams", &list); status != 200 || len(list.Items) == 0 {
		t.Fatalf("list: %d %+v", status, list)
	}
	apps := map[string]bool{}
	for _, it := range list.Items {
		apps[it.Name] = true
	}
	var groups struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups?limit=1000", &groups); status != 200 || len(groups.Items) <= len(apps) {
		t.Fatalf("groups: %d, %d of them for %d applications", status, len(groups.Items), len(apps))
	}
	said := 0
	for _, g := range groups.Items {
		var page map[string]json.RawMessage
		if status := r.get("/api/v1/clusters/demo/groups/"+g.Name, &page); status != 200 {
			t.Fatalf("%s: %d", g.Name, status)
		}
		raw, has := page["streams_app"]
		switch {
		case apps[g.Name] && string(raw) != "true":
			t.Errorf("%s is an application and its page says streams_app = %q", g.Name, raw)
		case !apps[g.Name] && has:
			t.Errorf("%s is not an application and its page carries streams_app = %s", g.Name, raw)
		}
		if apps[g.Name] {
			said++
		}
	}
	if said != len(apps) {
		t.Errorf("%d applications have a page of group, %d expected", said, len(apps))
	}
}

// The lags of the sub-topologies come from the report of the pass, live only: a date of the past does not take the
// report of today, and before the first pass they are null (the screen says the calculation is under way).
func TestStreamsRouteLagsComeFromThePassAndLiveOnly(t *testing.T) {
	r := streamsRig(t)
	type lagsIn struct {
		Lags []streamsSubLag `json:"lags"`
	}
	var o lagsIn
	if status := r.get("/api/v1/clusters/demo/streams/orders-enricher", &o); status != 200 || o.Lags != nil {
		t.Fatalf("before the first pass: %d %+v", status, o)
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	if status := r.get("/api/v1/clusters/demo/streams/orders-enricher", &o); status != 200 || len(o.Lags) != 2 {
		t.Fatalf("live after the pass: %d %+v", status, o)
	}
	at := r.clk.Now().Add(-5 * time.Minute).UnixMilli()
	o = lagsIn{}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/streams/orders-enricher?at=%d", at), &o); status != 200 || o.Lags != nil {
		t.Fatalf("at a date: %d %+v", status, o)
	}
}

// A topic that the last pass judged abandoned is out of the live view (and of the group page and the guard), but a
// date of the past does not take the report of today; before the first pass the view says it is computing.
func TestStreamsRouteAbandonedAreOutOfTheLiveViewOnly(t *testing.T) {
	r := streamsRig(t)
	var before streamsAppIn
	if status := r.get("/api/v1/clusters/demo/streams/orders-enricher", &before); status != 200 || len(before.Stores) != 3 {
		t.Fatalf("before the first pass: %d %+v", status, before.Application)
	}
	var computing struct {
		Computing bool `json:"computing"`
	}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &computing)
	if !computing.Computing {
		t.Fatal("before the first pass the live view says it is computing")
	}
	gone := before.Stores[0].Changelog
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: r.clk.Now().UnixMilli(), Apps: map[string]*streamsAppReport{}, Abandoned: map[string]bool{gone: true}}
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var live streamsAppIn
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &live)
	if len(live.Stores) != 2 {
		t.Fatalf("live: the abandoned changelog %s is out, stores = %+v", gone, live.Stores)
	}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &computing)
	if computing.Computing {
		t.Fatal("after the first pass it is no longer computing")
	}
	var past streamsAppIn
	at := r.clk.Now().Add(-5 * time.Minute).UnixMilli()
	r.get(fmt.Sprintf("/api/v1/clusters/demo/streams/orders-enricher?at=%d", at), &past)
	if len(past.Stores) != 3 {
		t.Fatalf("at a date nothing is judged, the three stores stay: %+v", past.Stores)
	}
	if app := r.c.streamsAppOf(r.c.coll.Latest().Topology, "orders-enricher"); app == nil || len(app.Stores) != 2 {
		t.Fatalf("the guard of the gestures deduces without the abandoned: %+v", app)
	}
}

// The orphans of the list come from the pass, live only; "not judged" is not an empty list.
func TestStreamsRouteOrphansComeFromThePassAndLiveOnly(t *testing.T) {
	r := streamsRig(t)
	type orphansIn struct {
		Orphans *streamOrphans `json:"orphans"`
	}
	var o orphansIn
	if r.get("/api/v1/clusters/demo/streams", &o); o.Orphans != nil {
		t.Fatalf("before the first pass: %+v", o.Orphans)
	}
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: r.clk.Now().UnixMilli(), Apps: map[string]*streamsAppReport{},
			Orphans: streamsOrphansOut{Judged: true, Items: []streams.Orphan{{Topic: "x-changelog", App: "x", LastWrite: 5, Abandoned: true}},
				Sizes: map[string]orphanSize{"x-changelog": {Partitions: 3, Bytes: new(int64)}}}}
	}
	r.c.streamsPass(r.ctx)
	if r.get("/api/v1/clusters/demo/streams", &o); o.Orphans == nil || !o.Orphans.Judged || len(o.Orphans.Items) != 1 || o.Orphans.Items[0].Topic != "x-changelog" {
		t.Fatalf("live: %+v", o.Orphans)
	}
	if it := o.Orphans.Items[0]; it.Partitions == nil || *it.Partitions != 3 || it.Bytes == nil || o.Orphans.Reason != nil {
		t.Fatalf("size of the pass and no reason when judged: %+v %+v", it, o.Orphans)
	}
	o = orphansIn{}
	r.get(fmt.Sprintf("/api/v1/clusters/demo/streams?at=%d", r.clk.Now().Add(-5*time.Minute).UnixMilli()), &o)
	if o.Orphans != nil {
		t.Fatalf("at a date nothing is judged: %+v", o.Orphans)
	}
}

// A group that is gone, whose name starts the name of a changelog, keeps it away from the longer-named live group: the
// page and the guard of the gestures attach it as the pass did, with the groups seen in 15 days.
func TestStreamsRouteGoneGroupAttachesLikeThePass(t *testing.T) {
	r := streamsRig(t)
	r.c.streamsMemo.compute = func(*Cluster, context.Context, time.Time) *streamsReport {
		return &streamsReport{At: r.clk.Now().UnixMilli(), Apps: map[string]*streamsAppReport{}, Seen: []string{"orders-enricher-orders-dedup"}}
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	var live streamsAppIn
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &live)
	if len(live.Stores) != 2 {
		t.Fatalf("live: the changelog of the gone group is not a store of orders-enricher: %+v", live.Stores)
	}
	if app := r.c.streamsAppOf(r.c.coll.Latest().Topology, "orders-enricher"); app == nil || len(app.Stores) != 2 {
		t.Fatalf("the guard attaches like the page: %+v", app)
	}
	var past streamsAppIn
	at := r.clk.Now().Add(-5 * time.Minute).UnixMilli()
	r.get(fmt.Sprintf("/api/v1/clusters/demo/streams/orders-enricher?at=%d", at), &past)
	if len(past.Stores) != 3 {
		t.Fatalf("at a date nothing of today is taken: %+v", past.Stores)
	}
}

// The page says the date of the pass it holds: nothing before the first pass or at a date of the past.
func TestStreamsRoutesSayTheDateOfThePass(t *testing.T) {
	r := streamsRig(t)
	type passIn struct {
		PassAt int64 `json:"pass_at"`
	}
	get := func(path string) passIn {
		var p passIn
		if status := r.get(path, &p); status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
		return p
	}
	app, list := "/api/v1/clusters/demo/streams/orders-enricher", "/api/v1/clusters/demo/streams"
	if get(app).PassAt != 0 || get(list).PassAt != 0 {
		t.Fatal("before the first pass: 0")
	}
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	want := r.c.streamsLast().At
	if want == 0 || get(app).PassAt != want || get(list).PassAt != want {
		t.Fatalf("live: want %d, app %d, list %d", want, get(app).PassAt, get(list).PassAt)
	}
	at := fmt.Sprintf("?at=%d", r.clk.Now().Add(-5*time.Minute).UnixMilli())
	if get(app+at).PassAt != 0 || get(list+at).PassAt != 0 {
		t.Fatal("at a date of the past: 0")
	}
}
