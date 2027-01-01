package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/auth"
	"koncierge/internal/buildinfo"
	"koncierge/internal/store"
)

// SessionInfo answers GET /api/v1/session (the UI starts there) and a
// successful login.
type SessionInfo struct {
	Mode          string    `json:"mode"` // none, local, ldap, oidc: none shows a warning banner
	Authenticated bool      `json:"authenticated"`
	User          string    `json:"user,omitempty"`
	Role          auth.Role `json:"role,omitempty"`
	// Unmasked: the caller reads the masked fields of messages in the clear.
	Unmasked bool `json:"unmasked"`
	// Super: the caller is a super administrator (the entry of the settings in the menu). In mode
	// none, on a loopback address only; never without a session.
	Super bool `json:"super"`
	// Rescue: the rescue account is open on this server (directory mode, started with
	// KONCIERGE_BOOTSTRAP_PASSWORD): the screen shows the banner "rescue account open: restart without
	// the variable once the directory is repaired". Told to a super administrator and to the session of
	// the rescue account only, never to a caller without a session.
	Rescue  bool   `json:"rescue"`
	CSRF    string `json:"csrf,omitempty"`  // X-CSRF-Token of state-changing requests
	Prefs   *Prefs `json:"prefs,omitempty"` // language and theme of the account
	Version string `json:"version"`
	// OIDCIssuer names the identity provider (host and path of the issuer, no scheme): in oidc mode only, signed in or not.
	OIDCIssuer string `json:"oidc_issuer,omitempty"`
	// What follows is for a caller with a session: how it signed in, which group gave its role (oidc only), the roles on the
	// clusters that have their own, and the end of the session in milliseconds since the epoch, like the other dates of the API.
	SignedInBy   string        `json:"signed_in_by,omitempty"` // oidc, ldap, local or rescue
	RoleGroup    string        `json:"role_group,omitempty"`
	ClusterRoles []ClusterRole `json:"cluster_roles,omitempty"`
	ExpiresMs    int64         `json:"expires_ms,omitempty"`
	// BuiltMs is the date of the version (the commit it was built from), in milliseconds; absent when the binary does not say.
	BuiltMs int64 `json:"built_ms,omitempty"`
	// Assistant is absent when the assistant is off, and for a caller
	// without a session.
	Assistant *AssistantInfo `json:"assistant,omitempty"`
}

// ClusterRole is the role of a session on a cluster that has its own, and the group that gave it when an identity provider did.
type ClusterRole struct {
	Cluster string    `json:"cluster"`
	Role    auth.Role `json:"role"`
	Group   string    `json:"group,omitempty"`
}

