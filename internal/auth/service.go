package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// Modes (config auth.mode).
const (
	ModeNone  = "none"  // everybody is an operator (warning banner)
	ModeLocal = "local" // local accounts
	ModeLDAP  = "ldap"  // directory accounts
	ModeOIDC  = "oidc"  // accounts of an OpenID Connect identity provider
)

// Role of an account.
type Role string

// Roles: a reader sees everything, an operator also acts, with no role one
// sees nothing.
const (
	RoleNone     Role = ""
	RoleReader   Role = "reader"
	RoleOperator Role = "operator"
)

// ParseRole reads a role as the store and the command line spell it: reader,
// operator or none. A word that is none of them gives no role, and false.
func ParseRole(s string) (Role, bool) {
	switch Role(s) {
	case RoleReader, RoleOperator:
		return Role(s), true
	}
	return RoleNone, s == "none"
}

// RoleName is the spelling of a role in the store and on the command line:
// none for no role.
func RoleName(r Role) string {
	if r == RoleNone {
		return "none"
	}
	return string(r)
}

// Account sources.
const (
	SourceLocal = "local"
	SourceLDAP  = "ldap"
	SourceOIDC  = "oidc"
)

// CookieName is the session cookie.
const CookieName = "koncierge_session"

// User is the authenticated caller.
type User struct {
	Name string
	// Role is the role on the clusters that have none of their own for the
	// caller; it may be none.
	Role Role
	// Clusters holds the roles on the clusters that have their own, none
	// included. Ask RoleOn, not this.
	Clusters map[string]Role
	CSRF     string
	// NoAuth marks the caller of an instance without authentication (mode
	// none): it has no session, hence no CSRF token.
	NoAuth bool
	// Unmasked says that the caller reads the masked fields in the clear: it
	// is named in masking.exempt.users, or (directory accounts) it is in a
	// group of masking.exempt.groups at the last check of the directory. Never
	// in mode none.
	Unmasked bool
	// ExemptBy says why: "user" when the account is named in masking.exempt.users,
	// "group" when a group of the directory exempts it; empty when Unmasked is not set.
	ExemptBy string
	// Super says that the caller is a super administrator: its account is named in
	// auth.super_admins, and nothing else makes one. It adds to the role, it replaces nothing.
	// It is read from the configuration at each request, so that a name taken off the file stops
	// counting at the next start. It is only set on a request of a session: never in mode none,
	// never for a personal token, and the calls in process of the assistant and the MCP server
	// take it off (see api.Server.Call).
	Super bool
	// Source is the source of the account: local, ldap or oidc.
	Source string
	// Expires is the absolute end of the session; zero for a caller without one.
	Expires time.Time
	// RoleGroup and ClusterGroups say which group of the identity provider gave the global role and the role on each cluster. Only for
	// a session opened by an OIDC sign-in, empty otherwise.
	RoleGroup     string
	ClusterGroups map[string]string
	// Rescue says that the caller is the rescue account, signed in while the server was started
	// with KONCIERGE_BOOTSTRAP_PASSWORD in directory mode (see rescue.go).
	Rescue bool
	// Platform is the name of the platform access that speaks for the caller: set only for a
	// person that a shared agent represents (see ResolvePlatform), empty for everybody else.
	// The audit trail names it next to the person.
	Platform string
	// Token is the name of the personal token that the request presented, empty for a session, a platform access, a
	// call in process and mode none. The audit trail names it with the person.
	Token string
}

// RoleOn is the role of the caller on a cluster: its own when it has one,
// the global one otherwise.
func (u User) RoleOn(cluster string) Role {
	if r, ok := u.Clusters[cluster]; ok {
		return r
	}
	return u.Role
}

// Operates says whether the caller is an operator somewhere: of the clusters
// without a role of their own for it, or of one that has.
func (u User) Operates() bool {
	if u.Role == RoleOperator {
		return true
	}
	for _, r := range u.Clusters {
		if r == RoleOperator {
			return true
		}
	}
	return false
}

// Anonymous is the caller of an instance without authentication.
func Anonymous() User { return User{Name: "anonymous", Role: RoleOperator, NoAuth: true} }

// SetLocalListen tells the service whether the server listens on a loopback address only. In mode
// none the visitor of such a server is a super administrator (the simplest trial shows the settings
// and the assistant that adds a cluster); on any other address nobody is. Call it before serving.
func (s *Service) SetLocalListen(local bool) { s.localNone.Store(local) }

