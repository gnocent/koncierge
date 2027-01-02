// Package api serves the REST API and the embedded web UI: the HTTP
// plumbing (router, JSON, errors, role guards, CSRF), the session and
// account routes, the audit trail and the OpenAPI document. The cluster
// routes are registered by their own packages through Server.Handle.
package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/buildinfo"
	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// Role of the caller required by a route.
type Role = auth.Role

// Roles accepted by Handle: Reader lets every session in, Operator only the
// operators: those of the cluster of the route when its path names one
// (/clusters/{id}), else the operators of the clusters without a role of their
// own for them. OperatorAnywhere is for the routes that serve every cluster
// and whose handler checks which: it lets in whoever operates at least one.
// OperatorOrSuperAudit is OperatorAnywhere, and lets in as well a session of a super
// administrator that asks for the journal of one platform access (platform=): the link of the settings.
// Super is for the routes of the super administrators (the settings): a session
// of one, and nobody else, who gets 404 as if the route did not exist. It is
// never reached by a personal token, nor by a call in process of the assistant
// or the MCP server (Call takes the flag off): register such a route with
// srv.Handle(pattern, api.Super, handler), never with HandleBearer.
const (
	Reader           = auth.RoleReader
	Operator         = auth.RoleOperator
	OperatorAnywhere = auth.Role("operator-anywhere")
	Super            = auth.Role("super")

	OperatorOrSuperAudit = auth.Role("operator-or-super-audit")
)

// clusterPath is what the pattern of a route has when it is about the cluster
// {id}: its caller needs a role there, and never learns that it exists
// otherwise.
const clusterPath = "/api/v1/clusters/{id}"

// Options wires the server.
type Options struct {
	Log   *slog.Logger // nil: discarded
	Clock clock.Clock  // nil: the wall clock
	Store *store.Store
	// Auth authenticates the callers; nil means everybody is an anonymous
	// operator (tests).
	Auth *auth.Service
	// TLS says that the listener serves HTTPS (HSTS header).
	TLS bool
	// UI is served for everything outside /api/ and /healthz (nil: 404).
	UI http.Handler
	// Assistant says which doors of the assistant are open; the MCP server
	// also opens the personal tokens.
	Assistant AssistantInfo
	// DataDir holds zones-labels.json (the labels of the zones overlay); empty: the working directory.
	DataDir string
}

// AssistantInfo tells the UI which parts of the assistant are on.
type AssistantInfo struct {
	Panel bool `json:"panel"` // the chat panel
	MCP   bool `json:"mcp"`   // the MCP server, with the personal tokens
	// Dictation says that the panel may offer the microphone (a transcription endpoint is configured).
	Dictation bool `json:"dictation,omitempty"`
	// Speech says that the server has a voice for the read-aloud (a speech endpoint is configured).
	Speech bool `json:"speech,omitempty"`
	// Models are those the person may choose in the panel, the default first.
	Models []ModelInfo `json:"models,omitempty"`
}

// ModelInfo is a model of the panel: its name for the endpoint, its label for the person.
type ModelInfo struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// Server holds the HTTP handlers' dependencies.
type Server struct {
	log      *slog.Logger
	clock    clock.Clock
	store    *store.Store
	auth     *auth.Service
	tls      bool
	ui       http.Handler
	assist   AssistantInfo
	started  time.Time
	mux      *http.ServeMux
	patterns []string
	// known says whether a cluster exists (nil: every id does).
	known func(id string) bool
	// auditChanges reads the changes that the collection saw, for the page of the journal (nil: none).
	auditChanges AuditChangeReader
	// auditSummary counts them for the summary of the journal (nil: none).
	auditSummary AuditSummaryReader
	// stop ends when the process is asked to stop (nil: never); see Stream.
	stop context.Context
	// restart asks the process to stop and start again (nil: not available, as in tests).
	restart func()
	// settings is what the routes of the settings validate against; see SetSettingsBase.
	settings settingsBase
	// denials counts the refusals that the journal keeps quiet; see Denied.
	denials deniedLog
	zones   zoneStore
	habits  habitMemo
}