// withSession adds to the answer what a session says about itself. Nothing for a caller of a server without authentication.
func (s *Server) withSession(info *SessionInfo, u auth.User) {
	if u.NoAuth {
		return
	}
	switch {
	case u.Rescue:
		info.SignedInBy = "rescue"
	default:
		info.SignedInBy = u.Source
	}
	info.RoleGroup = u.RoleGroup
	info.BuiltMs = buildinfo.BuiltMs()
	ids := make([]string, 0, len(u.Clusters))
	for id, role := range u.Clusters {
		if role != auth.RoleNone {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		info.ClusterRoles = append(info.ClusterRoles, ClusterRole{Cluster: id, Role: u.Clusters[id], Group: u.ClusterGroups[id]})
	}
	if !u.Expires.IsZero() {
		info.ExpiresMs = u.Expires.UnixMilli()
	}
}

// assistant is the part of SessionInfo about the assistant.
func (s *Server) assistant() *AssistantInfo {
	if !s.assist.Panel && !s.assist.MCP {
		return nil
	}
	a := s.assist
	return &a
}

// Prefs are the UI preferences stored with the account, so that they
// follow it from one browser to another.
type Prefs struct {
	Lang  string `json:"lang,omitempty"`  // fr, en
	Theme string `json:"theme,omitempty"` // light, dark, auto
	// TourSeen says the guided tour was offered to the account: once true it stays so (a PUT that does not say it keeps it).
	TourSeen bool `json:"tour_seen,omitempty"`
}

func (s *Server) mode() string {
	if s.auth == nil {
		return auth.ModeNone
	}
	return s.auth.Mode()
}

// prefs returns the stored preferences of an account (nil when none).
func (s *Server) prefs(r *http.Request, name string) *Prefs {
	if s.store == nil {
		return nil
	}
	rec, err := s.store.User(r.Context(), name)
	if err != nil || rec.Prefs == "" {
		return nil
	}
	var p Prefs
	if json.Unmarshal([]byte(rec.Prefs), &p) != nil {
		return nil
	}
	return &p
}

// rescueShown says whether the banner of the open rescue account is told to a caller.
func (s *Server) rescueShown(u auth.User) bool {
	return s.auth != nil && s.auth.RescueOpen() && (u.Super || u.Rescue)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	info := SessionInfo{Mode: s.mode(), Version: buildinfo.Version}
	if s.auth != nil {
		info.OIDCIssuer = s.auth.OIDCIssuer()
	}
	if s.auth == nil {
		info.Authenticated, info.User, info.Role = true, "anonymous", auth.RoleOperator
	} else if u, err := s.auth.Resolve(r.Context(), r); err == nil {
		info.Authenticated, info.User, info.Role, info.CSRF = true, u.Name, u.Role, u.CSRF
		info.Unmasked, info.Super = u.Unmasked, u.Super
		info.Rescue = s.rescueShown(u)
		s.withSession(&info, u)
		if !u.NoAuth {
			info.Prefs = s.prefs(r, u.Name)
		}
	} else if !errors.Is(err, auth.ErrUnauthenticated) {
		s.authUnavailable(w, r, err)
		return
	}
	// The setup of the assistant (its models) is not for a caller without
	// a session: the login page does without it.
	if info.Authenticated {
		info.Assistant = s.assistant()
	}
	WriteJSON(w, http.StatusOK, info)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	// Not behind guard (no session yet), but under the same rules: a page of
	// another site must not log a browser in.
	if why := crossSite(r); why != "" {
		s.DeniedWhy(r, "cross_site")
		WriteError(w, http.StatusForbidden, "cross_site", why)
		return
	}
	if s.auth == nil || s.mode() == auth.ModeNone {
		WriteError(w, http.StatusBadRequest, "no_auth", "authentication is disabled")
		return
	}
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		s.Fail(w, r, err)
		return
	}
	u, err := s.auth.Login(r.Context(), w, r, strings.TrimSpace(body.Name), body.Password)
	switch {
	case errors.Is(err, auth.ErrThrottled):
		s.DeniedWhy(r, "throttled")
		WriteError(w, http.StatusTooManyRequests, "throttled", err.Error())
	case errors.Is(err, auth.ErrUnavailable):
		WriteError(w, http.StatusServiceUnavailable, "directory_unavailable", "the directory is unavailable")
	case errors.Is(err, auth.ErrInvalid):
		WriteError(w, http.StatusUnauthorized, "invalid_credentials", "invalid credentials")
	case err != nil: // given up while waiting, or the store failed
		s.authUnavailable(w, r, err)
	default:
		info := SessionInfo{Mode: s.mode(), Version: buildinfo.Version, Authenticated: true, OIDCIssuer: s.auth.OIDCIssuer(),
			User: u.Name, Role: u.Role, Unmasked: u.Unmasked, Super: u.Super, Rescue: s.rescueShown(u), CSRF: u.CSRF, Prefs: s.prefs(r, u.Name), Assistant: s.assistant()}
		s.withSession(&info, u)
		WriteJSON(w, http.StatusOK, info)
	}
}

// oidcErrorCode is the short code of a refused sign-in with an identity provider, the only thing the login page is told: never the text
// of the provider nor a detail of ours (those are in the log and the audit trail).
func oidcErrorCode(err error) string {
	switch {
	case errors.Is(err, auth.ErrOIDCFlow):
		return "flow"
	case errors.Is(err, auth.ErrOIDCState):
		return "state"
	case errors.Is(err, auth.ErrOIDCCancelled):
		return "cancelled"
	case errors.Is(err, auth.ErrOIDCProvider):
		return "provider"
	case errors.Is(err, auth.ErrOIDCToken):
		return "token"
	case errors.Is(err, auth.ErrOIDCAccount):
		return "account"
	case errors.Is(err, auth.ErrOIDCDenied):
		return "denied"
	}
	return "failed"
}

