package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

var t0 = time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// authConfig is a validated configuration of the given mode.
func authConfig(mode string) config.Auth {
	return config.Auth{Mode: mode, Session: config.Session{Idle: 12 * time.Hour, Max: 7 * 24 * time.Hour}}
}

func newTestService(t *testing.T, cfg config.Auth) (*Service, *store.Store, *clock.Manual) {
	t.Helper()
	clk := clock.NewManual(t0)
	st, err := store.Open(context.Background(), t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(cfg, st, clk, discardLog(), false), st, clk
}

func loginFrom(addr string) *http.Request {
	r := httptest.NewRequest("POST", "/api/v1/login", nil)
	r.RemoteAddr = addr + ":1234"
	return r
}

func addLocal(t *testing.T, st *store.Store, name string, role Role, password string) {
	t.Helper()
	h, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(context.Background(), store.User{Name: name, Role: string(role), Source: SourceLocal, Password: h}); err != nil {
		t.Fatal(err)
	}
}

// withSession returns a request carrying the cookies set by a login.
func withSession(rec *httptest.ResponseRecorder, method, path string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	for _, ck := range rec.Result().Cookies() {
		r.AddCookie(ck)
	}
	return r
}

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Errorf("hash %s", h)
	}
	if ok, err := VerifyPassword(h, "correct horse battery"); !ok || err != nil {
		t.Errorf("valid password refused: %v", err)
	}
	if ok, _ := VerifyPassword(h, "wrong"); ok {
		t.Error("wrong password accepted")
	}
	h2, _ := HashPassword("correct horse battery")
	if h2 == h {
		t.Error("same salt twice")
	}
	if _, err := VerifyPassword("$bcrypt$x", "x"); err != ErrBadHash {
		t.Errorf("malformed hash: %v", err)
	}
	if ValidPassword("short") == nil || ValidPassword("twelve chars") != nil {
		t.Error("password length rule")
	}
}

func TestLimiter(t *testing.T) {
	clk := clock.NewManual(t0)
	l := NewLimiter(clk)
	for i := 0; i < 5; i++ {
		if ok, _ := l.Allowed("user:a"); !ok {
			t.Fatalf("attempt %d refused", i)
		}
		l.Failure("user:a")
	}
	ok, wait := l.Allowed("user:a")
	if ok || wait != 2*time.Second {
		t.Fatalf("after 5 failures: ok=%v wait=%v", ok, wait)
	}
	clk.Advance(2 * time.Second)
	if ok, _ := l.Allowed("user:a"); !ok {
		t.Error("still blocked after the delay")
	}
	l.Failure("user:a") // 7th: 4 s
	if _, wait := l.Allowed("user:a"); wait != 4*time.Second {
		t.Errorf("exponential delay: %v", wait)
	}
	if ok, _ := l.Allowed("user:b"); !ok {
		t.Error("another key blocked")
	}
	l.Success("user:a")
	if ok, _ := l.Allowed("user:a"); !ok {
		t.Error("success did not clear the key")
	}
	for i := 0; i < 40; i++ {
		l.Failure("ip:x")
	}
	if _, wait := l.Allowed("ip:x"); wait > 15*time.Minute {
		t.Errorf("delay not capped: %v", wait)
	}
}

func TestLimiterReserve(t *testing.T) {
	clk := clock.NewManual(t0)
	l := NewLimiter(clk)
	for i := 0; i < 5; i++ {
		if ok, _ := l.Reserve("a", "b"); !ok {
			t.Fatalf("attempt %d refused", i)
		}
	}
	if ok, wait := l.Reserve("a"); ok || wait != 2*time.Second {
		t.Fatalf("6th attempt: ok=%v wait=%v", ok, wait)
	}
	// A refused attempt counts for no key.
	if ok, _ := l.Reserve("a", "c"); ok {
		t.Fatal("blocked key allowed")
	}
	if ok, _ := l.Reserve("c"); !ok {
		t.Error("key counted by a refused attempt")
	}
	// An attempt given back frees its place.
	l.Release("a", "b")
	if ok, _ := l.Reserve("a", "b"); !ok {
		t.Error("released attempt still counted")
	}
	if ok, _ := l.Reserve("a"); ok {
		t.Error("quota exceeded after a release")
	}
	l.Success("a")
	if ok, _ := l.Reserve("a"); !ok {
		t.Error("success did not clear the key")
	}
}

