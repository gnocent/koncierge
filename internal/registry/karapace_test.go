package registry_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
)

// What Karapace 6.2.4 answers where the registry of Confluent answers otherwise (probed on the bench of
// the ecosystem): the level of a subject that it does not have is a 404, and the test of a schema against
// the last version of such a subject says that the version -1 is not found.
func karapace(t *testing.T) *registry.Client {
	t.Helper()
	mux := http.NewServeMux()
	json := func(w http.ResponseWriter, status int, body string) {
		w.Header().Set("Content-Type", "application/vnd.schemaregistry.v1+json")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}
	mux.HandleFunc("GET /config", func(w http.ResponseWriter, r *http.Request) { json(w, 200, `{"compatibilityLevel":"BACKWARD"}`) })
	mux.HandleFunc("GET /config/{subject}", func(w http.ResponseWriter, r *http.Request) {
		json(w, 404, `{"error_code":40401,"message":"Subject '`+r.PathValue("subject")+`' not found."}`)
	})
	mux.HandleFunc("POST /compatibility/subjects/{subject}/versions/{version}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("version") == "latest" {
			json(w, 404, `{"error_code":40402,"message":"Version -1 not found."}`)
			return
		}
		json(w, 404, `{"error_code":40402,"message":"Version 3 not found."}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTheLevelOfASubjectThatKarapaceDoesNotHaveIsTheGlobalOne(t *testing.T) {
	c := karapace(t)
	level, err := c.Level(context.Background(), "new-value")
	if err != nil || level != "BACKWARD" {
		t.Errorf("level of a subject not registered yet: %q, %v", level, err)
	}
	// Its own level is what it is: none.
	if own, err := c.OwnLevel(context.Background(), "new-value"); err != nil || own != "" {
		t.Errorf("own level: %q, %v", own, err)
	}
}

func TestTheTestAgainstTheLastVersionOfASubjectThatKarapaceDoesNotHaveIsASubjectNotFound(t *testing.T) {
	c := karapace(t)
	candidate := registry.Schema{Type: registry.Avro, Schema: `{"type":"string"}`}
	if _, err := c.Compatibility(context.Background(), "new-value", registry.Latest, candidate); !registry.SubjectNotFound(err) {
		t.Errorf("latest of a subject that is not there: %v", err)
	}
	// A version that is asked for by its number and is not there stays a version that is not found.
	if _, err := c.Compatibility(context.Background(), "new-value", 3, candidate); err == nil || registry.SubjectNotFound(err) || !registry.NotFound(err) {
		t.Errorf("version 3: %v", err)
	}
}

// Karapace has no /contexts: the registry has no context, and a schema is read as without any.
func TestKarapaceHasNoContext(t *testing.T) {
	c := karapace(t)
	if got, err := c.Contexts(context.Background()); err != nil || len(got) != 0 {
		t.Errorf("contexts: %v %v", got, err)
	}
}
