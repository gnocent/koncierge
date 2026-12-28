//go:build bench

package recette

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
)

// --- the clusters of Koncierge --------------------------------------------------------------------------------

// colCluster is a cluster of Koncierge on the bench, whose agents of the brokers are read as source says
// (prometheus or jolokia), with the settings of the agents in agent (indented by 6), and the node_exporters of the two
// hosts when hosts is true: the node 1 is on the host lab-a and the node 2 on lab-b, which names tell the address of (the
// brokers all announce localhost).
func colCluster(id, source, agent string, hosts bool, addr1, addr2 string) string {
	p1, p2 := colPorts[1], colPorts[2]
	port, port2 := p1.jmx, p2.jmx
	if source == "jolokia" {
		port, port2 = p1.jol, p2.jol
	}
	brokers1 := ""
	if addr1 != "" {
		brokers1 = fmt.Sprintf("1: \"%s\", ", addr1)
	}
	if addr2 == "" {
		addr2 = fmt.Sprintf("localhost:%d", port2)
	}
	y := fmt.Sprintf("  - id: %s\n    name: %s\n    bootstrap: [localhost:%d, localhost:%d]\n    metrics:\n      source: %s\n      port: %d\n      brokers: {%s2: \"%s\"}\n%s",
		id, id, p1.ext, p2.ext, source, port, brokers1, addr2, agent)
	if hosts {
		y += fmt.Sprintf("    hosts:\n      map: {1: lab-a, 2: lab-b}\n      names: {lab-a: \"localhost:%d\", lab-b: \"localhost:%d\"}\n", p1.node, p2.node)
	}
	return y
}

// colTaps makes the taps on the agents of the two nodes, reading them directly every second.
func (b *colBench) colTaps(ctx context.Context, caPEM []byte, user, pw string, secure bool) map[string]*colTap {
	taps := map[string]*colTap{}
	scheme := "http"
	if secure {
		scheme = "https"
	}
	plain := colHTTP(nil)
	tls := colHTTP(caPEM)
	for id := 1; id <= 2; id++ {
		id, p := id, colPorts[id]
		// A secure bench has a plain node (1) and a secure one (2); the host agents are always plain.
		sec := secure && id == 2
		sch, cl, u, w := "http", plain, "", ""
		if sec {
			sch, cl, u, w = scheme, tls, user, pw
		}
		taps[fmt.Sprintf("prom%d", id)] = &colTap{name: "prom", read: func() (map[string]float64, error) {
			return colPromRead(cl, fmt.Sprintf("%s://localhost:%d/metrics", sch, p.jmx), u, w)
		}}
		taps[fmt.Sprintf("jol%d", id)] = &colTap{name: "jol", read: func() (map[string]float64, error) {
			return colJolRead(cl, fmt.Sprintf("%s://localhost:%d/jolokia/", sch, p.jol), u, w, colWants())
		}}
		taps[fmt.Sprintf("node%d", id)] = &colTap{name: "node", read: func() (map[string]float64, error) {
			return colPromRead(plain, fmt.Sprintf("http://127.0.0.1:%d/metrics", p.node), "", "")
		}}
	}
	for _, tp := range taps {
		go tp.run(ctx)
	}
	return taps
}

// --- the comparison of the brokers --------------------------------------------------------------------------------

// directKey gives the series of the direct reading that holds a metric, and its rank among the sources.
func colDirectKey(tap *colTap, s colSpec, src string) (string, int) {
	if src == "prom" {
		for i, k := range s.prom {
			if tap.has(k) {
				return k, i
			}
		}
		return "", 0
	}
	for i, j := range s.jol {
		if tap.has(j.key()) {
			return j.key(), i
		}
	}
	return "", 0
}

// compareBroker compares the metrics that Koncierge gives of a broker with what its agent says when asked directly. A rate is
// compared to the rate between the two readings of the agent that surround the two dates of Koncierge's readings (a minute apart),
// a gauge to the span of what the agent said around the date.
func (r *colRun) compareBroker(cluster string, id int, src string) {
	r.compareBrokerTry(cluster, id, src, true)
}

