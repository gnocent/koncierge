package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	h := Handler()
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	for _, p := range []string{"/", "/login", "/c/banc", "/c/banc?at=1"} {
		rec := get(p)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `<div id="app">`) || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d %q", p, rec.Code, rec.Header().Get("Cache-Control"))
		}
		if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'self'") {
			t.Errorf("%s: no CSP", p)
		}
	}
	// A hashed asset referenced by index.html is served with a long cache.
	body := get("/").Body.String()
	i := strings.Index(body, "/assets/")
	if i < 0 {
		t.Fatal("index.html references no asset")
	}
	asset := body[i : i+strings.IndexByte(body[i:], '"')]
	rec := get(asset)
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("%s: %d %q", asset, rec.Code, rec.Header().Get("Cache-Control"))
	}
	for _, p := range []string{"/api/v1/nope", "/healthz"} {
		if rec := get(p); rec.Code != 404 {
			t.Errorf("%s served by the UI: %d", p, rec.Code)
		}
	}
}