// oidcRedirect sends the browser on, after a navigation: these two routes are reached by links, not by the UI's calls.
func oidcRedirect(w http.ResponseWriter, r *http.Request, to string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, to, http.StatusFound)
}

// handleOIDCStart sends the browser to the identity provider. Not behind guard: there is no session yet. Another mode has no such door.
func (s *Server) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || s.mode() != auth.ModeOIDC {
		WriteError(w, http.StatusNotFound, "not_found", "no such route")
		return
	}
	to, err := s.auth.Begin(w, r)
	if err != nil {
		s.log.Warn("oidc: sign-in not started", "err", err)
		oidcRedirect(w, r, "/login?error="+oidcErrorCode(err))
		return
	}
	oidcRedirect(w, r, to)
}

// handleOIDCCallback ends the sign-in: to the home page when the session is open, else to the login page with a short code. Finish
// already writes the failures to the audit trail.
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil || s.mode() != auth.ModeOIDC {
		WriteError(w, http.StatusNotFound, "not_found", "no such route")
		return
	}
	if _, err := s.auth.Finish(r.Context(), w, r); err != nil {
		code := oidcErrorCode(err)
		if code == "failed" {
			s.log.Warn("oidc: sign-in failed", "err", err)
		}
		oidcRedirect(w, r, "/login?error="+code)
		return
	}
	oidcRedirect(w, r, "/")
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		s.auth.Logout(r.Context(), w, r)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePrefsGet(w http.ResponseWriter, r *http.Request) {
	p := &Prefs{}
	if me := s.User(r); !me.NoAuth {
		if stored := s.prefs(r, me.Name); stored != nil {
			p = stored
		}
	}
	WriteJSON(w, http.StatusOK, p)
}

// handlePrefsPut stores the language, theme and tour state of the caller's account. In
// mode none there is no account: the browser keeps them.
func (s *Server) handlePrefsPut(w http.ResponseWriter, r *http.Request) {
	var p Prefs
	if err := DecodeJSON(r, &p); err != nil {
		s.Fail(w, r, err)
		return
	}
	if (p.Lang != "" && p.Lang != "fr" && p.Lang != "en") || (p.Theme != "" && p.Theme != "light" && p.Theme != "dark" && p.Theme != "auto") {
		s.Fail(w, r, BadRequest("lang must be fr or en, theme light, dark or auto"))
		return
	}
	me := s.User(r)
	if me.NoAuth {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// What the body does not say stays as it was (the language and the theme left out, the tour seen: once true it stays so),
	// read and written in one transaction; a stored record that does not read fails the write, it is not erased.
	err := s.store.UpdateUserPrefs(r.Context(), me.Name, func(stored string) (string, error) {
		var old Prefs
		if stored != "" {
			if err := json.Unmarshal([]byte(stored), &old); err != nil {
				return "", fmt.Errorf("the stored preferences do not read: %w", err)
			}
		}
		if p.Lang == "" {
			p.Lang = old.Lang
		}
		if p.Theme == "" {
			p.Theme = old.Theme
		}
		p.TourSeen = p.TourSeen || old.TourSeen
		b, err := json.Marshal(p)
		return string(b), err
	})
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePassword lets a local user change its password. The current one
// is checked under the login throttling, and the other sessions of the
// account end.
func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		s.Fail(w, r, err)
		return
	}
	ctx, me := r.Context(), s.User(r)
	if me.NoAuth || s.auth == nil {
		WriteError(w, http.StatusBadRequest, "not_local", "authentication is disabled")
		return
	}
	u, err := s.store.User(ctx, me.Name)
	if err != nil || u.Source != auth.SourceLocal {
		WriteError(w, http.StatusBadRequest, "not_local", "only local accounts have a password here")
		return
	}
	if err := auth.ValidPassword(body.New); err != nil {
		s.Fail(w, r, BadRequest(err.Error()))
		return
	}
	switch err := s.auth.CheckPassword(ctx, r, u, body.Old); {
	case errors.Is(err, auth.ErrThrottled):
		WriteError(w, http.StatusTooManyRequests, "throttled", err.Error())
		return
	case errors.Is(err, auth.ErrInvalid):
		WriteError(w, http.StatusForbidden, "invalid_credentials", "wrong current password")
		return
	case err != nil:
		s.authUnavailable(w, r, err)
		return
	}
	h, err := auth.HashPasswordContext(ctx, body.New)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	if err := s.store.ChangePassword(ctx, me.Name, h, auth.SessionHash(r)); err != nil {
		s.Fail(w, r, err)
		return
	}
	s.Audit(r, "user.password", me.Name, nil)
	w.WriteHeader(http.StatusNoContent)
}