// Service authenticates web requests.
type Service struct {
	localNone atomic.Bool // mode none on a loopback address: the visitor is a super administrator
	cfg       config.Auth
	st        *store.Store
	clock     clock.Clock
	log       *slog.Logger
	secure    bool     // HTTPS listener: Secure cookies
	limiter   *Limiter // per user and client address, and per client address
	global    *Limiter // per user, whatever the address
	// access holds the groups of the clusters that have their own.
	access map[string]config.Access
	// exempt names who is exempted from the masking (masking.exempt): replaced while the server runs
	// (SetMasking), read with exemptNow.
	exempt atomic.Pointer[config.MaskExempt]
	// due says when the directory is asked again about each directory account
	// (see recheck). An account that is not in it is asked about at once, as
	// after a start. lastOK is when the directory last answered about it: an
	// account that is not in it has no answer to rely on.
	dueMu  sync.Mutex
	due    map[string]time.Time
	lastOK map[string]time.Time
	// checking holds the check of the directory under way for an account: the
	// requests that find no answer to rely on wait for its end.
	checking map[string]*checkRun
	// touchFailed holds when the activity of a session or token (by hash)
	// last failed to be written: see touch.
	touchMu     sync.Mutex
	touchFailed map[string]time.Time
	// ending holds the sessions (by hash) that were logged out and that the
	// store could not delete, with the time of the last try: see endSession.
	// Lost at a restart of the process.
	endMu  sync.Mutex
	ending map[string]time.Time
	// persons holds what the directory said of the people that a platform access
	// represents (see person), by folded name.
	personMu sync.Mutex
	persons  map[string]personAnswer
	// platformWatch counts the refusals of people per access (see platform_watch.go); platformAudited holds
	// when each line of the platform door was last written, so that it is not written for each request.
	platformWatch   *platformWatch
	platformMu      sync.Mutex
	platformAudited map[string]time.Time
	// rescueHash is the hash of KONCIERGE_BOOTSTRAP_PASSWORD when the rescue account is open (see
	// rescue.go): never stored. Set once by Bootstrap, before the first request.
	rescueHash string
	// oidcRT is the provider once its discovery succeeded (oidcProvider).
	oidcMu sync.Mutex
	oidcRT *oidcRuntime
	// oidcWait is open while one discovery runs (the others wait for it); oidcFailUntil is the end of the delay in which a failed
	// discovery is answered again without asking the provider.
	oidcWait      chan struct{}
	oidcFailUntil time.Time
	oidcFlows     oidcFlowStore
	// The cadences of recheck; the tests of the real directory shorten them.
	recheckEvery, retryEvery, outageGrace time.Duration
}

// New returns the authentication service for cfg (validated by the config
// package: a known mode, session bounds set, LDAP secrets read). secure
// says that the listener serves HTTPS.
func New(cfg config.Auth, st *store.Store, clk clock.Clock, log *slog.Logger, secure bool) *Service {
	// The per-user limit is keyed with the client address, otherwise anybody
	// could lock an account out; the global one only stops a distributed
	// attack on one account.
	global := NewLimiter(clk)
	global.free = 50
	return &Service{cfg: cfg, st: st, clock: clk, log: log, secure: secure, limiter: NewLimiter(clk), global: global,
		platformWatch: newPlatformWatch(clk), platformAudited: map[string]time.Time{},
		due: map[string]time.Time{}, lastOK: map[string]time.Time{}, touchFailed: map[string]time.Time{}, ending: map[string]time.Time{}, checking: map[string]*checkRun{}, persons: map[string]personAnswer{},
		recheckEvery: directoryRecheck, retryEvery: directoryRetry, outageGrace: directoryGrace}
}

// SetClusters tells the service which clusters have groups of their own
// (access): at each login, the directory gives the person a role on each of
// them, and none on a cluster that none of its groups reach. A directory
// account never takes the global role on such a cluster, whatever was stored.
func (s *Service) SetClusters(clusters []config.Cluster) {
	s.access = map[string]config.Access{}
	for _, c := range clusters {
		if c.Access != nil {
			s.access[c.ID] = *c.Access
		}
	}
}

// Mode returns the authentication mode.
func (s *Service) Mode() string { return s.cfg.Mode }

// OIDCIssuer names the identity provider for a person: the host of the issuer followed by its path when it has one (no scheme, no
// query), as in sso.example.org/realms/production-kafka. Empty outside the oidc mode.
func (s *Service) OIDCIssuer() string {
	if s.cfg.Mode != ModeOIDC {
		return ""
	}
	u, err := url.Parse(s.cfg.OIDC.Issuer)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Host + strings.TrimRight(u.EscapedPath(), "/")
}