// Only the caller of an instance without authentication goes without a
// CSRF token: an empty token is not a pass.
func TestCheckCSRF(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	if !CheckCSRF(Anonymous(), r) {
		t.Error("mode none refused")
	}
	if CheckCSRF(User{Name: "alice", Role: RoleOperator}, r) {
		t.Error("a user without token passes")
	}
	r.Header.Set("X-CSRF-Token", "abc")
	if !CheckCSRF(User{Name: "alice", CSRF: "abc"}, r) || CheckCSRF(User{Name: "alice", CSRF: "abd"}, r) {
		t.Error("token comparison")
	}
}

func TestLocalLoginAndResolve(t *testing.T) {
	ctx := context.Background()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleOperator, "a-long-enough-pw")
	for _, tc := range []struct{ name, pw string }{{"alice", "wrong-password!"}, {"nobody", "a-long-enough-pw"}, {"", "a-long-enough-pw"}, {"alice", ""}} {
		if u, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), tc.name, tc.pw); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q/%q: %+v %v", tc.name, tc.pw, u, err)
		}
	}
	rec := httptest.NewRecorder()
	u, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "Alice", "a-long-enough-pw") // case-insensitive lookup
	if err != nil || u.Name != "alice" || u.Role != RoleOperator || u.CSRF == "" || u.NoAuth {
		t.Fatalf("login: %+v %v", u, err)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != CookieName || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Secure {
		t.Fatalf("cookie: %+v", cookies)
	}
	if rec2, _ := st.User(ctx, "alice"); rec2.LastLoginMs != t0.UnixMilli() {
		t.Errorf("last login not recorded: %+v", rec2)
	}
	// The token is not stored, only its hash.
	if _, err := st.SessionByHash(ctx, cookies[0].Value); !errors.Is(err, store.ErrNotFound) {
		t.Error("the session token itself is stored")
	}
	if _, err := st.SessionByHash(ctx, hashToken(cookies[0].Value)); err != nil {
		t.Errorf("session by hash: %v", err)
	}
	r := withSession(rec, "GET", "/api/v1/session")
	got, err := svc.Resolve(ctx, r)
	if err != nil || got.Name != "alice" || got.CSRF != u.CSRF {
		t.Fatalf("resolve: %+v %v", got, err)
	}
	if _, err := svc.Resolve(ctx, httptest.NewRequest("GET", "/", nil)); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("no cookie: %v", err)
	}
	bad := httptest.NewRequest("GET", "/", nil)
	bad.AddCookie(&http.Cookie{Name: CookieName, Value: "forged"})
	if _, err := svc.Resolve(ctx, bad); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("forged cookie: %v", err)
	}
	// Idle timeout: 12 h without activity; activity is recorded.
	clk.Advance(11 * time.Hour)
	if _, err := svc.Resolve(ctx, r); err != nil {
		t.Fatalf("after 11 h: %v", err)
	}
	clk.Advance(11 * time.Hour)
	if _, err := svc.Resolve(ctx, r); err != nil {
		t.Fatalf("after 11 h of activity: %v", err)
	}
	clk.Advance(12*time.Hour + time.Second)
	if _, err := svc.Resolve(ctx, r); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("idle session: %v", err)
	}
	if _, err := st.SessionByHash(ctx, SessionHash(r)); !errors.Is(err, store.ErrNotFound) {
		t.Error("expired session kept")
	}
	// Absolute lifetime: 7 days whatever the activity.
	rec = httptest.NewRecorder()
	if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	r = withSession(rec, "GET", "/")
	for i := 0; i < 7*24-1; i++ {
		clk.Advance(time.Hour)
		if _, err := svc.Resolve(ctx, r); err != nil {
			t.Fatalf("hour %d: %v", i+1, err)
		}
	}
	clk.Advance(time.Hour)
	if _, err := svc.Resolve(ctx, r); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("session alive 7 days after the login: %v", err)
	}
	// Logout.
	rec = httptest.NewRecorder()
	svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw")
	r = withSession(rec, "POST", "/api/v1/logout")
	out := httptest.NewRecorder()
	svc.Logout(ctx, out, r)
	if ck := out.Result().Cookies(); len(ck) != 1 || ck[0].MaxAge != -1 {
		t.Errorf("logout cookie: %+v", ck)
	}
	if _, err := svc.Resolve(ctx, r); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("session after logout: %v", err)
	}
	// Audit trail.
	log, _ := st.Audits(ctx, 100, 0)
	actions := map[string]int{}
	for _, a := range log {
		actions[a.Action]++
	}
	if actions["login"] != 3 || actions["login.failure"] != 3 {
		t.Errorf("audit: %v", actions)
	}
}

