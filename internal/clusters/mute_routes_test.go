package clusters

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
	"koncierge/internal/source"
)

// quietSource is a cluster whose brokers say nothing to a live reading: each one waits for the end of its context. The collection has
// already read the cluster, so what the pages show is what it reported.
type quietSource struct{ source.Source }

func wait[T any](ctx context.Context) (T, error) {
	var zero T
	<-ctx.Done()
	return zero, ctx.Err()
}

func (quietSource) ACLs(ctx context.Context) ([]security.ACL, error) {
	return wait[[]security.ACL](ctx)
}
func (quietSource) SCRAMUsers(ctx context.Context) ([]security.SCRAMUser, error) {
	return wait[[]security.SCRAMUser](ctx)
}
func (quietSource) Quotas(ctx context.Context) ([]security.Quota, error) {
	return wait[[]security.Quota](ctx)
}
func (quietSource) TopicConfig(ctx context.Context, _ string) ([]source.ConfigEntry, error) {
	return wait[[]source.ConfigEntry](ctx)
}
func (quietSource) BrokerConfig(ctx context.Context, _ int32) ([]source.ConfigEntry, error) {
	return wait[[]source.ConfigEntry](ctx)
}
func (quietSource) Producers(ctx context.Context, _ []string) (map[string]map[int32]source.PartitionProducers, error) {
	return wait[map[string]map[int32]source.PartitionProducers](ctx)
}
func (quietSource) Topic(ctx context.Context, _ string) (*source.Topic, error) {
	return wait[*source.Topic](ctx)
}
func (quietSource) Features(ctx context.Context) (*kafkaclient.Features, error) {
	return wait[*kafkaclient.Features](ctx)
}
func (quietSource) OffsetAfter(ctx context.Context, _ string, _ int32, _ int64) (int64, error) {
	return wait[int64](ctx)
}
func (quietSource) ReplicasMoving(ctx context.Context) ([]source.PartitionRef, error) {
	return wait[[]source.PartitionRef](ctx)
}
func (quietSource) Scan(ctx context.Context, _ string, _ int32, _ int64, _ func(source.Record) bool) error {
	_, err := wait[int](ctx)
	return err
}
func (quietSource) Tail(ctx context.Context, _ string, _ func(source.Record) bool) error {
	_, err := wait[int](ctx)
	return err
}

// The routes that a person asks for on purpose, which read the messages: they are not about a page that draws itself.
var muteExcluded = map[string]string{
	"/topics/{name}/messages":        "reading of messages, asked for",
	"/topics/{name}/messages/export": "reading of messages, asked for",
	"/topics/{name}/tail":            "reading of messages, asked for (a flow)",
}

// The exceptions of the reframing (26/11): Kafka Connect is read in the background (lot E1) and so are the routes of the Schema
// Registry (lot E2), but for the text of a version that was never read. Each is named, with what it waits for.
var muteExceptions = map[string]string{
	"/schemas/{subject}/versions/{version}":     "text of a version that was never read, asked of the registry, 5 s (reframing of the lot E2)",
	"/schemas/{subject}/diff":                   "text of a version that was never read, asked of the registry, 5 s (reframing of the lot E2)",
	"/schema-ids/{schema}":                      "an identifier asked of the registry on the click of \"Ask the registry\", 5 s (lot R0, W-22)",
	"/connect-plugins/{connect}":                "the form of a gesture, asked for",
	"/connect-plugins/{connect}/{class}/fields": "the form of a gesture, asked for",
}

var routeParam = regexp.MustCompile(`\{([^}]+)\}`)

// With a broker that says nothing, every page of a cluster still draws itself: each route GET of the router answers in less than six seconds, by
// a content or by an error that says why. The routes are enumerated from the router, so that a route added by another lot is taken; a route
// whose parameters this test does not know how to fill fails it, to be added; the messages that a person asks for are excluded, and the
// Registry and Connect are named exceptions.
func TestEveryPageRouteAnswersWhileTheBrokersSayNothing(t *testing.T) {
	shortBudget(t, 400*time.Millisecond)
	r := newRig(t)
	r.run(6)
	r.c.src = quietSource{r.c.src}

	topo := r.c.coll.Latest().Topology
	values := map[string]string{
		"id": "demo", "name": topo.Topics[0].Name, "topic": topo.Topics[0].Name, "group": topo.Groups[0].Name, "broker": "1", "annotation": "999999", "host": "kafka-a",
		"partition": "0", "job": "x", "approval": "1", "subject": "x", "version": "1", "connect": "x", "connector": "x", "class": "x", "app": "x", "operation": "1", "schema": "1", "bid": "x", "entry": "1",
	}
	const prefix = "GET /api/v1/clusters/{id}"
	var paths []string
	var unknown []string
	for _, p := range r.server.Patterns() {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		tail := strings.TrimPrefix(p, prefix)
		if _, ok := muteExcluded[tail]; ok {
			continue
		}
		if _, ok := muteExceptions[tail]; ok {
			continue
		}
		path := "/api/v1/clusters/demo" + tail
		for _, m := range routeParam.FindAllStringSubmatch(tail, -1) {
			v, ok := values[strings.TrimSuffix(m[1], "...")]
			if !ok {
				unknown = append(unknown, p)
				continue
			}
			path = strings.ReplaceAll(path, m[0], v)
		}
		paths = append(paths, path)
	}
	if len(unknown) > 0 {
		t.Errorf("routes whose parameters this test does not know how to fill (say what to put in values): %v", unknown)
	}
	if len(paths) < 40 {
		t.Fatalf("only %d routes enumerated from the router", len(paths))
	}
	sort.Strings(paths)
	var mu sync.Mutex
	var slow []string
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	client := &http.Client{Timeout: 6 * time.Second}
	for _, path := range paths {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			start := time.Now()
			resp, err := client.Get(r.http.URL + path)
			if err == nil {
				_, err = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
			if took := time.Since(start); err != nil || took >= 6*time.Second {
				mu.Lock()
				slow = append(slow, fmt.Sprintf("%s (%s, %v)", path, took.Round(time.Millisecond), err))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(slow) > 0 {
		sort.Strings(slow)
		t.Errorf("routes that did not answer in 6 s while the brokers say nothing:\n  %s", strings.Join(slow, "\n  "))
	}
	// The exclusions and the exceptions are real routes: a name that matches none is an old one, to remove.
	for _, list := range []map[string]string{muteExcluded, muteExceptions} {
		for tail := range list {
			found := false
			for _, p := range r.server.Patterns() {
				found = found || p == prefix+tail
			}
			if !found {
				t.Errorf("%s is named here and is not a route of the router any more", tail)
			}
		}
	}
}