// Bootstrap applies KONCIERGE_BOOTSTRAP_PASSWORD at the first start in local
// mode: when no account exists, it creates the operator "admin" with that
// password. Afterwards the variable is ignored. In directory mode the variable
// opens the rescue account instead, at every start that has it: see rescue.go.
func (s *Service) Bootstrap(ctx context.Context, password string) error {
	if s.cfg.Mode == ModeLDAP || s.cfg.Mode == ModeOIDC {
		return s.openRescue(ctx, password)
	}
	if s.cfg.Mode != ModeLocal || password == "" {
		return nil
	}
	users, err := s.st.Users(ctx)
	if err != nil {
		return err
	}
	if len(users) > 0 {
		s.log.Info("accounts exist: KONCIERGE_BOOTSTRAP_PASSWORD ignored")
		return nil
	}
	if err := ValidPassword(password); err != nil {
		return fmt.Errorf("KONCIERGE_BOOTSTRAP_PASSWORD: %w", err)
	}
	h, err := HashPassword(password)
	if err != nil {
		return err
	}
	if err := s.st.CreateUser(ctx, store.User{Name: "admin", Role: string(RoleOperator), Source: SourceLocal, Password: h}); err != nil {
		return err
	}
	s.log.Info("first start: account 'admin' (operator) created with KONCIERGE_BOOTSTRAP_PASSWORD")
	return s.st.Audit(ctx, "system", "user.bootstrap", "admin", nil)
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// ErrInvalid is returned for wrong credentials; ErrThrottled when too many
// attempts failed; ErrUnauthenticated by Resolve when the request carries no
// valid session.
var (
	ErrInvalid         = errors.New("invalid credentials")
	ErrThrottled       = errors.New("too many attempts, retry later")
	ErrUnauthenticated = errors.New("authentication required")
)

// maxNameLen bounds what is kept of a submitted login name (limiter keys,
// audit trail): it comes from an unauthenticated request, and may be a
// password typed in the wrong field.
const maxNameLen = 128

func shortName(name string) string {
	if r := []rune(name); len(r) > maxNameLen {
		return string(r[:maxNameLen])
	}
	return name
}

// attempt is a login attempt, counted by the limiters before the password
// is checked.
type attempt struct {
	s            *Service
	keys         []string
	user         string
	name, client string // audit trail
}

// reserve counts an attempt for name from the client of r, or returns
// ErrThrottled.
func (s *Service) reserve(r *http.Request, name string) (attempt, error) {
	ip := clientIP(r)
	user := "user:" + foldName(shortName(name))
	a := attempt{s: s, keys: []string{user + "|" + ip, "ip:" + ip}, user: user, name: shortName(name), client: ip}
	if ok, _ := s.limiter.Reserve(a.keys...); !ok {
		return a, ErrThrottled
	}
	if ok, _ := s.global.Reserve(a.user); !ok {
		s.limiter.Release(a.keys...)
		return a, ErrThrottled
	}
	return a, nil
}

// release gives the attempt back: no password was checked.
func (a attempt) release() {
	a.s.limiter.Release(a.keys...)
	a.s.global.Release(a.user)
}

// success clears the account keys. The client address only gets the
// attempt back: a holder of one account must not wipe out, by logging in,
// the failures of that address on the other accounts.
func (a attempt) success() {
	a.s.limiter.Success(a.keys[0])
	a.s.limiter.Release(a.keys[1])
	a.s.global.Success(a.user)
}

// foldName maps a name to a key shared by all the names that
// strings.EqualFold matches (the lookup of local accounts): each rune is
// replaced by the smallest rune of its case-folding orbit, so that "ſam"
// and "sam" are counted together, which strings.ToLower does not do.
func foldName(name string) string {
	return strings.Map(func(r rune) rune {
		m := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			m = min(m, f)
		}
		return m
	}, name)
}

// failure records the attempt in the audit trail; the attempt stays counted unless the caller gave it back (release).
func (a attempt) failure(ctx context.Context, details string) {
	var d any
	if details != "" {
		d = details
	}
	a.s.st.Audit(ctx, a.name, "login.failure", a.client, d)
}

// localAccount returns the local account designated by a login name. The
// match ignores the case, like a directory does. found without an account
// means that several local accounts match and none exactly.
func (s *Service) localAccount(ctx context.Context, name string) (u store.User, found bool, err error) {
	users, err := s.st.Users(ctx)
	if err != nil {
		return u, false, err
	}
	n := 0
	for _, c := range users {
		if c.Source != SourceLocal || !strings.EqualFold(c.Name, name) {
			continue
		}
		if c.Name == name {
			return c, true, nil
		}
		u = c
		n++
	}
	if n > 1 {
		u = store.User{}
	}
	return u, n > 0, nil
}

// Login checks the credentials and opens a session: local accounts in
// local mode, the directory in LDAP mode, nothing in mode none.
func (s *Service) Login(ctx context.Context, w http.ResponseWriter, r *http.Request, name, password string) (User, error) {
	if strings.TrimSpace(name) == "" || s.cfg.Mode == ModeNone || (s.cfg.Mode == ModeOIDC && !s.rescueName(name)) {
		return User{}, ErrInvalid
	}
	at, err := s.reserve(r, name)
	if err != nil {
		return User{}, err
	}
	var (
		u      store.User
		local  bool
		hash   string
		rescue bool
	)
	if s.cfg.Mode == ModeLDAP || s.cfg.Mode == ModeOIDC {
		if !s.rescueName(name) {
			return s.ldapLogin(ctx, w, r, name, password, at)
		}
		// The rescue account is open and this is its name: the directory is not asked, whatever
		// the password, and a person of the directory cannot be it (see rescue.go).
		rescue = true
		switch u, err = s.st.User(ctx, RescueName); {
		case err == nil:
			local, hash = s.isRescue(u), s.rescueHash
		case !errors.Is(err, store.ErrNotFound):
			at.release()
			return User{}, err
		}
	} else {
		if u, local, err = s.localAccount(ctx, name); err != nil {
			at.release()
			return User{}, err
		}
		hash = u.Password
	}
	valid := false
	if local && hash != "" {
		valid, err = VerifyPasswordContext(ctx, hash, password)
	} else {
		// Same cost whether the account exists or not.
		_, err = VerifyPasswordContext(ctx, dummyHash, password)
	}
	if errors.Is(err, ErrBusy) {
		at.release()
		return User{}, err
	}
	if !valid {
		if rescue {
			at.failure(ctx, "rescue")
		} else {
			at.failure(ctx, "")
		}
		return User{}, ErrInvalid
	}
	// A password that is right for an account with no role would open a
	// session on a screen with nothing in it: refused, like the directory does.
	if me, err := s.caller(ctx, u); errors.Is(err, ErrUnauthenticated) || (err == nil && me.Role == RoleNone && !hasRole(me.Clusters)) {
		// The password was right: the refusal is not a failure of the person, who would insist and be throttled.
		// The attempt is given back, and the refusal is kept in the audit trail.
		s.log.Warn("local login refused: the account has no role", "user", u.Name)
		at.release()
		at.failure(ctx, "local: no role")
		return User{}, ErrInvalid
	} else if err != nil {
		at.release()
		return User{}, err
	}
	at.success()
	if rescue {
		s.log.Warn("login by the rescue account: the directory was not asked", "user", u.Name, "client", at.client)
		s.st.Audit(ctx, u.Name, "login.rescue", at.client, nil)
	}
	return s.open(ctx, w, r, u)
}