func TestModeNone(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newTestService(t, authConfig(ModeNone))
	u, err := svc.Resolve(ctx, httptest.NewRequest("GET", "/", nil))
	if err != nil || !u.NoAuth || u.Role != RoleOperator || u.Name != "anonymous" {
		t.Errorf("mode none: %+v %v", u, err)
	}
	if _, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "alice", "x"); !errors.Is(err, ErrInvalid) {
		t.Errorf("login in mode none: %v", err)
	}
}

// A session of an account of the other source (a directory account after a
// switch to local mode) or without a known role opens nothing.
func TestResolveChecksSourceAndRole(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	for name, u := range map[string]store.User{
		"ldap":  {Name: "ldap", Role: "reader", Source: SourceLDAP},
		"ghost": {Name: "ghost", Role: "", Source: SourceLocal},
		"root":  {Name: "root", Role: "admin", Source: SourceLocal},
	} {
		if err := st.SaveUser(ctx, u); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		if _, err := svc.open(ctx, rec, loginFrom("10.0.0.1"), u); err != nil {
			t.Fatal(err)
		}
		if got, err := svc.Resolve(ctx, withSession(rec, "GET", "/")); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestBootstrap(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	if err := svc.Bootstrap(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if users, _ := st.Users(ctx); len(users) != 0 {
		t.Fatal("account created without a password")
	}
	if err := svc.Bootstrap(ctx, "short"); err == nil || !strings.Contains(err.Error(), "KONCIERGE_BOOTSTRAP_PASSWORD") {
		t.Errorf("short password: %v", err)
	}
	if err := svc.Bootstrap(ctx, "a-long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	u, err := st.User(ctx, "admin")
	if err != nil || u.Role != string(RoleOperator) || u.Source != SourceLocal {
		t.Fatalf("admin: %+v %v", u, err)
	}
	if got, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "admin", "a-long-enough-pw"); err != nil || got.Role != RoleOperator {
		t.Errorf("login as admin: %+v %v", got, err)
	}
	// Afterwards the variable is ignored, even a bad one.
	if err := svc.Bootstrap(ctx, "short"); err != nil {
		t.Errorf("second start: %v", err)
	}
	if err := svc.Bootstrap(ctx, "another-long-pw"); err != nil {
		t.Errorf("second start: %v", err)
	}
	if got, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "admin", "a-long-enough-pw"); err != nil || got.Role != RoleOperator {
		t.Errorf("password changed by a second bootstrap: %+v %v", got, err)
	}
	// Other modes ignore it.
	none, _, _ := newTestService(t, authConfig(ModeNone))
	if err := none.Bootstrap(ctx, "a-long-enough-pw"); err != nil {
		t.Errorf("mode none: %v", err)
	}
	if log, _ := st.Audits(ctx, 10, 0); len(log) == 0 || log[len(log)-1].Action != "user.bootstrap" {
		t.Errorf("bootstrap not audited: %+v", log)
	}
}

// Parallel wrong logins cannot exceed the free quota: the attempt is
// counted before the password is checked.
func TestParallelLoginsAreThrottled(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "admin", RoleOperator, "a-long-enough-pw")

	const n = 12
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "admin", "wrong-password")
		}()
	}
	wg.Wait()
	invalid, throttled := 0, 0
	for _, err := range errs {
		switch {
		case errors.Is(err, ErrInvalid):
			invalid++
		case errors.Is(err, ErrThrottled):
			throttled++
		default:
			t.Errorf("unexpected result: %v", err)
		}
	}
	if invalid != 5 || throttled != n-5 {
		t.Errorf("%d passwords checked, %d attempts throttled; want 5 and %d", invalid, throttled, n-5)
	}
}

// goroutineID is the number of the calling goroutine, as a stack dump names it.
func goroutineID() string {
	buf := make([]byte, 64)
	return strings.Fields(string(buf[:runtime.Stack(buf, false)]))[1]
}

