package export

import (
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// fakeES answers the calls of the setup and the _bulk of an Elasticsearch, and
// remembers what it was asked.
type fakeES struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex
	// wantAuth is the Authorization header that it requires, none when empty.
	wantAuth string
	version  string

	policies  map[string]bool
	templates map[string]map[string]any
	streams   map[string]bool

	calls     []string // the requests but the _bulk, "METHOD /path"
	auths     []string // the Authorization of every request
	encodings []string // the Content-Encoding of every _bulk
	bulks     [][]esLine
	accepted  []esLine
	ids       map[string]bool

	// answer gives the status of the document i of the request req of a _bulk,
	// 201 when it is nil; status overrides the one of a whole request.
	answer func(req, i int, l esLine) int
	status func(req int) int
	// denial is the type of the error that comes with a 401 or a 403, whether of a
	// request or of a document: security_exception when empty.
	denial string
}

func newFakeES(t *testing.T) *fakeES {
	t.Helper()
	f := &fakeES{t: t, version: "8.19.0", policies: map[string]bool{}, templates: map[string]map[string]any{}, streams: map[string]bool{}, ids: map[string]bool{}}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeES) url() string { return f.srv.URL }

func reply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}

const notFound = `{"error":{"type":"resource_not_found_exception","reason":"not there"},"status":404}`

func (f *fakeES) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	auth := r.Header.Get("Authorization")
	f.auths = append(f.auths, auth)
	if f.wantAuth != "" && auth != f.wantAuth {
		reply(w, 401, `{"error":{"type":"security_exception","reason":"unable to authenticate"},"status":401}`)
		return
	}
	path := r.URL.Path
	if path != "/_bulk" {
		f.calls = append(f.calls, r.Method+" "+path)
	}
	name := path[strings.LastIndex(path, "/")+1:]
	switch {
	case r.Method == http.MethodGet && path == "/":
		reply(w, 200, fmt.Sprintf(`{"name":"n","version":{"number":%q}}`, f.version))
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/_ilm/policy/"):
		if !f.policies[name] {
			reply(w, 404, notFound)
			return
		}
		reply(w, 200, `{}`)
	case r.Method == http.MethodPut && strings.HasPrefix(path, "/_ilm/policy/"):
		f.policies[name] = true
		reply(w, 200, `{"acknowledged":true}`)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/_index_template/"):
		tpl, ok := f.templates[name]
		if !ok {
			reply(w, 404, notFound)
			return
		}
		reply(w, 200, fmt.Sprintf(`{"index_templates":[{"name":%q,"index_template":{"version":%v}}]}`, name, tpl["version"]))
	case r.Method == http.MethodPut && strings.HasPrefix(path, "/_index_template/"):
		var tpl map[string]any
		if err := json.NewDecoder(r.Body).Decode(&tpl); err != nil {
			f.t.Errorf("template %s: %v", name, err)
		}
		f.templates[name] = tpl
		reply(w, 200, `{"acknowledged":true}`)
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/_rollover"):
		if !f.streams[strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/_rollover")] {
			reply(w, 404, notFound)
			return
		}
		reply(w, 200, `{"acknowledged":true,"rolled_over":true}`)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/_data_stream/"):
		if !f.streams[name] {
			reply(w, 404, notFound)
			return
		}
		reply(w, 200, `{"data_streams":[]}`)
	case r.Method == http.MethodPut && strings.HasPrefix(path, "/_data_stream/"):
		f.streams[name] = true
		reply(w, 200, `{"acknowledged":true}`)
	case r.Method == http.MethodPost && path == "/_bulk":
		f.bulk(w, r)
	default:
		f.t.Errorf("unexpected request: %s %s", r.Method, path)
		reply(w, 400, `{"error":{"type":"illegal_argument_exception","reason":"unexpected"},"status":400}`)
	}
}

