package clusters

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"

	"koncierge/internal/api"
	"koncierge/internal/registry"
	"koncierge/internal/registry/semdiff"
)

func registerSchemaDiff(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/schemas/{subject}/diff", api.Reader, h.schemaDiff)
}

// diffOut is what changed in the content of a subject between two of its versions.
type diffOut struct {
	Subject string `json:"subject"`
	From    int    `json:"from"`
	To      int    `json:"to"`
	Type    string `json:"type"`
	// Comparable is false when a text could not be read as a schema of its format: Reason says so, and nothing else is given.
	Comparable bool   `json:"comparable"`
	Reason     string `json:"reason,omitempty"`
	*semdiff.Result
	// Judged says that the result carries a verdict by level of compatibility: only Avro has one (its rules are written in its
	// specification); for the others the registry decides, and the test of compatibility asks it.
	Judged bool `json:"judged"`
}

func versionParam(r *http.Request, name string) (int, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, api.BadRequest(name + " is a version number, from 1")
	}
	return n, nil
}

func (h *handlers) schemaDiff(w http.ResponseWriter, r *http.Request) {
	c, ok := h.schemaCluster(w, r)
	if !ok {
		return
	}
	subject := r.PathValue("subject")
	from, err := versionParam(r, "from")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	to, err := versionParam(r, "to")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if from == 0 || to == 0 {
		// The last version and the one before it, from what the collection holds of the subject.
		st := c.schemaSnapshot().subject[subject]
		all := st.Detail.allVersions()
		if st.ReadMs == 0 || len(all) < 2 {
			h.s.Fail(w, r, api.BadRequest("from and to are required for a subject whose versions are not known, or that has only one"))
			return
		}
		if to == 0 {
			to = all[len(all)-1]
		}
		if from == 0 {
			from = all[len(all)-2]
			for i := len(all) - 1; i >= 0; i-- {
				if all[i] < to {
					from = all[i]
					break
				}
			}
		}
	}
	if from == to {
		h.s.Fail(w, r, api.BadRequest("from and to are the same version"))
		return
	}
	older, err := c.schemaTextOf(r.Context(), subject, from)
	if err != nil {
		h.s.Fail(w, r, schemaError(err))
		return
	}
	newer, err := c.schemaTextOf(r.Context(), subject, to)
	if err != nil {
		h.s.Fail(w, r, schemaError(err))
		return
	}
	out := diffOut{Subject: subject, From: from, To: to, Type: schemaTypeOf(newer.s.Type)}
	// the schemas that the two versions import are read all at once, and the whole of it is bounded: a registry that is slow must
	// not make the page wait for each of them in turn
	ctx, cancel := context.WithTimeout(r.Context(), schemaTextWait)
	defer cancel()
	var olderRefs, newerRefs semdiff.Refs
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); olderRefs = c.refTextsCached(ctx, older.s.References) }()
	go func() { defer wg.Done(); newerRefs = c.refTextsCached(ctx, newer.s.References) }()
	wg.Wait()
	res, err := semdiff.DiffRefs(out.Type, older.s.Schema, newer.s.Schema, olderRefs, newerRefs)
	switch {
	case errors.Is(err, semdiff.ErrUnreadable):
		out.Reason = "unreadable"
	case errors.Is(err, semdiff.ErrFormat):
		out.Reason = "format"
	case err != nil:
		h.s.Fail(w, r, err)
		return
	default:
		out.Comparable, out.Result, out.Judged = true, res, res.Verdict != nil
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// refTextsCached reads the schemas that a version imports through the memory of the texts, at the same time; one that cannot be
// read (or not before ctx ends) is left out.
func (c *Cluster) refTextsCached(ctx context.Context, refs []registry.Reference) semdiff.Refs {
	if len(refs) == 0 {
		return nil
	}
	refs = refs[:min(len(refs), 10)]
	texts := make([]string, len(refs))
	got := make([]bool, len(refs))
	var wg sync.WaitGroup
	for i, ref := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if t, err := c.schemaTextOf(ctx, ref.Subject, ref.Version); err == nil {
				texts[i], got[i] = t.s.Schema, true
			}
		}()
	}
	wg.Wait()
	out := semdiff.Refs{}
	for i, ref := range refs {
		if got[i] {
			out[ref.Name] = texts[i]
		}
	}
	return out
}
