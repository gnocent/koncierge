package clusters

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/registry"
)

// W-22: "1042", "id 1042" or "#1042" in the search finds the subjects whose last version carries that identifier. The answer is the
// memory of the collection: no registry is asked while typing. A schema that is not there (an older version, a registry not
// collected yet) is asked of the registry only when the person clicks (schemaByID).

var schemaIDQuery = regexp.MustCompile(`^(?:id\s*|#\s*)?(\d{1,10})$`)

// schemaIDAsked reads the identifier a search text asks for, 0 when it asks for none.
func schemaIDAsked(q string) int {
	m := schemaIDQuery.FindStringSubmatch(q)
	if m == nil {
		return 0
	}
	id, _ := strconv.Atoi(m[1])
	return id
}

// subjectsOfLatestID gives the live subjects whose last version carries the identifier, sorted, with that version.
func (c *Cluster) subjectsOfLatestID(id int) (subjects []string, versions []int) {
	if c.Cfg.SchemaRegistry == nil {
		return nil, nil
	}
	s := &c.schemaSt
	s.mu.Lock()
	for name, st := range s.subject {
		if st.Detail.Latest.ID == id && st.Detail.Latest.Version > 0 && !st.Detail.Deleted() && !s.deleted[name] {
			subjects = append(subjects, name)
		}
	}
	slices.Sort(subjects)
	for _, name := range subjects {
		versions = append(versions, s.subject[name].Detail.Latest.Version)
	}
	s.mu.Unlock()
	return subjects, versions
}

// schemaPlace is a subject and a version that hold a schema.
type schemaPlace struct {
	Subject string `json:"subject"`
	Version int    `json:"version"`
}

// schemaByIDOut is what the registry says of an identifier.
type schemaByIDOut struct {
	ID       int           `json:"id"`
	Type     string        `json:"type"`
	Subjects []schemaPlace `json:"subjects"`
}

func registerSchemaByID(s *api.Server, h *handlers) {
	// Not under /schemas/: that tree already holds {subject}/usage, diff and history, which this pattern would overlap.
	s.Handle("GET /api/v1/clusters/{id}/schema-ids/{schema}", api.Reader, h.schemaByID)
}

// schemaByID asks the registry for an identifier, on the click of "Ask the registry": the schema, and where it is registered.
func (h *handlers) schemaByID(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	id, err := strconv.Atoi(r.PathValue("schema"))
	if err != nil || id < 1 {
		h.s.Fail(w, r, api.BadRequest("invalid schema identifier "+r.PathValue("schema")))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), schemaTextWait)
	defer cancel()
	s, err := c.schemas.SchemaByID(ctx, id)
	if err != nil {
		h.s.Fail(w, r, schemaError(err))
		return
	}
	out := schemaByIDOut{ID: id, Type: s.Type, Subjects: []schemaPlace{}}
	// A registry older than the route has none: the schema is known, its places are not.
	places, err := c.schemas.SubjectsOfID(ctx, id)
	if err != nil && !registry.NotFound(err) {
		h.s.Fail(w, r, schemaError(err))
		return
	}
	for _, p := range places {
		out.Subjects = append(out.Subjects, schemaPlace{Subject: p.Subject, Version: p.Version})
	}
	api.WriteJSON(w, http.StatusOK, out)
}
