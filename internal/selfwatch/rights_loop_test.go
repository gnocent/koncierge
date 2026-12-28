package selfwatch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

type fakeBrokers struct {
	asked, rechecked int
	err              error
	reading          AuthorizedReading
}

func (f *fakeBrokers) target(id string) RightsTarget {
	return RightsTarget{ID: id, Actions: true,
		Read: func(context.Context) (AuthorizedReading, error) {
			f.asked++
			return f.reading, f.err
		},
		Recheck: func() { f.rechecked++ }}
}

func rightsWatcher(t *testing.T) (*Watcher, *feed, *fakeBrokers) {
	t.Helper()
	w, f := newFeed("a", "b")
	fb := &fakeBrokers{reading: AuthorizedReading{ClusterKnown: true, Cluster: []string{"Describe"}}}
	w.SetRights(func() []RightsTarget {
		return []RightsTarget{fb.target("a"), {ID: "b"}} // b cannot be asked
	})
	w.Sample()
	return w, f, fb
}

// The brokers are asked once an hour, never at each cycle, and a reading that failed is tried again in five minutes.
func TestTheBrokersAreAskedOnceAnHour(t *testing.T) {
	w, f, fb := rightsWatcher(t)
	ctx := context.Background()
	if !w.rightsDue("a") {
		t.Fatal("never read: due")
	}
	for _, tg := range w.rightsTargets() {
		w.readRights(ctx, tg)
	}
	if fb.asked != 1 {
		t.Fatalf("asked %d times", fb.asked)
	}
	f.clk.Advance(59 * time.Minute)
	if w.rightsDue("a") {
		t.Error("read less than an hour ago: not due")
	}
	f.clk.Advance(2 * time.Minute)
	if !w.rightsDue("a") {
		t.Error("an hour later: due")
	}
	// A failed reading is tried again in five minutes, and what was read before stays.
	fb.err = errors.New("dial tcp 10.1.2.3:9092 refused")
	w.readRights(ctx, w.rightsTargets()["a"])
	rs := w.RightsFor(nil)
	if rs[0].Err == "" || rs[0].ReadAt == 0 {
		t.Errorf("the failure is said and the old reading kept: %+v", rs[0])
	}
	f.clk.Advance(4 * time.Minute)
	if w.rightsDue("a") {
		t.Error("tried 4 minutes ago: not yet")
	}
	f.clk.Advance(2 * time.Minute)
	if !w.rightsDue("a") {
		t.Error("tried 6 minutes ago: due")
	}
}

// A cluster that cannot be asked has its rights unknown, never missing, and says it cannot be asked.
func TestAClusterThatCannotBeAskedIsUnknown(t *testing.T) {
	w, _, _ := rightsWatcher(t)
	for _, c := range w.RightsFor(nil) {
		if c.ID == "b" && (c.Readable || c.Counts.Closed != 0 || c.Counts.Degraded != 0 || len(c.Missing) != 0) {
			t.Errorf("b: %+v", c)
		}
		if c.ID == "a" && !c.Readable {
			t.Errorf("a can be asked")
		}
	}
}

// "Recheck now" asks the brokers at once and tells the collection to ask again for what it stopped asking; once a minute at most.
func TestRecheckNowAsksAtOnceOnceAMinute(t *testing.T) {
	w, f, fb := rightsWatcher(t)
	ctx := context.Background()
	if err := w.RefreshRights(ctx, "a"); err != nil || fb.asked != 1 || fb.rechecked != 1 {
		t.Fatalf("%v asked %d rechecked %d", err, fb.asked, fb.rechecked)
	}
	if err := w.RefreshRights(ctx, "a"); !errors.Is(err, ErrTooSoon) || fb.asked != 1 {
		t.Errorf("a second one a moment later: %v", err)
	}
	f.clk.Advance(61 * time.Second)
	if err := w.RefreshRights(ctx, "a"); err != nil || fb.asked != 2 {
		t.Errorf("a minute later: %v", err)
	}
	if err := w.RefreshRights(ctx, "nope"); !errors.Is(err, ErrUnknownCluster) {
		t.Errorf("unknown: %v", err)
	}
	// A cluster that cannot be asked still has its collection told to ask again; it says it cannot be asked.
	if err := w.RefreshRights(ctx, "b"); !errors.Is(err, ErrCannotAsk) {
		t.Errorf("b: %v", err)
	}
}

// The route is read by whoever has a role, on the clusters of that role; "recheck now" is for the super administrators and is journaled.
func TestTheRightsRoutes(t *testing.T) {
	s, w, _ := healthServer(t)
	w.SetRights(func() []RightsTarget { return nil })
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", RightsRoute, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var r Rights
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil || len(r.Clusters) != 2 || r.EverySec != 3600 {
		t.Fatalf("%v %+v", err, r)
	}
	reader := auth.User{Name: "r", Clusters: map[string]auth.Role{"a": auth.RoleReader}}
	code, body, err := s.Call(context.Background(), reader, "GET", RightsRoute, nil)
	if err != nil || code != http.StatusOK || strings.Contains(string(body), `"b"`) || !strings.Contains(string(body), `"a"`) {
		t.Errorf("a reader of a: %d %v %s", code, err, body)
	}
	code, _, _ = s.Call(context.Background(), reader, "POST", RightsRefreshRoute, []byte(`{"cluster":"a"}`))
	if code != http.StatusNotFound { // a route for the super administrators is not found by anyone else
		t.Errorf("only a super administrator rechecks: %d", code)
	}
}

func TestTheRecheckRoute(t *testing.T) {
	s, w, _ := healthServer(t)
	fb := &fakeBrokers{reading: AuthorizedReading{ClusterKnown: true, Cluster: []string{"Describe"}}}
	w.SetRights(func() []RightsTarget { return []RightsTarget{fb.target("a")} })
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		w.refreshHandler(s)(rec, httptest.NewRequest("POST", RightsRefreshRoute, strings.NewReader(body)))
		return rec
	}
	rec := post(`{"cluster":"a"}`)
	var r Rights
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &r) != nil || len(r.Clusters) != 1 || r.Clusters[0].ReadAt == 0 || r.Clusters[0].RefreshAt == 0 || fb.rechecked != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if c := post(`{"cluster":"a"}`).Code; c != http.StatusTooManyRequests {
		t.Errorf("a second one at once: %d", c)
	}
	if c := post(`{"cluster":"nope"}`).Code; c != http.StatusNotFound {
		t.Errorf("unknown: %d", c)
	}
	if c := post(`{"cluster":"a","x":1}`).Code; c != http.StatusBadRequest {
		t.Errorf("unknown field: %d", c)
	}
}

// The line of a recheck bears its cluster as every other line does, so that the scope of a reader holds it back.
func TestTheRecheckIsWrittenOnItsCluster(t *testing.T) {
	_, w, f := healthServer(t)
	st, err := store.Open(context.Background(), t.TempDir(), f.clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := api.New(api.Options{Clock: f.clk, Store: st})
	fb := &fakeBrokers{reading: AuthorizedReading{ClusterKnown: true}}
	w.SetRights(func() []RightsTarget { return []RightsTarget{fb.target("a")} })
	w.refreshHandler(s)(httptest.NewRecorder(), httptest.NewRequest("POST", RightsRefreshRoute, strings.NewReader(`{"cluster":"a"}`)))
	got, err := st.Audits(context.Background(), 10, 0)
	if err != nil || len(got) != 1 || got[0].Target != "a/" {
		t.Errorf("%+v %v", got, err)
	}
}
