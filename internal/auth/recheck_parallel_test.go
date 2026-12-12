package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
)

// concurrently runs n requests of the same account at once (a page that fires
// its calls together), by token and by session alternately, and gives the errors.
func (r *recheckRig) concurrently(s *Service, name string, n int) []error {
	errs := make([]error, n)
	// The requests are made first: a recorder is not read by two goroutines.
	reqs := make([]*http.Request, n)
	for i := range reqs {
		if i%2 == 0 {
			reqs[i] = httptest.NewRequest("POST", "/mcp", nil)
			reqs[i].Header.Set("Authorization", "Bearer "+r.tokens[name])
		} else {
			reqs[i] = withSession(r.sessions[name], http.MethodGet, "/")
		}
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if i%2 == 0 {
				_, errs[i] = s.ResolveToken(context.Background(), reqs[i])
			} else {
				_, errs[i] = s.Resolve(context.Background(), reqs[i])
			}
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

// After a restart (the service has no answer of the directory) a page that fires
// ten calls at once gets ten answers: the one request that asks the directory
// is not alone to be served, the others wait for its answer, and the directory
// is searched once.
func TestParallelRequestsAfterARestartWaitForTheDirectory(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.login("alice", "alice", ldaptest.AlicePassword)
	fresh := New(r.svc.cfg, r.st, r.clk, discardLog(), false)
	r.srv.SetDelay(400 * time.Millisecond)
	binds := len(r.srv.Binds())
	for i, err := range r.concurrently(fresh, "alice", 10) {
		if err != nil {
			t.Errorf("request %d after a restart, directory slow: %v", i, err)
		}
	}
	if got := len(r.srv.Binds()) - binds; got != 1 {
		t.Errorf("%d searches of the directory, want 1", got)
	}
	// The answer holds: the next ones are served at once, without a search.
	r.srv.SetDelay(0)
	if _, err := r.viaToken(fresh, "alice"); err != nil {
		t.Errorf("request after the answer: %v", err)
	}
	if got := len(r.srv.Binds()) - binds; got != 1 {
		t.Errorf("%d searches in all, want 1", got)
	}
}

// The waiting ones get what the directory said: a person that it no longer has
// is refused by all, not served with the role that was stored.
func TestParallelRequestsWaitingForTheDirectoryGetItsRefusal(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.login("alice", "alice", ldaptest.AlicePassword)
	fresh := New(r.svc.cfg, r.st, r.clk, discardLog(), false)
	r.srv.Remove("uid=alice," + ldaptest.PeopleBase)
	r.srv.SetDelay(300 * time.Millisecond)
	for i, err := range r.concurrently(fresh, "alice", 6) {
		if !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("request %d, person gone from the directory: %v", i, err)
		}
	}
}

// Past the grace, with the directory down, the parallel requests are all refused
// and the directory is tried once, not once per request.
func TestParallelRequestsPastTheGraceWithTheDirectoryDownTryOnce(t *testing.T) {
	r := newRecheckRig(t, nil)
	r.login("alice", "alice", ldaptest.AlicePassword)
	r.clk.Advance(2 * time.Hour)
	tries, _ := r.cutDirectory()
	for i, err := range r.concurrently(r.svc, "alice", 10) {
		if !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("request %d, directory down past the grace: %v", i, err)
		}
	}
	if got := tries.Load(); got != 1 {
		t.Errorf("%d tries of the directory, want 1", got)
	}
}