// waitsForASlot says whether the goroutine of that number is parked in the
// wait for a slot of argon.
func waitsForASlot(id string) bool {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.HasPrefix(g, "goroutine "+id+" [select") && strings.Contains(g, "auth.argon(") {
			return true
		}
	}
	return false
}

// The hash computations are bounded: a request waits for its turn, and
// gives up with its context.
func TestHashSlots(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < cap(argonSlots); i++ {
		argonSlots <- struct{}{}
	}
	free := func() {
		for len(argonSlots) > 0 {
			<-argonSlots
		}
	}
	defer free()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := VerifyPasswordContext(ctx, h, "correct horse battery"); !errors.Is(err, ErrBusy) {
		t.Errorf("verify without a free slot: %v", err)
	}
	if _, err := HashPasswordContext(ctx, "x"); !errors.Is(err, ErrBusy) {
		t.Errorf("hash without a free slot: %v", err)
	}

	// A login given up while waiting is not a failed attempt. The context ends
	// once the login waits for its slot, not on a timer: on a loaded machine a
	// timer can end during the lookup of the account, which fails otherwise.
	svc, _, _ := newTestService(t, authConfig(ModeLocal))
	for i := 0; i < 8; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		ids, res := make(chan string, 1), make(chan error, 1)
		go func() {
			ids <- goroutineID()
			_, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "admin", "x")
			res <- err
		}()
		id := <-ids
		for deadline := time.Now().Add(30 * time.Second); !waitsForASlot(id); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("login %d never waits for a slot", i)
			}
		}
		cancel()
		if err := <-res; !errors.Is(err, ErrBusy) {
			t.Fatalf("login %d without a free slot: %v", i, err)
		}
	}
	free()
	if ok, err := VerifyPasswordContext(context.Background(), h, "correct horse battery"); !ok || err != nil {
		t.Errorf("verify once the slots are free: %v %v", ok, err)
	}
}

