package web

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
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
		csp := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("%s: no CSP", p)
		}
		// The voice of the server plays a blob: of the page, from this origin only.
		if !strings.Contains(csp, "media-src 'self' blob:") {
			t.Errorf("%s: the CSP does not allow the sound of the voice: %q", p, csp)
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

func TestHandlerGzip(t *testing.T) {
	js := strings.Repeat("console.log('koncierge');\n", 500)
	h := handler(fstest.MapFS{
		"index.html":     {Data: []byte(`<div id="app">`)},
		"assets/app.js":  {Data: []byte(js)},
		"assets/f.woff2": {Data: []byte("font")},
	})
	get := func(ae string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
		if ae != "" {
			req.Header.Set("Accept-Encoding", ae)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, ae := range []string{"gzip", "br, gzip;q=0.5", "*", "GZIP"} {
		rec := get(ae)
		if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Vary") != "Accept-Encoding" ||
			!strings.Contains(rec.Header().Get("Cache-Control"), "immutable") || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src") {
			t.Errorf("%q: %v", ae, rec.Header())
		}
		zr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("%q: %v", ae, err)
		}
		raw, _ := io.ReadAll(zr)
		if string(raw) != js {
			t.Errorf("%q: decompressed content differs", ae)
		}
	}
	for _, ae := range []string{"", "gzip;q=0", "identity", "br", "*;q=0", "gzip;q=0, *"} {
		rec := get(ae)
		if rec.Header().Get("Content-Encoding") != "" || rec.Header().Get("Vary") != "Accept-Encoding" || rec.Body.String() != js {
			t.Errorf("%q: %v", ae, rec.Header())
		}
	}
	// Not a compressible type: served as is, no Vary.
	req := httptest.NewRequest(http.MethodGet, "/assets/f.woff2", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "font" {
		t.Errorf("woff2: %v", rec.Header())
	}
	// Range applies to the compressed bytes.
	req = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("Range", "bytes=0-9")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.Len() != 10 || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("range: %d %d", rec.Code, rec.Body.Len())
	}
	// Concurrent first requests.
	h = handler(fstest.MapFS{"assets/b.css": {Data: []byte(js)}})
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/assets/b.css", nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Header().Get("Content-Encoding") != "gzip" || rec.Body.Len() == 0 {
				t.Error("concurrent: not gzip")
			}
		}()
	}
	wg.Wait()
}

func TestSourcesEmbedded(t *testing.T) {
	for _, c := range []struct {
		name string
		fsys fs.FS
		file string
	}{{"Aide", Aide(), "flux.json"}, {"Tree", Tree(), "consommation.json"}} {
		if _, err := fs.Stat(c.fsys, c.file); err != nil {
			t.Errorf("%s(): %v", c.name, err)
		}
	}
}
