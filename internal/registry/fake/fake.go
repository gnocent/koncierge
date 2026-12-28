// Package fake is a Schema Registry in memory that speaks the REST API of
// Confluent, for the tests and for the simulated clusters: it answers what the
// real one answers on the subjects, the versions, the schemas by identifier,
// the compatibility levels and the modes, and it takes the schemas that are
// registered, the versions and subjects that are deleted (softly first, then for good) and the
// levels that are set. Its compatibility check is basic: it
// reads the fields of Avro records and their types, and lets Protobuf and JSON
// Schema through.
package fake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The types of schema, as the registry names them.
const (
	Avro       = "AVRO"
	Protobuf   = "PROTOBUF"
	JSONSchema = "JSON"
)

// Levels lists the compatibility levels that the registry takes.
var Levels = []string{"NONE", "BACKWARD", "BACKWARD_TRANSITIVE", "FORWARD", "FORWARD_TRANSITIVE", "FULL", "FULL_TRANSITIVE"}

// Ref is a schema that another one imports.
type Ref struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Version int    `json:"version"`
}

type schema struct {
	typ  string
	text string
	refs []Ref
}

// version is a version of a subject; deleted is the soft deletion, which keeps it out of sight
// of the reads that do not ask for it.
type version struct {
	n, id   int
	deleted bool
}

// Registry is a Schema Registry in memory. It is an http.Handler.
type Registry struct {
	mu       sync.Mutex
	mux      *http.ServeMux
	schemas  []schema // the identifier is the index plus one
	subjects map[string][]version
	global   string
	own      map[string]string         // the levels set on subjects
	mode     string                    // the global mode
	ownMode  map[string]string         // the modes set on subjects
	journal  func(Record)              // where the changes are written, when the registry keeps a history (schemalog.go)
	contexts map[string]map[int]schema // the schemas of the contexts other than the default one, by identifier (context.go)
	days     map[string]int            // the days before now of its own that History dates its records with (crowd.go)
}

// New is an empty registry, at the level BACKWARD and in the mode READWRITE.
func New() *Registry {
	r := &Registry{subjects: map[string][]version{}, global: "BACKWARD", own: map[string]string{}, mode: "READWRITE", ownMode: map[string]string{}, mux: http.NewServeMux()}
	r.mux.HandleFunc("GET /subjects", r.listSubjects)
	r.mux.HandleFunc("GET /subjects/{subject}/versions", r.listVersions)
	r.mux.HandleFunc("POST /subjects/{subject}/versions", r.register)
	r.mux.HandleFunc("POST /subjects/{subject}", r.lookupSchema)
	r.mux.HandleFunc("DELETE /subjects/{subject}", r.deleteSubject)
	r.mux.HandleFunc("DELETE /subjects/{subject}/versions/{version}", r.deleteVersion)
	r.mux.HandleFunc("GET /subjects/{subject}/versions/{version}/referencedby", r.referencedBy)
	r.mux.HandleFunc("GET /subjects/{subject}/versions/{version}", r.getVersion)
	r.mux.HandleFunc("GET /schemas/ids/{id}", r.getSchema)
	r.mux.HandleFunc("GET /contexts", r.listContexts)
	r.mux.HandleFunc("GET /schemas/ids/{id}/versions", r.getSchemaVersions)
	r.mux.HandleFunc("POST /compatibility/subjects/{subject}/versions/{version}", r.testCompatibility)
	r.mux.HandleFunc("GET /config", r.getConfig)
	r.mux.HandleFunc("PUT /config", r.putConfig)
	r.mux.HandleFunc("DELETE /config", r.deleteConfig)
	r.mux.HandleFunc("GET /config/{subject}", r.getConfig)
	r.mux.HandleFunc("PUT /config/{subject}", r.putConfig)
	r.mux.HandleFunc("DELETE /config/{subject}", r.deleteConfig)
	r.mux.HandleFunc("GET /v1/metadata/version", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]string{"version": "7.9.1", "commitId": "fake"})
	})
	r.mux.HandleFunc("GET /mode", r.getMode)
	r.mux.HandleFunc("GET /mode/{subject}", r.getMode)
	return r
}

func (r *Registry) ServeHTTP(w http.ResponseWriter, req *http.Request) { r.mux.ServeHTTP(w, req) }

