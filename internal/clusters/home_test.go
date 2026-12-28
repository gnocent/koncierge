package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type issuesOut struct {
	Live  bool         `json:"live"`
	Items []diag.Issue `json:"items"`
}

func issue(out issuesOut, kind string) *diag.Issue {
	for i := range out.Items {
		if out.Items[i].Kind == kind {
			return &out.Items[i]
		}
	}
	return nil
}

func TestHomeRoutes(t *testing.T) {
	r := newRig(t)
	// Before a reading the problems that need none are served (issues_unread_test.go); the map waits.
	if status := r.get("/api/v1/clusters/demo/map", nil); status != 503 {
		t.Errorf("map before a reading: %d", status)
	}
	r.run(13) // at least 8 samples of lag
	var out issuesOut
	if status := r.get("/api/v1/clusters/demo/issues", &out); status != 200 || !out.Live {
		t.Fatalf("issues: %d %+v", status, out)
	}
	for kind, name := range map[string]string{
		diag.KindExposedBroker:  "legacy-events",
		diag.KindExposedMachine: "hot-events",
		diag.KindStoppedWithLag: "analytics",
		diag.KindGrowingLag:     "clickstream-agg",
		diag.KindNoReader:       "audit-log",
	} {
		iss := issue(out, kind)
		if iss == nil {
			t.Errorf("no %s issue: %+v", kind, out.Items)
			continue
		}
		found := false
		for _, it := range iss.Items {
			found = found || it.Name == name
		}
		if !found {
			t.Errorf("%s misses %s: %+v", kind, name, iss.Items)
		}
	}

	var m struct {
		Live bool `json:"live"`
		diag.Map
	}
	if status := r.get("/api/v1/clusters/demo/map", &m); status != 200 || !m.Live || len(m.Racks) != 3 || m.MaxReplicas == 0 {
		t.Fatalf("map: %d %+v", status, m)
	}

	var e diag.Exposure
	if status := r.get("/api/v1/clusters/demo/exposure?scope=machine&name=kafka-a", &e); status != 200 {
		t.Fatalf("exposure: %d", status)
	}
	if len(e.Brokers) != 4 || e.Offline != 5 || e.Topics[0].Name != "hot-events" {
		t.Errorf("exposure of kafka-a: %+v", e)
	}
	if status := r.get("/api/v1/clusters/demo/exposure?scope=machine&name=nope", nil); status != 404 {
		t.Errorf("unknown machine: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/exposure?scope=planet&name=x", nil); status != 400 {
		t.Errorf("bad scope: %d", status)
	}

	var b diag.BrokerView
	if status := r.get("/api/v1/clusters/demo/brokers/1", &b); status != 200 {
		t.Fatalf("broker: %d", status)
	}
	if b.Rack != "dc-a" || b.Machine != "kafka-a" || len(b.Items) != b.Replicas || len(b.Items) == 0 || len(b.LogDirs) != 1 || b.Config == nil {
		t.Errorf("broker 1: %+v", b.MapBroker)
	}
	// items=false keeps the counts and leaves the list out.
	var light diag.BrokerView
	if status := r.get("/api/v1/clusters/demo/brokers/1?items=false", &light); status != 200 || light.Items != nil || light.Replicas != b.Replicas {
		t.Errorf("broker without items: %d, %d items, %d replicas", status, len(light.Items), light.Replicas)
	}
	leaders := 0
	for _, rep := range b.Items {
		if rep.Role == diag.RoleLeader {
			leaders++
		}
	}
	if leaders != b.Leaders {
		t.Errorf("%d leaders listed, %d counted", leaders, b.Leaders)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/99", nil); status != 404 {
		t.Errorf("unknown broker: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/x", nil); status != 400 {
		t.Errorf("bad broker: %d", status)
	}
}

// A loss reads the same at its date as it did live.
func TestHomeAtADate(t *testing.T) {
	r := newRig(t)
	r.run(25) // past the first aggregates
	r.c.coll.CollectTopology(r.ctx)
	r.sim.MachineDown("kafka-b")
	r.run(3)
	during := r.clk.Now().Add(-15 * time.Second)
	var live issuesOut
	r.get("/api/v1/clusters/demo/issues", &live)
	if iss := issue(live, diag.KindMachineLost); iss == nil || iss.Subject != "kafka-b" {
		t.Fatalf("live: %+v", live.Items)
	}
	r.sim.MachineUp("kafka-b")
	r.run(25)

	var now issuesOut
	r.get("/api/v1/clusters/demo/issues", &now)
	if issue(now, diag.KindMachineLost) != nil {
		t.Errorf("still lost: %+v", now.Items)
	}
	var past issuesOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/issues?at=%d", during.UnixMilli()), &past); status != 200 || past.Live {
		t.Fatalf("issues at the outage: %d %+v", status, past)
	}
	iss := issue(past, diag.KindMachineLost)
	if iss == nil || iss.Counts.Partitions != issue(live, diag.KindMachineLost).Counts.Partitions {
		t.Fatalf("at the outage: %+v", past.Items)
	}
	if iss.Since == 0 || iss.Since > during.UnixMilli() || during.UnixMilli()-iss.Since > 60_000 {
		t.Errorf("since %d, outage seen at %d", iss.Since, during.UnixMilli())
	}
	if stopped := issue(past, diag.KindStoppedWithLag); stopped == nil {
		t.Errorf("the stopped group is lost at that date: %+v", past.Items)
	}
	var m struct{ diag.Map }
	r.get(fmt.Sprintf("/api/v1/clusters/demo/map?at=%d", during.UnixMilli()), &m)
	if len(m.Racks) != 3 || !m.Racks[1].Machines[0].Lost {
		t.Errorf("map at the outage: %+v", m.Racks)
	}
}

type noOffsets struct{ source.Source }

func (noOffsets) Offsets(context.Context, []string, []string) (*source.OffsetsSample, error) {
	return nil, context.DeadlineExceeded
}

// Lags frozen on a screen that looks fine are worse than no lag at all.
func TestOffsetsFailureIsAnIssue(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.coll.SetSource(noOffsets{r.sim})
	r.run(2)
	var out issuesOut
	r.get("/api/v1/clusters/demo/issues", &out)
	if len(out.Items) == 0 || out.Items[0].Kind != diag.KindCollectionFailed || !strings.Contains(out.Items[0].Subject, "deadline") {
		t.Errorf("issues: %+v", out.Items)
	}
}

func TestCollectionFailureIsAnIssue(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.coll.SetSource(failing{r.sim})
	r.run(2)
	var out issuesOut
	r.get("/api/v1/clusters/demo/issues", &out)
	if len(out.Items) == 0 || out.Items[0].Kind != diag.KindCollectionFailed || out.Items[0].Severity != diag.Severe {
		t.Errorf("issues: %+v", out.Items)
	}
}

// sourceErrors is a source whose reading of the offsets comes with errors, as a broker that refuses it gives.
type sourceErrors struct {
	source.Source
	errs []string
}

func (s sourceErrors) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	out, err := s.Source.Offsets(ctx, topics, groups)
	if err == nil {
		out.Errors = append(out.Errors, s.errs...)
	}
	return out, err
}