// auditScope is what the caller may read of the journal. An operator of the
// clusters without a role of their own for them reads everything but the
// entries of the clusters where it is less than that; anyone else reads the
// entries of the clusters it operates, and nothing of what has no cluster
// (logins, tokens, accounts).
func auditScope(me auth.User) store.AuditScope {
	var sc store.AuditScope
	if me.Role != auth.RoleOperator {
		sc.Only = []string{}
	}
	for id, role := range me.Clusters {
		switch {
		case role == auth.RoleOperator && sc.Only != nil:
			sc.Only = append(sc.Only, id+"/")
		case role != auth.RoleOperator && sc.Only == nil:
			sc.Except = append(sc.Except, id+"/")
		}
	}
	return sc
}

// parseCursorID reads before=, the id of the last entry of the previous page.
func parseCursorID(v string) (int64, error) {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, BadRequest("invalid before=" + v + " (expected an entry id)")
	}
	return n, nil
}

// handleAudit returns the latest actions, newest first: limit (1 to 1000,
// 100 by default) and before (the id of the last entry of the previous
// page) paginate. The caller reads the entries of the clusters it operates; with platform=, a super administrator reads
// moreover the lines of the door of that access.
func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	limit, err := IntParam(r, "limit", 100, 1, store.MaxAuditPage)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		if before, err = parseCursorID(v); err != nil {
			s.Fail(w, r, err)
			return
		}
	}
	filters, err := parseAuditFilters(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	rd, ok := s.AuditReader(w, r, false)
	if !ok {
		return
	}
	me, sc := rd.me, rd.scope
	query := rd.Query(filters.Query)
	query.Before, query.Limit = before, limit
	// The gestures (the entries of the journal), unless the page asks for the changes alone.
	var gestures store.AuditPage
	if !filters.Unknown && filters.Show != ShowChanges {
		if gestures, err = s.store.AuditsFind(r.Context(), query); err != nil {
			s.Fail(w, r, err)
			return
		}
	}
	// The changes that the collection saw, with changes=1: not for one platform access (a change has none), nor for a
	// nature that is not one, nor for a chosen author (what he did is under his gestures).
	var changes AuditChangePage
	if BoolParam(r, "changes", false) && sc.Platform == "" && s.auditChanges != nil &&
		(filters.Show == ShowAll || filters.Show == ShowChanges) && query.Actor == "" {
		req := AuditChangeRequest{
			Clusters: filters.Clusters, Families: filters.Query.Families, Object: query.Object, Text: query.Text,
			From: query.From, To: query.To, Limit: limit, After: r.URL.Query().Get("cbefore"),
			Operates: func(id string) bool { return me.RoleOn(id) == auth.RoleOperator },
		}
		if filters.Unknown {
			changes, err = s.unexplainedChanges(r.Context(), req)
		} else {
			changes, err = s.auditChanges(r.Context(), req)
		}
		if err != nil {
			s.Fail(w, r, err)
			return
		}
	}
	merged := MergeAudit(MergeInput{Gestures: gestures, Changes: changes, Before: before, CBefore: r.URL.Query().Get("cbefore"), Limit: limit})
	if !s.markUnusual(w, r, rd, query.From, merged.Items) {
		return
	}
	for i := range merged.Items {
		merged.Items[i].AuditEntry = rd.Clean(merged.Items[i].AuditEntry)
	}
	WriteJSON(w, http.StatusOK, merged.Items)
}

