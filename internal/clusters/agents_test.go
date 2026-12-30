package clusters

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/source"
)

const agentsYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: agents\n    metrics: {sim: true, source: jolokia}\n    hosts: {sim: true}\n"

// runAgents reads the cluster as the collector does, and its agents once a minute, n times.
func (r *rig) runAgents(n int) {
	r.t.Helper()
	for i := 0; i < n; i++ {
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
		r.c.coll.CollectBrokerAgents(r.ctx)
		r.c.coll.CollectHostAgents(r.ctx)
		r.clk.Advance(time.Minute)
	}
}

func (r *rig) issueKinds() map[string]issueOut {
	r.t.Helper()
	out := map[string]issueOut{}
	for _, it := range r.issues(0) {
		out[it.Kind] = it
	}
	return out
}

type metricRow struct {
	Metric  string   `json:"metric"`
	Item    string   `json:"item"`
	Unit    string   `json:"unit"`
	Value   *float64 `json:"value"`
	Avg     *float64 `json:"avg_15m"`
	Trend   string   `json:"trend"`
	Missing bool     `json:"missing"`
}

type metricsAnswer struct {
	At     int64 `json:"at"`
	Live   bool  `json:"live"`
	Source string
	State  *struct {
		OK      bool     `json:"ok"`
		Error   string   `json:"error"`
		Since   int64    `json:"since"`
		Missing []string `json:"missing"`
		Brokers []int32  `json:"brokers"`
	} `json:"state"`
	Items   []metricRow `json:"items"`
	Lacking []metricRow `json:"lacking"`
}

func (a metricsAnswer) row(metric, item string) *metricRow {
	for i := range a.Items {
		if a.Items[i].Metric == metric && a.Items[i].Item == item {
			return &a.Items[i]
		}
	}
	return nil
}

