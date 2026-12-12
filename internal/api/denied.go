package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"koncierge/internal/auth"
)

// deniedWindow is the time during which a refusal of the same person, on the same route and cluster, is counted
// instead of written again.
const deniedWindow = 10 * time.Minute

type deniedKey struct{ actor, route, cluster string }

type deniedState struct {
	last time.Time
	more int
}

// deniedLog remembers when a refusal was last written, and how many were kept quiet since.
type deniedLog struct {
	mu sync.Mutex
	by map[deniedKey]*deniedState
}

// next says whether the refusal is written now, and how many refusals of the same key were kept quiet since the
// previous line.
func (d *deniedLog) next(k deniedKey, now time.Time) (write bool, more int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[deniedKey]*deniedState{}
	}
	if len(d.by) > 2000 {
		for key, st := range d.by {
			if now.Sub(st.last) >= deniedWindow {
				delete(d.by, key)
			}
		}
	}
	st, ok := d.by[k]
	if ok && now.Sub(st.last) < deniedWindow {
		st.more++
		return false, 0
	}
	more = 0
	if ok {
		more = st.more
	}
	d.by[k] = &deniedState{last: now}
	return true, more
}

// Denied writes the journal line of a 403 `forbidden` that Koncierge answers to the caller of r: one line at most per
// person, route and cluster every ten minutes, with the count of those kept quiet since the previous line. The
// request names the cluster by {id}; a call of the assistant in process is marked `via: assistant`. Errors are logged:
// the answer does not change.
func (s *Server) Denied(r *http.Request, need string) {
	s.DeniedOn(r, "", need)
}

// DeniedOn is Denied for a refusal on the cluster that the handler names, when the route has no {id} (the silences,
// the notes) or the missing role is the one of another cluster than {id}; empty, the cluster of the route.
func (s *Server) DeniedOn(r *http.Request, cluster, need string) {
	if cluster == "" {
		cluster = r.PathValue("id")
	}
	s.deniedBy(r, s.User(r), cluster, need)
}

func (s *Server) deniedBy(r *http.Request, u auth.User, cluster, need string) {
	if s.store == nil || u.Name == "" {
		return
	}
	route := r.Pattern
	if route == "" {
		route = r.Method + " " + r.URL.Path
	}
	write, more := s.denials.next(deniedKey{u.Name, route, cluster}, s.clock.Now())
	if !write {
		return
	}
	d := map[string]any{"route": route, "need": need}
	if cluster != "" {
		d["have"] = auth.RoleName(u.RoleOn(cluster))
	} else if u.Role != auth.RoleNone {
		d["have"] = auth.RoleName(u.Role)
	}
	if d["have"] == "" || d["have"] == "none" {
		delete(d, "have")
	}
	if more > 0 {
		d["more"] = more
	}
	target := ""
	if cluster != "" {
		target = cluster + "/"
	}
	// The user is not in the context yet when the guard refuses.
	r = r.WithContext(context.WithValue(r.Context(), userKey{}, u))
	s.Audit(r, "auth.denied", target, d)
}