// compareBrokerTry is compareBroker, which only tells the differences (and counts them) when final is false: the rate over the
// minute that follows the restart of a node moves with the leaders that come back, and a window apart by a few seconds gives
// another figure.
func (r *colRun) compareBrokerTry(cluster string, id int, src string, final bool) (mismatches int) {
	t := r.t
	t.Helper()
	fail := func(format string, args ...any) {
		mismatches++
		if final {
			t.Errorf(format, args...)
		} else {
			t.Logf("(to try again) "+format, args...)
		}
	}
	tap := r.taps[fmt.Sprintf("%s%d", src, id)]
	m := r.brokerMetrics(cluster, id, 0)
	byName := map[string]colItem{}
	for _, it := range m.Items {
		byName[it.Metric] = it
	}
	var report, uncovered []string
	compared := 0
	for _, s := range colSpecs {
		it, listed := byName[s.metric]
		key, rank := colDirectKey(tap, s, src)
		if key == "" {
			if listed && it.Value != nil {
				fail("[%s] broker %d: %s is %v in Koncierge, and the agent does not give it", cluster, id, s.metric, *it.Value)
			}
			continue
		}
		if !listed || it.Value == nil {
			fail("[%s] broker %d: the agent gives %s and Koncierge has no value", cluster, id, s.metric)
			continue
		}
		got, at := *it.Value, time.UnixMilli(it.At)
		detail, ok, covered := r.brokerWithin(src, id, s, key, rank, got, at)
		if !covered {
			uncovered = append(uncovered, s.metric)
			t.Logf("[%s] broker %d: %s: the direct readings do not cover the window of Koncierge's: %s", cluster, id, s.metric, detail)
			continue
		}
		if !ok {
			fail("[%s] broker %d: %s is %s", cluster, id, s.metric, detail)
		}
		compared++
		report = append(report, fmt.Sprintf("%s %.4g", s.metric, got))
	}
	if compared < 14 {
		fail("[%s] broker %d: only %d metrics compared; the direct readings did not cover the window of %d (%s)", cluster, id, compared, len(uncovered), strings.Join(uncovered, ", "))
	}
	if mismatches == 0 {
		t.Logf("fact: [%s] broker %d, %d metrics from %s equal to what the agent says when asked directly (rates over the same minute, gauges within the span around the date), the values of Koncierge: %s", cluster, id, compared, src, strings.Join(report, ", "))
	}
	return mismatches
}

// brokerWithin says whether a value that Koncierge gives of a metric of a broker at a date (in its API, its documents or its
// points) is what the agent said when asked directly: a rate over the minute that ends at the date, a gauge in the span of what
// the agent said around it. covered is false when the direct readings do not reach the window.
func (r *colRun) brokerWithin(src string, id int, s colSpec, key string, rank int, got float64, at time.Time) (detail string, ok, covered bool) {
	tap := r.taps[fmt.Sprintf("%s%d", src, id)]
	// The rate and the gauge need a direct reading later than the date of Koncierge's value.
	if last, ok := tap.after(at, colAfterWait); !ok {
		return fmt.Sprintf("the last direct reading is %s, the value is dated %s and no later reading came within %s",
			last.Format("15:04:05.000"), at.Format("15:04:05.000"), colAfterWait), true, false
	}
	switch s.kind {
	case "rate", "idle":
		v1, ok1 := tap.value(key, at)
		v0, ok0 := tap.value(key, at.Add(-time.Minute))
		if !ok1 || !ok0 {
			return "", true, false
		}
		want, tol := (v1-v0)/60, s.tol
		if s.kind == "idle" {
			want = (v1 - v0) / 60e9
			// Kafka 3.9 has one counter for every pool of the JVM: in combined mode it adds the pool of the controller.
			if rank == 1 && id == 1 && r.b.v39 {
				want /= 2
			}
		} else {
			tol = math.Max(tol, 0.12*math.Abs(want))
		}
		return fmt.Sprintf("%.4g, the agent says %.4g over the same minute (tolerance %.3g)", got, want, tol), math.Abs(got-want) <= tol, true
	default:
		lo, hi, n := tap.span(key, at.Add(-30*time.Second), at.Add(30*time.Second))
		if n == 0 {
			return "", true, false
		}
		lo, hi = lo-s.tol-0.1*math.Abs(lo), hi+s.tol+0.1*math.Abs(hi)
		return fmt.Sprintf("%.4g, the agent said between %.4g and %.4g around that date", got, lo, hi), got >= lo && got <= hi, true
	}
}

// --- the comparison of the hosts --------------------------------------------------------------------------------------

// near gives the reading of a tap nearest to a date.
func (c *colTap) near(at time.Time) colSnap {
	c.mu.Lock()
	defer c.mu.Unlock()
	best, bestD := colSnap{}, time.Duration(math.MaxInt64)
	for _, s := range c.snaps {
		d := s.at.Sub(at)
		if d < 0 {
			d = -d
		}
		if d < bestD {
			best, bestD = s, d
		}
	}
	return best
}

// within gives the readings of a tap between two dates.
func (c *colTap) within(from, to time.Time) []colSnap {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []colSnap
	for _, s := range c.snaps {
		if !s.at.Before(from) && !s.at.After(to) {
			out = append(out, s)
		}
	}
	return out
}