// New builds the HTTP handler tree with the built-in routes.
func New(o Options) *Server {
	if o.Log == nil {
		o.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	s := &Server{log: o.Log, clock: o.Clock, store: o.Store, auth: o.Auth, tls: o.TLS, ui: o.UI, assist: o.Assistant,
		started: o.Clock.Now(), mux: http.NewServeMux(),
		zones: zoneStore{path: filepath.Join(o.DataDir, zonesFile)}}
	s.route("GET /healthz", s.handleHealthz)
	s.route("GET /api/v1/openapi.yaml", s.handleOpenAPI)
	s.route("GET /api/v1/session", s.handleSession)
	s.route("POST /api/v1/login", s.handleLogin)
	s.route("GET /api/v1/login/oidc", s.handleOIDCStart)
	s.route("GET /api/v1/login/oidc/callback", s.handleOIDCCallback)
	s.Handle("POST /api/v1/logout", Reader, s.handleLogout)
	s.Handle("GET /api/v1/me/prefs", Reader, s.handlePrefsGet)
	s.Handle("PUT /api/v1/me/prefs", Reader, s.handlePrefsPut)
	s.Handle("PUT /api/v1/me/password", Reader, s.handlePassword)
	s.Handle("GET /api/v1/audit", OperatorOrSuperAudit, s.handleAudit)
	s.Handle("GET /api/v1/audit/mine", Reader, s.handleAuditMine)
	s.Handle("GET /api/v1/audit/summary", Reader, s.handleAuditSummary)
	s.Handle("GET /api/v1/settings/whoami", Super, s.handleSuperWhoami)
	s.Handle("GET /api/v1/settings", Super, s.handleSettings)
	s.Handle("GET /api/v1/settings/bootstrap", Super, s.handleSettingsBootstrap)
	s.Handle("GET /api/v1/settings/secrets", Super, s.handleSettingsSecrets)
	s.Handle("GET /api/v1/settings/versions", Super, s.handleSettingsVersions)
	s.Handle("GET /api/v1/settings/versions/{id}", Super, s.handleSettingsVersion)
	s.Handle("GET /api/v1/settings/sections/{key}", Super, s.handleSettingsSection)
	s.Handle("GET /api/v1/settings/export", Super, s.handleSettingsExport)
	s.Handle("PUT /api/v1/settings/sections/{key}", Super, s.handleSettingsSave)
	s.Handle("POST /api/v1/settings/versions/{id}/rollback", Super, s.handleSettingsRollback)
	s.Handle("POST /api/v1/settings/import", Super, s.handleSettingsImport)
	s.Handle("POST /api/v1/settings/ldap/test", Super, s.handleSettingsLDAPTest)
	s.Handle("POST /api/v1/clusters/check", Super, s.handleClusterCheck)
	s.Handle("POST /api/v1/clusters", Super, s.handleClustersAdd)
	s.Handle("GET /api/v1/zones/labels", Super, s.handleZoneLabels)
	s.Handle("PUT /api/v1/zones/labels/{id}", Super, s.handleZoneLabelPut)
	if o.Assistant.MCP {
		s.Handle("GET /api/v1/me/tokens", Reader, s.handleTokens)
		s.Handle("POST /api/v1/me/tokens", Reader, s.handleTokenCreate)
		s.Handle("DELETE /api/v1/me/tokens/{id}", Reader, s.handleTokenRevoke)
		s.Handle("GET /api/v1/platform-accesses", Super, s.handlePlatformList)
		s.Handle("POST /api/v1/platform-accesses", Super, s.handlePlatformCreate)
		s.Handle("DELETE /api/v1/platform-accesses/{id}", Super, s.handlePlatformRevoke)
	}
	s.mux.HandleFunc("GET /", s.fallback)
	return s
}

// route registers an unguarded route (no session needed).
func (s *Server) route(pattern string, h http.HandlerFunc) {
	s.mux.HandleFunc(pattern, h)
	s.patterns = append(s.patterns, pattern)
}

// Public registers a route without a session, like /healthz: a scraper has no
// account. It must give away nothing a reader of the network should not see.
func (s *Server) Public(pattern string, h http.HandlerFunc) { s.route(pattern, h) }

// Handle registers a route behind the guard of role: the caller must have a
// session (any role for Reader, an operator for Operator), and a
// state-changing request must come from the UI (or a deliberate client)
// with the CSRF token. pattern is a Go 1.22 ServeMux pattern with a method:
// "GET /api/v1/clusters/{id}/topics".
func (s *Server) Handle(pattern string, role Role, h http.HandlerFunc) {
	s.mux.HandleFunc(pattern, s.guard(role, strings.Contains(pattern, clusterPath), h))
	s.patterns = append(s.patterns, pattern)
}

// SetAuditChanges gives the page of the journal the reader of the changes that the collection saw (the clusters register theirs).
func (s *Server) SetAuditChanges(r AuditChangeReader) { s.auditChanges = r }

// SetClusterLookup tells the server which clusters exist. A route about a
// cluster answers "unknown cluster" for one that does not, as for one where
// the caller has no role, before any refusal for lack of the operator role: the
// answer must not tell the two apart.
func (s *Server) SetClusterLookup(known func(id string) bool) { s.known = known }

// StopWith tells the server which context ends when the process is asked to stop.
// The long flows (a live tail, an answer of the assistant) end with it; the
// other requests do not, they have the grace period of the stop to finish.
func (s *Server) StopWith(ctx context.Context) { s.stop = ctx }

// SetRestart gives the server the function that stops the process the way a signal does and starts it again.
func (s *Server) SetRestart(f func()) { s.restart = f }

// RequestRestart asks for the restart of the process (nothing without SetRestart); the stop is the one of a signal.
func (s *Server) RequestRestart() {
	if s.restart != nil {
		s.restart()
	}
}

// Stream gives the context of a long flow: the one of the request, which also
// ends when the server is stopping. The cancel function must be called.
func (s *Server) Stream(r *http.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	if s.stop == nil {
		return ctx, cancel
	}
	end := context.AfterFunc(s.stop, cancel)
	return ctx, func() { end(); cancel() }
}

// hidden says that a cluster does not exist or that the caller has no role
// there: the answer, "unknown cluster", is the same for both.
func (s *Server) hidden(u auth.User, id string) bool {
	return (s.known != nil && !s.known(id)) || u.RoleOn(id) == auth.RoleNone
}

// HandleBearer registers a route for the clients that present a personal
// token or a platform secret (Authorization: Bearer) instead of a session,
// such as the assistants calling /mcp: they send no cookie, hence no CSRF
// token to check, but a state-changing request must still not come from a page
// of another site. A personal token is the account of its owner, which it
// cannot replace by another person's. A platform secret is the shared agent:
// the person it asks for comes in the header auth.PersonHeader, and is the
// caller. The role is checked by the handler, through the routes it calls.
func (s *Server) HandleBearer(pattern string, h http.HandlerFunc) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if stateChanging(r) {
			if why := crossSite(r); why != "" {
				s.DeniedWhy(r, "cross_site")
				WriteError(w, http.StatusForbidden, "cross_site", why)
				return
			}
		}
		u := auth.Anonymous()
		if s.auth != nil {
			var err error
			if auth.IsPlatformSecret(r) {
				u, err = s.auth.ResolvePlatform(r.Context(), r)
			} else {
				u, err = s.auth.ResolveToken(r.Context(), r)
				if err == nil && !u.NoAuth && r.Header.Get(auth.PersonHeader) != "" {
					WriteError(w, http.StatusForbidden, "person_not_allowed", "a personal token speaks for its owner only: it cannot name another person")
					return
				}
			}
			switch {
			case errors.Is(err, auth.ErrUnauthenticated):
				w.Header().Set("WWW-Authenticate", `Bearer realm="koncierge"`)
				WriteError(w, http.StatusUnauthorized, "unauthenticated", "a personal token or a platform secret is required (Authorization: Bearer)")
				return
			case errors.Is(err, auth.ErrPersonRequired):
				WriteError(w, http.StatusBadRequest, "person_required", err.Error())
				return
			case errors.Is(err, auth.ErrPersonRefused):
				WriteError(w, http.StatusForbidden, "person_refused", err.Error())
				return
			case errors.Is(err, auth.ErrThrottled):
				// A platform access that has too many refusals of people: see auth.ResolvePlatform.
				WriteError(w, http.StatusTooManyRequests, "throttled", err.Error())
				return
			case err != nil:
				s.authUnavailable(w, r, err)
				return
			}
		}
		h(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	})
	s.patterns = append(s.patterns, pattern)
}