func TestTheAgentsAreInTheProblemsOfTheCluster(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(8)
	got := r.issueKinds()
	for kind, want := range map[string]struct {
		severity string
		total    int
	}{
		"agent_silent":              {"warn", 1},
		"host_agent_silent":         {"warn", 1},
		"request_threads_saturated": {"severe", 1},
		"disk_full":                 {"warn", 1}, // the file system of kafka-b is the disk of broker 5: one problem, the broker's
	} {
		it, ok := got[kind]
		if !ok || it.Severity != want.severity || it.Total != want.total || it.ID != kind {
			t.Errorf("%s: %+v (%v)", kind, it, ok)
		}
	}
	if it, ok := got["host_disk_full"]; ok {
		t.Errorf("the file system of broker 5 is told twice: %+v", it)
	}
	if s := got["agent_silent"]; !strings.Contains(s.Detail, "connection refused") || s.Since == 0 {
		t.Errorf("silent: %+v", s)
	}
	// They are the live view's: a date in the past has no state of the agents to tell.
	var past struct {
		Items []issueOut `json:"items"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/issues?at=%d", r.clk.Now().Add(-5*time.Minute).UnixMilli()), &past); status != 200 {
		t.Fatalf("issues at a date: %d", status)
	}
	for _, it := range past.Items {
		if strings.Contains(it.Kind, "agent") || it.Kind == "request_threads_saturated" || it.Kind == "host_disk_full" {
			t.Errorf("a problem of the agents at a past date: %+v", it)
		}
	}

	// The agent that was silent answers again: the problem goes at the next reading.
	r.sim.SetAgentSilent(3, false)
	r.runAgents(1)
	if _, still := r.issueKinds()["agent_silent"]; still {
		t.Error("the agent of broker 3 answers, and is still a problem")
	}
	// And one that stops is one.
	r.sim.SetAgentSilent(7, true)
	r.runAgents(1)
	if it, ok := r.issueKinds()["agent_silent"]; !ok || it.Total != 1 {
		t.Errorf("broker 7: %+v", it)
	}
}

func TestTheMetricsOfABrokerAndTheirTrend(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(40)
	var a metricsAnswer
	if status := r.get("/api/v1/clusters/demo/brokers/1/metrics", &a); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !a.Live || a.Source != "jolokia" || a.State == nil || !a.State.OK {
		t.Fatalf("%+v", a)
	}
	if len(a.Items) != 34 {
		t.Errorf("%d metrics", len(a.Items))
	}
	for _, name := range []string{"bytes_in", "bytes_out", "messages_in", "request_handler_idle", "network_idle", "produce_mean_ms", "heap_used_bytes", "process_cpu"} {
		row := a.row(name, "")
		if row == nil || row.Value == nil || row.Avg == nil || row.Trend == "" || row.Unit == "" {
			t.Errorf("%s: %+v", name, row)
		}
	}
	// A percentile has a value and a trend, and no mean: a mean of percentiles is no percentile.
	if row := a.row("produce_p99_ms", ""); row == nil || row.Value == nil || row.Avg != nil || row.Trend == "" {
		t.Errorf("produce_p99_ms: %+v", row)
	}
	if idle := *a.row("request_handler_idle", "").Value; idle < 0.5 || idle > 1 {
		t.Errorf("idle %v", idle)
	}
	// The election meter is absent from a KRaft node, said missing rather than zero.
	if row := a.row("leader_elections", ""); row == nil || row.Value != nil || row.Avg != nil {
		t.Errorf("leader_elections: %+v", row)
	}
	// Broker 2 has no CPU and says so.
	var two metricsAnswer
	r.get("/api/v1/clusters/demo/brokers/2/metrics", &two)
	if row := two.row("process_cpu", ""); row == nil || row.Value != nil || !row.Missing {
		t.Errorf("process_cpu of broker 2: %+v", row)
	}
	// Broker 3 is silent: its state says why, and it has no value.
	var three metricsAnswer
	if status := r.get("/api/v1/clusters/demo/brokers/3/metrics", &three); status != 200 || three.State == nil || three.State.OK || three.State.Error == "" {
		t.Errorf("broker 3: %d %+v", status, three.State)
	}
	if row := three.row("bytes_in", ""); row == nil || row.Value != nil {
		t.Errorf("broker 3: %+v", row)
	}

	// At a date in the past the series answer, without the state of the moment.
	at := r.clk.Now().Add(-20 * time.Minute)
	var past metricsAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/metrics?at=%d", at.UnixMilli()), &past); status != 200 {
		t.Fatalf("status %d", status)
	}
	if past.Live || past.State != nil || past.row("bytes_in", "").Value == nil || past.At != at.UnixMilli() {
		t.Errorf("%+v", past)
	}
	// Before the first reading there is nothing to say of that date.
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/1/metrics?at=%d", t0.Add(-24*time.Hour).UnixMilli()), nil); status != 404 {
		t.Errorf("before the readings: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/99/metrics", nil); status != 404 {
		t.Errorf("an unknown broker: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/x/metrics", nil); status != 400 {
		t.Errorf("a broker that is not a number: %d", status)
	}
}

func TestTheMetricsOfAHost(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(40)
	var a metricsAnswer
	if status := r.get("/api/v1/clusters/demo/hosts/kafka-b/metrics", &a); status != 200 {
		t.Fatalf("status %d", status)
	}
	if a.State == nil || !a.State.OK || !slices.Equal(a.State.Brokers, []int32{5, 6, 7, 8}) {
		t.Fatalf("%+v", a.State)
	}
	for _, c := range [][2]string{{"cpu_busy", ""}, {"memory_used_ratio", ""}, {"fs_used_ratio", "/"}, {"fs_used_ratio", "/data/broker-5"}, {"disk_written_bytes", "nvme0n1"}, {"net_transmit_bytes", "eth0"}} {
		row := a.row(c[0], c[1])
		if row == nil || row.Value == nil || row.Trend == "" {
			t.Errorf("%v: %+v", c, row)
		}
	}
	if used := *a.row("fs_used_ratio", "/data/broker-5").Value; used < 0.9 {
		t.Errorf("used %v", used)
	}
	if a.row("cpu_busy_seconds", "") != nil {
		t.Error("the raw seconds of the CPU are not a metric")
	}
	// The free blocks of a file system are one, as the export needs them for the bytes used.
	if row := a.row("fs_free_bytes", "/"); row == nil || row.Value == nil || *row.Value <= 0 {
		t.Errorf("fs_free_bytes: %+v", row)
	}
	// The silent host has a state and no value.
	var c metricsAnswer
	if status := r.get("/api/v1/clusters/demo/hosts/kafka-c/metrics", &c); status != 200 || c.State == nil || c.State.OK || len(c.Items) != 0 {
		t.Errorf("kafka-c: %d %+v", status, c)
	}
	if status := r.get("/api/v1/clusters/demo/hosts/nowhere/metrics", nil); status != 404 {
		t.Errorf("an unknown host: %d", status)
	}
}

func TestAClusterWithoutAgentsSaysSo(t *testing.T) {
	r := newRig(t)
	r.run(4)
	for _, path := range []string{"/api/v1/clusters/demo/brokers/1/metrics", "/api/v1/clusters/demo/hosts/kafka-a/metrics"} {
		var e struct{ Code string }
		resp, err := httpGetJSON(r, path, &e)
		if err != nil || resp != 404 || e.Code != "no_metrics" {
			t.Errorf("%s: %d %v %+v", path, resp, err, e)
		}
	}
	var a agentsOut
	if status := r.get("/api/v1/clusters/demo/agents", &a); status != 200 || a.Brokers.On || a.Hosts.On || len(a.Brokers.Items) != 0 || len(a.Hosts.Items) != 0 {
		t.Errorf("%d %+v", status, a)
	}
}

func TestTheAgentsListSaysWhoAnswers(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3)
	var a agentsOut
	if status := r.get("/api/v1/clusters/demo/agents", &a); status != 200 || !a.Brokers.On || !a.Hosts.On || a.Brokers.Source != "jolokia" {
		t.Fatalf("%d %+v", status, a)
	}
	answering, silent := 0, []string{}
	for _, b := range a.Brokers.Items {
		if b.OK {
			answering++
		} else {
			silent = append(silent, b.Name)
		}
	}
	if answering != 11 || !slices.Equal(silent, []string{"3"}) {
		t.Errorf("%d answer, silent %v", answering, silent)
	}
	if len(a.Hosts.Items) != 3 || a.Hosts.Items[2].Name != "kafka-c" || a.Hosts.Items[2].OK || !slices.Equal(a.Hosts.Items[2].Brokers, []int32{9, 10, 11, 12}) {
		t.Errorf("%+v", a.Hosts.Items)
	}
}

// The curve of a metric is read as the other curves, in the unit of the metric.
func TestTheCurveOfAMetric(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(60)
	to := r.clk.Now().UnixMilli()
	var c struct {
		Points []struct {
			T int64
			V float64
		}
	}
	q := url.Values{"kind": {"broker_metric"}, "key": {"1|network_idle"}, "from": {fmt.Sprint(to - 3_600_000)}, "to": {fmt.Sprint(to)}}
	if status := r.get("/api/v1/clusters/demo/curve?"+q.Encode(), &c); status != 200 {
		t.Fatalf("status %d", status)
	}
	if len(c.Points) < 50 {
		t.Fatalf("%d points", len(c.Points))
	}
	for _, p := range c.Points {
		if p.V < 0.9 || p.V > 1 {
			t.Errorf("an idle ratio of %v at %d (thousandths shown as such)", p.V, p.T)
		}
	}
	q = url.Values{"kind": {"host_metric"}, "key": {"kafka-b|fs_used_ratio|/data/broker-5"}, "from": {fmt.Sprint(to - 3_600_000)}, "to": {fmt.Sprint(to)}}
	c.Points = nil
	if status := r.get("/api/v1/clusters/demo/curve?"+q.Encode(), &c); status != 200 || len(c.Points) == 0 || math.Abs(c.Points[len(c.Points)-1].V-0.92) > 0.01 {
		t.Errorf("host curve: %d %+v", status, c.Points)
	}
	// Beyond the retention of the minute series, the five minutes ones answer: a window of ten
	// days has points all the same, and a kind that does not exist is refused.
	q.Set("from", fmt.Sprint(to-10*24*3_600_000))
	c.Points = nil
	if status := r.get("/api/v1/clusters/demo/curve?"+q.Encode(), &c); status != 200 || len(c.Points) == 0 {
		t.Errorf("ten days: %d %d points", status, len(c.Points))
	}
	if status := r.get("/api/v1/clusters/demo/curve?kind=nothing&key=x", nil); status != 400 {
		t.Errorf("an unknown kind: %d", status)
	}
}

// httpGetJSON reads the answer of any status as JSON, which r.get does for a 200 only.
func httpGetJSON(r *rig, path string, v any) (int, error) {
	resp, err := http.Get(r.http.URL + path)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	return resp.StatusCode, json.Unmarshal(b, v)
}

// The list of the clusters says which read agents, so that the interface asks for their metrics only then; it says
// nothing of the others, as before.
func TestTheListOfClustersSaysWhichReadAgents(t *testing.T) {
	flag := func(yaml string) (present bool, raw string) {
		r := rigWith(t, yaml)
		var out struct {
			Items []map[string]any `json:"items"`
		}
		if status := r.get("/api/v1/clusters", &out); status != 200 || len(out.Items) != 1 {
			t.Fatalf("%d %+v", status, out)
		}
		_, present = out.Items[0]["agents"]
		return present, fmt.Sprint(out.Items[0]["agents"])
	}
	for yaml, want := range map[string]bool{
		"clusters:\n  - id: demo\n    sim: small\n":                                             false,
		"clusters:\n  - id: demo\n    sim: small\n    hosts: {map: {1: a}}\n":                   false,
		"clusters:\n  - id: demo\n    sim: small\n    metrics: {sim: true}\n":                   true,
		"clusters:\n  - id: demo\n    sim: small\n    hosts: {sim: true}\n":                     true,
		"clusters:\n  - id: demo\n    sim: small\n    hosts: {port: 9100}\n":                    true,
		"clusters:\n  - id: demo\n    sim: small\n    metrics: {source: jolokia, port: 8778}\n": true,
	} {
		if got, raw := flag(yaml); got != want || (got && raw != "true") {
			t.Errorf("%q: agents present %v (%s), want %v", yaml, got, raw, want)
		}
	}
}

// A machine that left the capture is no longer read, and has no state, but its series are kept: they say
// which metrics it had, at a date in the past and now, and nothing is a 404 while series exist.
func TestTheMetricsOfAHostThatLeftComeFromTheSeries(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(40)
	past := r.clk.Now().Add(-10 * time.Minute).UnixMilli()
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.runAgents(3)
	var agents agentsOut
	if r.get("/api/v1/clusters/demo/agents", &agents); len(agents.Hosts.Items) != 2 {
		t.Fatalf("the machine that is down is still read: %+v", agents.Hosts.Items)
	}
	for what, path := range map[string]string{
		"at a past date": fmt.Sprintf("/api/v1/clusters/demo/hosts/kafka-b/metrics?at=%d", past),
		"now":            "/api/v1/clusters/demo/hosts/kafka-b/metrics",
	} {
		var a metricsAnswer
		if status := r.get(path, &a); status != 200 {
			t.Errorf("%s: status %d", what, status)
			continue
		}
		if a.State != nil {
			t.Errorf("%s: the state of an agent that is not read: %+v", what, a.State)
		}
		for _, c := range [][2]string{{"cpu_busy", ""}, {"memory_used_ratio", ""}, {"fs_used_ratio", "/"}, {"fs_used_ratio", "/data/broker-5"}, {"disk_written_bytes", "nvme0n1"}, {"net_receive_bytes", "eth0"}} {
			// Three minutes without a reading: the metric is still there, with its mean, and says nothing of now.
			if row := a.row(c[0], c[1]); row == nil || row.Avg == nil || (row.Value == nil) != (what == "now") {
				t.Errorf("%s: %v: %+v", what, c, row)
			}
		}
	}
	// What no series holds is unknown.
	if status := r.get("/api/v1/clusters/demo/hosts/nowhere/metrics", nil); status != 404 {
		t.Errorf("an unknown host: %d", status)
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/hosts/kafka-b/metrics?at=%d", t0.Add(-24*time.Hour).UnixMilli()), nil); status != 404 {
		t.Errorf("before the series: %d", status)
	}
}

func TestAFileSystemThatABrokerHoldsIsNotAProblemOfTheMachine(t *testing.T) {
	const total, usable = int64(1000), int64(80)
	key := func(m hostmetrics.Metric, item string) hostmetrics.Key { return hostmetrics.Key{Metric: m, Item: item} }
	host := func(size, avail float64) collector.HostAgent {
		return collector.HostAgent{Brokers: []int32{5}, Values: map[hostmetrics.Key]float64{
			key(collector.HostFSUsed, "/data"): 0.92, key(hostmetrics.FSSize, "/data"): size, key(hostmetrics.FSAvail, "/data"): avail,
			key(collector.HostFSUsed, "/"): 0.92, key(hostmetrics.FSSize, "/"): 5000, key(hostmetrics.FSAvail, "/"): 400,
		}}
	}
	muteHost := func(h collector.HostAgent) collector.HostAgent { h.Tried, h.OK = true, false; return h }
	noSize := host(0, 0)
	delete(noSize.Values, key(hostmetrics.FSSize, "/data"))
	delete(noSize.Values, key(hostmetrics.FSAvail, "/data"))
	dir := func(path string, total, usable int64) *source.Topology {
		return &source.Topology{LogDirs: []source.LogDir{{Broker: 5, Dir: path, Total: total, Usable: usable}}}
	}
	for _, c := range []struct {
		name  string
		topo  *source.Topology
		host  collector.HostAgent
		mount string
		want  bool
	}{
		{"by the size, the same path", dir("/data/kafka", total, usable), host(1000, 85), "/data", true},
		{"by the path, the size not read", dir("/data/kafka", total, usable), noSize, "/data", true},
		{"the path under a root of another size", dir("/data/kafka", total, usable), host(1000, 85), "/", false},
		{"by the size, the paths differing", dir("/var/lib/kafka", total, usable), host(1000, 85), "/data", true},
		{"another total", dir("/var/lib/kafka", total, usable), host(2000, 160), "/data", false},
		{"another free share", dir("/var/lib/kafka", total, usable), host(1000, 400), "/data", false},
		{"the broker does not say its size", dir("/data/kafka", 0, 0), host(1000, 80), "/data", false},
		{"a broker of another machine", &source.Topology{LogDirs: []source.LogDir{{Broker: 9, Dir: "/data/kafka", Total: total, Usable: usable}}}, host(1000, 80), "/data", false},
		{"no topology", nil, host(1000, 80), "/data", false},
		{"a mute machine, an old free share", dir("/var/lib/kafka", total, usable), muteHost(host(1000, 400)), "/data", true},
		{"a mute machine, another total", dir("/var/lib/kafka", total, usable), muteHost(host(2000, 160)), "/data", false},
	} {
		if got := brokerHoldsFS(c.topo, c.host, c.mount); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTheObjectiveJudgesTheMountOfALogDirectoryOnly(t *testing.T) {
	key := func(m hostmetrics.Metric, item string) hostmetrics.Key { return hostmetrics.Key{Metric: m, Item: item} }
	host := collector.HostAgent{Brokers: []int32{5}, Values: map[hostmetrics.Key]float64{
		key(collector.HostFSUsed, "/"): 0.78, key(hostmetrics.FSSize, "/"): 1000,
		key(collector.HostFSUsed, "/var"): 0.78, key(hostmetrics.FSSize, "/var"): 500,
	}}
	dir := func(path string, total int64) *source.Topology {
		return &source.Topology{LogDirs: []source.LogDir{{Broker: 5, Dir: path, Total: total, Usable: 1}}}
	}
	for _, c := range []struct {
		name, mount string
		topo        *source.Topology
		want        float64
	}{
		{"the root holds the directory", "/", dir("/kafka", 1000), 0.7},
		{"the same, the size of the directory not read", "/", dir("/kafka", 0), 0.7},
		{"another mount of the machine", "/var", dir("/kafka", 1000), 0},
		{"a broker in a container names its own path", "/var", dir("/var/lib/kafka/data", 2000), 0},
	} {
		if got := logDirLimit(c.topo, host, c.mount, 0.7); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
