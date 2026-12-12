package export

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Found by the real run on Elasticsearch 9.5.5 with an API key that lacks the
// privilege manage: the first start, which has no data stream to roll over, told
// three times that the data stream could not be rolled over (403). A stream is
// rolled over to a newer template only where it exists; and a rollover that is
// refused is told and stops nothing.
func TestElasticRollsOverOnlyTheStreamsThatExist(t *testing.T) {
	ctx := context.Background()
	f := newFakeES(t)
	var mu sync.Mutex
	var rollovers []string
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/_rollover") {
			mu.Lock()
			rollovers = append(rollovers, r.URL.Path)
			mu.Unlock()
			reply(w, 403, `{"error":{"type":"security_exception","reason":"action [indices:admin/rollover] is unauthorized"},"status":403}`)
			return
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	var logs bytes.Buffer
	start := func() *elastic {
		e, err := newElastic(esConfig(front.URL), slog.New(slog.NewTextHandler(&logs, nil)))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	asked := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), rollovers...)
	}

	// The first start: no stream, so nothing to roll over, and nothing to tell.
	if err := start().SendMetrics(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got := asked(); len(got) != 0 {
		t.Errorf("a start with no data stream asked for a rollover: %v", got)
	}
	if strings.Contains(logs.String(), "not rolled over") {
		t.Errorf("a start with no data stream told of a rollover that failed:\n%s", logs.String())
	}

	// A newer template, the streams being there: each is rolled over, the refusal
	// is told, and the setup goes through.
	f.mu.Lock()
	for _, tpl := range f.templates {
		tpl["version"] = float64(0)
	}
	f.mu.Unlock()
	if err := start().SendMetrics(ctx, nil); err != nil {
		t.Fatalf("a rollover refused stopped the setup: %v", err)
	}
	want := []string{"/koncierge-metrics/_rollover", "/koncierge-lag/_rollover", "/koncierge-events/_rollover"}
	if got := asked(); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("rollovers %v, want %v", got, want)
	}
	if n := strings.Count(logs.String(), "data stream not rolled over"); n != 3 {
		t.Errorf("%d refusals told, want 3:\n%s", n, logs.String())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for name, tpl := range f.templates {
		if tpl["version"] != float64(esTemplateVersion) {
			t.Errorf("%s: version %v, the newer template was not put", name, tpl["version"])
		}
	}
}

// The journal does not detect dates: a value that looks like one (a name, an
// offset written in a field) would otherwise map the field as a date for good and
// every other value would be refused. The template that carries it is of a newer
// version, so that the installs that have the one before put it again and roll
// the streams over to it.
func TestTheEventsTemplateDoesNotDetectDates(t *testing.T) {
	ctx := context.Background()
	if esTemplateVersion < 2 {
		t.Fatalf("the version %d of the templates is that of the mappings that detected dates", esTemplateVersion)
	}
	if got := esEventsMapping()["date_detection"]; got != false {
		t.Errorf("date_detection of the events: %v", got)
	}

	// An install of the version before: the streams are there, with the old template.
	f := newFakeES(t)
	f.mu.Lock()
	for _, s := range []string{"koncierge-timeseries", "koncierge-events"} {
		f.policies[s] = true
	}
	for _, s := range []string{esStreamMetrics, esStreamLag, esStreamEvents} {
		f.streams["koncierge-"+s] = true
		f.templates["koncierge-"+s] = map[string]any{"version": float64(1)}
	}
	f.mu.Unlock()
	if err := esSink(t, esConfig(f.url())).SendEvents(ctx, nil); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range []string{esStreamMetrics, esStreamLag, esStreamEvents} {
		tpl := f.templates["koncierge-"+s]
		if v, _ := at(tpl, "version"); v != float64(esTemplateVersion) {
			t.Errorf("%s: version %v, the newer template was not put", s, v)
		}
		detection, set := at(tpl, "template.mappings.date_detection")
		if (s == esStreamEvents) != set || (set && detection != false) {
			t.Errorf("%s: date_detection %v (set: %v)", s, detection, set)
		}
	}
	rolled := map[string]bool{}
	for _, c := range f.calls {
		rolled[c] = true
	}
	for _, s := range []string{esStreamMetrics, esStreamLag, esStreamEvents} {
		if !rolled["POST /koncierge-"+s+"/_rollover"] {
			t.Errorf("%s: not rolled over to the new template (%v)", s, f.calls)
		}
	}
}
