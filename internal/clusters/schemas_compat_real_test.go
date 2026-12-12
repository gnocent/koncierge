package clusters

import (
	"net/http"
	"strings"
	"testing"
)

// Found on a real registry (Confluent 7.9): asked whether a schema is compatible with the last
// version of a subject it does not have, it answers that it is, with a 200, where the simulated
// one answers 404. The subject is still new: nothing is there to be compatible with, and the
// answer says so.
func TestASchemaForANewSubjectIsNewEvenWhenTheRegistryAnswersCompatible(t *testing.T) {
	asked := 0
	r, _ := httpRegistry(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Method == http.MethodPost && strings.HasPrefix(req.URL.Path, "/compatibility/subjects/brand-new-value/") {
				asked++
				w.Header().Set("Content-Type", "application/vnd.schemaregistry.v1+json")
				w.Write([]byte(`{"is_compatible":true}`))
				return
			}
			next.ServeHTTP(w, req)
		})
	}, "")
	status, got := r.compat("brand-new-value", map[string]any{"schema": orderIncompatible})
	if asked != 1 || status != 200 || !got.Compatible || got.Note != "new_subject" || got.Level != "BACKWARD" || got.Messages == nil || len(got.Messages) != 0 {
		t.Fatalf("new subject (the registry asked %d times): %d %+v", asked, status, got)
	}
	// A subject it has is not new for that, whatever it answers.
	if status, got = r.compat("orders-value", map[string]any{"schema": orderCompatible}); status != 200 || !got.Compatible || got.Note != "" {
		t.Errorf("a subject the registry has: %d %+v", status, got)
	}
}