// colSum adds the series of a reading whose name starts with prefix, apart from those that hold one of the skipped texts.
func colSum(s colSnap, prefix string, skip ...string) float64 {
	var sum float64
next:
	for k, v := range s.vals {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		for _, x := range skip {
			if strings.Contains(k, x) {
				continue next
			}
		}
		sum += v
	}
	return sum
}

// colMount finds the series of a file system by its mount point in a reading, and says if there is exactly one.
func colMount(s colSnap, metric, mount string) (float64, bool) {
	var found []float64
	for k, v := range s.vals {
		if strings.HasPrefix(k, metric+"{") && strings.Contains(k, `mountpoint="`+mount+`"`) {
			found = append(found, v)
		}
	}
	if len(found) != 1 {
		return 0, false
	}
	return found[0], true
}

func (r *colRun) compareHost(cluster, host string, tap *colTap) {
	t := r.t
	t.Helper()
	m := r.hostMetrics(cluster, host, 0)
	var latest time.Time
	for _, it := range m.Items {
		if it.Value != nil && time.UnixMilli(it.At).After(latest) {
			latest = time.UnixMilli(it.At)
		}
	}
	if last, ok := tap.after(latest, colAfterWait); !ok && !latest.IsZero() {
		t.Logf("[%s] host %s: the last direct reading is %s, the latest value of Koncierge is dated %s and no later reading came within %s: the rates of the hosts are compared on the readings there are",
			cluster, host, last.Format("15:04:05.000"), latest.Format("15:04:05.000"), colAfterWait)
	}
	var report []string
	kinds := map[string]int{}
	for _, it := range m.Items {
		if it.Value == nil {
			continue
		}
		got, at := *it.Value, time.UnixMilli(it.At)
		before := at.Add(-time.Minute)
		s1 := tap.near(at)
		check := func(what string, want, tol float64) {
			kinds[it.Metric]++
			if math.Abs(got-want) > tol {
				t.Errorf("[%s] host %s: %s %s is %.5g in Koncierge, the node_exporter says %.5g (tolerance %.3g)", cluster, host, it.Metric, it.Item, got, want, tol)
			}
			if kinds[it.Metric] <= 2 {
				report = append(report, fmt.Sprintf("%s %s %.4g/%.4g", it.Metric, it.Item, got, want))
			}
		}
		// The date of a value is the start of its minute, and the reading fell somewhere in it: the value is the rate of the minute
		// that ended at that reading. On counters that go by bursts (the disk, the network of a machine), the minute that ends at the
		// date is another one: the value is held against the span of the minutes that end within that of the date, the nearest of it.
		rate := func(key string, tol, floor float64) {
			lo, hi := math.Inf(1), math.Inf(-1)
			for end := at; !end.After(at.Add(time.Minute)); end = end.Add(time.Second) {
				v1, ok1 := tap.value(key, end)
				v0, ok0 := tap.value(key, end.Add(-time.Minute))
				if ok1 && ok0 {
					lo, hi = math.Min(lo, (v1-v0)/60), math.Max(hi, (v1-v0)/60)
				}
			}
			if math.IsInf(lo, 1) {
				return
			}
			want := math.Min(math.Max(got, lo), hi)
			if v1, ok1 := tap.value(key, at); ok1 {
				if v0, ok0 := tap.value(key, before); ok0 && math.Abs(got-(v1-v0)/60) > math.Max(floor, tol*math.Abs((v1-v0)/60)) {
					t.Logf("[%s] host %s: %s %s is %.5g in Koncierge; the minute that ends at %s gives %.5g, those that end in the next one from %.5g to %.5g",
						cluster, host, it.Metric, it.Item, got, at.Format("15:04:05"), (v1-v0)/60, lo, hi)
				}
			}
			check("rate", want, math.Max(floor, tol*math.Abs(want)))
		}
		switch it.Metric {
		case "cpu_busy":
			busy := func(s colSnap) float64 {
				return colSum(s, "node_cpu_seconds_total{", `mode="idle"`, `mode="iowait"`)
			}
			total := func(s colSnap) float64 { return colSum(s, "node_cpu_seconds_total{") }
			if lo, hi, ok := tap.ratioSpan(busy, total, at, at.Add(time.Minute)); ok {
				check("cpu", math.Min(math.Max(got, lo), hi), 0.06)
			}
		case "cpu_cores":
			n := 0
			for k := range s1.vals {
				if strings.HasPrefix(k, "node_cpu_seconds_total{") && strings.Contains(k, `mode="idle"`) {
					n++
				}
			}
			check("cores", float64(n), 0)
		case "memory_used_ratio":
			// The memory of a WSL2 machine moves by gigabytes when its caches are given back: the span of what the node_exporter
			// said around the date, not one reading.
			lo, hi := math.Inf(1), math.Inf(-1)
			for _, s := range tap.within(at.Add(-45*time.Second), at.Add(45*time.Second)) {
				u := 1 - s.vals["node_memory_MemAvailable_bytes"]/s.vals["node_memory_MemTotal_bytes"]
				lo, hi = math.Min(lo, u), math.Max(hi, u)
			}
			if !math.IsInf(lo, 1) {
				want := math.Min(math.Max(got, lo), hi) // the nearest value of the span
				check("memory", want, 0.03)
			}
		case "memory_total_bytes":
			check("memory total", s1.vals["node_memory_MemTotal_bytes"], 0)
		case "fs_size_bytes":
			if v, ok := colMount(s1, "node_filesystem_size_bytes", it.Item); ok {
				check("fs size", v, 0)
			}
		case "fs_used_ratio":
			size, ok1 := colMount(s1, "node_filesystem_size_bytes", it.Item)
			free, ok2 := colMount(s1, "node_filesystem_free_bytes", it.Item)
			avail, ok3 := colMount(s1, "node_filesystem_avail_bytes", it.Item)
			if ok1 && ok2 && ok3 && (size-free)+avail > 0 {
				check("fs used", (size-free)/((size-free)+avail), 0.01)
			}
		case "disk_read_bytes":
			rate(fmt.Sprintf(`node_disk_read_bytes_total{device=%q}`, it.Item), 0.3, 60e3)
		case "disk_written_bytes":
			rate(fmt.Sprintf(`node_disk_written_bytes_total{device=%q}`, it.Item), 0.3, 200e3)
		case "disk_io_seconds":
			rate(fmt.Sprintf(`node_disk_io_time_seconds_total{device=%q}`, it.Item), 0.5, 0.25)
		case "net_receive_bytes":
			rate(fmt.Sprintf(`node_network_receive_bytes_total{device=%q}`, it.Item), 0.3, 40e3)
		case "net_transmit_bytes":
			rate(fmt.Sprintf(`node_network_transmit_bytes_total{device=%q}`, it.Item), 0.3, 40e3)
		}
	}
	for _, need := range []string{"cpu_busy", "memory_used_ratio", "fs_used_ratio", "disk_written_bytes", "net_transmit_bytes"} {
		if kinds[need] == 0 {
			t.Errorf("[%s] host %s: no %s compared", cluster, host, need)
		}
	}
	t.Logf("fact: [%s] host %s: %v values equal to the node_exporter's (the first two of each kind, Koncierge/node_exporter): %s", cluster, host, kinds, strings.Join(report, ", "))
}

