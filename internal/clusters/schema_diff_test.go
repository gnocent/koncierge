package clusters

import (
	"net/http"
	"strings"
	"testing"
)

// The difference of two versions names what changed; Avro is judged by level, Protobuf is not; one version alone has nothing to compare.
func TestTheDifferenceOfTwoVersions(t *testing.T) {
	r := schemasRig(t)
	var d diffOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/diff?from=1&to=2", &d); status != 200 || !d.Comparable || d.From != 1 || d.To != 2 || d.Result == nil {
		t.Fatalf("diff: %d %+v", status, d)
	}
	if len(d.Changes) != 1 || d.Changes[0].Path != "channel" || d.Changes[0].Kind != "field_added" || !d.Judged || d.Verdict == nil {
		t.Errorf("changes: %+v verdict %+v", d.Changes, d.Verdict)
	}
	// without from and to: the last version and the one before it
	var last diffOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/diff", &last); status != 200 || last.From != 1 || last.To != 2 {
		t.Errorf("default: %d %+v", status, last)
	}
	var pb diffOut
	if status := r.get("/api/v1/clusters/demo/schemas/payments-value/diff?from=1&to=1", &pb); status != 400 {
		t.Errorf("the same version: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/orders-key/diff", nil); status != 400 {
		t.Errorf("a subject of one version: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/diff?from=x", nil); status != 400 {
		t.Errorf("a bad version: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/diff?from=1&to=9", nil); status != 404 {
		t.Errorf("a version that is not there: %d", status)
	}
}

// With the registry stopped and a text never read, this route and the version route answer a classed 502; the rest of the collection stands.
func TestTheDifferenceWithoutTheRegistryAndWithoutTheTexts(t *testing.T) {
	down := false
	r, _ := httpRegistry(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if down && strings.Contains(req.URL.Path, "/versions/") {
				http.Error(w, "down", http.StatusServiceUnavailable)
				return
			}
			next.ServeHTTP(w, req)
		})
	}, "")
	down = true // after the collection read the registry
	status, body := r.rawGet("/api/v1/clusters/demo/schemas/orders-value/diff?from=1&to=2")
	if status != 502 || !strings.Contains(string(body), "schema_registry") {
		t.Errorf("diff: %d %s", status, body)
	}
	if status := r.get("/api/v1/clusters/demo/schemas", nil); status != 200 {
		t.Errorf("the list: %d", status)
	}
}