func (f *fakeES) bulk(w http.ResponseWriter, r *http.Request) {
	var body io.Reader = r.Body
	f.encodings = append(f.encodings, r.Header.Get("Content-Encoding"))
	if r.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			f.t.Errorf("bulk: %v", err)
			reply(w, 400, `{}`)
			return
		}
		body = zr
	}
	if got := r.Header.Get("Content-Type"); got != "application/x-ndjson" {
		f.t.Errorf("bulk: Content-Type %q", got)
	}
	raw, _ := io.ReadAll(body)
	text := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(text)%2 != 0 {
		f.t.Errorf("bulk: %d lines", len(text))
	}
	var lines []esLine
	for i := 0; i+1 < len(text); i += 2 {
		var act struct {
			Create struct {
				Index string `json:"_index"`
				ID    string `json:"_id"`
			} `json:"create"`
		}
		var doc map[string]any
		if json.Unmarshal([]byte(text[i]), &act) != nil || act.Create.Index == "" {
			f.t.Errorf("bulk: the action %q is not a create", text[i])
		}
		if err := json.Unmarshal([]byte(text[i+1]), &doc); err != nil {
			f.t.Errorf("bulk: the document %q: %v", text[i+1], err)
		}
		lines = append(lines, esLine{Index: strings.TrimPrefix(act.Create.Index, "koncierge-"), ID: act.Create.ID, Doc: doc})
	}
	req := len(f.bulks)
	f.bulks = append(f.bulks, lines)
	if f.status != nil {
		if s := f.status(req); s != 0 {
			typ := "es_rejected_execution_exception"
			if s == 401 || s == 403 {
				typ = f.denialType()
			}
			reply(w, s, `{"error":{"type":"`+typ+`","reason":"queue is full"},"status":`+fmt.Sprint(s)+`}`)
			return
		}
	}
	items := make([]map[string]any, len(lines))
	failed := false
	for i, l := range lines {
		status := 201
		switch {
		case f.answer != nil:
			status = f.answer(req, i, l)
		case l.ID != "" && f.ids[l.Index+"/"+l.ID]:
			status = 409
		}
		item := map[string]any{"status": status}
		switch {
		case status == 201:
			f.accepted = append(f.accepted, l)
			if l.ID != "" {
				f.ids[l.Index+"/"+l.ID] = true
			}
		case status == 409:
			item["error"] = map[string]any{"type": "version_conflict_engine_exception", "reason": "already there"}
			failed = true
		case status == 401 || status == 403:
			item["error"] = map[string]any{"type": f.denialType(), "reason": "not allowed"}
			failed = true
		case status == 429:
			item["error"] = map[string]any{"type": "es_rejected_execution_exception", "reason": "queue is full"}
			failed = true
		case status >= 500:
			item["error"] = map[string]any{"type": "unavailable_shards_exception", "reason": "no shard"}
			failed = true
		default:
			item["error"] = map[string]any{"type": "mapper_parsing_exception", "reason": "failed to parse"}
			failed = true
		}
		items[i] = map[string]any{"create": item}
	}
	out, _ := json.Marshal(map[string]any{"errors": failed, "items": items})
	reply(w, 200, string(out))
}

func (f *fakeES) denialType() string {
	if f.denial == "" {
		return "security_exception"
	}
	return f.denial
}

// used gives a copy of what the fake remembers of the calls.
func (f *fakeES) used() (calls []string, bulks [][]esLine, accepted []esLine) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls), slices.Clone(f.bulks), slices.Clone(f.accepted)
}