// --- koncierge check ------------------------------------------------------------------------------------------------------

func (r *colRun) check(cluster string) (string, error) {
	out, err := exec.Command(binary, "check", "-config", r.s.path, "-cluster", cluster).CombinedOutput()
	var lines []string
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, "broker metrics") || strings.Contains(l, "host metrics") || strings.Contains(l, "partial:") {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	return strings.Join(lines, " | "), err
}

// --- Kafka's own count -------------------------------------------------------------------------------------------------------

// underReplicated counts the partitions led by a broker whose in-sync replicas are fewer than its replicas, as Kafka says it.
func (b *colBench) underReplicated(leader int32) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	md, err := b.adm.Metadata(ctx)
	if err != nil {
		return -1
	}
	n := 0
	for _, td := range md.Topics {
		for _, pd := range td.Partitions {
			if pd.Leader == leader && len(pd.ISR) < len(pd.Replicas) {
				n++
			}
		}
	}
	return n
}

// --- the test --------------------------------------------------------------------------------------------------------------------

// TestCollectOnARealKafka plays the trials of the collects. Phases: 1 the agents in the clear, compared to the direct
// readings, then exported (1b a broker that is paused, 1c a replay across changes of leader: collect_mute_test.go and
// collect_replay_test.go); 2 an agent that stops; 3 agents on https with a basic authentication.
func TestCollectOnARealKafka(t *testing.T) {
	b := colUp(t)
	b.startTraffic()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	b.startLoad(ctx)
	t.Logf("fact: image %s, Jolokia %s, jmx_exporter %s, node_exporter v1.8.2; the node 1 is a broker and a controller, the node 2 a broker only", b.image, b.jolokia, colJmxJar)

	r := &colRun{t: t, b: b, ctx: ctx}
	r.taps = b.colTaps(ctx, nil, "", "", false)
	waitFor(t, "the first readings of the agents", 60*time.Second, func() bool {
		for _, tp := range r.taps {
			if len(tp.snaps) == 0 {
				return false
			}
		}
		return true
	})
	r.exp = colExportTargets(t)

	// ---- phase 1: the agents in the clear.
	top := fmt.Sprintf("auth:\n  mode: none\nexport:\n  interval: 15s\n  otlp: {url: %s}\n  elastic: {urls: [%s], setup: false}\n", r.exp.ot.URL, r.exp.es.URL)
	// The agents of the node 2 are read through two proxies of the test, so that they can be made unreachable while the node lives.
	r.promProxy = colProxyTo(t, fmt.Sprintf("localhost:%d", colPorts[2].jmx))
	r.jolProxy = colProxyTo(t, fmt.Sprintf("localhost:%d", colPorts[2].jol))
	r.s = start(t, top, colCluster("prom", "prometheus", "", true, "", r.promProxy.addr())+colCluster("jol", "jolokia", "", false, "", r.jolProxy.addr()))
	r.c = r.s.client()
	r.c.http.Timeout = 2 * time.Minute
	r.plainAgents()
	r.exportedFigures()

	// ---- phase 1b: the broker 2 goes mute (docker pause), then comes back; phase 1c: a replay while the leaders change.
	// Both leave the bench with its two brokers alive and in sync, as the phase 2 takes it.
	r.mutedBroker()
	r.replayAcrossLeaderChanges()

	// The trials of the later steps go here, with the brokers, the traffic and r.s at hand.

	// ---- phase 2: the agents stop.
	r.silentAgents()

	// ---- phase 3: agents on https with a basic authentication.
	r.secureAgents()
}