// The lock of an account is keyed with the client address; a much higher
// limit per account, whatever the address, stays as a backstop.
func TestUserLimitPerClientAndGlobal(t *testing.T) {
	svc, _, _ := newTestService(t, authConfig(ModeLocal))
	for i := 0; i < 5; i++ {
		if _, err := svc.reserve(loginFrom("10.6.6.6"), "Alice"); err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, err := svc.reserve(loginFrom("10.6.6.6"), "alice"); !errors.Is(err, ErrThrottled) {
		t.Fatalf("6th attempt from the same address: %v", err)
	}
	at, err := svc.reserve(loginFrom("10.0.0.1"), "alice")
	if err != nil {
		t.Fatalf("another address is locked out: %v", err)
	}
	at.release()
	for i := 5; i < 50; i++ {
		if _, err := svc.reserve(loginFrom(fmt.Sprintf("10.1.0.%d", i)), "alice"); err != nil {
			t.Fatalf("attempt %d from a new address: %v", i, err)
		}
	}
	if _, err := svc.reserve(loginFrom("10.2.0.1"), "alice"); !errors.Is(err, ErrThrottled) {
		t.Errorf("51st attempt on the account: %v", err)
	}
	if _, err := svc.reserve(loginFrom("10.2.0.1"), "bob"); err != nil {
		t.Errorf("another account: %v", err)
	}
}

// A successful login only clears the keys of its account: the holder of
// one account cannot reset, by logging in, the count of the failures of
// its address on the other accounts.
func TestSuccessKeepsAddressFailures(t *testing.T) {
	svc, _, _ := newTestService(t, authConfig(ModeLocal))
	for i := 0; i < 5; i++ {
		if _, err := svc.reserve(loginFrom("10.6.6.6"), fmt.Sprintf("victim%d", i)); err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
		if i == 4 {
			break
		}
		at, err := svc.reserve(loginFrom("10.6.6.6"), "eve")
		if err != nil {
			t.Fatalf("login %d of the account holder: %v", i, err)
		}
		at.success()
	}
	if _, err := svc.reserve(loginFrom("10.6.6.6"), "victim9"); !errors.Is(err, ErrThrottled) {
		t.Errorf("6th failure from the address after successful logins: %v", err)
	}
	// The successes themselves are not counted against the address.
	svc2, _, _ := newTestService(t, authConfig(ModeLocal))
	for i := 0; i < 20; i++ {
		at, err := svc2.reserve(loginFrom("10.7.7.7"), fmt.Sprintf("user%d", i))
		if err != nil {
			t.Fatalf("successful login %d from one address: %v", i, err)
		}
		at.success()
	}
}

// The names that the lookup of local accounts takes for the same account
// (strings.EqualFold) share their limiter keys: "ſam" is "sam".
func TestLimiterKeysFoldLikeAccounts(t *testing.T) {
	svc, _, _ := newTestService(t, authConfig(ModeLocal))
	if !strings.EqualFold("ſam", "sam") {
		t.Fatal("EqualFold no longer matches ſam and sam")
	}
	for i := 0; i < 50; i++ {
		if _, err := svc.reserve(loginFrom(fmt.Sprintf("10.1.0.%d", i)), "sam"); err != nil {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	for _, n := range []string{"SAM", "ſam", "ſAM"} {
		if _, err := svc.reserve(loginFrom("10.2.0.1"), n); !errors.Is(err, ErrThrottled) {
			t.Errorf("%q escapes the limit of sam: %v", n, err)
		}
	}
	if foldName("µ") != foldName("μ") || foldName("ς") != foldName("Σ") {
		t.Errorf("fold orbits: µ %q μ %q, ς %q Σ %q", foldName("µ"), foldName("μ"), foldName("ς"), foldName("Σ"))
	}
}

// The login name of a failed attempt is cut in the audit trail: it may be
// huge, or a password typed in the wrong field.
func TestAuditedLoginNameIsCut(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	if _, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), strings.Repeat("x", 5000), "wrong-password!"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("login: %v", err)
	}
	log, _ := st.Audits(ctx, 10, 0)
	if len(log) != 1 || log[0].Action != "login.failure" || len(log[0].Actor) != maxNameLen || log[0].Target != "10.0.0.1" {
		t.Errorf("audit: %+v", log)
	}
}

func TestSecureCookie(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleReader, "a-long-enough-pw")
	login := func(s *Service, origin string, tls bool) *http.Cookie {
		t.Helper()
		rec := httptest.NewRecorder()
		r := loginFrom("10.0.0.1")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if tls {
			r = httptest.NewRequest("POST", "https://example.com/api/v1/login", nil)
		}
		if _, err := s.Login(ctx, rec, r, "alice", "a-long-enough-pw"); err != nil {
			t.Fatal(err)
		}
		return rec.Result().Cookies()[0]
	}
	if login(svc, "", false).Secure {
		t.Error("plain HTTP: the browser would drop a Secure cookie")
	}
	if !login(svc, "https://example.com", false).Secure {
		t.Error("HTTPS origin behind a proxy: cookie without Secure")
	}
	if !login(svc, "", true).Secure {
		t.Error("TLS request: cookie without Secure")
	}
	tls := New(authConfig(ModeLocal), st, clock.NewManual(t0), discardLog(), true)
	if !login(tls, "", false).Secure {
		t.Error("TLS listener: cookie without Secure")
	}
}

// The journal keeps a year: an older entry goes, a younger one stays.
func TestJanitorPurgesTheAudit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	if err := st.Audit(ctx, "alice", "topic.create", "old", nil); err != nil {
		t.Fatal(err)
	}
	clk.Advance(200 * 24 * time.Hour)
	if err := st.Audit(ctx, "alice", "topic.create", "young", nil); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { svc.Janitor(ctx); close(done) }()
	clk.BlockUntil(1)
	clk.Advance(170 * 24 * time.Hour)
	clk.BlockUntil(1) // the second wait: the first purge is done
	left, err := st.Audits(ctx, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].Target != "young" {
		t.Errorf("left: %+v", left)
	}
	cancel()
	<-done
}

func TestJanitorPurgesSessions(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleReader, "a-long-enough-pw")
	rec := httptest.NewRecorder()
	if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	h := SessionHash(withSession(rec, "GET", "/"))
	done := make(chan struct{})
	go func() { svc.Janitor(ctx); close(done) }()
	clk.BlockUntil(1)
	clk.Advance(13 * time.Hour)
	clk.BlockUntil(1) // the second wait: the first purge is done
	if _, err := st.SessionByHash(ctx, h); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("idle session not purged: %v", err)
	}
	cancel()
	<-done
}

