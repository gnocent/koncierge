package selfwatch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

func readTarget(id string, read func(context.Context) (AuthorizedReading, error), ready func() bool) func() []RightsTarget {
	return func() []RightsTarget { return []RightsTarget{{ID: id, Actions: true, Read: read, Ready: ready}} }
}

// The first reading waits for the first topology (no group is known before), and one made without is made again when the topology comes.
func TestTheFirstReadingWaitsForTheTopology(t *testing.T) {
	w, _ := newFeed("a")
	topology := false
	asked := 0
	w.SetRights(readTarget("a", func(context.Context) (AuthorizedReading, error) {
		asked++
		return AuthorizedReading{ClusterKnown: true, Cluster: []string{"Describe"}, NoTopology: !topology}, nil
	}, func() bool { return topology }))
	w.Sample()
	if w.rightsDue("a") {
		t.Fatal("no topology yet: the first reading waits")
	}
	// A "recheck now" before the topology reads anyway: it is marked, and due again as soon as the topology is there.
	if err := w.RefreshRights(context.Background(), "a"); err != nil || asked != 1 {
		t.Fatalf("%v %d", err, asked)
	}
	if w.rightsDue("a") {
		t.Error("read without a topology and still none: nothing to redo")
	}
	topology = true
	if !w.rightsDue("a") {
		t.Fatal("the topology came: the reading made without it is made again")
	}
	w.readRights(context.Background(), w.rightsTargets()["a"])
	if asked != 2 || w.rightsDue("a") {
		t.Errorf("asked %d, due %v", asked, w.rightsDue("a"))
	}
}

// A reading that lacks a part does not replace a complete one for an hour without saying so: the old one stays, the error is shown, and the
// next try comes in five minutes.
func TestAPartialReadingDoesNotReplaceACompleteOne(t *testing.T) {
	w, f := newFeed("a")
	next := AuthorizedReading{ClusterKnown: true, Cluster: []string{"Describe", "Alter"}, TopicsKnown: true, Topics: map[string][]string{"x": {"Describe"}}}
	w.SetRights(readTarget("a", func(context.Context) (AuthorizedReading, error) { return next, nil }, nil))
	w.Sample()
	ctx := context.Background()
	w.readRights(ctx, w.rightsTargets()["a"])
	complete := w.RightsFor(nil)[0]
	if complete.Err != "" || complete.Topics != 1 {
		t.Fatalf("%+v", complete)
	}
	f.clk.Advance(10 * time.Minute)
	// This time DescribeCluster timed out: the cluster is not known and the reading says so.
	next = AuthorizedReading{TopicsKnown: true, Topics: map[string][]string{"x": {"Describe"}, "y": {"Describe"}}, Err: "DescribeCluster: i/o timeout"}
	w.readRights(ctx, w.rightsTargets()["a"])
	got := w.RightsFor(nil)[0]
	if got.Err == "" || got.ErrKind != "partial" || got.Topics != 1 || got.ReadAt != complete.ReadAt {
		t.Errorf("the complete reading stays, with the error: %+v", got)
	}
	if fn(t, got, "leaders").Needs[0].State != NeedGranted {
		t.Errorf("what the complete reading said still holds: %+v", fn(t, got, "leaders"))
	}
	if w.rightsDue("a") {
		t.Error("tried a moment ago")
	}
	f.clk.Advance(6 * time.Minute)
	if !w.rightsDue("a") {
		t.Error("a partial reading is tried again in five minutes, not an hour")
	}
	// The next reading is whole again: the error goes.
	next = AuthorizedReading{ClusterKnown: true, Cluster: []string{"Describe"}}
	w.readRights(ctx, w.rightsTargets()["a"])
	if g := w.RightsFor(nil)[0]; g.Err != "" || g.ErrKind != "" {
		t.Errorf("%+v", g)
	}
	// Without any complete reading before, the partial one is what there is, said as such.
	w2, _ := newFeed("a")
	next = AuthorizedReading{TopicsKnown: true, Topics: map[string][]string{"x": {"Describe"}}, Err: "DescribeCluster: i/o timeout"}
	w2.SetRights(readTarget("a", func(context.Context) (AuthorizedReading, error) { return next, nil }, nil))
	w2.Sample()
	w2.readRights(ctx, w2.rightsTargets()["a"])
	if g := w2.RightsFor(nil)[0]; g.Err == "" || g.Topics != 1 || w2.rightsDue("a") {
		t.Errorf("%+v", g)
	}
}