func (r *colRun) plainAgents() {
	t := r.t
	t.Logf("--- phase 1: the agents in the clear")
	r.waitReadings("prom", false, 3)
	r.waitReadings("jol", false, 3)
	r.waitReadings("prom", true, 3)

	a := r.agents("prom")
	if !a.Brokers.On || a.Brokers.Source != "prometheus" || len(a.Brokers.Items) != 2 || !a.Hosts.On || len(a.Hosts.Items) != 2 {
		t.Fatalf("the agents of prom: %+v", a)
	}
	for _, ag := range append(append([]colAgent{}, a.Brokers.Items...), a.Hosts.Items...) {
		if !ag.OK || ag.Error != "" {
			t.Errorf("the agent %s: %+v", ag.Name, ag)
		}
	}
	// The hosts are attached to their brokers, and the combined node is the controller.
	for _, h := range a.Hosts.Items {
		want := map[string][]int32{"lab-a": {1}, "lab-b": {2}}[h.Name]
		if !slices.Equal(h.Brokers, want) {
			t.Errorf("the host %s runs the brokers %v, wanted %v", h.Name, h.Brokers, want)
		}
	}
	for _, br := range a.Brokers.Items {
		if br.Controller != (br.Name == "1") {
			t.Errorf("the broker %s: controller %v", br.Name, br.Controller)
		}
		t.Logf("fact: the agent of broker %s is read at %s, missing metrics %v", br.Name, br.Address, br.Missing)
	}
	t.Logf("fact: hosts lab-a (brokers %v) and lab-b (brokers %v) are read at %s and %s", a.Hosts.Items[0].Brokers, a.Hosts.Items[1].Brokers, a.Hosts.Items[0].Address, a.Hosts.Items[1].Address)

	for id := 1; id <= 2; id++ {
		r.compareBroker("prom", id, "prom")
		r.compareBroker("jol", id, "jol")
	}
	r.compareHost("prom", "lab-a", r.taps["node1"])
	r.compareHost("prom", "lab-b", r.taps["node2"])

	out, err := r.check("prom")
	t.Logf("fact: koncierge check -cluster prom: %s", out)
	if err != nil || !regexp.MustCompile(`ok +broker metrics +2 of 2 answer \(prometheus\)`).MatchString(out) || !regexp.MustCompile(`ok +host metrics +2 of 2 answer \(node_exporter\)`).MatchString(out) {
		t.Errorf("koncierge check does not say that the agents answer (%v): %s", err, out)
	}
	out, err = r.check("jol")
	t.Logf("fact: koncierge check -cluster jol: %s", out)
	if err != nil || !regexp.MustCompile(`ok +broker metrics +2 of 2 answer \(jolokia\)`).MatchString(out) {
		t.Errorf("koncierge check does not say that the agents of Jolokia answer (%v): %s", err, out)
	}
}

type colIssue struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Detail   string `json:"detail"`
}

func (r *colRun) issuesOf(cluster string) []colIssue {
	var out struct {
		Items []colIssue `json:"items"`
	}
	r.c.get("/api/v1/clusters/"+cluster+"/issues", &out)
	return out.Items
}