// SetLevel sets the compatibility level of a subject, the global one when the
// subject is empty.
func (r *Registry) SetLevel(subject, level string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if subject == "" {
		r.global = level
	} else {
		r.own[subject] = level
	}
	r.emitLevel(subject, level)
}

// Add registers a schema under a subject without any check, and gives its
// identifier and its version. A schema that the last version already holds is
// not registered again.
func (r *Registry) Add(subject, typ, text string, refs ...Ref) (id, ver int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.add(subject, schema{typ: typ, text: text, refs: refs})
}

func (r *Registry) add(subject string, s schema) (id, ver int) {
	id = r.idOf(s)
	if live := r.live(subject); len(live) > 0 && live[len(live)-1].id == id {
		return id, live[len(live)-1].n
	}
	// A number is not used again, a deleted version keeping its own.
	versions := r.subjects[subject]
	ver = 1
	if n := len(versions); n > 0 {
		ver = versions[n-1].n + 1
	}
	r.subjects[subject] = append(versions, version{n: ver, id: id})
	r.emitSchema(subject, version{n: ver, id: id})
	return id, ver
}

// live gives the versions of a subject that were not deleted, the oldest first.
func (r *Registry) live(subject string) []version {
	var out []version
	for _, v := range r.subjects[subject] {
		if !v.deleted {
			out = append(out, v)
		}
	}
	return out
}

// shown gives the versions that a read sees: the live ones, or every one when it asks for the
// deleted ones too.
func (r *Registry) shown(subject string, deleted bool) []version {
	if deleted {
		return r.subjects[subject]
	}
	return r.live(subject)
}

// SetMode sets the mode of a subject, the global one when the subject is empty: READWRITE,
// READONLY or IMPORT. In READONLY the registry takes no schema and deletes none.
func (r *Registry) SetMode(subject, mode string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if subject == "" {
		r.mode = mode
	} else {
		r.ownMode[subject] = mode
	}
	r.emitMode(subject, mode)
}

// readOnly says that the mode that applies to a subject (its own wins) refuses the writes of schemas.
func (r *Registry) readOnly(subject string) bool {
	mode, ok := r.ownMode[subject]
	if !ok {
		mode = r.mode
	}
	return strings.HasPrefix(mode, "READONLY")
}

// find gives the identifier of a schema that is held, 0 for one that is not:
// the same text, type and references have the same one under every subject.
func (r *Registry) find(s schema) int {
	for i, o := range r.schemas {
		if o.typ == s.typ && o.text == s.text && slices.Equal(o.refs, s.refs) {
			return i + 1
		}
	}
	return 0
}

func (r *Registry) idOf(s schema) int {
	if id := r.find(s); id != 0 {
		return id
	}
	r.schemas = append(r.schemas, s)
	return len(r.schemas)
}

// effective is the level that applies to a subject.
func (r *Registry) effective(subject string) string {
	if l, ok := r.own[subject]; ok {
		return l
	}
	return r.global
}

// reply writes a JSON answer.
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/vnd.schemaregistry.v1+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fail writes an error as the registry does.
func fail(w http.ResponseWriter, status, code int, format string, args ...any) {
	reply(w, status, map[string]any{"error_code": code, "message": fmt.Sprintf(format, args...)})
}

