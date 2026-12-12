package clusters

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"koncierge/internal/security"
	"koncierge/internal/source"
)

// blocking is a source whose live readings never answer (a broker that says nothing): each waits for the end of its context.
type blocking struct{ source.Source }

func (blocking) ACLs(ctx context.Context) ([]security.ACL, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (blocking) SCRAMUsers(ctx context.Context) ([]security.SCRAMUser, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (blocking) Quotas(ctx context.Context) ([]security.Quota, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (blocking) TopicConfig(ctx context.Context, topic string) ([]source.ConfigEntry, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (blocking) BrokerConfig(ctx context.Context, id int32) ([]source.ConfigEntry, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func shortBudget(t *testing.T, d time.Duration) {
	t.Helper()
	was := readBudget
	readBudget = d
	t.Cleanup(func() { readBudget = was })
}

// A page that reads the security or the configuration while it is drawn answers within its budget even when the brokers say nothing: the
// block fails on its own, with its reason, and no older reading is served. The three readings of /security share one budget, and the wait
// behind a reading in progress counts in it.
func TestRoutesThatReadLiveAreBoundedByTheirBudget(t *testing.T) {
	shortBudget(t, 300*time.Millisecond)
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	r.c.src = blocking{r.c.src}
	get := func(path string) (int, string, time.Duration) {
		start := time.Now()
		resp, err := http.Get(r.http.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), time.Since(start)
	}
	base := "/api/v1/clusters/demo"
	for _, path := range []string{"/security", "/security/acls", "/security/access?principal=User:x", "/security/users", "/security/quotas", "/teams"} {
		code, body, took := get(base + path)
		if took > 3*time.Second {
			t.Errorf("%s took %s, the budget is 300 ms", path, took)
		}
		// The teams say the state of their principals ("error"), the others the reason as well.
		if code != http.StatusOK || !(strings.Contains(body, "did not answer within") || (path == "/teams" && strings.Contains(body, `"principals":"error"`))) {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	// The configuration of a broker and of a topic (v30, lot C2): the page does not fail, it shows what the collection knows, dated
	// (stale_at) and with its reason; it was a 502 before.
	topic := r.c.coll.Latest().Topology.Topics[0].Name
	for _, path := range []string{"/brokers/1/config", "/topics/" + topic + "/config"} {
		code, body, took := get(base + path)
		var a struct {
			StaleAt int64  `json:"stale_at"`
			Reason  string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(body), &a); err != nil || took > 3*time.Second || code != http.StatusOK || a.Reason != "unreachable" || a.StaleAt == 0 {
			t.Errorf("%s: %d in %s: %s", path, code, took, body)
		}
	}
}

// A second call that waits behind a reading in progress does not wait for it: it gives up with the budget of its own route.
func TestTheWaitBehindAReadingCountsInTheBudget(t *testing.T) {
	var o readOnce[int]
	started, release := make(chan struct{}), make(chan struct{})
	slow := func(ctx context.Context) (int, error) {
		close(started)
		select {
		case <-release:
			return 0, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	long, stop := context.WithCancel(context.Background())
	waiter := make(chan struct{})
	go func() { defer close(waiter); o.get(long, time.Now, slow) }()
	// The caller that waits and the reading it started both end before the test does: they read the budget, which the next test sets.
	defer func() {
		o.mu.Lock()
		f := o.flight
		o.mu.Unlock()
		stop()
		<-waiter
		close(release)
		if f != nil {
			<-f.done
		}
	}()
	<-started
	short, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	begin := time.Now()
	got := o.get(short, time.Now, func(context.Context) (int, error) { return 1, nil })
	if time.Since(begin) > time.Second || got.err == nil || !strings.Contains(got.err.Error(), "did not answer within") {
		t.Errorf("waited %s: %+v", time.Since(begin), got)
	}
	if o.peek() != nil {
		t.Error("a failed reading is kept")
	}
}