// exportedFigures compares the documents that went to Elasticsearch and the points that went by OTLP with the API.
func (r *colRun) exportedFigures() {
	t := r.t
	t.Logf("--- phase 1: the figures of the agents, exported")
	waitFor(t, "documents of the agents and points by OTLP", 120*time.Second, func() bool {
		r.exp.mu.Lock()
		defer r.exp.mu.Unlock()
		pts := 0
		for _, p := range r.exp.pts {
			if p.name == "kafka.broker.bytes_in_rate" && p.cluster == "prom" {
				pts++
			}
		}
		return len(r.exp.docs) >= 6 && pts >= 2
	})
	fields := map[string]string{"bytes_in": "net.in.bytes_per_sec", "messages_in": "messages_in", "request_handler_idle": "request.handler.idle", "process_cpu": "process.cpu",
		"request_queue_size": "request.channel.queue.size", "produce_p99_ms": "request.produce.p99_ms", "under_replicated_partitions": "replication.under_replicated_partitions"}
	r.exp.mu.Lock()
	docs := slices.Clone(r.exp.docs)
	pts := slices.Clone(r.exp.pts)
	r.exp.mu.Unlock()
	// The latest document of each broker of the cluster prom.
	latest := map[int]map[string]any{}
	for _, d := range docs {
		ev, _ := d["event"].(map[string]any)
		kafka, _ := d["kafka"].(map[string]any)
		cl, _ := kafka["cluster"].(map[string]any)
		broker, _ := kafka["broker"].(map[string]any)
		if ev["dataset"] != "kafka.broker" || cl["name"] != "prom" || broker == nil {
			continue
		}
		id := int(broker["id"].(float64))
		if old, ok := latest[id]; !ok || fmt.Sprint(d["@timestamp"]) > fmt.Sprint(old["@timestamp"]) {
			latest[id] = d
		}
	}
	if len(latest) != 2 {
		t.Fatalf("documents kafka.broker of prom for %d brokers", len(latest))
	}
	// The documents hold the latest reading of the agent when the period is made, the API the point of the series at that date:
	// a reading apart at the most. What is compared is the agent itself, asked directly, as the API is.
	compared := 0
	specs := map[string]colSpec{}
	for _, s := range colSpecs {
		specs[s.metric] = s
	}
	for id, d := range latest {
		stamp, _ := time.Parse(time.RFC3339Nano, d["@timestamp"].(string))
		broker := d["kafka"].(map[string]any)["broker"].(map[string]any)
		for metric, path := range fields {
			var v any = broker
			for _, p := range strings.Split(path, ".") {
				mm, _ := v.(map[string]any)
				v = mm[p]
			}
			got, ok := v.(float64)
			if !ok {
				continue
			}
			s := specs[metric]
			key, rank := colDirectKey(r.taps[fmt.Sprintf("prom%d", id)], s, "prom")
			detail, within, covered := r.brokerWithin("prom", id, s, key, rank, got, stamp)
			if !covered {
				continue
			}
			compared++
			if !within {
				t.Errorf("broker %d: kafka.broker.%s of the document of %s is %s", id, path, stamp.Format("15:04:05"), detail)
			}
		}
	}
	if compared < 10 {
		t.Errorf("only %d fields of the documents compared", compared)
	}
	t.Logf("fact: Elasticsearch: the latest kafka.broker document of each broker, %d fields, each what the agent said around its date", compared)
	// The host documents.
	hostDocs := 0
	for _, d := range docs {
		ev, _ := d["event"].(map[string]any)
		if ds, _ := ev["dataset"].(string); strings.HasPrefix(ds, "system.") {
			hostDocs++
		}
	}
	if hostDocs == 0 {
		t.Errorf("no document system.* sent to Elasticsearch")
	}
	// OTLP: the latest point of the rates and of the host.
	var lastBytes, lastCPU colOTLPPoint
	for _, p := range pts {
		switch {
		case p.name == "kafka.broker.bytes_in_rate" && p.cluster == "prom" && p.broker == "1" && p.at.After(lastBytes.at):
			lastBytes = p
		case p.name == "system.cpu.utilization" && p.cluster == "prom" && p.host == "lab-a" && p.at.After(lastCPU.at):
			lastCPU = p
		}
	}
	if lastBytes.at.IsZero() || lastCPU.at.IsZero() {
		t.Fatalf("OTLP: no point for the bytes in of the broker 1 (%v) or the CPU of lab-a (%v)", lastBytes.at, lastCPU.at)
	}
	spec := specs["bytes_in"]
	key, rank := colDirectKey(r.taps["prom1"], spec, "prom")
	if detail, within, covered := r.brokerWithin("prom", 1, spec, key, rank, lastBytes.value, lastBytes.at); covered && !within {
		t.Errorf("OTLP: kafka.broker.bytes_in_rate is %s", detail)
	}
	tap := r.taps["node1"]
	busy := func(s colSnap) float64 {
		return colSum(s, "node_cpu_seconds_total{", `mode="idle"`, `mode="iowait"`)
	}
	total := func(s colSnap) float64 { return colSum(s, "node_cpu_seconds_total{") }
	// The point is dated by its export, and tells the last reading of the machine: a minute that ended within the one before it.
	if lo, hi, ok := tap.ratioSpan(busy, total, lastCPU.at.Add(-time.Minute), lastCPU.at); ok {
		if want := math.Min(math.Max(lastCPU.value, lo), hi); math.Abs(want-lastCPU.value) > 0.08 {
			t.Errorf("OTLP: system.cpu.utilization is %.3f, the node_exporter says from %.3f to %.3f over the minutes that end in the one before the point", lastCPU.value, lo, hi)
		}
	}
	t.Logf("fact: OTLP: kafka.broker.bytes_in_rate of the broker 1 %.0f B/s and system.cpu.utilization of lab-a %.3f, what the agents said over the same minute; %d points of the agents received, %d host documents sent to Elasticsearch", lastBytes.value, lastCPU.value, len(pts), hostDocs)
}