var dummyHash, _ = HashPassword("not a real password")

// CheckPassword verifies the current password of a local account for the
// client of r (password change), throttled like a login.
func (s *Service) CheckPassword(ctx context.Context, r *http.Request, u store.User, password string) error {
	at, err := s.reserve(r, u.Name)
	if err != nil {
		return err
	}
	ok, err := VerifyPasswordContext(ctx, u.Password, password)
	if errors.Is(err, ErrBusy) {
		at.release()
		return err
	}
	if !ok {
		at.failure(ctx, "password change")
		return ErrInvalid
	}
	at.success()
	return nil
}

// ldapLogin authenticates against the directory and records the account
// (source ldap, roles from the groups at each login: the global one and one
// for each cluster that has groups of its own), named by the user attribute of
// the entry found. A local account is never replaced. A person who has a role
// on no cluster at all is refused.
func (s *Service) ldapLogin(ctx context.Context, w http.ResponseWriter, r *http.Request, name, password string, at attempt) (User, error) {
	res, err := ldapAuthenticate(s.cfg.LDAP, strings.ToLower(name), password)
	if errors.Is(err, ErrUnavailable) {
		// Not counted as a failure: no password was checked.
		at.release()
		s.log.Warn("LDAP authentication unavailable", "user", at.name, "err", err)
		s.st.Audit(ctx, at.name, "login.ldap_unavailable", at.client, err.Error())
		return User{}, err
	}
	// In none of the global groups is not yet a refusal: the groups of a
	// cluster may still give a role.
	roles := clusterRoles(res.Groups, s.access)
	if err != nil && !errors.Is(err, errNoGlobalRole) {
		at.failure(ctx, "ldap")
		return User{}, ErrInvalid
	}
	if res.Role == RoleNone && !hasRole(roles) {
		// The password was right: like a local account without role, the refusal is no failure of the person. The attempt is
		// given back, never cleared with success (it would reset the failures of the name), and the refusal is kept in the audit trail.
		s.log.Warn("directory login refused: the account has no role", "user", res.Name)
		at.release()
		at.failure(ctx, "ldap: no role")
		return User{}, ErrInvalid
	}
	if ReservedName(res.Name) {
		// The directory has a person by a name that the audit trail keeps for Koncierge itself: no account is made for it.
		s.log.Warn("directory login refused: the name is reserved", "user", res.Name)
		at.release()
		at.failure(ctx, "ldap: reserved name")
		return User{}, ErrInvalid
	}
	existing, uerr := s.st.User(ctx, res.Name)
	if uerr != nil && !errors.Is(uerr, store.ErrNotFound) {
		at.release()
		return User{}, uerr
	}
	if uerr == nil && existing.Source != SourceLDAP {
		s.log.Warn("directory login refused: a local account has that name", "user", res.Name)
		at.release()
		at.failure(ctx, "ldap: local account")
		return User{}, ErrInvalid
	}
	at.success()
	u := directoryUser(res.Name, res.Role, roles, memberOfAny(res.Groups, s.exemptNow().Groups))
	if uerr == nil {
		before, err := s.st.UserClusterRoles(ctx, res.Name)
		if err != nil {
			return User{}, err
		}
		if existing.Role != u.Role || !maps.Equal(before, u.Clusters) {
			// The sessions opened with the previous roles end.
			if err := s.st.DeleteUserSessions(ctx, res.Name, ""); err != nil {
				return User{}, err
			}
		}
	}
	if err := s.st.SaveUser(ctx, u); err != nil {
		return User{}, err
	}
	s.setDue(u.Name, s.recheckEvery)
	s.setAnswered(u.Name)
	return s.open(ctx, w, r, u)
}

// directoryUser is the account of a person the directory knows: the global role
// and the one on each cluster that has groups of its own, and whether the groups
// exempt it from the masking.
func directoryUser(name string, global Role, roles map[string]Role, unmasked bool) store.User {
	u := store.User{Name: name, Role: RoleName(global), Source: SourceLDAP, Clusters: map[string]string{}, Unmasked: unmasked}
	for id, role := range roles {
		u.Clusters[id] = RoleName(role)
	}
	return u
}