// The card of a partial reading lists every error it counts: one line by error, the count being the number
// of the lines, up to the cut of the items.
func TestPartialReadingListsEveryErrorItCounts(t *testing.T) {
	r := newRig(t)
	errs := []string{"end offsets: broker 2 is not available", "start offsets: context deadline exceeded", "commits: 3 groups: not authorized"}
	r.c.coll = collector.New(r.c.Cfg, sourceErrors{r.c.src, errs}, r.c.hist, collector.Options{Clock: r.clk})
	r.run(2)
	var got *diag.Issue
	for _, is := range r.c.collectionIssue() {
		if is.Kind == diag.KindCollectionPartial {
			got = &is
		}
	}
	if got == nil || got.Total != len(errs) || len(got.Items) != len(errs) {
		t.Fatalf("partial reading: %+v", got)
	}
	for i, it := range got.Items {
		if it.Name != errs[i] {
			t.Errorf("line %d: %q, want %q", i, it.Name, errs[i])
		}
	}
	if got.Subject != errs[0] {
		t.Errorf("subject %q", got.Subject)
	}
}

// A full disk says where the history is kept (the data directory) and the room left there.
func TestTheDataDiskIsTheDataDirectoryWithItsFreeRoom(t *testing.T) {
	r := newRig(t)
	d := r.c.dataDisk()
	if d == nil {
		t.Fatal("no disk")
	}
	if _, err := os.Stat(filepath.Join(d.Path, "clusters")); err != nil {
		t.Errorf("%s is not the data directory: %v", d.Path, err)
	}
	if free, ok := store.FreeSpace(d.Path); ok && (d.Free == nil || *d.Free <= 0 || *d.Free > int64(free)*2) {
		t.Errorf("free room %v, the system says %d", d.Free, free)
	}
}

// A write refused for want of room serves where the history is kept and what is left there; another error serves
// no disk.
func TestAFullDiskIsServedWithItsDataDirectory(t *testing.T) {
	r := newRig(t)
	storage := func(hl collector.Health) *diag.Issue {
		for _, is := range r.c.collectionIssueOf(hl) {
			if is.Kind == diag.KindStorageFailed {
				return &is
			}
		}
		return nil
	}
	full := storage(collector.Health{StoreError: "put series: database or disk is full (13)", StoreErrorSince: 42, StoreDiskFull: true})
	want := r.c.dataDisk()
	if full == nil || full.Cause != diag.CauseDiskFull || full.Disk == nil || want == nil || full.Disk.Path != want.Path || full.Disk.Free == nil {
		t.Fatalf("full disk: %+v, data disk %+v", full, want)
	}
	if other := storage(collector.Health{StoreError: "unable to open database file (14)", StoreErrorSince: 42}); other == nil || other.Disk != nil {
		t.Errorf("another error: %+v", other)
	}
}