// Patterns returns the registered route patterns (method and path), for
// the OpenAPI coverage test.
func (s *Server) Patterns() []string { return append([]string(nil), s.patterns...) }

// Store returns the meta store (nil in some tests).
func (s *Server) Store() *store.Store { return s.store }

// Now is the date of the server's clock.
func (s *Server) Now() time.Time { return s.clock.Now() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if s.tls || r.TLS != nil {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	}
	s.mux.ServeHTTP(w, r)
}

// fallback serves the UI for everything that is not a route; the API
// namespace answers 404 as JSON.
func (s *Server) fallback(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/healthz" {
		WriteError(w, http.StatusNotFound, "not_found", "no such route")
		return
	}
	if s.ui == nil {
		http.NotFound(w, r)
		return
	}
	s.ui.ServeHTTP(w, r)
}

type userKey struct{}

// User returns the authenticated caller of a guarded handler. Outside one
// it is nobody: no name, no role, never the operator of mode none (guard
// sets that one).
func (s *Server) User(r *http.Request) auth.User {
	if u, ok := r.Context().Value(userKey{}).(auth.User); ok {
		return u
	}
	return auth.User{}
}

// RequestedWith is the value of the X-Requested-With header that the UI
// sends with every body-less state-changing request.
const RequestedWith = "koncierge"