// messageEntryHidden says whether an entry of the composed messages (alert.message, alert.message_export) is kept from the caller: one that names clusters, in
// `clusters` or in `cluster`, is read by the accounts that operate every one of them; a super administrator reads them all. Such an
// entry has no target, so the scope of the caller does not hold it back, and it carries the addresses and the texts of a message.
// As on the screen of the messages, a cluster that known no longer has is read by no role: the entry is then its author's and the
// super administrators'.
func messageEntryHidden(me auth.User, actor, action string, details json.RawMessage, known ...func(string) bool) bool {
	if me.Super || (action != "alert.message" && action != "alert.message_export") {
		return false
	}
	var d struct {
		Clusters []string `json:"clusters"`
		Cluster  string   `json:"cluster"`
	}
	if json.Unmarshal(details, &d) != nil {
		return actor != me.Name
	}
	if d.Cluster != "" {
		d.Clusters = append(d.Clusters, d.Cluster)
	}
	if len(d.Clusters) == 0 { // a free mail: its author and the super administrators
		return actor != me.Name
	}
	for _, c := range d.Clusters {
		if len(known) > 0 && known[0] != nil && !known[0](c) {
			if actor != me.Name {
				return true
			}
			continue
		}
		if me.RoleOn(c) != auth.RoleOperator {
			return true
		}
	}
	return false
}

// visibleClusters takes out of the details of an entry the clusters that the
// caller has no role on: the entries of the accounts (user.add, user.role) list
// the roles on clusters, now and before, and have no cluster of their own, so they
// are read by the global operators, whom some clusters may be hidden from. The
// details are stored whole.
func visibleClusters(me auth.User, details json.RawMessage) json.RawMessage {
	if !bytes.Contains(details, []byte(`"clusters"`)) && !bytes.Contains(details, []byte(`"cluster"`)) {
		return details
	}
	var d, before map[string]json.RawMessage
	if json.Unmarshal(details, &d) != nil {
		return details
	}
	changed := false
	if pruned, ok := pruneClusters(me, d["clusters"]); ok {
		d["clusters"], changed = pruned, true
	}
	// The arguments of a call of a tool name clusters at any depth (the series of compare).
	var callArgs any
	dec := json.NewDecoder(bytes.NewReader(d["args"]))
	dec.UseNumber()
	if dec.Decode(&callArgs) == nil {
		if pruned, hidden := pruneArgs(me, &callArgs); hidden {
			delete(d, "args")
			changed = true
		} else if pruned {
			d["args"], _ = json.Marshal(callArgs)
			changed = true
		}
	}
	if json.Unmarshal(d["before"], &before) == nil {
		if pruned, ok := pruneClusters(me, before["clusters"]); ok {
			before["clusters"] = pruned
			d["before"], _ = json.Marshal(before)
			changed = true
		}
	}
	if !changed {
		return details
	}
	out, err := json.Marshal(d)
	if err != nil {
		return nil
	}
	return out
}

// pruneArgs takes out of v, at any depth, the values of `cluster` and `clusters` that the caller has no role on. changed says
// that something went; hidden that v itself names a hidden cluster in `cluster`, or only hidden ones in `clusters`: such an
// object goes whole, from the list or the object that holds it.
func pruneArgs(me auth.User, v *any) (changed, hidden bool) {
	unseen := func(x any) bool {
		id, ok := x.(string)
		return ok && id != "" && me.RoleOn(id) == auth.RoleNone
	}
	switch t := (*v).(type) {
	case map[string]any:
		for key, val := range t {
			if key == "cluster" || key == "clusters" {
				if unseen(val) {
					delete(t, key)
					changed, hidden = true, true
					continue
				}
				if list, ok := val.([]any); ok {
					n := len(list)
					list = slices.DeleteFunc(list, unseen)
					t[key], val = list, list
					changed = changed || len(list) != n
					hidden = hidden || n > 0 && len(list) == 0
				}
			}
			c, h := pruneArgs(me, &val)
			changed = changed || c
			if h && key != "cluster" && key != "clusters" {
				delete(t, key)
				continue
			}
			t[key] = val
		}
	case []any:
		kept := []any{}
		for _, val := range t {
			c, h := pruneArgs(me, &val)
			changed = changed || c
			if !h {
				kept = append(kept, val)
			}
		}
		*v = kept
	}
	return changed, hidden
}
