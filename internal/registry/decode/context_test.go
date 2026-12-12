package decode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
)

// The same identifier designates a schema in each context: the cache keeps them apart.
func TestContextSameIdentifierTwoSchemas(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/schemas/ids/7" {
			http.NotFound(w, r)
			return
		}
		asked.Add(1)
		if r.URL.Query().Get("subject") == ":.paris:" {
			_, _ = w.Write([]byte(`{"schema":"{\"type\":\"long\"}"}`))
			return
		}
		_, _ = w.Write([]byte(`{"schema":"{\"type\":\"string\"}"}`))
	}))
	t.Cleanup(srv.Close)
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	d := New(c, nil)
	msg := []byte{0, 0, 0, 0, 7, 2, 'a'}
	// As a string: the zigzag byte 2 is the length 1, then "a".
	r, err := d.Decode(context.Background(), msg, "")
	if err != nil || r.Text != `"a"` {
		t.Fatalf("default context: %q %v", r.Text, err)
	}
	// As a long: the byte 2 is 1, and "a" is left over.
	r, err = d.Decode(WithContext(context.Background(), ".paris"), []byte{0, 0, 0, 0, 7, 2}, "")
	if err != nil || r.Text != "1" {
		t.Fatalf(".paris context: %q %v", r.Text, err)
	}
	for i := 0; i < 2; i++ {
		_, _ = d.Decode(context.Background(), msg, "")
		_, _ = d.Decode(WithContext(context.Background(), ".paris"), []byte{0, 0, 0, 0, 7, 2}, "")
	}
	if asked.Load() != 2 {
		t.Errorf("schema 7 asked %d times, want once per context", asked.Load())
	}
}

// Within a context, the places of the identifier and the schemas it refers to are asked in that context, not in the default one.
func TestContextAsksPlacesAndReferencesInContext(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.RequestURI())
		mu.Unlock()
		switch r.URL.Path {
		case "/schemas/ids/7":
			_, _ = w.Write([]byte(`{"schemaType":"AVRO","schema":"{\"type\":\"record\",\"name\":\"A\",\"fields\":[{\"name\":\"b\",\"type\":\"B\"}]}","references":[{"name":"B","subject":"b-value","version":1}]}`))
		case "/schemas/ids/7/versions":
			_, _ = w.Write([]byte(`[{"subject":":.paris:a-value","version":1}]`))
		default:
			_, _ = w.Write([]byte(`{"schemaType":"AVRO","schema":"{\"type\":\"record\",\"name\":\"B\",\"fields\":[{\"name\":\"x\",\"type\":\"string\"}]}"}`))
		}
	}))
	t.Cleanup(srv.Close)
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	d := New(c, nil)
	if _, err := d.Decode(WithContext(context.Background(), ".paris"), []byte{0, 0, 0, 0, 7, 2, 'a'}, ""); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	got := strings.Join(asked, " ")
	for _, want := range []string{"/schemas/ids/7/versions?subject=%3A.paris%3A", "/subjects/:.paris:b-value/versions/1"} {
		if !strings.Contains(got, want) {
			t.Errorf("not asked %q in %s", want, got)
		}
	}
}
