//go:build bench

package recette

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The trial of the v9 on a real Elasticsearch 8.19 (security on, HTTPS with the CA of the node), played by
// recette/pass-elastic.sh: Koncierge exports a simulated cluster whose agents of metrics are simulated too,
// with the account of a user that holds only the privileges it needs (no superuser), and
//   - the three templates are installed in their version 3 and the data streams are time series;
//   - the documents kafka.broker.* and system.* are accepted, with the values the API of Koncierge gives;
//   - the policy of the lifecycle is given a short rollover by that same user, and the data stream rolls over
//     by itself while Koncierge goes on writing: not a document lost nor written twice.
// The oracles are Elasticsearch itself (the documents, the lifecycle explained) and Koncierge's counters
// (koncierge_export_docs_total...) and API.

const (
	esContainer = "kc-es-trial"
	esHostPort  = "29290"
)

type esTrial struct {
	t      *testing.T
	dir    string
	cl     *http.Client
	url    string
	root   string // the password of the user elastic
	userPW string // the password of the user koncierge
}

func (e *esTrial) do(method, path string, body any) (int, []byte) {
	return e.doAs("elastic", e.root, method, path, body)
}

func (e *esTrial) doAs(user, pw, method, path string, body any) (int, []byte) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.url+path, rd)
	if err != nil {
		e.t.Fatal(err)
	}
	req.SetBasicAuth(user, pw)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.cl.Do(req)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// search runs a search and decodes the answer.
func (e *esTrial) search(index string, body any, v any) {
	e.t.Helper()
	status, raw := e.do("POST", "/"+index+"/_search", body)
	if status != 200 || json.Unmarshal(raw, v) != nil {
		e.t.Fatalf("search %s: %d %.300s", index, status, raw)
	}
}

func esUpTrial(t *testing.T, image string) *esTrial {
	t.Helper()
	exec.Command("docker", "rm", "-fv", esContainer).Run()
	dir := t.TempDir()
	raw := make([]byte, 9)
	rand.Read(raw)
	e := &esTrial{t: t, dir: dir, url: "https://localhost:" + esHostPort, root: "kc-" + hex.EncodeToString(raw)}
	rand.Read(raw)
	e.userPW = "kc-" + hex.EncodeToString(raw)
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "30", esContainer).CombinedOutput()
			t.Logf("docker logs %s:\n%s", esContainer, out)
		}
		exec.Command("docker", "rm", "-fv", esContainer).Run()
	})
	if out, err := exec.Command("docker", "run", "-d", "--pull=never", "--name", esContainer, "-p", "127.0.0.1:"+esHostPort+":9200",
		"-e", "discovery.type=single-node", "-e", "ES_JAVA_OPTS=-Xms512m -Xmx512m", "-e", "ELASTIC_PASSWORD="+e.root, "-e", "xpack.ml.enabled=false",
		image).CombinedOutput(); err != nil {
		t.Fatalf("run Elasticsearch: %v\n%s", err, out)
	}
	// The node makes a CA of its own at its first start.
	ca := filepath.Join(dir, "http_ca.crt")
	waitFor(t, "the CA of the node", 180*time.Second, func() bool {
		return exec.Command("docker", "cp", esContainer+":/usr/share/elasticsearch/config/certs/http_ca.crt", ca).Run() == nil
	})
	pem, err := os.ReadFile(ca)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		t.Fatalf("the CA of the node is not a certificate: %.100s", pem)
	}
	e.cl = &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	waitFor(t, "the node", 240*time.Second, func() bool {
		status, raw := e.do("GET", "/_cluster/health?wait_for_status=yellow&timeout=1s", nil)
		return status == 200 && regexp.MustCompile(`"status":"(yellow|green)"`).Match(raw)
	})
	return e
}

// scrape gives a counter or a gauge of the /metrics of Koncierge, the labels written as they are (target="elastic").
func scrape(t *testing.T, addr, name, labels string) float64 {
	t.Helper()
	resp, err := http.Get("http://" + addr + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	prefix := name
	if labels != "" {
		prefix += "{" + labels + "} "
	} else {
		prefix += " "
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, prefix) {
			v, _ := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(line, prefix)), 64)
			return v
		}
	}
	return 0
}

