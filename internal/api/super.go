package api

import "net/http"

// handleSuperWhoami is the first route behind the Super guard, and proves it: it answers 200 to
// a session of a super administrator and 404 to everybody else (see allowed). The routes of the
// settings come next to it.
func (s *Server) handleSuperWhoami(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, map[string]any{"user": s.User(r).Name, "super": true})
}