func esSink(t testing.TB, cfg config.ExportElastic) *elastic {
	t.Helper()
	if cfg.Prefix == "" {
		cfg.Prefix = "koncierge"
	}
	e, err := newElastic(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	e.retryWait = time.Millisecond
	return e
}

func esConfig(urls ...string) config.ExportElastic {
	return config.ExportElastic{URLs: urls, Prefix: "koncierge", BulkMaxDocs: 2000}
}

func builtFrame() Frame { return withPeriod(Build(fixture(), 1_000_000)) }

// builtDocs is how many documents the built frame makes: a series of the frame
// each, the replicas of the partitions counted, and the problems.
func builtDocs(f Frame) int { return f.Series + len(f.Problems) }

func TestElasticSetupOnceAndNeverOverwritesAPolicy(t *testing.T) {
	ctx := context.Background()
	f := newFakeES(t)
	f.policies["koncierge-timeseries"] = true // the operator's own
	e := esSink(t, esConfig(f.url()))
	for i := 0; i < 3; i++ {
		if err := e.SendMetrics(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.SendEvents(ctx, nil); err != nil {
		t.Fatal(err)
	}
	calls, _, _ := f.used()
	puts := map[string]int{}
	for _, c := range calls {
		if strings.HasPrefix(c, "PUT ") {
			puts[c]++
		}
	}
	want := map[string]int{
		"PUT /_ilm/policy/koncierge-events":      1,
		"PUT /_index_template/koncierge-metrics": 1,
		"PUT /_index_template/koncierge-lag":     1,
		"PUT /_index_template/koncierge-events":  1,
		"PUT /_data_stream/koncierge-metrics":    1,
		"PUT /_data_stream/koncierge-lag":        1,
		"PUT /_data_stream/koncierge-events":     1,
	}
	if fmt.Sprint(puts) != fmt.Sprint(want) {
		t.Errorf("puts: %v\nwant %v", puts, want)
	}
	if puts["PUT /_ilm/policy/koncierge-timeseries"] != 0 {
		t.Error("a policy that exists was overwritten")
	}

	// The templates: time series for the metrics and the lag, a plain data stream for the events.
	for name, tc := range map[string]struct {
		policy string
		dims   []string
	}{
		"koncierge-metrics": {"koncierge-timeseries", esMetricsDimensions},
		"koncierge-lag":     {"koncierge-timeseries", esLagDimensions},
		"koncierge-events":  {"koncierge-events", nil},
	} {
		tpl := f.templates[name]
		if !sameJSON(tpl["index_patterns"], []string{name}) || tpl["data_stream"] == nil || tpl["version"] != float64(esTemplateVersion) {
			t.Errorf("%s: %v", name, tpl)
		}
		inner := tpl["template"].(map[string]any)
		settings := inner["settings"].(map[string]any)
		if settings["index.lifecycle.name"] != tc.policy {
			t.Errorf("%s: policy %v", name, settings["index.lifecycle.name"])
		}
		if (settings["index.mode"] == "time_series") != (tc.dims != nil) {
			t.Errorf("%s: index.mode %v", name, settings["index.mode"])
		}
		mapping := inner["mappings"].(map[string]any)
		var routing []string
		for _, d := range tc.dims {
			if mappingField(mapping, d)["time_series_dimension"] != true {
				t.Errorf("%s: %s is not a dimension", name, d)
			}
			if mappingType(mapping, d) == "keyword" {
				routing = append(routing, d)
			}
		}
		if tc.dims != nil && (!sameJSON(settings["index.routing_path"], routing) || slices.Contains(routing, "kafka.partition.id") || slices.Contains(routing, "kafka.broker.id")) {
			t.Errorf("%s: routing path %v, only the keyword dimensions %v expected", name, settings["index.routing_path"], routing)
		}
	}

	// A new start finds all in place: no policy, no template.
	e2 := esSink(t, esConfig(f.url()))
	if err := e2.SendMetrics(ctx, nil); err != nil {
		t.Fatal(err)
	}
	calls, _, _ = f.used()
	n := 0
	for _, c := range calls {
		if strings.HasPrefix(c, "PUT ") {
			n++
		}
	}
	if n != len(want) {
		t.Errorf("a second start put %d things more", n-len(want))
	}

	// With the setup off, the sink asks nothing but the _bulk.
	off := false
	g := newFakeES(t)
	cfg := esConfig(g.url())
	cfg.Setup = &off
	if err := esSink(t, cfg).SendMetrics(ctx, []Frame{handFrame()}); err != nil {
		t.Fatal(err)
	}
	if calls, bulks, _ := g.used(); len(calls) != 0 || len(bulks) == 0 {
		t.Errorf("setup off: calls %v, %d bulks", calls, len(bulks))
	}
}

func TestElasticDocumentsReachTheirStreams(t *testing.T) {
	f := newFakeES(t)
	e := esSink(t, esConfig(f.url()))
	frame := builtFrame()
	if err := e.SendMetrics(context.Background(), []Frame{frame}); err != nil {
		t.Fatal(err)
	}
	_, _, accepted := f.used()
	if len(accepted) != builtDocs(frame) {
		t.Fatalf("%d documents, %d expected", len(accepted), builtDocs(frame))
	}
	count := map[string]int{}
	for _, l := range accepted {
		d, _ := at(l.Doc, "event.dataset")
		count[fmt.Sprintf("%s %v", l.Index, d)]++
		if l.ID != "" {
			t.Errorf("%s: an _id %q", l.Index, l.ID)
		}
		expect(t, l.Index, l.Doc, map[string]any{"@timestamp": "2026-11-06T12:00:00Z", "kafka.cluster.name": "prod", "kafka.cluster.id": "kid"})
	}
	want := map[string]int{
		"metrics koncierge.cluster": 1, "metrics koncierge.broker": 4, "metrics koncierge.topic": 3, "metrics koncierge.group": 2,
		"metrics koncierge.problem": 4, "metrics kafka.partition": 14, "metrics kafka.consumergroup": 9, "lag koncierge.lag": 3,
	}
	if fmt.Sprint(count) != fmt.Sprint(want) {
		t.Errorf("documents:\n%v\nwant\n%v", count, want)
	}

	// A replica has a document and its own size: events/1 is on 2 (30 bytes) and on 4, a broker that is lost (30 bytes).
	partitions := byDataset(accepted, "kafka.partition")
	expect(t, "events/1 on 4", only(t, "events/1 on 4", pick(partitions, "kafka.partition", "kafka.partition.topic_broker_id", "1-events-4")), map[string]any{
		"kafka.partition.size_bytes": 30, "kafka.partition.partition.insync_replica": false, "kafka.partition.partition.is_leader": false,
		"kafka.partition.produce_rate": nil, "kafka.broker.address": "h4:9093",
	})
	orders := pick(partitions, "kafka.partition", "kafka.topic.name", "orders")
	if len(orders) != 9 {
		t.Errorf("orders: %d documents, 3 partitions of 3 replicas expected", len(orders))
	}
	sizes := map[string]float64{}
	for _, l := range orders {
		id, _ := at(l.Doc, "kafka.partition.topic_broker_id")
		size, _ := at(l.Doc, "kafka.partition.size_bytes")
		sizes[id.(string)] = size.(float64)
	}
	if sizes["0-orders-1"] != 100 || sizes["1-orders-3"] != 200 || sizes["2-orders-2"] != 50 {
		t.Errorf("sizes of the replicas: %v", sizes)
	}
}

func TestElasticBulkSplitsAndCompresses(t *testing.T) {
	f := newFakeES(t)
	cfg := esConfig(f.url())
	cfg.BulkMaxDocs = 7
	e := esSink(t, cfg)
	frame := builtFrame()
	if err := e.SendMetrics(context.Background(), []Frame{frame}); err != nil {
		t.Fatal(err)
	}
	total := builtDocs(frame)
	_, bulks, accepted := f.used()
	if want := (total + 6) / 7; len(bulks) != want {
		t.Errorf("%d requests, %d expected for %d documents", len(bulks), want, total)
	}
	for i, b := range bulks {
		if len(b) > 7 || (i < len(bulks)-1 && len(b) != 7) {
			t.Errorf("request %d holds %d documents", i, len(b))
		}
	}
	if len(accepted) != total {
		t.Errorf("%d documents arrived of %d", len(accepted), total)
	}
	for _, enc := range f.encodings {
		if enc != "gzip" {
			t.Errorf("a request is not gzip: %q", enc)
		}
	}
	if st := e.Stats(); st.Sent != int64(total) || st.Duplicates != 0 || st.Rejected != 0 || st.Requests != int64(len(bulks)) {
		t.Errorf("stats: %+v", st)
	}
}

func TestElasticConflictIsADuplicateNotAnError(t *testing.T) {
	f := newFakeES(t)
	f.answer = func(req, i int, l esLine) int {
		if i%3 == 0 {
			return 409
		}
		return 201
	}
	e := esSink(t, esConfig(f.url()))
	frame := builtFrame()
	if err := e.SendMetrics(context.Background(), []Frame{frame}); err != nil {
		t.Fatalf("a 409 is no error: %v", err)
	}
	total := builtDocs(frame)
	dups := (total + 2) / 3
	if st := e.Stats(); st.Duplicates != int64(dups) || st.Sent != int64(total-dups) || st.Rejected != 0 || st.Retried != 0 {
		t.Errorf("stats: %+v, %d duplicates expected", st, dups)
	}
}

// The documents that Elasticsearch could not take now are offered again, alone, and
// none is sent twice.
func TestElasticRetriesTheDocumentsItCouldNotTake(t *testing.T) {
	ctx := context.Background()
	f := newFakeES(t)
	f.answer = func(req, i int, l esLine) int {
		if req == 0 && (i == 2 || i == 7) {
			return 429
		}
		if req == 1 && i == 0 {
			return 503
		}
		return 201
	}
	e := esSink(t, esConfig(f.url()))
	frame := builtFrame()
	if err := e.SendMetrics(ctx, []Frame{frame}); err != nil {
		t.Fatal(err)
	}
	_, bulks, accepted := f.used()
	if len(bulks) != 3 || len(bulks[1]) != 2 || len(bulks[2]) != 1 {
		t.Fatalf("requests of %v documents: one of everything, then the 2 refused, then the 1 refused again", lens(bulks))
	}
	if !sameJSON(bulks[1][0].Doc, bulks[0][2].Doc) || !sameJSON(bulks[1][1].Doc, bulks[0][7].Doc) || !sameJSON(bulks[2][0].Doc, bulks[0][2].Doc) {
		t.Error("the documents offered again are not the ones that were refused")
	}
	seen := map[string]bool{}
	for _, l := range accepted {
		b, _ := json.Marshal(l.Doc)
		if seen[string(b)] {
			t.Errorf("a document was taken twice: %s", b)
		}
		seen[string(b)] = true
	}
	total := builtDocs(frame)
	if len(accepted) != total {
		t.Errorf("%d documents taken of %d", len(accepted), total)
	}
	if st := e.Stats(); st.Sent != int64(total) || st.Retried != 3 || st.Rejected != 0 {
		t.Errorf("stats: %+v", st)
	}

	// A request that is refused as a whole (429) is offered again as a whole.
	g := newFakeES(t)
	g.status = func(req int) int {
		if req < 2 {
			return 429
		}
		return 0
	}
	e = esSink(t, esConfig(g.url()))
	if err := e.SendMetrics(ctx, []Frame{handFrame()}); err != nil {
		t.Fatal(err)
	}
	if _, bulks, accepted := g.used(); len(bulks) != 3 || len(accepted) != len(bulks[0]) {
		t.Errorf("requests of %v documents, %d taken", lens(bulks), len(accepted))
	}
}

func lens(bulks [][]esLine) []int {
	var out []int
	for _, b := range bulks {
		out = append(out, len(b))
	}
	return out
}

// What cannot be taken for good is counted and told; what could not be taken yet is
// offered again a few times, not for ever, and not past the time of the send.
func TestElasticGivesUpAndTellsWhy(t *testing.T) {
	ctx := context.Background()
	f := newFakeES(t)
	f.answer = func(req, i int, l esLine) int {
		if dataset, _ := at(l.Doc, "event.dataset"); dataset == "koncierge.cluster" {
			return 429 // for ever
		}
		if req == 0 && i == 1 {
			return 400
		}
		return 201
	}
	e := esSink(t, esConfig(f.url()))
	frame := handFrame()
	err := e.SendMetrics(ctx, []Frame{frame})
	var ee *Error
	if !asError(err, &ee) || ee.Kind != KindRejected || !strings.Contains(ee.Detail, "2 documents refused") || !strings.Contains(ee.Detail, "mapper_parsing_exception") {
		t.Fatalf("error: %v", err)
	}
	if ee.Permanent { // one of the two is only lost to the retries: a new try may take it
		t.Errorf("permanent: %#v", ee)
	}
	_, bulks, accepted := f.used()
	if len(bulks) != 1+esRetries { // the whole, then the 429 alone, esRetries times
		t.Errorf("requests of %v documents", lens(bulks))
	}
	st := e.Stats()
	if st.Rejected != 2 || st.Retried != esRetries || st.Sent != int64(len(accepted)) {
		t.Errorf("stats: %+v", st)
	}

	// The end of the time of the send ends the tries. The setup is left out: it is
	// a dozen calls that would share the time of the send, and on a machine under
	// load they alone could use it all, which is another failure than the one asked.
	g := newFakeES(t)
	g.answer = func(req, i int, l esLine) int { return 429 }
	noSetup := false
	cfg := esConfig(g.url())
	cfg.Setup = &noSetup
	slow := esSink(t, cfg)
	slow.retryWait = time.Hour
	short, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	begin := time.Now()
	if err := slow.SendEvents(short, []Event{{Cluster: "prod", ID: "e1", At: at0, Message: "m"}}); KindOf(err) != KindRejected {
		t.Errorf("error: %v", err)
	}
	if time.Since(begin) > 5*time.Second {
		t.Errorf("the send took %s past its time", time.Since(begin))
	}
}

// A document that Elasticsearch refuses with a 4xx of its own makes the error
// permanent once the others were taken: sending it again would change nothing, and
// the runner gives it up instead of holding the target at the same place for ever.
// What the person can mend (the right to write) or a new try may cure (429, 5xx
// that lasted) is not permanent, and nor is a duplicate.
func TestElasticSaysWhenARefusalIsFinal(t *testing.T) {
	ctx := context.Background()
	events := []Event{{Cluster: "prod", ID: "e1", At: at0, Message: "a"}, {Cluster: "prod", ID: "e2", At: at0, Message: "b"}, {Cluster: "prod", ID: "e3", At: at0, Message: "c"}}
	// send answers by the message of the event, which a document that is offered again
	// keeps, where its place in the request changes.
	send := func(statuses map[string]int) (*fakeES, *elastic, error) {
		f := newFakeES(t)
		f.answer = func(req, i int, l esLine) int {
			message, _ := at(l.Doc, "message")
			if status, ok := statuses[message.(string)]; ok {
				return status
			}
			return 201
		}
		e := esSink(t, esConfig(f.url()))
		return f, e, e.SendEvents(ctx, events)
	}

	f, e, err := send(map[string]int{"b": 400})
	var ee *Error
	if !asError(err, &ee) || ee.Kind != KindRejected || !ee.Permanent || ee.Refused != 1 || !Permanent(err) {
		t.Errorf("one document refused for good: %#v", err)
	}
	if _, bulks, accepted := f.used(); len(accepted) != 2 || len(bulks) != 1 {
		t.Errorf("%d documents taken in %d requests: the others must go through", len(accepted), len(bulks))
	}
	if st := e.Stats(); st.Rejected != 1 || st.Sent != 2 {
		t.Errorf("stats %+v", st)
	}

	// A right that is lacking is mended by the person, with nothing lost meanwhile.
	for _, status := range []int{401, 403} {
		_, _, err = send(map[string]int{"b": status})
		if !asError(err, &ee) || ee.Kind != KindUnauthorized || ee.Permanent {
			t.Errorf("a document refused with %d: %#v", status, err)
		}
	}

	// A document that stays at 429 may be taken later.
	_, _, err = send(map[string]int{"a": 400, "b": 429})
	if !asError(err, &ee) || ee.Kind != KindRejected || ee.Permanent {
		t.Errorf("a document lost to the retries beside one refused for good: %#v", err)
	}

	// A document that is there already is no error at all.
	_, _, err = send(map[string]int{"a": 409, "b": 409, "c": 409})
	if err != nil {
		t.Errorf("duplicates: %v", err)
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}

func TestElasticFailsOverToTheNextNode(t *testing.T) {
	ctx := context.Background()
	healthy := newFakeES(t)
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close() // a node that refuses the connection

	var unavailable atomic.Int32
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		unavailable.Add(1)
		reply(w, 503, `{"error":{"type":"master_not_discovered_exception","reason":"no master"},"status":503}`)
	}))
	defer busy.Close()

	for _, first := range []string{deadURL, busy.URL} {
		e := esSink(t, esConfig(first+"/", healthy.url()))
		frame := handFrame()
		if err := e.SendMetrics(ctx, []Frame{frame}); err != nil {
			t.Fatalf("with %s first: %v", first, err)
		}
		if err := e.SendMetrics(ctx, []Frame{frame}); err != nil {
			t.Fatal(err)
		}
	}
	if n := unavailable.Load(); n != 1 {
		t.Errorf("the node that answers 503 was asked %d times: once, then the node that answered stays the first", n)
	}
	if _, _, accepted := healthy.used(); len(accepted) == 0 {
		t.Error("nothing reached the healthy node")
	}
}

func TestElasticSaysWhenNoNodeAnswers(t *testing.T) {
	ctx := context.Background()
	var urls []string
	for i := 0; i < 2; i++ {
		s := httptest.NewServer(http.NotFoundHandler())
		urls = append(urls, s.URL)
		s.Close()
	}
	check := func(what string, err error) {
		t.Helper()
		if KindOf(err) != KindConnect {
			t.Errorf("%s: kind %q (%v)", what, KindOf(err), err)
		}
		for _, leak := range []string{"127.0.0.1", "http://", "dial"} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("%s: the error tells %q: %v", what, leak, err)
			}
		}
	}
	e := esSink(t, esConfig(urls...))
	check("setup", e.SendMetrics(ctx, []Frame{handFrame()}))
	check("check", e.Check(ctx))

	// Without a setup, the first request that fails ends the send: the rest of the frame is not even made.
	off := false
	cfg := esConfig(urls...)
	cfg.Setup, cfg.BulkMaxDocs = &off, 3
	e = esSink(t, cfg)
	check("bulk", e.SendMetrics(ctx, []Frame{builtFrame()}))
	if st := e.Stats(); st.Requests != 1 || st.Rejected != 3 {
		t.Errorf("stats: %+v", st)
	}
}