func TestElasticsearchHTTPSAndRollover(t *testing.T) {
	image := env("KC_ES_IMAGE", "docker.elastic.co/elasticsearch/elasticsearch:8.19.23")
	e := esUpTrial(t, image)
	_, raw := e.do("GET", "/", nil)
	var info struct {
		Version struct {
			Number string `json:"number"`
		} `json:"version"`
	}
	json.Unmarshal(raw, &info)
	t.Logf("fact: Elasticsearch %s, HTTPS with the CA of the node, security on", info.Version.Number)

	// A user that holds what Koncierge needs and nothing else: not a superuser.
	if status, raw := e.do("PUT", "/_security/role/koncierge-export", map[string]any{
		"cluster": []string{"monitor", "manage_ilm", "manage_index_templates"},
		"indices": []map[string]any{{"names": []string{"koncierge-*"}, "privileges": []string{"auto_configure", "create_index", "create_doc", "view_index_metadata"}}},
	}); status != 200 {
		t.Fatalf("role: %d %s", status, raw)
	}
	if status, raw := e.do("PUT", "/_security/user/koncierge", map[string]any{"password": e.userPW, "roles": []string{"koncierge-export"}}); status != 200 {
		t.Fatalf("user: %d %s", status, raw)
	}
	if status, _ := e.doAs("koncierge", e.userPW, "GET", "/_cluster/health", nil); status != 200 {
		t.Fatalf("the user koncierge cannot read the health: %d", status)
	}
	if status, _ := e.doAs("koncierge", e.userPW, "GET", "/_security/user", nil); status != 403 {
		t.Fatalf("the user koncierge is not limited: %d", status)
	}
	pwFile := filepath.Join(e.dir, "es.pw")
	os.WriteFile(pwFile, []byte(e.userPW), 0o600)

	// Koncierge, on a simulated cluster whose agents are simulated, exporting every 15 s.
	top := fmt.Sprintf(`auth:
  mode: none
export:
  interval: 15s
  elastic:
    urls: [%s]
    username: koncierge
    password_file: %s
    ca_file: %s
`, e.url, pwFile, filepath.Join(e.dir, "http_ca.crt"))
	// agents has the metrics of the agents (their scenario moves: an agent is absent for a while); small is steady, and tells
	// whether every period is whole.
	clusters := "  - {id: agents, name: Agents, sim: agents, metrics: {sim: true}, hosts: {sim: true}}\n  - {id: small, name: Small, sim: small}\n"
	s := start(t, top, clusters)
	sent := func() float64 { return scrape(t, s.addr, "koncierge_export_periods_sent_total", `target="elastic"`) }
	waitFor(t, "three periods to reach Elasticsearch", 150*time.Second, func() bool { return sent() >= 3 })

	// koncierge check, with the same account.
	cfg := s.path
	out, err := exec.Command(binary, "check", "-config", cfg).CombinedOutput()
	t.Logf("koncierge check:\n%s", out)
	if err != nil || !regexp.MustCompile(`(?m)^  ok +elastic\S* +reached and accepted`).Match(out) {
		t.Errorf("koncierge check does not say that Elasticsearch accepts the export (%v)", err)
	}

	// --- the setup: templates in their version 3, time series data streams, the lifecycle.
	status, raw := e.do("GET", "/_index_template/koncierge-*", nil)
	var tpls struct {
		Templates []struct {
			Name     string `json:"name"`
			Template struct {
				Version int `json:"version"`
			} `json:"index_template"`
		} `json:"index_templates"`
	}
	if status != 200 || json.Unmarshal(raw, &tpls) != nil {
		t.Fatalf("templates: %d %s", status, raw)
	}
	versions := map[string]int{}
	for _, tp := range tpls.Templates {
		versions[tp.Name] = tp.Template.Version
	}
	if len(versions) != 3 || versions["koncierge-metrics"] != 3 || versions["koncierge-lag"] != 3 || versions["koncierge-events"] != 3 {
		t.Errorf("the templates are %v, wanted the three in version 3", versions)
	}
	t.Logf("fact: the index templates put in place by Koncierge with the account of a user that is not a superuser: %v", versions)
	status, raw = e.do("GET", "/_data_stream/koncierge-*", nil)
	var streams struct {
		DataStreams []struct {
			Name      string `json:"name"`
			IndexMode string `json:"index_mode"`
			Indices   []struct {
				Name string `json:"index_name"`
			} `json:"indices"`
		} `json:"data_streams"`
	}
	if status != 200 || json.Unmarshal(raw, &streams) != nil {
		t.Fatalf("data streams: %d %s", status, raw)
	}
	modes := map[string]string{}
	for _, ds := range streams.DataStreams {
		modes[ds.Name] = ds.IndexMode
	}
	if modes["koncierge-metrics"] != "time_series" || modes["koncierge-lag"] != "time_series" || modes["koncierge-events"] != "standard" {
		t.Errorf("the data streams are %v", modes)
	}
	t.Logf("fact: data streams %v", modes)

	// --- the documents of the agents, in the time series, equal to what the API says.
	e.do("POST", "/_refresh", nil)
	var agg struct {
		Aggregations struct {
			D struct {
				Buckets []struct {
					Key   string `json:"key"`
					Count int    `json:"doc_count"`
				} `json:"buckets"`
			} `json:"d"`
		} `json:"aggregations"`
	}
	e.search("koncierge-metrics", map[string]any{"size": 0, "query": map[string]any{"term": map[string]any{"kafka.cluster.name": "agents"}},
		"aggs": map[string]any{"d": map[string]any{"terms": map[string]any{"field": "event.dataset", "size": 60}}}}, &agg)
	datasets := map[string]int{}
	for _, b := range agg.Aggregations.D.Buckets {
		datasets[b.Key] = b.Count
	}
	// The simulated hosts have a CPU, a memory and file systems; their disks and cards come with the probe below.
	for _, want := range []string{"kafka.broker", "system.cpu", "system.memory", "system.filesystem"} {
		if datasets[want] == 0 {
			t.Errorf("no document of the dataset %s in koncierge-metrics: %v", want, datasets)
		}
	}
	t.Logf("fact: documents by dataset after %d periods: %v", int(sent()), datasets)
	r := &esCompare{t: t, e: e, s: s}
	r.brokerDocsEqualTheAPI("agents")
	e.probe(filepath.Join(e.dir, "http_ca.crt"))

	// --- the lifecycle: the same user gives the policy a short rollover, and the stream rolls over by itself.
	if status, raw := e.do("PUT", "/_cluster/settings", map[string]any{"persistent": map[string]any{"indices.lifecycle.poll_interval": "5s"}}); status != 200 {
		t.Fatalf("poll interval: %d %s", status, raw)
	}
	status, raw = e.doAs("koncierge", e.userPW, "GET", "/_ilm/policy/koncierge-timeseries", nil)
	var pol map[string]struct {
		Policy map[string]any `json:"policy"`
	}
	if status != 200 || json.Unmarshal(raw, &pol) != nil {
		t.Fatalf("policy: %d %s", status, raw)
	}
	policy := pol["koncierge-timeseries"].Policy
	phases := policy["phases"].(map[string]any)
	hot := phases["hot"].(map[string]any)
	t.Logf("fact: the policy that Koncierge put in place: hot %v", hot["actions"])
	hot["actions"] = map[string]any{"rollover": map[string]any{"max_age": "40s"}}
	if status, raw := e.doAs("koncierge", e.userPW, "PUT", "/_ilm/policy/koncierge-timeseries", map[string]any{"policy": policy}); status != 200 {
		t.Fatalf("a short rollover given by the user koncierge: %d %s", status, raw)
	}
	begin := time.Now()
	e.lifecycleNeedsManage()
	begin = time.Now()
	backing := func() []string {
		_, raw := e.do("GET", "/_data_stream/koncierge-metrics", nil)
		var ds struct {
			DataStreams []struct {
				Indices []struct {
					Name string `json:"index_name"`
				} `json:"indices"`
			} `json:"data_streams"`
		}
		json.Unmarshal(raw, &ds)
		var names []string
		for _, d := range ds.DataStreams {
			for _, i := range d.Indices {
				names = append(names, i.Name)
			}
		}
		return names
	}
	before := len(backing())
	// An index that went to ERROR keeps, when it is retried, the policy as it was when it entered its phase: whether the short
	// rollover that was put meanwhile applies is what this finds out; if it does not within 75 s, the policy is put again.
	applied := false
	for end := time.Now().Add(75 * time.Second); time.Now().Before(end) && !applied; time.Sleep(3 * time.Second) {
		applied = len(backing()) > before
	}
	if !applied {
		if status, raw := e.doAs("koncierge", e.userPW, "PUT", "/_ilm/policy/koncierge-timeseries", map[string]any{"policy": policy}); status != 200 {
			t.Fatalf("the policy put again by the user koncierge: %d %s", status, raw)
		}
		t.Logf("fact: no rollover in the 75 s after the lifecycle left ERROR: the indices were still on the policy of 1 day, the short one was put again")
	} else {
		t.Logf("fact: the lifecycle that left ERROR applied the short policy put meanwhile: it rolled the stream over by itself")
	}
	waitFor(t, "the data stream to roll over by its lifecycle", 3*time.Minute, func() bool { return len(backing()) > before })
	t.Logf("fact: the lifecycle (rollover at 40 s, checked every 5 s) rolled koncierge-metrics over in %v, Koncierge writing every 15 s: %v", time.Since(begin).Round(time.Second), backing())
	// A rollover asked for by hand, while it writes.
	if status, raw := e.do("POST", "/koncierge-metrics/_rollover", nil); status != 200 {
		t.Errorf("rollover by hand: %d %s", status, raw)
	}
	// A time series routes a document to the backing index whose time range holds its date: the new index starts where the
	// previous one ends (index.look_ahead_time, 2 hours after its creation), so the writes go on in the previous index and the
	// new one stays empty until then, and does not roll over for it holds no document (min_docs). Told by the count by index.
	sent0 := sent()
	waitFor(t, "periods after the rollovers", 120*time.Second, func() bool { return sent() >= sent0+2 })
	e.do("POST", "/_refresh", nil)
	var perIndex struct {
		Aggregations struct {
			I struct {
				Buckets []struct {
					Key   string `json:"key"`
					Count int    `json:"doc_count"`
				} `json:"buckets"`
			} `json:"i"`
		} `json:"aggregations"`
	}
	e.search("koncierge-metrics", map[string]any{"size": 0, "aggs": map[string]any{"i": map[string]any{"terms": map[string]any{"field": "_index", "size": 20}}}}, &perIndex)
	var counts []string
	for _, b := range perIndex.Aggregations.I.Buckets {
		counts = append(counts, fmt.Sprintf("%s: %d", strings.TrimPrefix(b.Key, ".ds-koncierge-metrics-"), b.Count))
	}
	slices.Sort(counts)
	t.Logf("fact: documents by backing index after the rollovers (a time series writes on in the previous index until its end time, 2 hours after its creation): %v", counts)
	// Let a few periods go through the new write index, then take the figures between two periods.
	start := sent()
	waitFor(t, "periods after the rollovers", 120*time.Second, func() bool { return sent() >= start+3 })
	var docsBefore, docsAfter, dupBefore, dupAfter, rejBefore, rejAfter float64
	var count int
	waitFor(t, "a count of the documents between two periods", 120*time.Second, func() bool {
		e.do("POST", "/_refresh", nil)
		docsBefore, dupBefore, rejBefore = scrape(t, s.addr, "koncierge_export_docs_total", `target="elastic"`), scrape(t, s.addr, "koncierge_export_docs_duplicate_total", `target="elastic"`), scrape(t, s.addr, "koncierge_export_docs_rejected_total", `target="elastic"`)
		var c struct {
			Count int `json:"count"`
		}
		_, raw := e.do("POST", "/koncierge-*/_count", map[string]any{"query": map[string]any{"bool": map[string]any{"must_not": []any{map[string]any{"term": map[string]any{"kafka.cluster.name": "probe"}}}}}})
		json.Unmarshal(raw, &c)
		count = c.Count
		docsAfter, dupAfter, rejAfter = scrape(t, s.addr, "koncierge_export_docs_total", `target="elastic"`), scrape(t, s.addr, "koncierge_export_docs_duplicate_total", `target="elastic"`), scrape(t, s.addr, "koncierge_export_docs_rejected_total", `target="elastic"`)
		return docsBefore == docsAfter
	})
	t.Logf("fact: Elasticsearch holds %d documents (all koncierge-* streams), Koncierge counts %.0f taken, %.0f duplicates, %.0f refused", count, docsAfter, dupAfter, rejAfter)
	if int(docsAfter) != count || dupBefore != 0 || dupAfter != 0 || rejBefore != 0 || rejAfter != 0 {
		t.Errorf("Elasticsearch holds %d documents, Koncierge counts %.0f taken, %.0f duplicates, %.0f refused", count, docsAfter, dupAfter, rejAfter)
	}

	// Every period is whole: the same documents by dataset in each, across the rollovers.
	var per struct {
		Aggregations struct {
			T struct {
				Buckets []struct {
					Key string `json:"key_as_string"`
					D   struct {
						Buckets []struct {
							Key   string `json:"key"`
							Count int    `json:"doc_count"`
						} `json:"buckets"`
					} `json:"d"`
				} `json:"buckets"`
			} `json:"t"`
		} `json:"aggregations"`
	}
	e.search("koncierge-metrics", map[string]any{"size": 0, "query": map[string]any{"term": map[string]any{"kafka.cluster.name": "small"}}, "aggs": map[string]any{"t": map[string]any{
		"terms": map[string]any{"field": "@timestamp", "size": 1000, "order": map[string]any{"_key": "asc"}},
		"aggs":  map[string]any{"d": map[string]any{"terms": map[string]any{"field": "event.dataset", "size": 60}}}}}}, &per)
	vectors := map[string]int{}
	var keys []string
	shape := map[string]string{}
	for _, b := range per.Aggregations.T.Buckets {
		var parts []string
		for _, d := range b.D.Buckets {
			if d.Key == "koncierge.problem" { // the problems come and go with the scenario
				continue
			}
			parts = append(parts, fmt.Sprintf("%s=%d", d.Key, d.Count))
		}
		slices.Sort(parts)
		shape[b.Key] = strings.Join(parts, " ")
		vectors[shape[b.Key]]++
		keys = append(keys, b.Key)
	}
	var mode string
	for v, n := range vectors {
		if n > vectors[mode] {
			mode = v
		}
	}
	odd := 0
	for i, k := range keys {
		if i == 0 || i == len(keys)-1 { // the first period has no rates yet, the last may be on its way
			continue
		}
		if shape[k] != mode {
			odd++
			t.Errorf("the period %s holds %s, the usual one %s", k, shape[k], mode)
		}
	}
	t.Logf("fact: %d periods in koncierge-metrics across %d backing indices, %d of them different from the usual one (%s)", len(keys), len(backing()), odd, mode)
	if len(keys) < 6 {
		t.Errorf("only %d periods in koncierge-metrics", len(keys))
	}

	// The lifecycle itself, explained by Elasticsearch: no step in error.
	status, raw = e.do("GET", "/koncierge-metrics/_ilm/explain", nil)
	var explain struct {
		Indices map[string]struct {
			Managed  bool   `json:"managed"`
			Phase    string `json:"phase"`
			Action   string `json:"action"`
			Step     string `json:"step"`
			FailedAt string `json:"failed_step"`
			Info     any    `json:"step_info"`
		} `json:"indices"`
	}
	if status != 200 || json.Unmarshal(raw, &explain) != nil {
		t.Fatalf("explain: %d %s", status, raw)
	}
	var states []string
	for _, name := range slices.Sorted(mapKeys(explain.Indices)) {
		x := explain.Indices[name]
		states = append(states, fmt.Sprintf("%s: managed %v %s/%s/%s", strings.TrimPrefix(name, ".ds-"), x.Managed, x.Phase, x.Action, x.Step))
		if x.Step == "ERROR" || x.FailedAt != "" {
			t.Errorf("the lifecycle of %s is in error: %+v", name, x)
		}
		if !x.Managed {
			t.Errorf("%s is not managed by a lifecycle policy", name)
		}
	}
	t.Logf("fact: the lifecycle of the backing indices, explained by Elasticsearch: %s", strings.Join(states, "; "))

	// Koncierge stops as asked: nothing is lost on the way, and it has written no password in its log.
	s.cmd.Process.Signal(syscall.SIGTERM)
	s.cmd.Wait()
	if strings.Contains(s.log.String(), e.userPW) || strings.Contains(s.log.String(), e.root) {
		t.Errorf("a password is in the log of Koncierge")
	}
	if hits, _, _ := scanFor(s.dataDir, []string{e.userPW, e.root}); len(hits) > 0 {
		t.Errorf("a password is in the data directory: %v", hits)
	}
	warnings := map[string]int{}
	for _, line := range strings.Split(s.log.String(), "\n") {
		if strings.Contains(line, "level=WARN") || strings.Contains(line, "level=ERROR") {
			warnings[regexp.MustCompile(`^time=\S+ `).ReplaceAllString(line, "")[:min(len(line)-35, 160)]]++
		}
	}
	for w, n := range warnings {
		t.Logf("fact: log of Koncierge: %d x %s", n, w)
	}
}