// What the directory said of a directory account stands for directoryRecheck: a
// session or a token that is presented later asks again. When the directory does
// not answer, the role it last gave goes on for directoryGrace after that answer
// (an outage of the directory must not cut the operators off at once), and the
// next try is directoryRetry later; past the grace, or with no answer known since
// the start, the request is refused, and nothing is removed.
const (
	directoryRecheck = 5 * time.Minute
	directoryRetry   = 5 * time.Minute
	directoryGrace   = time.Hour
)

// setDue fixes when the directory is asked again about an account: d from now.
func (s *Service) setDue(name string, d time.Duration) {
	s.dueMu.Lock()
	defer s.dueMu.Unlock()
	s.due[name] = s.clock.Now().Add(d)
}

// setAnswered notes that the directory has just answered about an account.
func (s *Service) setAnswered(name string) {
	s.dueMu.Lock()
	defer s.dueMu.Unlock()
	s.lastOK[name] = s.clock.Now()
}

// checkRun is a check of the directory under way: done is closed when it has
// ended, and user and err are then what the request that made it was given.
type checkRun struct {
	done chan struct{}
	user store.User
	err  error
}

// claimCheck says whether the directory has to be asked about the account now.
// If so it also postpones the next question by retryEvery, and gives the check
// to be ended with endCheck: the one request that asks goes to the directory,
// the others go on with what is stored. If not, running is the check under way
// for the account, or nil.
func (s *Service) claimCheck(name string) (run *checkRun, claimed bool) {
	now := s.clock.Now()
	s.dueMu.Lock()
	defer s.dueMu.Unlock()
	if r, ok := s.checking[name]; ok {
		return r, false
	}
	if due, ok := s.due[name]; ok && now.Before(due) {
		return nil, false
	}
	s.due[name] = now.Add(s.retryEvery)
	run = &checkRun{done: make(chan struct{})}
	s.checking[name] = run
	return run, true
}

// endCheck ends the check claimed for the account with what its request got.
func (s *Service) endCheck(name string, run *checkRun, u store.User, err error) {
	s.dueMu.Lock()
	defer s.dueMu.Unlock()
	run.user, run.err = u, err
	delete(s.checking, name)
	close(run.done)
}

// stale says that the last answer of the directory about the account is too old
// to serve it: older than outageGrace, or none since the start.
func (s *Service) stale(name string) bool {
	now := s.clock.Now()
	s.dueMu.Lock()
	defer s.dueMu.Unlock()
	last, ok := s.lastOK[name]
	return !ok || now.Sub(last) > s.outageGrace
}

// recheck asks the directory again about a directory account when the last answer
// is older than recheckEvery, and returns the account to serve: with the roles
// the directory gives it now, which are stored as at a login. An account that the
// directory no longer has, or that gives it a role on no cluster at all, loses its
// sessions and its tokens, and the error is ErrUnauthenticated. A directory that
// does not answer changes nothing, but for an account whose last answer is older
// than outageGrace (or unknown): ErrUnauthenticated too, with nothing removed.
// One request alone asks the directory; while it does, the others of an account
// that has no usable answer wait for it and get what it got (the others are
// served with the stored role).
func (s *Service) recheck(ctx context.Context, u store.User) (out store.User, err error) {
	run, claimed := s.claimCheck(u.Name)
	if !claimed {
		if run != nil && s.stale(u.Name) {
			// No answer to rely on: the answer to wait for is the one of the
			// check under way.
			return s.awaitCheck(ctx, run, u)
		}
		return s.outage(u)
	}
	defer func() { s.endCheck(u.Name, run, out, err) }()
	return s.askDirectory(ctx, u)
}

// outage is what a request gets when the directory cannot tell.
func (s *Service) outage(u store.User) (store.User, error) {
	if s.stale(u.Name) {
		return u, ErrUnauthenticated
	}
	return u, nil
}

// awaitCheck waits for the check under way, for the request (its context) and
// for the time a search of the directory may take, and gives what it gave. A
// request that gives up, or that waits too long, gets what an outage gives.
func (s *Service) awaitCheck(ctx context.Context, run *checkRun, u store.User) (store.User, error) {
	t := time.NewTimer(ldapTimeout)
	defer t.Stop()
	select {
	case <-run.done:
		// The roles are those that the directory gave; the account is the
		// one of this request.
		u.Role, u.Unmasked = run.user.Role, run.user.Unmasked
		return u, run.err
	case <-ctx.Done():
		return u, ctx.Err()
	case <-t.C:
		return s.outage(u)
	}
}