// bodyTypes lists, by route, the body types accepted besides JSON. The
// dictation sends a recording as audio/wav: a page of another site cannot
// send that type without a CORS preflight, which Koncierge never answers, so
// it keeps the guarantee of the JSON body. Every other check of crossSite
// (origin, fetch metadata) and the CSRF token still apply to the route.
var bodyTypes = map[string][]string{
	"/api/v1/assistant/transcribe": {"audio/wav"},
}

// crossSite tells why a state-changing request is refused as possibly
// forged by a page of another site ("" when it is not). It holds in every
// authentication mode, mode none included, where there is no CSRF token: the
// browser must not announce another site (Sec-Fetch-Site, Origin), and the
// request must be one that a cross-site form or a simple fetch cannot
// produce: a JSON body, or the X-Requested-With header when it has no body.
func crossSite(r *http.Request) string {
	if v := r.Header.Get("Sec-Fetch-Site"); v != "" && v != "same-origin" && v != "none" {
		return "cross-site request refused"
	}
	if o := r.Header.Get("Origin"); o != "" {
		if u, err := url.Parse(o); err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
			return "cross-site request refused: the origin is not this host"
		}
	}
	if r.ContentLength != 0 {
		mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || (mt != "application/json" && !slices.Contains(bodyTypes[r.URL.Path], mt)) {
			return "Content-Type: application/json is required"
		}
	} else if r.Header.Get("X-Requested-With") != RequestedWith {
		return "the header X-Requested-With: " + RequestedWith + " is required"
	}
	return ""
}

// authUnavailable answers a request whose caller could not be determined
// (unreadable sessions, request given up): it is refused, never served as
// if authentication were disabled. A write that the full disk of meta.db
// refused (a login) is said as such: storage_full.
func (s *Server) authUnavailable(w http.ResponseWriter, r *http.Request, err error) {
	if s.writeDiskFull(w, r, err) {
		return
	}
	if r.Context().Err() != nil {
		s.log.Debug("authentication unavailable", "path", r.URL.Path, "err", err)
	} else {
		s.log.Error("authentication unavailable", "path", r.URL.Path, "err", err)
	}
	WriteError(w, http.StatusServiceUnavailable, "auth_unavailable", "authentication is unavailable, retry later")
}

func stateChanging(r *http.Request) bool {
	return r.Method != http.MethodGet && r.Method != http.MethodHead
}