// esCompare compares the documents of Elasticsearch to the API of Koncierge.
type esCompare struct {
	t *testing.T
	e *esTrial
	s *server
}

// brokerDocsEqualTheAPI takes the latest period of kafka.broker documents and compares, for each broker, the
// fields to the metrics that the API gives at that very date.
func (r *esCompare) brokerDocsEqualTheAPI(cluster string) {
	t := r.t
	var hits struct {
		Hits struct {
			Hits []struct {
				Source map[string]any `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	r.e.search("koncierge-metrics", map[string]any{"size": 1, "sort": []any{map[string]any{"@timestamp": "desc"}},
		"query": map[string]any{"term": map[string]any{"event.dataset": "kafka.broker"}}}, &hits)
	if len(hits.Hits.Hits) == 0 {
		t.Fatalf("no kafka.broker document")
	}
	stamp, _ := hits.Hits.Hits[0].Source["@timestamp"].(string)
	var all struct {
		Hits struct {
			Hits []struct {
				Source map[string]any `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	r.e.search("koncierge-metrics", map[string]any{"size": 100, "query": map[string]any{"bool": map[string]any{"filter": []any{
		map[string]any{"term": map[string]any{"event.dataset": "kafka.broker"}}, map[string]any{"term": map[string]any{"@timestamp": stamp}},
		map[string]any{"term": map[string]any{"kafka.cluster.name": cluster}}}}}}, &all)
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		t.Fatalf("the date %q of the document: %v", stamp, err)
	}
	c := r.s.client()
	if len(all.Hits.Hits) > 0 { // a date in the running minute reads the finished minutes only (frozenEnd): wait for the minute to end
		kafka, _ := all.Hits.Hits[0].Source["kafka"].(map[string]any)
		broker, _ := kafka["broker"].(map[string]any)
		first, _ := broker["id"].(float64)
		waitFor(t, "the API to answer at the date of the period", 70*time.Second, func() bool {
			return c.get(fmt.Sprintf("/api/v1/clusters/%s/brokers/%d/metrics?at=%d", cluster, int(first), at.UnixMilli()), nil) == 200
		})
	}
	compared, fields := 0, 0
	for _, h := range all.Hits.Hits {
		kafka, _ := h.Source["kafka"].(map[string]any)
		broker, _ := kafka["broker"].(map[string]any)
		id := int(broker["id"].(float64))
		var m struct {
			Items []struct {
				Metric string   `json:"metric"`
				Value  *float64 `json:"value"`
			} `json:"items"`
		}
		if status := c.get(fmt.Sprintf("/api/v1/clusters/%s/brokers/%d/metrics?at=%d", cluster, id, at.UnixMilli()), &m); status != 200 {
			t.Errorf("broker %d: the API answers %d", id, status)
			continue
		}
		byMetric := map[string]float64{}
		for _, it := range m.Items {
			if it.Value != nil {
				byMetric[it.Metric] = *it.Value
			}
		}
		for metric, field := range map[string]string{"bytes_in": "net.in.bytes_per_sec", "messages_in": "messages_in", "under_replicated_partitions": "replication.under_replicated_partitions", "request_queue_size": "request.channel.queue.size", "produce_p99_ms": "request.produce.p99_ms"} {
			want, ok := byMetric[metric]
			if !ok {
				continue
			}
			var v any = broker
			for _, p := range strings.Split(field, ".") {
				m, _ := v.(map[string]any)
				v = m[p]
			}
			got, ok := v.(float64)
			if !ok {
				t.Errorf("broker %d: the document has no %s (the API says %s = %v)", id, field, metric, want)
				continue
			}
			fields++
			if math.Abs(got-want) > 0.002+1e-6*math.Abs(want) {
				t.Errorf("broker %d: kafka.broker.%s is %v in Elasticsearch, %s is %v in the API at the same date", id, field, got, metric, want)
			}
		}
		compared++
	}
	if compared == 0 || fields == 0 {
		t.Errorf("no broker compared (%d), no field (%d)", compared, fields)
	}
	t.Logf("fact: the kafka.broker documents of the period %s, %d brokers, %d fields, equal to the metrics that the API of Koncierge gives at that date", stamp, compared, fields)
}
