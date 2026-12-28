package selfwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
)

func healthServer(t *testing.T) (*api.Server, *Watcher, *feed) {
	t.Helper()
	w, f := newFeed("a", "b")
	// b is lost: its main sources are red.
	f.in[1].Lost = true
	w.SetStorage(StorageSource{DataDir: t.TempDir()})
	w.Sample()
	s := api.New(api.Options{Clock: f.clk})
	Register(s, w)
	return s, w, f
}

func TestHealthRouteGivesTheVerdictAndTheClusters(t *testing.T) {
	s, _, _ := healthServer(t)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", HealthRoute, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var h Health
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	if len(h.Clusters) != 2 || h.Verdict.Level != LevelBad || h.Verdict.Cluster != "b" || h.Resources.At == 0 || h.StartedAt == 0 || h.Errors == nil {
		t.Errorf("%+v", h)
	}
}

// Whoever has a role on one cluster sees that one, and the verdict is computed over it alone.
func TestHealthRouteIsFilteredByRole(t *testing.T) {
	s, _, _ := healthServer(t)
	reader := auth.User{Name: "r", Clusters: map[string]auth.Role{"a": auth.RoleReader}}
	code, body, err := s.Call(context.Background(), reader, "GET", HealthRoute, nil)
	if err != nil || code != http.StatusOK {
		t.Fatalf("%d %v %s", code, err, body)
	}
	var h Health
	if err := json.Unmarshal(body, &h); err != nil {
		t.Fatal(err)
	}
	if len(h.Clusters) != 1 || h.Clusters[0].ID != "a" || h.Verdict.Level == LevelBad || strings.Contains(string(body), `"b"`) {
		t.Errorf("a reader of a sees %+v", h)
	}
	nobody := auth.User{Name: "n"}
	_, body, _ = s.Call(context.Background(), nobody, "GET", HealthRoute, nil)
	if err := json.Unmarshal(body, &h); err != nil || len(h.Clusters) != 0 {
		t.Errorf("a person without a role sees %s", body)
	}
}

func TestCurveRouteFollowsTheRole(t *testing.T) {
	s, w, f := healthServer(t)
	f.clk.Advance(SampleEvery)
	w.Sample()
	reader := auth.User{Name: "r", Clusters: map[string]auth.Role{"a": auth.RoleReader}}
	code, body, err := s.Call(context.Background(), reader, "GET", HealthRoute+"/curve?cluster=a&source=metadata", nil)
	if err != nil || code != http.StatusOK {
		t.Fatalf("%d %v %s", code, err, body)
	}
	var cv Curve
	if err := json.Unmarshal(body, &cv); err != nil || len(cv.Points) != 2 || cv.WarnAfterMs != 90_000 || cv.BadAfterMs != 600_000 || cv.StartedAt == 0 {
		t.Errorf("%v %+v", err, cv)
	}
	// A cluster that the caller has no role on answers as one that does not exist.
	for _, target := range []string{"/curve?cluster=b&source=metadata", "/curve?cluster=nope&source=metadata", "/curve?cluster=a&source=nope"} {
		if code, _, _ := s.Call(context.Background(), reader, "GET", HealthRoute+target, nil); code != http.StatusNotFound {
			t.Errorf("%s: %d", target, code)
		}
	}
}

// The file that is downloaded is the one of the preview, byte for byte, even when the state of the server moved between the two; a
// preview that has outlived its keeping answers "preview it again" instead of a file that was never shown; the preview says when a file
// is cut at 64 KiB.
func TestTheDownloadIsTheBundleOfThePreview(t *testing.T) {
	w, f := newFeed("a")
	w.Sample()
	calls := 0
	var big bool
	diag := NewDiagnostic(w, DiagnosticSource{Static: func() BundleInput {
		calls++
		in := sampleInput()
		in.Version = "v29-call-" + strings.Repeat("x", calls) // the state moves at every build
		if big {
			in.Config = map[string]any{"server": map[string]any{"listen": strings.Repeat("0123456789", 8000)}}
		}
		return in
	}}, f.clk.Now)
	s := api.New(api.Options{Clock: f.clk})
	h := diag.handler(s)
	get := func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest("GET", target, nil))
		return rec
	}
	big = true
	rec := get(DiagnosticRoute)
	var p DiagnosticPreview
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.ID == "" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	cut := false
	for _, file := range p.Files {
		cut = cut || (file.Truncated && len(file.Content) <= previewCut && file.Size > previewCut)
	}
	if !cut {
		t.Errorf("no file says that it is cut at 64 KiB")
	}
	got := get(DiagnosticRoute + "?download=1&id=" + p.ID)
	if got.Code != 200 || got.Header().Get("Content-Type") != "application/zip" || got.Body.Len() != p.Zipped {
		t.Fatalf("%d %d bytes, the preview said %d", got.Code, got.Body.Len(), p.Zipped)
	}
	again := get(DiagnosticRoute + "?download=1&id=" + p.ID)
	if !bytes.Equal(got.Body.Bytes(), again.Body.Bytes()) {
		t.Errorf("two downloads of the same preview differ")
	}
	// A file built anew (no id) is another one, built from the state of the moment.
	fresh := get(DiagnosticRoute + "?download=1")
	if bytes.Equal(fresh.Body.Bytes(), got.Body.Bytes()) {
		t.Errorf("the control is blind: a bundle built anew equals the previewed one")
	}
	// The preview kept for too long, or never shown, is not served.
	if c := get(DiagnosticRoute + "?download=1&id=nope").Code; c != http.StatusNotFound {
		t.Errorf("unknown id: %d", c)
	}
	f.clk.Advance(keptFor + time.Minute)
	if c := get(DiagnosticRoute + "?download=1&id=" + p.ID).Code; c != http.StatusNotFound {
		t.Errorf("an old preview is still served: %d", c)
	}
}