// allowed checks the role of the caller u for a route and writes the refusal
// when it falls short. A route about a cluster first hides it from whoever has no
// role there (404), then wants the operator role there, not the global one.
func (s *Server) allowed(w http.ResponseWriter, r *http.Request, u auth.User, role Role, clustered bool) bool {
	id := r.PathValue("id")
	if clustered && s.hidden(u, id) {
		WriteError(w, http.StatusNotFound, "not_found", "unknown cluster")
		return false
	}
	if role == Super {
		// 404, not 403, and the words of a path that is not a route: whoever is not a super
		// administrator must not learn that the settings exist. A cluster that is hidden from them has
		// answered above, in the words of every other route.
		if !u.Super {
			WriteError(w, http.StatusNotFound, "not_found", "no such route")
		}
		return u.Super
	}
	ok := true
	switch {
	case role == Operator && clustered:
		ok = u.RoleOn(id) == auth.RoleOperator
	case role == Operator:
		ok = u.Role == auth.RoleOperator
	case role == OperatorAnywhere:
		ok = u.Operates()
	case role == OperatorOrSuperAudit:
		// The journal of one platform access is open to a super administrator of a session (Super is taken off a
		// token, a call in process, a person an agent speaks for), operator or not; see handleAudit.
		ok = u.Operates() || (u.Super && r.URL.Query().Get("platform") != "")
	}
	if !ok {
		s.deniedBy(r, u, id, "operator")
		WriteError(w, http.StatusForbidden, "forbidden", "operator role required")
	}
	return ok
}

// guard authenticates the caller, checks its role and, for state-changing
// requests, that they come from the UI (or a deliberate client) and carry
// the CSRF token. clustered says that the route is about the cluster {id}.
func (s *Server) guard(role Role, clustered bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// A call in process (Call) comes with its caller already
		// authenticated; its role is checked like any other.
		if u, ok := r.Context().Value(internalKey{}).(auth.User); ok {
			if !s.allowed(w, r, u, role, clustered) {
				return
			}
			h(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
			return
		}
		if stateChanging(r) {
			if why := crossSite(r); why != "" {
				s.DeniedWhy(r, "cross_site")
				WriteError(w, http.StatusForbidden, "cross_site", why)
				return
			}
		}
		u := auth.Anonymous()
		if s.auth != nil {
			var err error
			if u, err = s.auth.Resolve(r.Context(), r); errors.Is(err, auth.ErrUnauthenticated) {
				s.DeniedWhy(r, "unauthenticated")
				WriteError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
				return
			} else if err != nil {
				s.authUnavailable(w, r, err)
				return
			}
		}
		if !s.allowed(w, r, u, role, clustered) {
			return
		}
		if stateChanging(r) && !auth.CheckCSRF(u, r) {
			s.DeniedWhy(r.WithContext(context.WithValue(r.Context(), userKey{}, u)), "csrf")
			WriteError(w, http.StatusForbidden, "csrf", "missing or invalid CSRF token")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	}
}

// Logger is the log of the server, for the handlers that other packages register.
func (s *Server) Logger() *slog.Logger { return s.log }

// Audit records an action of the caller of r (the acting user, or
// "anonymous" in mode none; with the platform access that speaks for her, if any). Errors are logged, not returned: the action
// itself went through.
func (s *Server) Audit(r *http.Request, action, target string, details any) {
	if s.store == nil {
		return
	}
	// The record is written even when the client went away meanwhile.
	if err := s.store.Audit(context.WithoutCancel(r.Context()), s.User(r).Name, action, target, s.identity(r, details)); err != nil {
		s.log.Error("audit", "action", action, "target", target, "err", err)
	}
}

// AuditBegin is Audit for an action that writes outside and must be in the journal before it does: it
// gives the identifier of the entry, and the error, which the caller answers by not writing. AuditFinish
// completes the entry. The other callers of Audit are not changed.
func (s *Server) AuditBegin(r *http.Request, action, target string, details any) (int64, error) {
	if s.store == nil {
		return 0, errors.New("no journal")
	}
	id, err := s.store.AuditBegin(context.WithoutCancel(r.Context()), s.User(r).Name, action, target, s.identity(r, details))
	if err != nil {
		s.log.Error("audit", "action", action, "target", target, "err", err)
	}
	return id, err
}

// AuditBeginOnce is AuditBegin that consumes an execution token in the same write (see store.AuditBeginOnce): a
// token consumed already gives store.ErrTokenUsed and nothing is written.
func (s *Server) AuditBeginOnce(r *http.Request, action, target string, details any, token, cluster string) (int64, error) {
	if s.store == nil {
		return 0, errors.New("no journal")
	}
	id, err := s.store.AuditBeginOnce(context.WithoutCancel(r.Context()), s.User(r).Name, action, target, s.identity(r, details), token, cluster)
	if err != nil && !errors.Is(err, store.ErrTokenUsed) {
		s.log.Error("audit", "action", action, "target", target, "err", err)
	}
	return id, err
}

// AuditBeginOnceDraft is AuditBeginOnce that also takes the reading of the preview back from the draft in the same write (ErrStale when the
// draft no longer holds that token).
func (s *Server) AuditBeginOnceDraft(r *http.Request, action, target string, details any, token, cluster string, draft int64, seen string, line *store.MessageSent) (int64, error) {
	if s.store == nil {
		return 0, errors.New("no journal")
	}
	id, err := s.store.AuditBeginOnceDraft(context.WithoutCancel(r.Context()), s.User(r).Name, action, target, s.identity(r, details), token, cluster, draft, seen, line)
	if err != nil && !errors.Is(err, store.ErrTokenUsed) && !errors.Is(err, store.ErrStale) && !errors.Is(err, store.ErrAlreadySent) {
		s.log.Error("audit", "action", action, "target", target, "err", err)
	}
	return id, err
}

// AuditFinish gives the entry that AuditBegin wrote its action and details, whatever the client does
// meanwhile. The error is logged and returned.
func (s *Server) AuditFinish(r *http.Request, id int64, action string, details any) error {
	if s.store == nil {
		return errors.New("no journal")
	}
	err := s.store.AuditFinish(context.WithoutCancel(r.Context()), id, action, s.identity(r, details))
	if err != nil {
		s.log.Error("audit", "action", action, "entry", id, "err", err)
	}
	return err
}

type healthz struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Uptime  string `json:"uptime"`
}

