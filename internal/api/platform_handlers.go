package api

import (
	"errors"
	"net/http"
	"strconv"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The routes of the accesses are registered with the Super guard (see New): a session of a super
// administrator, and nobody else.

// directoryOnly answers the routes of the platform accesses outside the directory mode: they do not
// exist there. It says whether it did.
func (s *Server) directoryOnly(w http.ResponseWriter) bool {
	if s.auth != nil && s.auth.Mode() == auth.ModeLDAP {
		return false
	}
	WriteError(w, http.StatusConflict, "not_ldap", auth.ErrNoPlatform.Error())
	return true
}

// PlatformCreated answers the creation of a platform access: the secret is shown this once.
type PlatformCreated struct {
	store.PlatformAccess
	Secret string `json:"secret"`
}

// handlePlatformList lists the platform accesses, newest first.
func (s *Server) handlePlatformList(w http.ResponseWriter, r *http.Request) {
	if s.directoryOnly(w) {
		return
	}
	list, err := s.store.PlatformAccesses(r.Context())
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, list)
}

// handlePlatformCreate creates a platform access for a shared agent.
func (s *Server) handlePlatformCreate(w http.ResponseWriter, r *http.Request) {
	if s.directoryOnly(w) {
		return
	}
	var body struct {
		Name       string   `json:"name"`
		Groups     []string `json:"groups"`
		AllowedIPs []string `json:"allowed_ips"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		s.Fail(w, r, err)
		return
	}
	secret, a, err := s.auth.CreatePlatformAccess(r.Context(), s.User(r).Name, auth.PlatformOptions{Name: body.Name, Groups: body.Groups, AllowedIPs: body.AllowedIPs})
	switch {
	case errors.Is(err, auth.ErrBadAccess):
		s.Fail(w, r, BadRequest(err.Error()))
		return
	case errors.Is(err, store.ErrExists):
		WriteError(w, http.StatusConflict, "exists", "a platform access has this name")
		return
	case err != nil:
		s.Fail(w, r, err)
		return
	}
	// The audit trail is read by every global operator: the name of the access (the target) and how many groups and
	// addresses it has, not which.
	s.Audit(r, "platform.create", a.Name, map[string]any{"id": a.ID, "groups": len(a.Groups), "allowed_ips": len(a.AllowedIPs)})
	WriteJSON(w, http.StatusCreated, PlatformCreated{PlatformAccess: a, Secret: secret})
}

// handlePlatformRevoke revokes a platform access: its secret opens nothing from then on.
func (s *Server) handlePlatformRevoke(w http.ResponseWriter, r *http.Request) {
	if s.directoryOnly(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.Fail(w, r, BadRequest("invalid access id"))
		return
	}
	// The name is read first: the audit trail names the access, not only its number.
	name := strconv.FormatInt(id, 10)
	if list, err := s.store.PlatformAccesses(r.Context()); err == nil {
		for _, a := range list {
			if a.ID == id {
				name = a.Name
			}
		}
	}
	if err := s.store.DeletePlatformAccess(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		s.Fail(w, r, NotFound("no such platform access"))
		return
	} else if err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Audit(r, "platform.revoke", name, map[string]any{"id": id})
	w.WriteHeader(http.StatusNoContent)
}