func (r *Registry) listSubjects(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	deleted := req.URL.Query().Get("deleted") == "true"
	names := make([]string, 0, len(r.subjects))
	for name := range r.subjects {
		if len(r.shown(name, deleted)) > 0 {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	reply(w, http.StatusOK, names)
}

func (r *Registry) listVersions(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	versions := r.shown(subject, req.URL.Query().Get("deleted") == "true")
	if len(versions) == 0 {
		fail(w, http.StatusNotFound, 40401, "Subject '%s' not found.", subject)
		return
	}
	out := make([]int, len(versions))
	for i, v := range versions {
		out[i] = v.n
	}
	reply(w, http.StatusOK, out)
}

// wire is a schema on the wire: the type is left out for Avro, as the registry does.
type wire struct {
	Subject    string `json:"subject,omitempty"`
	ID         int    `json:"id,omitempty"`
	Version    int    `json:"version,omitempty"`
	Type       string `json:"schemaType,omitempty"`
	References []Ref  `json:"references,omitempty"`
	Schema     string `json:"schema"`
}

func wireOf(s schema) wire {
	w := wire{Type: s.typ, References: s.refs, Schema: s.text}
	if s.typ == Avro {
		w.Type = ""
	}
	return w
}

// lookup finds a version of a subject by its number or "latest"; it answers
// the error itself when there is none.
func (r *Registry) lookup(w http.ResponseWriter, subject, v string, deleted bool) (version, bool) {
	versions := r.shown(subject, deleted)
	if len(versions) == 0 {
		fail(w, http.StatusNotFound, 40401, "Subject '%s' not found.", subject)
		return version{}, false
	}
	if v == "latest" || v == "-1" {
		// As the registry 7.9.1 of the bench does: latest with deleted=true finds nothing once
		// every version of the subject was deleted softly.
		if !slices.ContainsFunc(versions, func(x version) bool { return !x.deleted }) {
			fail(w, http.StatusNotFound, 40402, "Version -1 not found.")
			return version{}, false
		}
		return versions[len(versions)-1], true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		fail(w, http.StatusUnprocessableEntity, 42202, "The specified version '%s' is not a valid version id. Allowed values are between [1, 2^31-1] and the string \"latest\"", v)
		return version{}, false
	}
	i := slices.IndexFunc(versions, func(x version) bool { return x.n == n })
	if i < 0 {
		fail(w, http.StatusNotFound, 40402, "Version %d not found.", n)
		return version{}, false
	}
	return versions[i], true
}

func (r *Registry) getVersion(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	v, ok := r.lookup(w, subject, req.PathValue("version"), req.URL.Query().Get("deleted") == "true")
	if !ok {
		return
	}
	out := wireOf(r.schemas[v.id-1])
	out.Subject, out.ID, out.Version = subject, v.id, v.n
	reply(w, http.StatusOK, out)
}

func (r *Registry) getSchema(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, err := strconv.Atoi(req.PathValue("id"))
	if name, ok := contextOf(req.URL.Query().Get("subject")); ok {
		// Within a context, the identifier is that context's own.
		s, found := r.contexts[name][id]
		if err != nil || !found {
			fail(w, http.StatusNotFound, 40403, "Schema %s not found", req.PathValue("id"))
			return
		}
		reply(w, http.StatusOK, wireOf(s))
		return
	}
	if err != nil || id < 1 || id > len(r.schemas) {
		fail(w, http.StatusNotFound, 40403, "Schema %s not found", req.PathValue("id"))
		return
	}
	reply(w, http.StatusOK, wireOf(r.schemas[id-1]))
}

// getSchemaVersions lists the subjects and versions that a schema is under,
// by subject name.
func (r *Registry) getSchemaVersions(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, err := strconv.Atoi(req.PathValue("id"))
	if err != nil || id < 1 || id > len(r.schemas) {
		fail(w, http.StatusNotFound, 40403, "Schema %s not found", req.PathValue("id"))
		return
	}
	type place struct {
		Subject string `json:"subject"`
		Version int    `json:"version"`
	}
	out := []place{}
	for subject, versions := range r.subjects {
		for _, v := range versions {
			if v.id == id && !v.deleted {
				out = append(out, place{subject, v.n})
			}
		}
	}
	slices.SortFunc(out, func(a, b place) int { return strings.Compare(a.Subject, b.Subject) })
	reply(w, http.StatusOK, out)
}

// ID gives the identifier of a version of a subject, 0 when there is none.
func (r *Registry) ID(subject string, ver int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.live(subject) {
		if v.n == ver {
			return v.id
		}
	}
	return 0
}

// candidate reads the schema of a request body, answering the error itself
// when it is not one.
func candidate(w http.ResponseWriter, req *http.Request) (schema, bool) {
	var body struct {
		Schema     string `json:"schema"`
		SchemaType string `json:"schemaType"`
		References []Ref  `json:"references"`
	}
	data, _ := io.ReadAll(io.LimitReader(req.Body, 1<<20))
	if err := json.Unmarshal(data, &body); err != nil || strings.TrimSpace(body.Schema) == "" {
		fail(w, http.StatusUnprocessableEntity, 42201, "Unrecognized field or empty schema")
		return schema{}, false
	}
	s := schema{typ: body.SchemaType, text: body.Schema, refs: body.References}
	if s.typ == "" {
		s.typ = Avro
	}
	switch s.typ {
	case Avro, JSONSchema:
		if !json.Valid([]byte(s.text)) {
			fail(w, http.StatusUnprocessableEntity, 42201, "Invalid schema: not JSON")
			return schema{}, false
		}
	case Protobuf:
	default:
		fail(w, http.StatusUnprocessableEntity, 42201, "Invalid schema type %s", s.typ)
		return schema{}, false
	}
	return s, true
}

// incompatibilities checks a schema against the versions of a subject, as its
// level asks: the last one, or all of them for a transitive level.
func (r *Registry) incompatibilities(subject string, s schema) []string {
	level := r.effective(subject)
	versions := r.live(subject)
	if level == "NONE" || len(versions) == 0 {
		return nil
	}
	if !strings.HasSuffix(level, "_TRANSITIVE") {
		versions = versions[len(versions)-1:]
	}
	var out []string
	for _, v := range versions {
		out = append(out, avroIncompatibilities(strings.TrimSuffix(level, "_TRANSITIVE"), r.schemas[v.id-1], s)...)
	}
	return out
}

func (r *Registry) register(w http.ResponseWriter, req *http.Request) {
	s, ok := candidate(w, req)
	if !ok {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	if r.readOnly(subject) {
		failReadOnly(w, subject)
		return
	}
	// A schema that the subject holds in any of its versions is not registered again.
	if id := r.find(s); id != 0 && slices.ContainsFunc(r.live(subject), func(v version) bool { return v.id == id }) {
		reply(w, http.StatusOK, map[string]int{"id": id})
		return
	}
	if problems := r.incompatibilities(subject, s); len(problems) > 0 {
		fail(w, http.StatusConflict, 409, "Schema being registered is incompatible with an earlier schema for subject \"%s\", details: [%s]", subject, strings.Join(problems, ", "))
		return
	}
	id, _ := r.add(subject, s)
	reply(w, http.StatusOK, map[string]int{"id": id})
}

func (r *Registry) testCompatibility(w http.ResponseWriter, req *http.Request) {
	s, ok := candidate(w, req)
	if !ok {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	if _, ok := r.lookup(w, subject, req.PathValue("version"), false); !ok {
		return
	}
	problems := r.incompatibilities(subject, s)
	out := map[string]any{"is_compatible": len(problems) == 0}
	if req.URL.Query().Get("verbose") == "true" && len(problems) > 0 {
		out["messages"] = problems
	}
	reply(w, http.StatusOK, out)
}

func (r *Registry) getConfig(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	level, set := r.global, true
	if subject != "" {
		level, set = r.own[subject]
		if !set && req.URL.Query().Get("defaultToGlobal") == "true" {
			level, set = r.global, true
		}
	}
	if !set {
		fail(w, http.StatusNotFound, 40408, "Subject '%s' does not have subject-level compatibility configured", subject)
		return
	}
	reply(w, http.StatusOK, map[string]string{"compatibilityLevel": level})
}

func (r *Registry) putConfig(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Compatibility string `json:"compatibility"`
	}
	data, _ := io.ReadAll(io.LimitReader(req.Body, 1<<16))
	if json.Unmarshal(data, &body) != nil || !slices.Contains(Levels, body.Compatibility) {
		fail(w, http.StatusUnprocessableEntity, 42203, "Invalid compatibility level. Valid values are none, backward, backward_transitive, forward, forward_transitive, full, full_transitive")
		return
	}
	r.SetLevel(req.PathValue("subject"), body.Compatibility)
	reply(w, http.StatusOK, map[string]string{"compatibility": body.Compatibility})
}

// deleteConfig removes the level of a subject, which follows the global one
// again, or sets the global one back to BACKWARD; it answers the level removed.
func (r *Registry) deleteConfig(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	if subject == "" {
		old := r.global
		r.global = "BACKWARD"
		r.emitLevel("", "BACKWARD")
		reply(w, http.StatusOK, map[string]string{"compatibilityLevel": old})
		return
	}
	old, ok := r.own[subject]
	if !ok {
		fail(w, http.StatusNotFound, 40408, "Subject '%s' does not have subject-level compatibility configured", subject)
		return
	}
	delete(r.own, subject)
	r.emitLevel(subject, "")
	reply(w, http.StatusOK, map[string]string{"compatibilityLevel": old})
}