// secureAgents restarts the node 2 with its two agents on https and a basic authentication, and reads it as it should be,
// with a wrong password and without the CA.
func (r *colRun) secureAgents() {
	t, b := r.t, r.b
	t.Logf("--- phase 3: the agents on https with a basic authentication")
	r.s.cmd.Process.Kill()
	r.s.cmd.Wait()
	certs := b.colSecure()
	b.startBroker(2, true)
	waitFor(t, "the node 2, secure, to join again", 180*time.Second, func() bool { return b.brokersSeen() == 2 })
	// Its leaders come back by themselves after minutes, and the traffic with them: they are asked back at once, so that the
	// rates that follow are those of a steady traffic and not of a ramp.
	waitFor(t, "the node 2 to be in sync again", 180*time.Second, func() bool { return b.underReplicated(1) == 0 })
	{
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		res, err := b.adm.ElectLeaders(ctx, kadm.ElectPreferredReplica, nil)
		cancel()
		t.Logf("fact: the preferred leaders asked back after the restart of the node 2: %d topics, error %v", len(res), err)
	}
	time.Sleep(20 * time.Second)
	// The direct readings of the secure agents (the CA of the run, the account) replace those of the node 2.
	secure := b.colTaps(r.ctx, certs.caPEM, colAgentUser, b.agentPW, true)
	r.taps["prom2"], r.taps["jol2"] = secure["prom2"], secure["jol2"]
	waitFor(t, "the first direct readings of the secure agents", 60*time.Second, func() bool {
		return len(r.taps["prom2"].snaps) > 0 && len(r.taps["jol2"].snaps) > 0
	})
	// Without the account, the agents refuse; with it, they answer.
	for _, u := range []string{fmt.Sprintf("https://localhost:%d/metrics", colPorts[2].jmx), fmt.Sprintf("https://localhost:%d/jolokia/version", colPorts[2].jol)} {
		resp, err := colHTTP(certs.caPEM).Get(u)
		if err != nil || resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("the agent %s answers %v %v without credentials (the trial would prove nothing)", u, resp, err)
		}
		resp.Body.Close()
	}
	t.Logf("fact: the jmx_exporter (httpServer: ssl keyStore, authentication basic) and Jolokia (protocol https, authMode basic) of the node 2 answer 401 without credentials")

	agent := func(extra string) string {
		return fmt.Sprintf("      scheme: https\n      username: %s\n      password_file: %s\n%s", colAgentUser, filepath.ToSlash(filepath.Join(b.conf, "agent.pw")), extra)
	}
	tlsBlock := fmt.Sprintf("      tls: {ca_file: %s}\n", filepath.ToSlash(certs.caFile))
	// The clusters whose figures are compared read the node 1 at a port that nobody listens to: a round of readings is stamped when
	// its slowest agent has answered, and an agent in the clear that a cluster on https waits for 10 s would set the stamps of the
	// node 2 ten seconds late, which the comparison of a rate cannot tell from a difference.
	closed := "localhost:29999"
	clusters := colCluster("promsec", "prometheus", agent(tlsBlock), false, closed, "") + colCluster("jolsec", "jolokia", agent(tlsBlock), false, closed, "") +
		colCluster("badpw", "prometheus", strings.Replace(agent(tlsBlock), "agent.pw", "wrong.pw", 1), false, "", "") +
		colCluster("noca", "prometheus", agent(""), false, "", "")
	r.s = start(t, "auth:\n  mode: none\n", clusters)
	r.c = r.s.client()
	r.c.http.Timeout = 2 * time.Minute
	r.waitReadings("promsec", false, 2, "2")
	r.waitReadings("jolsec", false, 2, "2")
	// The leaders come back to a node that has just started: a rate that moves with them is read again at the next minute.
	for _, c := range []struct{ cluster, src string }{{"promsec", "prom"}, {"jolsec", "jol"}} {
		for try := 1; ; try++ {
			if r.compareBrokerTry(c.cluster, 2, c.src, try == 3) == 0 || try == 3 {
				break
			}
			time.Sleep(65 * time.Second)
		}
	}

	// The node 1 is in the clear: an https cluster says so, in words.
	for _, cl := range []string{"promsec", "badpw", "noca"} {
		for _, it := range r.agents(cl).Brokers.Items {
			t.Logf("fact: [%s] broker %s: ok %v denied %v: %.200s", cl, it.Name, it.OK, it.Denied, it.Error)
			switch {
			case cl == "promsec" && it.Name == "2" && !it.OK:
				t.Errorf("the secure agent of the broker 2 is silent: %+v", it)
			case cl == "badpw" && it.Name == "2" && (it.OK || !it.Denied):
				t.Errorf("a wrong password is not told as refused: %+v", it)
			case cl == "noca" && it.Name == "2" && (it.OK || !regexp.MustCompile(`(?i)certificate|x509|tls`).MatchString(it.Error)):
				t.Errorf("a certificate that is not trusted is not told: %+v", it)
			}
		}
	}
	for cl, want := range map[string]*regexp.Regexp{
		"promsec": regexp.MustCompile(`1 of 2 answer \(prometheus\); silent: broker 1 \(`),
		"badpw":   regexp.MustCompile(`0 of 2 answer \(prometheus\); silent: broker 1 \(.*\), broker 2 \(.*(?i:401|unauthori|denied|credential|refus)`),
		"noca":    regexp.MustCompile(`0 of 2 answer \(prometheus\); silent: broker 1 \(.*\), broker 2 \(.*(?i:certificate|x509|tls)`),
	} {
		out, err := r.check(cl)
		t.Logf("fact: koncierge check -cluster %s: %s", cl, out)
		if err == nil || !want.MatchString(out) {
			t.Errorf("koncierge check -cluster %s (%v): %s", cl, err, out)
		}
		if strings.Contains(out, b.agentPW) {
			t.Errorf("the password of the agents is in the output of koncierge check -cluster %s", cl)
		}
	}
	// No password in the log, the data directory nor the API.
	r.s.cmd.Process.Kill()
	r.s.cmd.Wait()
	if strings.Contains(r.s.log.String(), b.agentPW) {
		t.Errorf("the password of the agents is in the log of Koncierge")
	}
	if hits, _, _ := scanFor(r.s.dataDir, []string{b.agentPW}); len(hits) > 0 {
		t.Errorf("the password of the agents is in the data directory: %v", hits)
	}
	if _, err := os.Stat(filepath.Join(b.conf, "agent.pw")); err != nil {
		t.Fatal(err)
	}
}

