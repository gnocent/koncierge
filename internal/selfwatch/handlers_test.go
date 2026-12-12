package selfwatch

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
