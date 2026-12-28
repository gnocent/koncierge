package clusters

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/registry"
)

// stubRegistry answers like a registry of n subjects of one version each; down makes it answer 503.
type stubRegistry struct {
	mu      sync.Mutex
	n       int
	down    bool
	asked   map[string]int // by path
	softAll map[string]bool
	// contexts is what /contexts answers (JSON); empty: the route is not there, as on Karapace.
	contexts string
	// contextsFail makes /contexts answer 500.
	contextsFail bool
}

func (s *stubRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.asked[r.URL.Path]++
	down, n, contexts, contextsFail := s.down, s.n, s.contexts, s.contextsFail
	s.mu.Unlock()
	if down {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	path := r.URL.Path
	switch {
	case path == "/subjects":
		names := make([]string, 0, n)
		for i := 0; i < n; i++ {
			names = append(names, fmt.Sprintf("s%04d-value", i))
		}
		fmt.Fprint(w, `["`+strings.Join(names, `","`)+`"]`)
	case path == "/contexts" && contextsFail:
		w.WriteHeader(http.StatusInternalServerError)
	case path == "/contexts" && contexts != "":
		fmt.Fprint(w, contexts)
	case path == "/config":
		fmt.Fprint(w, `{"compatibilityLevel":"BACKWARD"}`)
	case path == "/mode":
		fmt.Fprint(w, `{"mode":"READWRITE"}`)
	case strings.HasSuffix(path, "/versions"):
		fmt.Fprint(w, `[1]`)
	case strings.Contains(path, "/versions/"):
		fmt.Fprint(w, `{"subject":"x","version":1,"id":7,"schema":"\"string\""}`)
	case strings.HasPrefix(path, "/config/"):
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"error_code":40408,"message":"no config"}`)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *stubRegistry) count(prefix string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for p, c := range s.asked {
		if strings.HasPrefix(p, prefix) {
			n += c
		}
	}
	return n
}

func stateRig(t *testing.T, n int) (*rig, *stubRegistry) {
	t.Helper()
	stub := &stubRegistry{n: n, asked: map[string]int{}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	r := newRig(t)
	r.run(2)
	cfg := config.SchemaRegistry{URLs: []string{srv.URL}}
	r.c.Cfg.SchemaRegistry = &cfg
	var err error
	if r.c.schemas, err = registry.New(cfg, nil); err != nil {
		t.Fatal(err)
	}
	return r, stub
}

func detailed(c *Cluster) int {
	c.schemaSt.mu.Lock()
	defer c.schemaSt.mu.Unlock()
	n := 0
	for _, st := range c.schemaSt.subject {
		if st.ReadMs > 0 {
			n++
		}
	}
	return n
}

// A thousand subjects are read in ten passes of a hundred; each pass lists them and says how far it got.
func TestSchemaStateReadsAThousandSubjectsInTenPasses(t *testing.T) {
	r, _ := stateRig(t, 1000)
	for i := 1; i <= 10; i++ {
		r.c.schemaPass(r.ctx)
		r.clk.Advance(time.Minute)
		if got := detailed(r.c); got != 100*i {
			t.Fatalf("pass %d: %d subjects detailed, want %d", i, got, 100*i)
		}
	}
	st := &r.c.schemaSt
	if len(st.listed) != 1000 || st.globalLevel != "BACKWARD" || st.mode != "READWRITE" || st.err != nil || st.failingSince != 0 {
		t.Errorf("state: %d listed, %q %q, %v", len(st.listed), st.globalLevel, st.mode, st.err)
	}
	// the eleventh pass goes round again, to the subject read longest ago
	first := st.subject["s0000-value"].ReadMs
	r.c.schemaPass(r.ctx)
	if st.subject["s0000-value"].ReadMs <= first {
		t.Error("the rotation did not come back to the first subject")
	}
}

// What a pass read is kept: after a restart the list and its details come from the base, a subject that was never
// detailed comes back as such, and a new one is read first.
func TestSchemaStateSurvivesARestart(t *testing.T) {
	r, stub := stateRig(t, 150)
	r.c.schemaPass(r.ctx) // 100 detailed, 50 listed only
	r.clk.Advance(time.Minute)
	r.c.schemaSt = schemaState{}
	r.c.loadSchemaStates(r.ctx)
	st := &r.c.schemaSt
	if len(st.subject) != 150 || detailed(r.c) != 100 {
		t.Fatalf("after the restart: %d subjects, %d detailed", len(st.subject), detailed(r.c))
	}
	d := st.subject["s0000-value"].Detail
	if len(d.Versions) != 1 || d.Latest.ID != 7 || d.Latest.Version != 1 {
		t.Errorf("detail: %+v", d)
	}
	if st.globalLevel != "BACKWARD" {
		t.Errorf("global level %q", st.globalLevel)
	}
	// a subject that appears is read at once, before the ones read longest ago
	stub.mu.Lock()
	stub.n = 151
	stub.mu.Unlock()
	r.c.schemaPass(r.ctx)
	if st.subject["s0150-value"] == nil || st.subject["s0150-value"].ReadMs == 0 {
		t.Error("the new subject was not read at once")
	}
	if got := detailed(r.c); got != 150+1 {
		t.Errorf("%d detailed", got)
	}
}

// A registry that stops answering leaves what was read, with the date it began to fail; it clears when it answers.
func TestSchemaStateKeepsWhatItReadWhenTheRegistryStops(t *testing.T) {
	r, stub := stateRig(t, 3)
	r.c.schemaPass(r.ctx)
	read := r.c.schemaSt.readMs
	r.clk.Advance(time.Minute)
	stub.mu.Lock()
	stub.down = true
	stub.mu.Unlock()
	r.c.schemaPass(r.ctx)
	st := &r.c.schemaSt
	if st.err == nil || st.failingSince != r.clk.Now().UnixMilli() || st.readMs != read || len(st.listed) != 3 || detailed(r.c) != 3 {
		t.Fatalf("down: err %v since %d read %d (was %d), %d listed", st.err, st.failingSince, st.readMs, read, len(st.listed))
	}
	since := st.failingSince
	r.clk.Advance(time.Minute)
	r.c.schemaPass(r.ctx)
	if st.failingSince != since {
		t.Errorf("failing since moved: %d", st.failingSince)
	}
	stub.mu.Lock()
	stub.down = false
	stub.mu.Unlock()
	r.c.schemaPass(r.ctx)
	if st.err != nil || st.failingSince != 0 || st.readMs != r.clk.Now().UnixMilli() {
		t.Errorf("up again: %v %d %d", st.err, st.failingSince, st.readMs)
	}
}

// A subject that left the registry leaves the state; a subject flagged is read first.
func TestSchemaStateDropsWhatLeftAndReadsWhatIsFlagged(t *testing.T) {
	r, stub := stateRig(t, 5)
	r.c.schemaPass(r.ctx)
	r.clk.Advance(time.Minute)
	stub.mu.Lock()
	stub.n = 4
	stub.mu.Unlock()
	schemaDetailBudget = 1
	t.Cleanup(func() { schemaDetailBudget = 100 })
	r.c.schemaSt.markDirty("s0002-value")
	r.c.schemaPass(r.ctx)
	st := &r.c.schemaSt
	if st.subject["s0004-value"] != nil {
		t.Error("the subject that left is still there")
	}
	if st.subject["s0002-value"].ReadMs != r.clk.Now().UnixMilli() {
		t.Error("the flagged subject was not read first")
	}
}

// The probe still asks /subjects alone; the pass is what asks for more.
func TestSchemaPassWithoutARegistryDoesNothing(t *testing.T) {
	r := newRig(t)
	r.c.schemaPass(r.ctx)
	if r.c.schemaSt.tried {
		t.Error("a pass was made without a registry")
	}
}

// The contexts of the registry are read with the pass and kept in its state; a registry without the route (404) has none; a failure of the route other than a 404 keeps the last list.
func TestSchemaStateKeepsTheContextsOfTheRegistry(t *testing.T) {
	r, stub := stateRig(t, 2)
	r.c.schemaPass(r.ctx)
	if got := r.c.schemaSnapshot().Contexts; len(got) != 0 {
		t.Fatalf("no route: %v", got)
	}
	stub.mu.Lock()
	stub.contexts = `[".",".paris"]`
	stub.mu.Unlock()
	r.clk.Advance(time.Minute)
	r.c.schemaPass(r.ctx)
	if got := r.c.schemaSnapshot().Contexts; strings.Join(got, ",") != ".,.paris" {
		t.Fatalf("contexts: %v", got)
	}
	// The registry answers the other routes and no longer this one: 404 is none, the list empties.
	stub.mu.Lock()
	stub.contexts = ""
	stub.mu.Unlock()
	r.clk.Advance(time.Minute)
	r.c.schemaPass(r.ctx)
	if got := r.c.schemaSnapshot().Contexts; len(got) != 0 {
		t.Errorf("route gone (404 is none): %v", got)
	}
}

// A failure of the route other than a 404 keeps the last list of the contexts.
func TestSchemaStateKeepsTheLastContextsOnAFailure(t *testing.T) {
	r, stub := stateRig(t, 2)
	stub.mu.Lock()
	stub.contexts = `[".",".paris"]`
	stub.mu.Unlock()
	r.c.schemaPass(r.ctx)
	if got := r.c.schemaSnapshot().Contexts; strings.Join(got, ",") != ".,.paris" {
		t.Fatalf("contexts: %v", got)
	}
	stub.mu.Lock()
	stub.contextsFail = true
	stub.mu.Unlock()
	r.clk.Advance(time.Minute)
	r.c.schemaPass(r.ctx)
	if got := r.c.schemaSnapshot().Contexts; strings.Join(got, ",") != ".,.paris" {
		t.Errorf("a 500 on the route emptied the list: %v", got)
	}
}

// sim_contexts gives the simulated registry its two contexts; without it the registry has none besides the default one.
func TestSimulatedRegistryHasContextsOnlyWithSimContexts(t *testing.T) {
	for _, tc := range []struct{ flag, want string }{{"true", ".,.paris,.reprise-2025"}, {"false", "."}} {
		r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    schema_registry: {sim: true, sim_contexts: "+tc.flag+"}\n")
		r.c.schemaPass(r.ctx)
		if got := strings.Join(r.c.schemaSnapshot().Contexts, ","); got != tc.want {
			t.Errorf("sim_contexts %s: contexts %q, want %q", tc.flag, got, tc.want)
		}
	}
}

// A registry that fails says how many times in a row, when it is tried again and where; one that answers says none of it.
func TestAFailingRegistryCountsItsTries(t *testing.T) {
	r, stub := stateRig(t, 2)
	r.c.schemaPass(r.ctx)
	if got := r.c.schemaSnapshot().collected(0); got.FailedTries != 0 || got.NextTryAt != 0 || got.Addresses != nil {
		t.Fatalf("answering: %+v", got)
	}
	bare := r.c.Cfg.SchemaRegistry.URLs[0]
	r.c.Cfg.SchemaRegistry.URLs = []string{strings.Replace(bare, "://", "://alice:secret@", 1)}
	stub.mu.Lock()
	stub.down = true
	stub.mu.Unlock()
	for range 2 {
		r.clk.Advance(time.Minute)
		r.c.schemaPass(r.ctx)
	}
	got := r.c.schemaSnapshot().collected(0)
	if got.FailedTries != 2 || got.NextTryAt != r.clk.Now().Add(probeEvery).UnixMilli() || !slices.Equal(got.Addresses, []string{bare}) {
		t.Errorf("down: %+v", got)
	}
	stub.mu.Lock()
	stub.down = false
	stub.mu.Unlock()
	r.c.schemaPass(r.ctx)
	if got := r.c.schemaSnapshot().collected(0); got.FailedTries != 0 || got.Addresses != nil {
		t.Errorf("back: %+v", got)
	}
}
