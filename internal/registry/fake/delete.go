package fake

import (
	"net/http"
	"slices"
	"strconv"
)

// The deletions, the lookup of a schema under a subject, the references and the modes: what the
// registry does in two times (a soft deletion that keeps what it deletes out of sight, then a
// permanent one that removes it), with the error codes of the real one: 40401 a subject it does not
// have, 40402 a version, 40404 a subject already deleted softly, 40405 a subject removed before
// being deleted, 40406 and 40407 the same for a version, 42205 a write in READONLY, 42206 a version
// that other schemas refer to.

// failReadOnly refuses a write, as the registry does in the mode READONLY.
func failReadOnly(w http.ResponseWriter, subject string) {
	fail(w, http.StatusUnprocessableEntity, 42205, "Subject '%s' in read-only mode", subject)
}

func failReferenced(w http.ResponseWriter, subject string, n int) {
	fail(w, http.StatusUnprocessableEntity, 42206, "One or more references exist to the schema {magic=1,keytype=SCHEMA,subject=%s,version=%d}.", subject, n)
}

// lookupSchema finds the version of a subject that holds the schema of the body.
func (r *Registry) lookupSchema(w http.ResponseWriter, req *http.Request) {
	s, ok := candidate(w, req)
	if !ok {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	live := r.live(subject)
	if len(live) == 0 {
		fail(w, http.StatusNotFound, 40401, "Subject '%s' not found.", subject)
		return
	}
	id := r.find(s)
	i := slices.IndexFunc(live, func(v version) bool { return id != 0 && v.id == id })
	if i < 0 {
		fail(w, http.StatusNotFound, 40403, "Schema not found")
		return
	}
	out := wireOf(r.schemas[id-1])
	out.Subject, out.ID, out.Version = subject, id, live[i].n
	reply(w, http.StatusOK, out)
}

// referenced gives the identifiers of the live schemas that refer to a version of a subject,
// without those of the subject itself when own is false.
func (r *Registry) referenced(subject string, n int, own bool) []int {
	out := []int{}
	for name := range r.subjects {
		if name == subject && !own {
			continue
		}
		for _, v := range r.live(name) {
			for _, ref := range r.schemas[v.id-1].refs {
				if ref.Subject == subject && ref.Version == n && !slices.Contains(out, v.id) {
					out = append(out, v.id)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

func (r *Registry) referencedBy(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	v, ok := r.lookup(w, subject, req.PathValue("version"), false)
	if !ok {
		return
	}
	reply(w, http.StatusOK, r.referenced(subject, v.n, true))
}

// deleteVersion deletes a version of a subject: softly, or for good (permanent=true) when it was
// deleted first.
func (r *Registry) deleteVersion(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subject, permanent := req.PathValue("subject"), req.URL.Query().Get("permanent") == "true"
	all := r.subjects[subject]
	if len(all) == 0 {
		fail(w, http.StatusNotFound, 40401, "Subject '%s' not found.", subject)
		return
	}
	if r.readOnly(subject) {
		failReadOnly(w, subject)
		return
	}
	var n int
	if v := req.PathValue("version"); v == "latest" || v == "-1" {
		live := r.live(subject)
		if len(live) == 0 {
			fail(w, http.StatusNotFound, 40401, "Subject '%s' not found.", subject)
			return
		}
		n = live[len(live)-1].n
	} else if x, err := strconv.Atoi(v); err != nil || x < 1 {
		fail(w, http.StatusUnprocessableEntity, 42202, "The specified version '%s' is not a valid version id. Allowed values are between [1, 2^31-1] and the string \"latest\"", v)
		return
	} else {
		n = x
	}
	i := slices.IndexFunc(all, func(v version) bool { return v.n == n })
	switch {
	case i < 0:
		fail(w, http.StatusNotFound, 40402, "Version %d not found.", n)
	case all[i].deleted && !permanent:
		fail(w, http.StatusNotFound, 40406, "Subject '%s' Version %d was soft deleted. Set permanent=true to delete permanently", subject, n)
	case !all[i].deleted && permanent:
		fail(w, http.StatusNotFound, 40407, "Subject '%s' Version %d was not deleted first before being permanently deleted", subject, n)
	case !permanent && len(r.referenced(subject, n, true)) > 0:
		failReferenced(w, subject, n)
	case permanent:
		r.emitGone(subject, n)
		r.subjects[subject] = slices.Delete(slices.Clone(all), i, i+1)
		if len(r.subjects[subject]) == 0 {
			delete(r.subjects, subject)
		}
		reply(w, http.StatusOK, n)
	default:
		r.subjects[subject][i].deleted = true
		r.emitSchema(subject, r.subjects[subject][i])
		reply(w, http.StatusOK, n)
	}
}

// deleteSubject deletes every version of a subject: softly, or for good (permanent=true) when they
// all were deleted first. It answers the versions deleted.
func (r *Registry) deleteSubject(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subject, permanent := req.PathValue("subject"), req.URL.Query().Get("permanent") == "true"
	all, live := r.subjects[subject], r.live(subject)
	if len(all) == 0 {
		fail(w, http.StatusNotFound, 40401, "Subject '%s' not found.", subject)
		return
	}
	if r.readOnly(subject) {
		failReadOnly(w, subject)
		return
	}
	switch {
	case !permanent && len(live) == 0:
		fail(w, http.StatusNotFound, 40404, "Subject '%s' was soft deleted.Set permanent=true to delete permanently", subject)
		return
	case permanent && len(live) > 0:
		fail(w, http.StatusNotFound, 40405, "Subject '%s' was not deleted first before being permanently deleted", subject)
		return
	}
	out := []int{}
	if permanent {
		for _, v := range all {
			out = append(out, v.n)
			r.emitGone(subject, v.n)
		}
		delete(r.subjects, subject)
		reply(w, http.StatusOK, out)
		return
	}
	for _, v := range live {
		if len(r.referenced(subject, v.n, false)) > 0 {
			failReferenced(w, subject, v.n)
			return
		}
	}
	for i := range all {
		if !all[i].deleted {
			out = append(out, all[i].n)
		}
		all[i].deleted = true
	}
	r.emitSubjectDeleted(subject, all[len(all)-1].n)
	reply(w, http.StatusOK, out)
}

// getMode answers the mode of the registry, or of a subject: its own, or the global one when it
// is asked to default to it.
func (r *Registry) getMode(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	subject := req.PathValue("subject")
	mode := r.mode
	if subject != "" {
		own, set := r.ownMode[subject]
		switch {
		case set:
			mode = own
		case req.URL.Query().Get("defaultToGlobal") != "true":
			fail(w, http.StatusNotFound, 40409, "Subject '%s' does not have subject-level mode configured", subject)
			return
		}
	}
	reply(w, http.StatusOK, map[string]string{"mode": mode})
}