// A reading that the caller abandons (the tab was closed) leaves no error and does not use up the minute of "recheck now".
func TestAnAbandonedReadingLeavesNoError(t *testing.T) {
	w, _ := newFeed("a")
	w.SetRights(readTarget("a", func(ctx context.Context) (AuthorizedReading, error) {
		<-ctx.Done()
		return AuthorizedReading{}, ctx.Err()
	}, nil))
	w.Sample()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if err := w.RefreshRights(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	c := w.RightsFor(nil)[0]
	if c.Err != "" || c.ErrKind != "" || c.ReadAt != 0 || c.NextAt != 0 {
		t.Errorf("nothing was read and nothing failed: %+v", c)
	}
	if c.RefreshAt != 0 {
		t.Errorf("the minute is not used up: %+v", c)
	}
	if !w.rightsDue("a") {
		t.Error("still to read")
	}
}

// A reading that times out is said as such, to be worded on the page.
func TestATimeoutIsKnownAsOne(t *testing.T) {
	w, _ := newFeed("a")
	w.SetRights(readTarget("a", func(context.Context) (AuthorizedReading, error) { return AuthorizedReading{}, context.DeadlineExceeded }, nil))
	w.Sample()
	w.readRights(context.Background(), w.rightsTargets()["a"])
	if c := w.RightsFor(nil)[0]; c.ErrKind != "timeout" || c.Err == "" {
		t.Errorf("%+v", c)
	}
}

// The time of the next try after a failure is the one of the attempt plus five minutes, in the future and the same at each refresh.
func TestTheNextTryAfterAFailureDoesNotSlide(t *testing.T) {
	w, f := newFeed("a")
	w.SetRights(readTarget("a", func(context.Context) (AuthorizedReading, error) {
		return AuthorizedReading{}, errors.New("broker down")
	}, nil))
	w.Sample()
	w.readRights(context.Background(), w.rightsTargets()["a"])
	first := w.RightsFor(nil)[0].NextAt
	now := f.clk.Now().UnixMilli()
	if first != now+RightsRetry.Milliseconds() {
		t.Fatalf("next %d, attempt %d", first, now)
	}
	f.clk.Advance(90 * time.Second)
	if again := w.RightsFor(nil)[0].NextAt; again != first {
		t.Errorf("slid from %d to %d", first, again)
	}
}

// "Recheck now" says why it waits: a minute not yet passed, or a reading that is running.
func TestTheRecheckSaysWhyItWaits(t *testing.T) {
	s, w, _ := healthServer(t)
	release := make(chan struct{})
	started := make(chan struct{})
	w.SetRights(readTarget("a", func(context.Context) (AuthorizedReading, error) {
		close(started)
		<-release
		return AuthorizedReading{ClusterKnown: true, Cluster: []string{"Describe"}}, nil
	}, nil))
	post := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		w.refreshHandler(s)(rec, httptest.NewRequest("POST", RightsRefreshRoute, strings.NewReader(`{"cluster":"a"}`)))
		return rec
	}
	done := make(chan *httptest.ResponseRecorder)
	go func() { done <- post() }()
	<-started
	busy := post()
	if busy.Code != http.StatusTooManyRequests || !strings.Contains(busy.Body.String(), `"busy"`) {
		t.Errorf("a reading is running: %d %s", busy.Code, busy.Body)
	}
	close(release)
	if rec := <-done; rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	soon := post()
	if soon.Code != http.StatusTooManyRequests || !strings.Contains(soon.Body.String(), `"throttled"`) {
		t.Errorf("a minute not yet passed: %d %s", soon.Code, soon.Body)
	}
}

// A super administrator sees every cluster, as the bundle and "recheck now" do; a call of the tools (which never carries the flag) stays limited.
func TestASuperAdministratorSeesEveryClusterOfTheRights(t *testing.T) {
	s, w, _ := healthServer(t)
	w.SetRights(func() []RightsTarget { return nil })
	super := auth.User{Name: "s", Super: true}
	nobody := auth.User{Name: "n"}
	if got := w.RightsFor(rightsVisibleTo(super)); len(got) != 2 {
		t.Errorf("a super administrator without a role sees %d clusters", len(got))
	}
	if got := w.RightsFor(rightsVisibleTo(nobody)); len(got) != 0 {
		t.Errorf("a person without a role sees %d clusters", len(got))
	}
	code, body, err := s.Call(context.Background(), super, "GET", RightsRoute, nil)
	if err != nil || code != http.StatusOK || strings.Contains(string(body), `"id":"a"`) {
		t.Errorf("a tool call is limited to the roles whatever the flag: %d %v %s", code, err, body)
	}
}