// askDirectory is the check itself, by the request that claimed it.
func (s *Service) askDirectory(ctx context.Context, u store.User) (store.User, error) {
	res, err := ldapLookup(s.cfg.LDAP, u.Name)
	var global Role
	var roles map[string]Role
	unmasked := false
	switch {
	case err == nil:
		global, roles = res.Role, clusterRoles(res.Groups, s.access)
		unmasked = memberOfAny(res.Groups, s.exemptNow().Groups)
	case errors.Is(err, errNoGlobalRole):
		roles = clusterRoles(res.Groups, s.access)
		unmasked = memberOfAny(res.Groups, s.exemptNow().Groups)
	case errors.Is(err, ErrInvalid):
		// The directory has no such account any more.
	case errors.Is(err, errUserFilter):
		// Refused at the start, so not expected: the directory was not asked.
		s.log.Error("directory not asked: the last roles of the account are kept for a while", "user", u.Name, "err", err)
		return s.outage(u)
	default:
		s.log.Warn("directory unavailable: the last roles of the account are kept for a while", "user", u.Name, "err", err)
		return s.outage(u)
	}
	s.setAnswered(u.Name)
	// Whatever fails from here, the next request asks again.
	fail := func(err error) (store.User, error) {
		s.setDue(u.Name, 0)
		return u, err
	}
	next := directoryUser(u.Name, global, roles, unmasked)
	before, err := s.st.UserClusterRoles(ctx, u.Name)
	if err != nil {
		return fail(err)
	}
	if u.Role != next.Role || u.Unmasked != next.Unmasked || !maps.Equal(before, next.Clusters) {
		if err := s.st.SaveUser(ctx, next); err != nil {
			return fail(err)
		}
		u.Role, u.Unmasked = next.Role, next.Unmasked
	}
	s.setDue(u.Name, s.recheckEvery)
	if global != RoleNone || hasRole(roles) {
		return u, nil
	}
	s.log.Warn("directory account without a role: its sessions and tokens are removed", "user", u.Name)
	if err := s.st.DeleteUserSessions(ctx, u.Name, ""); err != nil {
		return fail(err)
	}
	if err := s.st.DeleteUserTokens(ctx, u.Name); err != nil {
		return fail(err)
	}
	s.st.Audit(ctx, "system", "user.revoke", u.Name, "ldap: the account has no role in the directory any more")
	return u, ErrUnauthenticated
}

// clusterRoles gives the role that the groups of a person make on each
// cluster that has groups of its own: none when they reach none of them.
func clusterRoles(groups []string, access map[string]config.Access) map[string]Role {
	roles := make(map[string]Role, len(access))
	for id, a := range access {
		switch {
		case memberOfAny(groups, a.OperatorGroups):
			roles[id] = RoleOperator
		case memberOfAny(groups, a.ReaderGroups):
			roles[id] = RoleReader
		default:
			roles[id] = RoleNone
		}
	}
	return roles
}

// hasRole says whether some cluster gives a role.
func hasRole(roles map[string]Role) bool {
	for _, r := range roles {
		if r != RoleNone {
			return true
		}
	}
	return false
}

// caller builds the caller from its account: its role on the clusters that
// have none of their own, and on those that have. A directory account has one
// on each cluster with groups of its own, none if its last login gave it none;
// a local one only has those that were set for it. A role in a spelling
// unknown to the program is none.
func (s *Service) caller(ctx context.Context, u store.User) (User, error) {
	role, ok := ParseRole(u.Role)
	if !ok {
		return User{}, ErrUnauthenticated
	}
	stored, err := s.st.UserClusterRoles(ctx, u.Name)
	if err != nil {
		return User{}, err
	}
	// The accounts named in the configuration are read from it each time, so
	// that a name taken off stops exempting after a restart; the groups, from
	// the last check of the directory, which stored them.
	out := User{Name: u.Name, Role: role, Rescue: s.isRescue(u), Source: u.Source}
	out.Super = s.cfg.Mode != ModeNone && s.namedSuper(u.Name, u.Source)
	switch {
	case s.namedExempt(u.Name):
		out.Unmasked, out.ExemptBy = true, "user"
	case (u.Source == SourceLDAP || u.Source == SourceOIDC) && u.Unmasked:
		out.Unmasked, out.ExemptBy = true, "group"
	}
	set := func(id, spelling string) {
		if out.Clusters == nil {
			out.Clusters = map[string]Role{}
		}
		out.Clusters[id], _ = ParseRole(spelling)
	}
	if u.Source == SourceLDAP || u.Source == SourceOIDC {
		for id := range s.access {
			set(id, stored[id])
		}
	} else {
		for id, spelling := range stored {
			set(id, spelling)
		}
	}
	return out, nil
}

// secureCookie reports whether the session cookie gets the Secure
// attribute: always when the listener serves HTTPS, and when the browser
// says that the page is an HTTPS one (TLS ended by a reverse proxy). The
// Origin header proves nothing, but lying only yields a cookie that the
// liar's own browser will not send back; X-Forwarded-Proto is not read.
func (s *Service) secureCookie(r *http.Request) bool {
	if s.secure || r.TLS != nil || (s.cfg.Mode == ModeOIDC && s.oidcSecure()) {
		return true
	}
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Scheme == "https"
}

func (s *Service) open(ctx context.Context, w http.ResponseWriter, r *http.Request, u store.User) (User, error) {
	return s.openFrom(ctx, w, r, u, Origin{})
}