func TestElasticAuthentication(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		cfg    func(*config.ExportElastic)
		header string
	}{
		"api key":        {func(c *config.ExportElastic) { c.APIKey = "VnVhQ2ZHY0JDZGJrUW0=" }, "ApiKey VnVhQ2ZHY0JDZGJrUW0="},
		"id and api key": {func(c *config.ExportElastic) { c.APIKey = "id:secret" }, "ApiKey " + base64.StdEncoding.EncodeToString([]byte("id:secret"))},
		"basic":          {func(c *config.ExportElastic) { c.Username, c.Password = "koncierge", "s3cret" }, "Basic " + base64.StdEncoding.EncodeToString([]byte("koncierge:s3cret"))},
		"none":           {func(c *config.ExportElastic) {}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeES(t)
			f.wantAuth = tc.header
			cfg := esConfig(f.url())
			tc.cfg(&cfg)
			e := esSink(t, cfg)
			if err := e.Check(ctx); err != nil {
				t.Fatalf("check: %v", err)
			}
			if err := e.SendMetrics(ctx, []Frame{handFrame()}); err != nil {
				t.Fatalf("send: %v", err)
			}
			if err := e.SendEvents(ctx, []Event{{Cluster: "prod", ID: "e", At: at0, Message: "m"}}); err != nil {
				t.Fatalf("events: %v", err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.auths) < 5 {
				t.Fatalf("%d requests", len(f.auths))
			}
			for _, got := range f.auths {
				if got != tc.header {
					t.Errorf("Authorization %q, %q expected", got, tc.header)
				}
			}
		})
	}

	// Refused credentials: told in a word, with no secret in the error.
	f := newFakeES(t)
	f.wantAuth = "Basic " + base64.StdEncoding.EncodeToString([]byte("koncierge:right"))
	cfg := esConfig(f.url())
	cfg.Username, cfg.Password = "koncierge", "s3cret"
	e := esSink(t, cfg)
	for what, err := range map[string]error{"check": e.Check(ctx), "send": e.SendMetrics(ctx, []Frame{handFrame()}), "events": e.SendEvents(ctx, []Event{{ID: "e"}})} {
		if KindOf(err) != KindUnauthorized {
			t.Errorf("%s: %v", what, err)
			continue
		}
		for _, secret := range []string{"s3cret", base64.StdEncoding.EncodeToString([]byte("koncierge:s3cret"))} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error tells %q", what, secret)
			}
		}
	}
}

