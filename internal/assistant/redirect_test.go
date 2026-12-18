package assistant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
)

// redirectedAway gives a server that redirects to another one, and the count of the hits of that other one.
func redirectedAway(t *testing.T) (redirecting *httptest.Server, hits *atomic.Int32) {
	t.Helper()
	hits = &atomic.Int32{}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(other.Close)
	redirecting = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirecting.Close)
	return redirecting, hits
}

func TestTranscribeDoesNotFollowARedirectToAnotherOrigin(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	srv, hits := redirectedAway(t)
	u := &upstream{srv: srv}
	w := callTranscribe(b, u, "", "", wav(100))
	if w.Code != 502 {
		t.Fatalf("answer: %d %s", w.Code, w.Body)
	}
	if hits.Load() != 0 {
		t.Errorf("the other host was reached %d times", hits.Load())
	}
}

func TestAlertCommenterDoesNotFollowARedirectToAnotherOrigin(t *testing.T) {
	b := demoProblems(t)
	srv, hits := redirectedAway(t)
	cm := b.cat.AlertCommenter(config.Assistant{URL: srv.URL + "/v1", Model: "m", Label: "M", APIKey: "sk-test"}, b.clk.Now, (&audited{}).write)
	_, _, err := cm.model.complete(context.Background(), []message{{Role: "user", Content: "hi"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "another origin is refused") {
		t.Fatalf("err = %v", err)
	}
	if hits.Load() != 0 {
		t.Errorf("the other host was reached %d times", hits.Load())
	}
}
