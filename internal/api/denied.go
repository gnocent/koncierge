package api

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"koncierge/internal/auth"
)

// deniedWindow is the time during which a refusal of the same person, on the same route and cluster, is counted
// instead of written again.
const deniedWindow = 10 * time.Minute

type deniedKey struct{ actor, route, cluster, reason string }

type deniedState struct {
	last time.Time
	more int
}

// deniedLog remembers when a refusal was last written, and how many were kept quiet since.
type deniedLog struct {
	mu sync.Mutex
	by map[deniedKey]*deniedState
	// The window of the lines of anonymous refusals: its start, the lines written, the refusals kept out by the cap,
	// and the count of the previous window that the next line still has to say.
	anonStart                             time.Time
	anonWritten, anonSkipped, anonPending int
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

// anonymousCap is how many lines of refusals of people who are not identified the journal takes in an hour.
const (
	anonymousCap    = 60
	anonymousWindow = time.Hour
)

// nextAnonymous is next for a refusal of someone not identified: one line per address and reason in
// deniedWindow, and anonymousCap lines at most in an hour. unwritten is how many refusals the cap kept out of the
// journal in the windows that ended since the last line; it is given to the next line. Only the lines that are written
// are remembered, so the table stays as small as the cap.
func (d *deniedLog) nextAnonymous(k deniedKey, now time.Time) (write bool, more, unwritten int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.by == nil {
		d.by = map[deniedKey]*deniedState{}
	}
	if d.anonStart.IsZero() || now.Sub(d.anonStart) >= anonymousWindow {
		d.anonStart, d.anonWritten = now, 0
		d.anonPending += d.anonSkipped
		d.anonSkipped = 0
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
		return false, 0, 0
	}
	if d.anonWritten >= anonymousCap {
		d.anonSkipped++
		return false, 0, 0
	}
	if ok {
		more = st.more
	}
	d.by[k] = &deniedState{last: now}
	d.anonWritten++
	unwritten, d.anonPending = d.anonPending, 0
	return true, more, unwritten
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
	s.deniedWith(r, u, cluster, need, "")
}

// DeniedWhy writes the journal line of a refusal that is not a missing role, with its reason (`unauthenticated`,
// `cross_site`, `csrf`, `throttled`), for the person that r has, or for no one: then the actor is `anonymous`, the
// key is the address of the client (no port) and the reason, and the lines are capped at sixty an hour;
// the first line after that hour says how many were not written.
func (s *Server) DeniedWhy(r *http.Request, reason string) {
	if s.store == nil {
		return
	}
	u := s.User(r)
	if u.Name != "" {
		s.deniedWith(r, u, r.PathValue("id"), "", reason)
		return
	}
	route := routeOf(r)
	ip := clientAddr(r)
	write, more, unwritten := s.denials.nextAnonymous(deniedKey{"", "", ip, reason}, s.clock.Now())
	if !write {
		return
	}
	d := map[string]any{"route": route, "reason": reason, "ip": ip}
	if more > 0 {
		d["more"] = more
	}
	if unwritten > 0 {
		d["unwritten"] = unwritten
	}
	if err := s.store.Audit(context.WithoutCancel(r.Context()), "anonymous", "auth.denied", "", d); err != nil {
		s.log.Error("audit", "action", "auth.denied", "err", err)
	}
}

func routeOf(r *http.Request) string {
	if r.Pattern != "" {
		return r.Pattern
	}
	return r.Method + " " + r.URL.Path
}

// clientAddr is the address of the client without its port.
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) deniedWith(r *http.Request, u auth.User, cluster, need, reason string) {
	route := routeOf(r)
	write, more := s.denials.next(deniedKey{u.Name, route, cluster, reason}, s.clock.Now())
	if !write {
		return
	}
	d := map[string]any{"route": route}
	if need != "" {
		d["need"] = need
	}
	if reason != "" {
		d["reason"] = reason
	}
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