// Expired personal tokens go; the others stay.
func TestJanitorPurgesTokens(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	_, old, err := svc.CreateToken(ctx, "alice", "old")
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(60 * 24 * time.Hour)
	_, young, err := svc.CreateToken(ctx, "alice", "young")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { svc.Janitor(ctx); close(done) }()
	clk.BlockUntil(1)
	clk.Advance(31 * 24 * time.Hour)
	clk.BlockUntil(1) // the second wait: the first purge is done
	if _, err := st.TokenByHash(ctx, old.Hash); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("expired token not purged: %v", err)
	}
	if _, err := st.TokenByHash(ctx, young.Hash); err != nil {
		t.Errorf("valid token purged: %v", err)
	}
	cancel()
	<-done
}

// A local account with no role at all, global or on a cluster, is refused at
// the login, like a directory person in no group (T9.18): a session would open
// on a screen with nothing in it.
func TestLocalLoginRefusesAccountWithoutRole(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "idle", RoleNone, "a-long-enough-pw")
	addLocal(t, st, "scoped", RoleNone, "a-long-enough-pw")
	if err := st.UpdateUserRoles(ctx, "scoped", RoleName(RoleNone), map[string]string{"a": "reader"}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if u, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "idle", "a-long-enough-pw"); !errors.Is(err, ErrInvalid) {
		t.Errorf("no role: %+v %v", u, err)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Error("a cookie was set for an account without role")
	}
	if u, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "scoped", "a-long-enough-pw"); err != nil || u.Clusters["a"] != RoleReader {
		t.Errorf("role on a cluster only: %+v %v", u, err)
	}
}

// The right password of an account with no role is refused but is no failure: the person who insists is not
// throttled, nor the others behind the same address (T9.18).
func TestAGoodPasswordOnAnAccountWithoutRoleIsNotCountedAsAFailure(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "idle", RoleNone, "a-long-enough-pw")
	addLocal(t, st, "worker", RoleReader, "another-long-pw")
	for i := range 12 { // the limiter lets 5 failures through
		if _, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "idle", "a-long-enough-pw"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("attempt %d: %v, want the refusal, not the limit", i+1, err)
		}
	}
	if _, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "worker", "another-long-pw"); err != nil {
		t.Errorf("an account with a role behind the same address: %v", err)
	}
	// A wrong password is still counted.
	for range 5 {
		svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.2"), "idle", "wrong-wrong-wrong")
	}
	if _, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.2"), "idle", "wrong-wrong-wrong"); !errors.Is(err, ErrThrottled) {
		t.Errorf("sixth wrong password: %v, want the limit", err)
	}
}

// A login keeps the address it came from, for the journal of audit.
func TestLoginKeepsTheAddress(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleOperator, "a-long-enough-pw")
	if _, err := svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	log, _ := st.Audits(ctx, 1, 0)
	if len(log) != 1 || log[0].Action != "login" || string(log[0].Details) != `{"ip":"10.0.0.1"}` {
		t.Errorf("%+v", log)
	}
}

// A good password without a role gives its attempt back: the block that it would have set on the address is not kept,
// and a real block is not lifted by it.
func TestReleaseGivesBackTheBlockOfBefore(t *testing.T) {
	svc, _, clk := newTestService(t, authConfig(ModeLocal))
	for i := 0; i < 5; i++ {
		if _, err := svc.reserve(loginFrom("10.8.8.8"), fmt.Sprintf("other%d", i)); err != nil {
			t.Fatalf("failure %d: %v", i, err)
		}
	}
	if _, err := svc.reserve(loginFrom("10.8.8.8"), "bob"); !errors.Is(err, ErrThrottled) {
		t.Fatalf("6th attempt in the block: %v", err)
	}
	clk.Advance(3 * time.Second)
	at, err := svc.reserve(loginFrom("10.8.8.8"), "eve") // good password, no role
	if err != nil {
		t.Fatal(err)
	}
	// While it runs, a parallel attempt waits on the block that it sets.
	if _, err := svc.reserve(loginFrom("10.8.8.8"), "alice"); !errors.Is(err, ErrThrottled) {
		t.Fatalf("parallel attempt: %v", err)
	}
	at.release()
	if _, err := svc.reserve(loginFrom("10.8.8.8"), "alice"); err != nil {
		t.Errorf("alice after the release: %v", err)
	}
}