// openFrom opens the session, with the groups that gave the roles when an identity provider did.
func (s *Service) openFrom(ctx context.Context, w http.ResponseWriter, r *http.Request, u store.User, origin Origin) (User, error) {
	// An account whose role the program does not know gets a session that
	// Resolve then refuses.
	me, err := s.caller(ctx, u)
	if err != nil && !errors.Is(err, ErrUnauthenticated) {
		return User{}, err
	}
	token, csrf := RandomToken(32), RandomToken(24)
	now := s.clock.Now()
	if err := s.st.CreateSession(ctx, store.Session{TokenHash: hashToken(token), User: u.Name, CSRF: csrf,
		CreatedMs: now.UnixMilli(), LastSeenMs: now.UnixMilli(), ExpiresMs: now.Add(s.cfg.Session.Max).UnixMilli(), Origin: origin.encode()}); err != nil {
		return User{}, err
	}
	if err := s.st.SetLastLogin(ctx, u.Name); err != nil {
		return User{}, err
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: token, Path: "/", HttpOnly: true, Secure: s.secureCookie(r),
		SameSite: http.SameSiteStrictMode})
	s.st.Audit(ctx, u.Name, "login", "", map[string]any{"ip": clientIP(r)})
	me.Name, me.CSRF = u.Name, csrf
	me.Expires = now.Add(s.cfg.Session.Max)
	me.RoleGroup, me.ClusterGroups = origin.Group, origin.Clusters
	return me, nil
}

// Logout closes the session of the request.
func (s *Service) Logout(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if h := SessionHash(r); h != "" {
		s.endSession(ctx, h)
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.secureCookie(r),
		SameSite: http.SameSiteStrictMode})
}

// endSession deletes a session that was logged out. When the store cannot
// (a full disk), the session would stay readable for whoever holds the
// cookie: it is kept in memory as ended, and Resolve refuses it until its
// deletion succeeds, tried again at the next request that presents it, at
// most once a minute. After a restart of Koncierge during the failure the
// memory is lost and the session is served again until it expires.
func (s *Service) endSession(ctx context.Context, h string) {
	err := s.st.DeleteSession(ctx, h)
	s.endMu.Lock()
	defer s.endMu.Unlock()
	if err == nil {
		delete(s.ending, h)
		return
	}
	now := s.clock.Now()
	for k, at := range s.ending { // a session older than its absolute lifetime is refused by itself
		if now.Sub(at) > s.cfg.Session.Max {
			delete(s.ending, k)
		}
	}
	s.ending[h] = now
	s.log.Warn("session ended but not deleted, refused until it is", "err", err)
}

// ended says whether the session h was logged out and could not be deleted
// then: it is refused. The deletion is tried again, once a minute.
func (s *Service) ended(ctx context.Context, h string, now time.Time) bool {
	s.endMu.Lock()
	at, ok := s.ending[h]
	retry := ok && now.Sub(at) >= touchInterval
	if retry {
		s.ending[h] = now // one try per minute, whatever the requests
	}
	s.endMu.Unlock()
	if retry {
		if err := s.st.DeleteSession(ctx, h); err == nil {
			s.endMu.Lock()
			delete(s.ending, h)
			s.endMu.Unlock()
		} else if ctx.Err() == nil {
			s.log.Warn("session ended but still not deleted", "err", err)
		}
	}
	return ok
}

// SessionHash identifies the session of a request in the store ("" when it
// carries none).
func SessionHash(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	return hashToken(c.Value)
}

// touchInterval is how often the activity of a session is recorded: the
// idle timeout has that granularity.
const touchInterval = time.Minute

// touch records the activity of a session or a token, with write. The
// caller was read and is valid: a write that fails (a full disk) does not
// refuse the request. The failure is logged once per touchInterval and per
// session or token, and the write is tried again after that interval; the
// activity that was not written extends nothing, the idle timeout keeps
// counting from the last one written. what and user are for the log, key (a
// hash) only tells the sessions and tokens apart.
func (s *Service) touch(ctx context.Context, what, key, user string, now time.Time, write func() error) {
	s.touchMu.Lock()
	if at, ok := s.touchFailed[key]; ok && now.Sub(at) < touchInterval {
		s.touchMu.Unlock()
		return
	}
	s.touchMu.Unlock()
	err := write()
	s.touchMu.Lock()
	defer s.touchMu.Unlock()
	if err == nil {
		delete(s.touchFailed, key)
		return
	}
	if ctx.Err() != nil { // the request was given up, the store is not at fault
		return
	}
	for k, at := range s.touchFailed {
		if now.Sub(at) >= touchInterval {
			delete(s.touchFailed, k)
		}
	}
	s.touchFailed[key] = now
	s.log.Warn("activity not recorded, tried again in a minute", "what", what, "user", user, "err", err)
}

// Resolve returns the caller of a request. In mode none everybody is an
// operator. The error is ErrUnauthenticated when authentication is
// required and missing; any other error means that the caller could not be
// determined (unreadable sessions): the request must be refused, never
// served as in mode none.
func (s *Service) Resolve(ctx context.Context, r *http.Request) (User, error) {
	return s.resolve(ctx, r, true)
}

// Check is Resolve for a request that is still open: the same answer, but the session is not touched, so that a
// flow that looks again from time to time (a live tail) does not keep the session alive by itself.
func (s *Service) Check(ctx context.Context, r *http.Request) (User, error) {
	return s.resolve(ctx, r, false)
}