// handleHealthz reports liveness.
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, healthz{Status: "ok", Version: buildinfo.Version,
		Uptime: s.clock.Now().Sub(s.started).Truncate(time.Second).String()})
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(OpenAPI)
}

// identity adds to the details of an entry the way in of the caller, so that every entry says it and not only some: the platform
// access that speaks for a person (the person is the actor, the access is in the details), the name of the personal token that
// the request presented, and "via: assistant" for a call in process of an assistant tool (an entry that already says its way,
// as a call of a tool does with "mcp" or "panel", keeps it). A session has none of them.
func (s *Server) identity(r *http.Request, details any) any {
	u := s.User(r)
	if u.Platform != "" {
		details = withPlatform(details, u.Platform)
	}
	if u.Token != "" {
		details = withKey(details, "token", u.Token, true)
	}
	if _, internal := r.Context().Value(internalKey{}).(auth.User); internal {
		details = withKey(details, "via", "assistant", false)
	}
	return details
}

// withKey adds a key to the details of an entry, as withPlatform does: replacing the key when replace is set, keeping
// the one the details have otherwise.
func withKey(details any, key string, value any, replace bool) any {
	switch d := details.(type) {
	case nil:
		return map[string]any{key: value}
	case map[string]any:
		if _, has := d[key]; has && !replace {
			return d
		}
		out := make(map[string]any, len(d)+1)
		for k, v := range d {
			out[k] = v
		}
		out[key] = value
		return out
	}
	return map[string]any{key: value, "details": details}
}

// withPlatform adds the platform access to the details of an entry of the audit trail: a map gets a
// "platform" key, nothing becomes {"platform": name}, anything else is kept under "details".
func withPlatform(details any, platform string) any {
	switch d := details.(type) {
	case nil:
		return map[string]any{"platform": platform}
	case map[string]any:
		out := make(map[string]any, len(d)+1)
		for k, v := range d {
			out[k] = v
		}
		out["platform"] = platform
		return out
	}
	return map[string]any{"platform": platform, "details": details}
}