// TestColTapAfter: the wait for a reading later than a date gives the last reading when one came, and does not wait when the
// tap is silent.
func TestColTapAfter(t *testing.T) {
	now := time.Now()
	tap := &colTap{snaps: []colSnap{{now.Add(-3 * time.Second), nil}, {now.Add(-2 * time.Second), nil}}}
	if last, ok := tap.after(now.Add(-2500*time.Millisecond), time.Second); !ok || !last.Equal(now.Add(-2*time.Second)) {
		t.Errorf("a reading is later than the date: got %v, %v", last, ok)
	}
	// A date just after the last reading: a reading that comes during the wait is seen.
	at := now.Add(-time.Second)
	go func() {
		time.Sleep(300 * time.Millisecond)
		tap.mu.Lock()
		tap.snaps = append(tap.snaps, colSnap{time.Now(), nil})
		tap.mu.Unlock()
	}()
	if _, ok := tap.after(at, 5*time.Second); !ok {
		t.Errorf("a reading came 300 ms later and the wait did not see it")
	}
	// A silent tap: the wait runs out once, then does not start again.
	silent := &colTap{snaps: []colSnap{{now, nil}}}
	began := time.Now()
	if _, ok := silent.after(now.Add(400*time.Millisecond), 600*time.Millisecond); ok || time.Since(began) < 500*time.Millisecond {
		t.Errorf("a silent tap: ok %v after %s, want a wait of 600 ms and no reading", ok, time.Since(began))
	}
	began = time.Now()
	if _, ok := silent.after(now.Add(400*time.Millisecond), 600*time.Millisecond); ok || time.Since(began) > 200*time.Millisecond {
		t.Errorf("a tap that has stalled: ok %v after %s, want an immediate answer", ok, time.Since(began))
	}
	// A tap that said nothing for longer than the wait before the date is not waited for.
	began = time.Now()
	if _, ok := (&colTap{snaps: []colSnap{{now.Add(-time.Minute), nil}}}).after(now, 600*time.Millisecond); ok || time.Since(began) > 200*time.Millisecond {
		t.Errorf("a tap that is not read any more: ok %v after %s, want an immediate answer", ok, time.Since(began))
	}
}