func (s *Service) resolve(ctx context.Context, r *http.Request, touch bool) (User, error) {
	if s.cfg.Mode == ModeNone {
		u := Anonymous()
		u.Super = s.localNone.Load()
		return u, nil
	}
	h := SessionHash(r)
	if h == "" {
		return User{}, ErrUnauthenticated
	}
	if s.ended(ctx, h, s.clock.Now()) {
		return User{}, ErrUnauthenticated
	}
	se, err := s.st.SessionByHash(ctx, h)
	if errors.Is(err, store.ErrNotFound) {
		return User{}, ErrUnauthenticated
	} else if err != nil {
		return User{}, err
	}
	// Idle timeout, and absolute lifetime whatever the activity.
	now := s.clock.Now()
	if now.UnixMilli() >= se.ExpiresMs || now.Sub(time.UnixMilli(se.LastSeenMs)) > s.cfg.Session.Idle || se.CSRF == "" {
		s.st.DeleteSession(ctx, h)
		return User{}, ErrUnauthenticated
	}
	u, err := s.st.User(ctx, se.User)
	if errors.Is(err, store.ErrNotFound) {
		return User{}, ErrUnauthenticated
	} else if err != nil {
		return User{}, err
	}
	// An account of the other source has no business here: a directory
	// account after a switch to local mode, or the reverse. The rescue account, local in
	// directory mode, is let in while it is open only.
	if u.Source != s.source() && !s.isRescue(u) {
		return User{}, ErrUnauthenticated
	}
	if u.Source == SourceLDAP {
		if u, err = s.recheck(ctx, u); err != nil {
			return User{}, err
		}
	}
	me, err := s.caller(ctx, u)
	if err != nil {
		return User{}, err
	}
	if touch && now.Sub(time.UnixMilli(se.LastSeenMs)) >= touchInterval {
		s.touch(ctx, "session", h, me.Name, now, func() error { return s.st.TouchSession(ctx, h, now.UnixMilli()) })
	}
	me.CSRF = se.CSRF
	me.Expires = time.UnixMilli(se.ExpiresMs)
	if u.Source == SourceOIDC {
		o := decodeOrigin(se.Origin)
		me.RoleGroup, me.ClusterGroups = o.Group, o.Clusters
	}
	return me, nil
}

// source is the account source of the mode.
func (s *Service) source() string {
	switch s.cfg.Mode {
	case ModeLDAP:
		return SourceLDAP
	case ModeOIDC:
		return SourceOIDC
	}
	return SourceLocal
}

// CheckCSRF verifies the X-CSRF-Token header of a state-changing request.
// Only the caller of an instance without authentication has no token.
func CheckCSRF(u User, r *http.Request) bool {
	if u.NoAuth {
		return true
	}
	got := r.Header.Get("X-CSRF-Token")
	return u.CSRF != "" && got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(u.CSRF)) == 1
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// PurgeSessions removes the expired sessions.
func (s *Service) PurgeSessions(ctx context.Context) (int64, error) {
	return s.st.DeleteExpiredSessions(ctx, s.clock.Now().UnixMilli(), s.cfg.Session.Idle.Milliseconds())
}

// auditKept is how long the journal keeps an entry.
const auditKept = AuditKept

// AuditKept is how long the journal keeps an entry (the page says it).
const AuditKept = 365 * 24 * time.Hour

// Janitor purges the expired sessions, the expired personal tokens and the
// old journal every hour until ctx ends.
func (s *Service) Janitor(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.clock.After(time.Hour):
		}
		if n, err := s.PurgeSessions(ctx); err != nil {
			s.log.Warn("purge sessions", "err", err)
		} else if n > 0 {
			s.log.Debug("expired sessions purged", "count", n)
		}
		if n, err := s.st.DeleteExpiredTokens(ctx, s.clock.Now().UnixMilli()); err != nil {
			s.log.Warn("purge tokens", "err", err)
		} else if n > 0 {
			s.log.Debug("expired tokens purged", "count", n)
		}
		if n, err := s.st.PruneAudit(ctx, s.clock.Now().Add(-auditKept).UnixMilli()); err != nil {
			s.log.Warn("purge audit", "err", err)
		} else if n > 0 {
			s.log.Debug("old audit entries purged", "count", n)
		}
		if n, err := s.st.PruneFinished(ctx, s.clock.Now().Add(-auditKept).UnixMilli()); err != nil {
			s.log.Warn("purge finished jobs", "err", err)
		} else if n > 0 {
			s.log.Debug("old finished jobs and requests purged", "count", n)
		}
		if n, err := s.st.PurgeMessageDrafts(ctx, s.clock.Now().UnixMilli()-store.MessageDraftKeptMs); err != nil {
			s.log.Warn("purge message drafts", "err", err)
		} else if n > 0 {
			s.log.Debug("old message drafts purged", "count", n)
		}
		if n, err := s.st.PruneMessageSent(ctx, s.clock.Now().Add(-auditKept).UnixMilli()); err != nil {
			s.log.Warn("purge sent messages", "err", err)
		} else if n > 0 {
			s.log.Debug("old sent messages purged", "count", n)
		}
		if err := s.st.ReclaimPages(ctx); err != nil {
			s.log.Warn("reclaim free pages", "err", err)
		}
	}
}