func TestElasticTLSWithItsOwnCA(t *testing.T) {
	ctx := context.Background()
	f := newFakeES(t)
	srv := httptest.NewTLSServer(f)
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := esConfig(srv.URL)
	cfg.CAFile = ca
	e := esSink(t, cfg)
	if err := e.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.SendMetrics(ctx, []Frame{handFrame()}); err != nil {
		t.Fatal(err)
	}
	// Without the CA, the certificate is not trusted: told as a TLS failure.
	if err := esSink(t, esConfig(srv.URL)).Check(ctx); KindOf(err) != KindTLS {
		t.Errorf("without the CA: %v", err)
	}
	// A file that is no certificate stops the start, with no secret in it.
	bad := filepath.Join(t.TempDir(), "bad.pem")
	os.WriteFile(bad, []byte("not a certificate"), 0o600)
	cfg.CAFile = bad
	if _, err := newElastic(cfg, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil || !strings.Contains(err.Error(), "no PEM certificate") {
		t.Errorf("bad CA: %v", err)
	}
}

func TestElasticCheck(t *testing.T) {
	ctx := context.Background()
	f := newFakeES(t)
	e := esSink(t, esConfig(f.url()))
	if err := e.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if calls, _, _ := f.used(); fmt.Sprint(calls) != "[GET /]" {
		t.Errorf("a check touches only the root: %v", calls)
	}
	f.version = "7.17.5"
	if err := e.Check(ctx); KindOf(err) != esKindVersion || !strings.Contains(err.Error(), "7.17.5") {
		t.Errorf("old version: %v", err)
	}
	// Something that is not Elasticsearch.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>hello</html>") }))
	defer other.Close()
	if err := esSink(t, esConfig(other.URL)).Check(ctx); KindOf(err) != KindRejected {
		t.Errorf("not Elasticsearch: %v", err)
	}
}

// An event has its own _id: sent again, it meets a 409, which is no error.
func TestElasticEventsAreSentOnce(t *testing.T) {
	ctx := context.Background()
	f := newFakeES(t)
	e := esSink(t, esConfig(f.url()))
	events := []Event{
		{Cluster: "prod", ID: "history:1", At: at0, Source: SourceHistory, Type: "topic_created", Severity: "info", Subject: "orders",
			Message: "Topic orders created", Link: "/clusters/prod/topics/orders", Fields: map[string]string{"partitions": "6"}},
		{Cluster: "prod", ID: "alert:2:open", At: at0.Add(time.Second), Source: SourceAlert, Type: "open", Severity: "severe", Message: "Broker 4 lost"},
	}
	if err := e.SendEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	if err := e.SendEvents(ctx, events); err != nil {
		t.Fatalf("a second send of the same events: %v", err)
	}
	_, bulks, accepted := f.used()
	if len(bulks) != 2 || len(accepted) != 2 {
		t.Fatalf("%d requests, %d events taken", len(bulks), len(accepted))
	}
	for i, l := range accepted {
		if l.Index != esStreamEvents || l.ID != events[i].ID {
			t.Errorf("event %d: %s with the _id %q", i, l.Index, l.ID)
		}
	}
	expect(t, "event", accepted[0].Doc, map[string]any{
		"@timestamp": "2026-11-06T12:00:00Z", "event.dataset": "koncierge.event", "event.id": "history:1", "event.category": "history",
		"kafka.cluster.name": "prod", "message": "Topic orders created", "url.path": "/clusters/prod/topics/orders",
		"koncierge.partitions": "6", "koncierge.subject": "orders",
	})
	if st := e.Stats(); st.Sent != 2 || st.Duplicates != 2 || st.Rejected != 0 {
		t.Errorf("stats: %+v", st)
	}
}

func TestElasticSendsFramesAndEventsAtTheSameTime(t *testing.T) {
	f := newFakeES(t)
	e := esSink(t, esConfig(f.url()))
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 2; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); errs <- e.SendMetrics(context.Background(), []Frame{handFrame()}) }()
		go func() {
			defer wg.Done()
			errs <- e.SendEvents(context.Background(), []Event{{Cluster: "prod", ID: fmt.Sprint("e", i), At: at0, Message: "m"}})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	calls, _, _ := f.used()
	n := 0
	for _, c := range calls {
		if c == "PUT /_index_template/koncierge-metrics" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the template was put %d times", n)
	}
}

