package clusters

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/registry"
)

// The count of the shapes is out of the pass: what was read is served, and a gesture is not held, while texts are slow.
func TestThePassIsFreeWhileTheShapesAreCounted(t *testing.T) {
	r, stub := shapeRig(t, 1, 2)
	asked, release := make(chan struct{}, 8), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.Contains(req.URL.Path, "/versions/") && !strings.HasSuffix(req.URL.Path, "latest") {
			asked <- struct{}{}
			<-release
		}
		stub.ServeHTTP(w, req)
	}))
	defer srv.Close()
	var err error
	if r.c.schemas, err = registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil); err != nil {
		t.Fatal(err)
	}
	counted := make(chan struct{})
	go func() { r.c.schemaPass(r.ctx); close(counted) }()
	<-asked
	if st := r.c.schemaSnapshot().subject["s-value"]; st.ReadMs == 0 {
		t.Error("the detail waits for the count")
	}
	gesture := make(chan struct{})
	go func() { r.c.refreshSchemaSubject(r.ctx, "s-value"); close(gesture) }()
	select {
	case <-gesture:
	case <-time.After(3 * time.Second):
		t.Error("a gesture waits for the count")
	}
	close(release)
	<-counted
	<-gesture
	if got := r.shapes(); got != "1 2" {
		t.Errorf("%s", got)
	}
}
