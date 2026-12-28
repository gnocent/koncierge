package clusters

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/export"
)

// recordingES is an Elasticsearch that takes everything: what the setup looks
// for is not there yet, and every document of a _bulk is created.
type recordingES struct {
	mu   sync.Mutex
	docs []map[string]any // each with its data stream under "_stream"
}

func (f *recordingES) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet:
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":{"type":"resource_not_found_exception","reason":"none"},"status":404}`)
	case r.URL.Path == "/_bulk":
		var body io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(r.Body)
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			body = zr
		}
		sc := bufio.NewScanner(body)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		var stream string
		f.mu.Lock()
		defer f.mu.Unlock()
		for i := 0; sc.Scan(); i++ {
			if i%2 == 0 {
				var act struct {
					Create struct {
						Index string `json:"_index"`
					} `json:"create"`
				}
				json.Unmarshal(sc.Bytes(), &act)
				stream = act.Create.Index
				continue
			}
			var doc map[string]any
			if json.Unmarshal(sc.Bytes(), &doc) == nil {
				doc["_stream"] = stream
				f.docs = append(f.docs, doc)
			}
		}
		io.WriteString(w, `{"errors":false}`)
	default:
		io.WriteString(w, `{"acknowledged":true}`)
	}
}

func (f *recordingES) taken() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.docs...)
}

// docField reads a field of a document by its dotted path.
func docField(doc map[string]any, path string) (any, bool) {
	var cur any = doc
	for _, p := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// The runner, built from a section of the YAML, sends a period of a simulated
// cluster to an Elasticsearch, and the figures it wrote are the ones the API gives.
func TestTheElasticSinkThroughTheRunner(t *testing.T) {
	r, reg := exportRig(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(13)

	es := &recordingES{}
	srv := httptest.NewServer(es)
	defer srv.Close()
	cfg, err := config.Parse([]byte(fmt.Sprintf("export:\n  interval: 15s\n  max_series: 1000000\n  elastic: {urls: ['%s'], prefix: kc}\n", srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	runner, err := export.FromConfig(cfg.Export, reg, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || runner == nil {
		t.Fatalf("runner: %v", err)
	}
	reg.SetExport(runner)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	defer func() {
		cancel()
		<-done
	}()

	r.clk.BlockUntil(1) // the runner waits for the period
	r.clk.Advance(15 * time.Second)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if sinks, _ := runner.Stats(); sinks[0].PeriodsSent == 1 {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the period did not go through: %+v", sinks[0])
		}
		time.Sleep(time.Millisecond)
	}
	if sinks, _ := runner.Stats(); sinks[0].Name != "elastic" || sinks[0].Errors != 0 {
		t.Errorf("target: %+v", sinks[0])
	}

	byDataset := map[string][]map[string]any{}
	for _, d := range es.taken() {
		dataset, _ := docField(d, "event.dataset")
		byDataset[fmt.Sprintf("%v %v", d["_stream"], dataset)] = append(byDataset[fmt.Sprintf("%v %v", d["_stream"], dataset)], d)
		if name, _ := docField(d, "kafka.cluster.name"); name != "demo" {
			t.Errorf("a document of the cluster %v", name)
		}
	}
	for _, key := range []string{"kc-metrics koncierge.cluster", "kc-metrics koncierge.broker", "kc-metrics koncierge.topic", "kc-metrics koncierge.group",
		"kc-metrics kafka.partition", "kc-metrics kafka.consumergroup", "kc-lag koncierge.lag"} {
		if len(byDataset[key]) == 0 {
			t.Errorf("no document in %s", key)
		}
	}

	// The oracle is the API.
	same := func(what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: the document says %v, the API %v", what, got, want)
		}
	}
	for _, d := range byDataset["kc-metrics koncierge.topic"] {
		name, _ := docField(d, "kafka.topic.name")
		var list struct {
			Items []topicOut `json:"items"`
		}
		r.get("/api/v1/clusters/demo/topics?internal=true&q="+url.QueryEscape(name.(string)), &list)
		var o *topicOut
		for i := range list.Items {
			if list.Items[i].Name == name {
				o = &list.Items[i]
			}
		}
		if o == nil {
			t.Errorf("topic %v: not in the API", name)
			continue
		}
		size, _ := docField(d, "kafka.topic.size_bytes")
		partitions, _ := docField(d, "kafka.topic.partitions")
		same(fmt.Sprint("topic ", name, " size"), size, float64(orZero(o.Bytes)))
		same(fmt.Sprint("topic ", name, " partitions"), partitions, float64(o.Partitions))
		if o.Rate != nil {
			rate, _ := docField(d, "kafka.topic.produce_rate")
			same(fmt.Sprint("topic ", name, " rate"), rate, *o.Rate)
		}
	}

	// A document for each replica, the sizes of which add up to the size of the partition.
	type partKey struct {
		topic string
		id    float64
	}
	replicas, sizes := map[partKey]int{}, map[partKey]float64{}
	for _, d := range byDataset["kc-metrics kafka.partition"] {
		topic, _ := docField(d, "kafka.topic.name")
		id, _ := docField(d, "kafka.partition.id")
		k := partKey{topic.(string), id.(float64)}
		replicas[k]++
		if size, ok := docField(d, "kafka.partition.size_bytes"); ok {
			sizes[k] += size.(float64)
		}
	}
	checked := 0
	for _, d := range byDataset["kc-metrics koncierge.topic"] {
		name, _ := docField(d, "kafka.topic.name")
		var detail struct {
			Partitions []partitionOut `json:"partitions"`
		}
		if status := r.get("/api/v1/clusters/demo/topics/"+url.PathEscape(name.(string)), &detail); status != 200 {
			t.Fatalf("topic %v: %d", name, status)
		}
		for _, p := range detail.Partitions {
			k := partKey{name.(string), float64(p.ID)}
			same(fmt.Sprintf("partition %v/%d replicas", name, p.ID), replicas[k], max(len(p.Replicas), 1))
			same(fmt.Sprintf("partition %v/%d size", name, p.ID), sizes[k], float64(orZero(p.Size)))
			checked++
		}
	}
	if checked == 0 {
		t.Error("no partition was compared")
	}

	for _, d := range byDataset["kc-metrics koncierge.group"] {
		name, _ := docField(d, "kafka.consumergroup.id")
		var list struct {
			Items []groupOut `json:"items"`
		}
		r.get("/api/v1/clusters/demo/groups?q="+url.QueryEscape(name.(string)), &list)
		for _, o := range list.Items {
			if o.Name != name {
				continue
			}
			state, _ := docField(d, "kafka.consumergroup.state")
			same(fmt.Sprint("group ", name, " state"), state, o.State)
			if lag, ok := docField(d, "kafka.consumergroup.lag_sum"); ok && o.Lag != nil {
				same(fmt.Sprint("group ", name, " lag"), lag, float64(*o.Lag))
			}
		}
	}
}