// The store of a cluster that the caller has no role on does not colour the caller's verdict: the verdict says "resources" for
// the clusters kept alone (the fault found in the specs of the large fleet, where one account read two clusters of sixty-two).
func TestHealthVerdictIgnoresTheStoreOfAClusterNotSeen(t *testing.T) {
	s, w, _ := healthServer(t)
	w.mu.Lock()
	// The room left on the machine that runs the test is not its subject.
	w.resources.VolumeTotal, w.resources.VolumeFree, w.resources.UsedRatio = 100<<30, 90<<30, 0.1
	w.resources.Clusters = []ClusterSizes{{ID: "a"}, {ID: "b", StoreError: "io"}}
	w.resources.Level, w.resources.Reasons = JudgeResources(w.resources)
	w.mu.Unlock()
	reader := auth.User{Name: "r", Clusters: map[string]auth.Role{"a": auth.RoleReader}}
	_, body, err := s.Call(context.Background(), reader, "GET", HealthRoute, nil)
	if err != nil {
		t.Fatal(err)
	}
	var h Health
	if err := json.Unmarshal(body, &h); err != nil {
		t.Fatal(err)
	}
	if h.Verdict.Code == "resources" || h.Resources.Level != LevelOK || len(h.Resources.Reasons) != 0 {
		t.Errorf("%+v %+v", h.Verdict, h.Resources)
	}
	if got := w.Resources(nil); got.Level != LevelBad {
		t.Errorf("the whole is still judged bad: %v", got.Level)
	}
}

// A reader of one cluster learns nothing of the others from the sizes: when another one writes more, only what is said of
// the whole volume may change. The scope is "all" only for who has a role by default and on every cluster.
func TestHealthResourcesAreThoseOfTheReader(t *testing.T) {
	s, w, _ := healthServer(t)
	get := func(u auth.User, otherPerDay int64) map[string]any {
		t.Helper()
		w.mu.Lock()
		w.resources = Resources{At: 1, VolumeKnown: true, VolumeFree: 1 << 40, MetaBytes: 7, OwnBytes: 1, ProjectionDays: -1,
			Clusters: []ClusterSizes{{ID: "a", WeekBytes: 100, MarksBytes: 10, PerDayBytes: 50}, {ID: "b", WeekBytes: otherPerDay, PerDayBytes: otherPerDay}}}
		w.resources.ProjectionDays, w.resources.Projection = Project(1<<40, w.resources.total())
		w.mu.Unlock()
		_, body, err := s.Call(context.Background(), u, "GET", HealthRoute, nil)
		if err != nil {
			t.Fatal(err)
		}
		var h struct {
			Resources map[string]any `json:"resources"`
		}
		if err := json.Unmarshal(body, &h); err != nil {
			t.Fatal(err)
		}
		return h.Resources
	}
	reader := auth.User{Name: "r", Clusters: map[string]auth.Role{"a": auth.RoleReader}}
	little, much := get(reader, 1<<20), get(reader, 1<<30)
	if little["projection_days"] == much["projection_days"] {
		t.Errorf("the volume is judged whole: %v", much["projection_days"])
	}
	for _, m := range []map[string]any{little, much} {
		delete(m, "projection")
		delete(m, "projection_days")
	}
	if !reflect.DeepEqual(little, much) {
		t.Errorf("%v\n%v", little, much)
	}
	if much["per_day_bytes"] != 50.0 || much["growth_7d_bytes"] != 350.0 || much["settles_bytes"] != 100.0 || much["own_bytes"] != 110.0 || much["scope"] != "yours" {
		t.Errorf("%v", much)
	}
	all := get(auth.User{Name: "s", Role: auth.RoleReader}, 1000)
	if all["scope"] != "all" || all["own_bytes"] != 1117.0 || all["per_day_bytes"] != 1050.0 {
		t.Errorf("%v", all)
	}
	hidden := get(auth.User{Name: "e", Role: auth.RoleReader, Clusters: map[string]auth.Role{"b": auth.RoleNone}}, 1000)
	if hidden["scope"] != "yours" || hidden["own_bytes"] != 110.0 {
		t.Errorf("%v", hidden)
	}
	// meta.db holds what the accounts of every cluster write: only who sees all of them reads its size.
	if _, told := much["meta_bytes"]; told || hidden["meta_bytes"] != nil || all["meta_bytes"] != 7.0 {
		t.Errorf("meta: %v %v %v", much["meta_bytes"], hidden["meta_bytes"], all["meta_bytes"])
	}
}