// Documents that Elasticsearch refuses one by one, for good, while it takes the
// others, do not fail the period: a metrics period is sent, so it is not offered
// again, and the refusals are counted and told once, by their first reason. What a
// new try may cure (a document lost to the retries) or the person can mend (a
// right that is lacking) still makes the period an error.
func TestElasticARefusedDocumentDoesNotFailThePeriod(t *testing.T) {
	ctx := context.Background()
	refuse := func(status int) func(req, i int, l esLine) int {
		return func(req, i int, l esLine) int {
			if req == 0 && i%7 == 3 {
				return status
			}
			return 201
		}
	}
	frame := builtFrame()
	total := builtDocs(frame)
	refused := (total + 3) / 7

	f := newFakeES(t)
	f.answer = refuse(400)
	var logs strings.Builder
	e, err := newElastic(esConfig(f.url()), slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	e.retryWait = time.Millisecond
	if err := e.SendMetrics(ctx, []Frame{frame}); err != nil {
		t.Fatalf("documents refused for good failed the period: %v", err)
	}
	if st := e.Stats(); st.Rejected != int64(refused) || st.Sent != int64(total-refused) || st.Retried != 0 {
		t.Errorf("stats: %+v, %d of %d refused expected", st, refused, total)
	}
	if n := strings.Count(logs.String(), "documents refused by Elasticsearch for good"); n != 1 || !strings.Contains(logs.String(), "mapper_parsing_exception") ||
		!strings.Contains(logs.String(), fmt.Sprintf("refused=%d", refused)) {
		t.Errorf("the refusals are told %d times:\n%s", n, logs.String())
	}

	// Through the runner: the period went through.
	g := newFakeES(t)
	g.answer = refuse(422)
	e = esSink(t, esConfig(g.url()))
	r := NewRunner(testConfig(), &fakeSource{frames: func() []Frame { return []Frame{frame} }}, clock.NewManual(at0), quiet(), e)
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go r.work(rctx, r.sinks[0])
	r.tick(rctx)
	eventually(t, "the period was handled", func() bool { return idle(r) })
	if s := statsOf(r, "elastic"); s.PeriodsSent != 1 || s.Errors != 0 || s.LastSuccess.IsZero() || s.LastErrorKind != "" {
		t.Errorf("the period with refused documents: %+v", s)
	}

	// The right to write that is lacking is not a refusal for good.
	h := newFakeES(t)
	h.answer = refuse(403)
	err = esSink(t, esConfig(h.url())).SendMetrics(ctx, []Frame{frame})
	var ee *Error
	if !asError(err, &ee) || ee.Kind != KindUnauthorized || ee.Permanent {
		t.Errorf("a right that is lacking: %#v", err)
	}

	// A document that stays at 429 may be taken later, beside the ones refused.
	k := newFakeES(t)
	k.answer = func(req, i int, l esLine) int {
		if dataset, _ := at(l.Doc, "event.dataset"); dataset == "koncierge.cluster" {
			return 429 // for ever
		}
		if req == 0 && i == 1 {
			return 400
		}
		return 201
	}
	err = esSink(t, esConfig(k.url())).SendMetrics(ctx, []Frame{frame})
	if !asError(err, &ee) || ee.Kind != KindRejected || ee.Permanent {
		t.Errorf("a document lost to the retries: %#v", err)
	}
}

// A 403 that says the index is blocked for writing (a disk past its flood stage)
// is not a refusal of the credentials: it is told as unavailable, and it is
// mended by time. A 403 of the security is still a lack of rights.
func TestElasticABlockedIndexIsUnavailableNotUnauthorized(t *testing.T) {
	ctx := context.Background()
	event := []Event{{Cluster: "prod", ID: "e1", At: at0, Message: "m"}}
	var ee *Error

	// A document refused in a bulk that is taken.
	f := newFakeES(t)
	f.denial = "cluster_block_exception"
	f.answer = func(req, i int, l esLine) int { return 403 }
	err := esSink(t, esConfig(f.url())).SendEvents(ctx, event)
	if !asError(err, &ee) || ee.Kind != KindUnavailable || ee.Permanent {
		t.Errorf("a document of a blocked index: %#v", err)
	}
	if err := esSink(t, esConfig(f.url())).SendMetrics(ctx, []Frame{handFrame()}); !asError(err, &ee) || ee.Kind != KindUnavailable || ee.Permanent {
		t.Errorf("metrics for a blocked index: %#v", err)
	}

	// A request refused as a whole.
	g := newFakeES(t)
	g.denial = "cluster_block_exception"
	g.status = func(req int) int { return 403 }
	err = esSink(t, esConfig(g.url())).SendEvents(ctx, event)
	if !asError(err, &ee) || ee.Kind != KindUnavailable || ee.Permanent || strings.Contains(ee.Detail, g.url()) {
		t.Errorf("a request to a blocked index: %#v", err)
	}

	// The security of the cluster is the credentials, in a bulk and as a whole.
	h := newFakeES(t)
	h.answer = func(req, i int, l esLine) int { return 403 }
	if err := esSink(t, esConfig(h.url())).SendEvents(ctx, event); !asError(err, &ee) || ee.Kind != KindUnauthorized {
		t.Errorf("a document refused by the security: %#v", err)
	}
	k := newFakeES(t)
	k.status = func(req int) int { return 403 }
	if err := esSink(t, esConfig(k.url())).SendEvents(ctx, event); !asError(err, &ee) || ee.Kind != KindUnauthorized {
		t.Errorf("a request refused by the security: %#v", err)
	}
}

// A node that redirects to another host is not followed: the other host is never reached.
func TestElasticDoesNotFollowARedirectToAnotherOrigin(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer other.Close()
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer node.Close()
	e := esSink(t, esConfig(node.URL))
	err := e.SendMetrics(context.Background(), []Frame{builtFrame()})
	if err == nil || !strings.Contains(err.Error(), "another origin is refused") {
		t.Fatalf("err = %v", err)
	}
	if hits.Load() != 0 {
		t.Errorf("the other host was reached")
	}
}
