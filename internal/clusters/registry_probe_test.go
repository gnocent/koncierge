package clusters

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/registry"
)

// probeRig gives the cluster a registry at the address of a test server.
func probeRig(t *testing.T, h http.HandlerFunc) (*rig, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	r := newRig(t)
	r.run(2)
	cfg := config.SchemaRegistry{URLs: []string{srv.URL}}
	r.c.Cfg.SchemaRegistry = &cfg
	var err error
	if r.c.schemas, err = registry.New(cfg, nil); err != nil {
		t.Fatal(err)
	}
	return r, srv
}

func kindOf(items []diag.Issue) *diag.Issue {
	for i := range items {
		if items[i].Kind == diag.KindRegistryUnreachable {
			return &items[i]
		}
	}
	return nil
}

// A registry that answers 401 is joined and unusable (the reason is the code); one that answers is ok and says nothing;
// one that nobody answers at is unreachable, with no code. The problem ends when it answers again.
func TestRegistryProbe(t *testing.T) {
	code := http.StatusUnauthorized
	var asked []string
	r, srv := probeRig(t, func(w http.ResponseWriter, req *http.Request) {
		asked = append(asked, req.URL.Path)
		if code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		w.Write([]byte(`["payments-value"]`))
	})
	if st := r.c.registryState(); st == nil || st.State != RegistryUnread || len(r.c.registryIssue()) != 0 {
		t.Fatalf("before the probe: %+v", st)
	}
	r.c.probeRegistry(r.ctx)
	if st := r.c.registryState(); st == nil || st.State != RegistryUnusable || st.Status != 401 {
		t.Fatalf("401: %+v", st)
	}
	is := kindOf(r.c.registryIssue())
	if is == nil || is.Severity != diag.Warn || is.Subject != "401" || is.Detail == "" || is.Since != r.clk.Now().UnixMilli() {
		t.Fatalf("problem: %+v", is)
	}
	since := is.Since
	// it goes on failing: the date stands, and the problem is in the memo of the home screen, medium
	r.clk.Advance(time.Minute)
	r.c.probeRegistry(r.ctx)
	if got := kindOf(r.c.registryIssue()); got == nil || got.Since != since {
		t.Errorf("since: %+v", got)
	}
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	if m := r.c.fleetNow(); m.Summary.Registry == nil || m.Summary.Registry.State != RegistryUnusable || m.Counts.Warn == 0 {
		t.Errorf("memo: %+v %+v", m.Summary.Registry, m.Counts)
	}
	// it answers again
	code = http.StatusOK
	r.c.probeRegistry(r.ctx)
	if st := r.c.registryState(); st.State != RegistryOK || len(r.c.registryIssue()) != 0 {
		t.Errorf("answers: %+v", st)
	}
	// what Koncierge uses everywhere is what the probe asks: the subjects, not the configuration
	for _, path := range asked {
		if path != "/subjects" {
			t.Errorf("the probe asked %s", path)
		}
	}
	if len(asked) == 0 {
		t.Error("the probe asked nothing")
	}
	// nobody answers at that address
	srv.Close()
	r.c.probeRegistry(r.ctx)
	st := r.c.registryState()
	is = kindOf(r.c.registryIssue())
	if st.State != RegistryUnreachable || st.Status != 0 || is == nil || is.Subject != "" || is.Detail == "" {
		t.Errorf("closed: %+v %+v", st, is)
	}
}

// A registry that has no list of subjects is not usable, whatever else it answers: the code is the reason.
func TestRegistryProbeTakesA404OfTheSubjectsForAFailure(t *testing.T) {
	r, _ := probeRig(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	r.c.probeRegistry(r.ctx)
	if st := r.c.registryState(); st.State != RegistryUnusable || st.Status != 404 {
		t.Errorf("%+v", st)
	}
}

// A client that could not be built is said with its cause, at once: not "unread" for ever.
func TestRegistryThatIsNotStartedSaysWhy(t *testing.T) {
	r := newRig(t)
	r.c.Cfg.SchemaRegistry = &config.SchemaRegistry{URLs: []string{"https://registry.example"}}
	r.c.schemasErr = errors.New("read ca file /etc/ssl/missing.pem: no such file")
	st := r.c.registryState()
	if st == nil || st.State != RegistryNotStarted || !strings.Contains(st.Detail, "missing.pem") {
		t.Fatalf("state: %+v", st)
	}
	is := kindOf(r.c.registryIssue())
	if is == nil || is.Subject != diag.RegistryNotStarted || !strings.Contains(is.Detail, "missing.pem") {
		t.Errorf("problem: %+v", is)
	}
}

// A cluster without a registry has no state and no problem; the probe does nothing.
func TestRegistryProbeWithoutARegistry(t *testing.T) {
	r := newRig(t)
	r.c.probeRegistry(r.ctx)
	if r.c.registryState() != nil || len(r.c.registryIssue()) != 0 {
		t.Error("a registry that is not declared")
	}
}
