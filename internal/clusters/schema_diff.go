package clusters

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"sync"

	"koncierge/internal/api"
	"koncierge/internal/registry"
	"koncierge/internal/registry/semdiff"
)

func registerSchemaDiff(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/schemas/{subject}/diff", api.Reader, h.schemaDiff)
}

// unjudgedReference is the value of diffOut.Unjudged.
const unjudgedReference = "reference"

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
	// Unjudged says that a schema taken by reference was not read, so nothing is concluded; absent otherwise. For JSON Schema
	// and Protobuf nothing is compared then, and Reason says reference too.
	Unjudged string `json:"unjudged,omitempty"`
	// Order is which side to update first for this change to be safe; absent when it is not judged.
	Order string `json:"order,omitempty"`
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
		// The last live version and the one before it, from what the collection holds of the subject.
		st := c.schemaSnapshot().subject[subject]
		all := st.Detail.allVersions()
		if st.ReadMs == 0 || len(all) < 2 {
			h.s.Fail(w, r, api.BadRequest("from and to are required for a subject whose versions are not known, or that has only one"))
			return
		}
		if to == 0 {
			// the last live version; a subject with none is read by its last
			if to = st.Detail.Latest.Version; to == 0 {
				to = all[len(all)-1]
			}
		}
		if from == 0 {
			shapes := make([]schemaShape, len(all))
			at := len(all) - 1
			for i, v := range all {
				shapes[i] = schemaShape{Version: v, Deleted: slices.Contains(st.Detail.DeletedVersions, v)}
				if v == to {
					at = i
				}
			}
			if from = againstOf(shapes, at); from == 0 {
				h.s.Fail(w, r, api.BadRequest("version "+strconv.Itoa(to)+" has no version before it to compare with: give from and to"))
				return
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
	out, err := c.diffTexts(r.Context(), older.s, newer.s)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out.Subject, out.From, out.To = subject, from, to
	api.WriteJSON(w, http.StatusOK, out)
}

// diffTexts compares two schemas, with the schemas they import; the caller names the subject and the versions.
func (c *Cluster) diffTexts(ctx context.Context, older, newer registry.Schema) (diffOut, error) {
	out := diffOut{Type: schemaTypeOf(newer.Type)}
	// the schemas that the two versions import are read all at once, and the whole of it is bounded: a registry that is slow must
	// not make the page wait for each of them in turn
	ctx, cancel := context.WithTimeout(ctx, schemaTextWait)
	defer cancel()
	var olderRefs, newerRefs semdiff.Refs
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); olderRefs = c.refTextsCached(ctx, older.References) }()
	go func() { defer wg.Done(); newerRefs = c.refTextsCached(ctx, newer.References) }()
	wg.Wait()
	// JSON Schema and Protobuf read nothing right without what they import; Avro compares the rest and is not judged
	missed := missedRefs(older.References, olderRefs) || missedRefs(newer.References, newerRefs)
	if missed {
		out.Unjudged = unjudgedReference
		if out.Type != registry.Avro {
			out.Reason = unjudgedReference
			return out, nil
		}
	}
	res, err := semdiff.DiffRefs(out.Type, older.Schema, newer.Schema, olderRefs, newerRefs)
	switch {
	case errors.Is(err, semdiff.ErrUnreadable):
		out.Reason = "unreadable"
	case errors.Is(err, semdiff.ErrFormat):
		out.Reason = "format"
	case err != nil:
		return out, err
	default:
		out.Comparable, out.Result, out.Order = true, res, orderOfVerdict(res.Verdict)
		out.Judged = res.Verdict != nil && !res.Verdict.Partial
		if res.Unfollowed || res.Verdict != nil && res.Verdict.Partial {
			out.Unjudged = unjudgedReference
		}
	}
	return out, nil
}

// missedRefs says that a schema taken by reference was not read.
func missedRefs(refs []registry.Reference, got semdiff.Refs) bool {
	return slices.ContainsFunc(refs, func(r registry.Reference) bool { _, ok := got[r.Name]; return !ok })
}

// testedDiff draws a schema under test against the version it was tested against (registry.Latest: the last one); nil when
// there is nothing to draw: another type, or a text that cannot be read. The answer of the registry stands without it.
func (c *Cluster) testedDiff(ctx context.Context, subject string, version int, tested registry.Schema) *diffOut {
	older, err := c.schemaTextOf(ctx, subject, version)
	if err != nil || schemaTypeOf(older.s.Type) != schemaTypeOf(tested.Type) {
		return nil
	}
	out, err := c.diffTexts(ctx, older.s, tested)
	if err != nil || !out.Comparable {
		return nil
	}
	out.Subject, out.From = subject, older.s.Version
	return &out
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
