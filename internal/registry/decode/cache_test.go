package decode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
)

// A stream of identifiers that do not exist must not push out the schemas that
// are in use: the failures are the first to go, and the cache stays bounded.
func TestTheCacheIsBoundedAndKeepsWhatIsInUse(t *testing.T) {
	var forOne atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/schemas/ids/")
		if path == r.URL.Path || strings.HasSuffix(path, "/versions") {
			http.NotFound(w, r)
			return
		}
		n, _ := strconv.Atoi(path)
		if n == 1 {
			forOne.Add(1)
		}
		if n > 900 {
			http.Error(w, `{"error_code":40403,"message":"Schema not found"}`, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"schema":"{\"type\":\"string\"}"}`))
	}))
	t.Cleanup(srv.Close)
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	d := New(c, nil)
	read := func(id int) error {
		_, err := d.Decode(context.Background(), []byte{0, 0, 0, byte(id >> 8), byte(id), 2, 'a'}, "")
		return err
	}
	for id := 1; id <= 900; id++ {
		if err := read(id); err != nil {
			t.Fatalf("schema %d: %v", id, err)
		}
	}
	for id := 1001; id <= 2500; id++ {
		_ = read(id) // unknown: each one is a failure that is kept
		if len(d.entries) > maxSchemas {
			t.Fatalf("%d schemas kept at identifier %d", len(d.entries), id)
		}
	}
	// The ones in use were not the ones that left.
	if err := read(1); err != nil || forOne.Load() != 1 {
		t.Errorf("schema 1 after the flood: %v, asked %d times", err, forOne.Load())
	}
}
