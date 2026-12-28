// Package web embeds the compiled web UI (web/dist, built with `npm run
// build` and committed) so that the koncierge binary serves it without any
// file or network access.
package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed all:dist
var dist embed.FS

// The explanations of the screens and the table of the tree are JSON read by
// the server too (the assistant explains a screen from them).
//
//go:embed src/lib/aide/*.json src/lib/tree/*.json
var sources embed.FS

// Aide is the folder of the explanations of the screens (one JSON each).
func Aide() fs.FS { return sub("src/lib/aide") }

// Tree is the folder of the table of the tree (one JSON per domain).
func Tree() fs.FS { return sub("src/lib/tree") }

func sub(dir string) fs.FS {
	f, err := fs.Sub(sources, dir)
	if err != nil {
		panic(err) // the embed directive guarantees the directory
	}
	return f
}

// Handler serves the UI: hashed assets with a long cache, index.html for
// every other application route (permalinks), never for /api or /healthz.
func Handler() http.Handler {
	root, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // the embed directive guarantees the directory
	}
	return handler(root)
}

// gzFile is the gzip form of one asset, computed on first request.
type gzFile struct {
	once sync.Once
	data []byte
}

// acceptsGzip reports whether the Accept-Encoding header allows gzip
// (explicitly or by "*"), "gzip;q=0" being a refusal.
func acceptsGzip(h string) bool {
	q := -1.0
	for _, part := range strings.Split(h, ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		coding = strings.ToLower(strings.TrimSpace(coding))
		if coding != "gzip" && coding != "x-gzip" && coding != "*" {
			continue
		}
		v := 1.0
		for _, p := range strings.Split(params, ";") {
			if k, val, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if f, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
					v = f
				}
			}
		}
		if coding != "*" || q < 0 { // an explicit gzip entry wins over "*"
			q = v
		}
		if coding != "*" {
			break
		}
	}
	return q > 0
}

func compressible(name string) bool {
	switch path.Ext(name) {
	case ".js", ".css", ".svg", ".json":
		return true
	}
	return false
}

func handler(root fs.FS) http.Handler {
	gz := map[string]*gzFile{}
	var gzMu sync.Mutex
	gzipOf := func(name string) []byte {
		gzMu.Lock()
		g := gz[name]
		if g == nil {
			g = &gzFile{}
			gz[name] = g
		}
		gzMu.Unlock()
		g.once.Do(func() {
			raw, err := fs.ReadFile(root, name)
			if err != nil {
				return
			}
			var b bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
			zw.Write(raw)
			zw.Close()
			g.data = b.Bytes()
		})
		return g.data
	}
	files := http.FileServer(http.FS(root))
	index, _ := fs.ReadFile(root, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(p, "/api/") || p == "/healthz" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		name := strings.TrimPrefix(p, "/")
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(root, name); err == nil && !st.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					if compressible(name) {
						w.Header().Add("Vary", "Accept-Encoding")
						if acceptsGzip(r.Header.Get("Accept-Encoding")) {
							if data := gzipOf(name); data != nil {
								w.Header().Set("Content-Encoding", "gzip")
								http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
								return
							}
						}
					}
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(index)
	})
}