// The path of the data directory is for the operators of the cluster: a reader is told the room left and no path, and
// the problems of the others, shared, are not changed.
func TestThePathOfTheDataDirectoryIsForTheOperators(t *testing.T) {
	free := int64(1 << 20)
	items := []diag.Issue{{Kind: diag.KindStorageFailed, Disk: &diag.DiskInfo{Path: "/srv/koncierge", Free: &free}}, {Kind: diag.KindCollectionPartial}}
	if got := withoutPaths(items, true); got[0].Disk.Path != "/srv/koncierge" {
		t.Errorf("operator: %+v", got[0].Disk)
	}
	got := withoutPaths(items, false)
	if got[0].Disk == nil || got[0].Disk.Path != "" || got[0].Disk.Free == nil || *got[0].Disk.Free != free || got[1].Disk != nil {
		t.Errorf("reader: %+v", got)
	}
	if items[0].Disk.Path != "/srv/koncierge" {
		t.Error("the shared problem was changed")
	}
	if b, _ := json.Marshal(got[0]); strings.Contains(string(b), "/srv") || !strings.Contains(string(b), `"free"`) {
		t.Errorf("served to a reader: %s", b)
	}
}

// The route of the problems tells the data directory of a full disk to an operator of the cluster, and a reader the room
// left and no path.
func TestTheRouteOfTheProblemsServesThePathToTheOperatorsOnly(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small}
`)
	c, ok := rr.reg.Get("a")
	if !ok {
		t.Fatal("no cluster")
	}
	c.health = func() collector.Health {
		return collector.Health{StoreError: "put series: database or disk is full (13)", StoreErrorSince: 42, StoreDiskFull: true}
	}
	rr.addLocal("lena", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	rr.addLocal("olga", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	for who, wantPath := range map[string]bool{"lena": false, "olga": true} {
		status, body := rr.must(who, localPassword).do("GET", "/api/v1/clusters/a/issues", nil)
		if status != 200 {
			t.Fatalf("%s: %d %s", who, status, body)
		}
		var out issuesOut
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		is := issue(out, diag.KindStorageFailed)
		if is == nil || is.Disk == nil || is.Disk.Free == nil {
			t.Fatalf("%s: %s", who, body)
		}
		if has := is.Disk.Path != ""; has != wantPath {
			t.Errorf("%s: path %q, want one: %v", who, is.Disk.Path, wantPath)
		}
		if strings.Contains(body, c.dataDisk().Path) != wantPath {
			t.Errorf("%s: the data directory is in the answer: %v", who, !wantPath)
		}
	}
}

func TestExposureLimit(t *testing.T) {
	r := newRig(t)
	r.run(2)
	get := func(limit string) diag.Exposure {
		t.Helper()
		var e diag.Exposure
		if status := r.get("/api/v1/clusters/demo/exposure?scope=machine&name=kafka-a"+limit, &e); status != 200 {
			t.Fatalf("exposure%s: %d", limit, status)
		}
		return e
	}
	all := get("")
	if len(all.Topics) != all.TopicsTotal || all.TopicsTotal < 2 || all.Topics[0].Family != "hot-events" {
		t.Fatalf("%+v", all)
	}
	for limit, want := range map[string]int{"&limit=1": 1, "&limit=0": 0, "&limit=1000": all.TopicsTotal} {
		if e := get(limit); len(e.Topics) != want || e.TopicsTotal != all.TopicsTotal {
			t.Errorf("%s: %d topics of %d", limit, len(e.Topics), e.TopicsTotal)
		}
	}
	for _, limit := range []string{"x", "-1"} {
		if status := r.get("/api/v1/clusters/demo/exposure?scope=machine&name=kafka-a&limit="+limit, nil); status != 400 {
			t.Errorf("limit %s: %d", limit, status)
		}
	}
}

func TestExposureAll(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if status := r.get("/api/v1/clusters/demo/consumers/topology", nil); status != 200 {
		t.Fatalf("topology of the consumers: %d", status)
	}
	groups := len(r.c.topoMemo.entries)
	var all diag.Exposures
	for range 2 {
		if status := r.get("/api/v1/clusters/demo/exposure?scope=all", &all); status != 200 {
			t.Fatalf("exposure: %d", status)
		}
	}
	if len(all.Racks) != 3 || len(all.Machines) != 3 || len(all.Brokers) != 12 || all.Racks[0].Offline != 5 || all.Racks[0].Topics != nil {
		t.Errorf("%+v", all.Racks)
	}
	if len(r.c.exposeMemo.entries) != 1 || groups == 0 || len(r.c.topoMemo.entries) != groups {
		t.Errorf("memos: %d and %d, %d of consumer groups before", len(r.c.exposeMemo.entries), len(r.c.topoMemo.entries), groups)
	}
	if status := r.get("/api/v1/clusters/demo/exposure?scope=all&name=dc-a", nil); status != 400 {
		t.Errorf("a name with all: %d", status)
	}
}
