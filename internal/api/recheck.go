package api

import (
	"net/http"

	"koncierge/internal/auth"
)

// Recheck resolves the caller of a request that is still open once more, as the guard did when it came in (without touching the session, which it does not keep alive): a
// long flow (a live tail) asks it from time to time, to end when the session is over or the account changed. An
// error, whatever it is, means the flow must not go on.
func (s *Server) Recheck(r *http.Request) (auth.User, error) {
	if s.auth == nil {
		return auth.Anonymous(), nil
	}
	return s.auth.Check(r.Context(), r)
}
