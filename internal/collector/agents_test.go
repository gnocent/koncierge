package collector

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/sim"
)

// fakeBroker is the page of a jmx_exporter with the rules of Koncierge, whose counters
// move with the readings: each reading is a minute of the broker's life.
type fakeBroker struct {
	mu    sync.Mutex
	calls int
	// idleFactor is how many nanoseconds of idle time a reading adds, over the minute: 6e10
	// for a broker with every thread idle (the pool counts the time of its threads).
	idleFactor float64
	pool       string // "broker", or "all" for Kafka 3.9
	down       bool   // answers 500
	noCPU      bool
	controller bool
}

func (f *fakeBroker) page() string {
	var b strings.Builder
	n := float64(f.calls)
	value := map[brokermetrics.Metric]float64{
		brokermetrics.BytesIn:                  n * 60 * 1000,
		brokermetrics.BytesOut:                 n * 60 * 3000,
		brokermetrics.BytesRejected:            0,
		brokermetrics.MessagesIn:               n * 60 * 10,
		brokermetrics.ProduceFailed:            0,
		brokermetrics.FetchFailed:              0,
		brokermetrics.IsrShrinks:               n,
		brokermetrics.IsrExpands:               0,
		brokermetrics.UncleanLeaderElections:   0,
		brokermetrics.RequestHandlerIdle:       n * f.idleFactor,
		brokermetrics.RequestQueueSize:         3,
		brokermetrics.NetworkIdle:              0.9,
		brokermetrics.UnderReplicatedPartition: 0,
		brokermetrics.ProduceP99:               12,
		brokermetrics.FetchConsumerP99:         480,
		brokermetrics.FetchFollowerP99:         0,
		brokermetrics.HeapUsed:                 3e9,
	}
	if !f.noCPU {
		value[brokermetrics.ProcessCPU] = 0.25
	}
	if f.controller {
		value[brokermetrics.ActiveController] = 1
		value[brokermetrics.OfflinePartitions] = 0
	}
	for _, d := range brokermetrics.Catalog() {
		x, ok := value[d.Metric]
		if !ok {
			continue
		}
		// The first source is the one of our rules; the handler idle time has a pool label,
		// whose value says which counter this is.
		src := d.Prometheus[0]
		labels := ""
		for k, v := range src.Labels {
			if d.Metric == brokermetrics.RequestHandlerIdle && k == "pool" {
				v = f.pool
			}
			labels += fmt.Sprintf("%s=%q", k, v)
		}
		if labels != "" {
			labels = "{" + labels + "}"
		}
		fmt.Fprintf(&b, "%s%s %v\n", src.Name, labels, x)
	}
	return b.String()
}

func (f *fakeBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		http.Error(w, "down", http.StatusInternalServerError)
		return
	}
	f.calls++
	fmt.Fprint(w, f.page())
}

// agentRig is a rig whose cluster reads fake agents: every broker of the simulated
// cluster has the address of the agent that the test gives it (the others, none).
type agentRig struct {
	*rig
	brokers map[int32]*fakeBroker
}

func hostPort(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

// newAgentRig makes a cluster whose brokers 1 to n have an agent. A map entry of the
// fakes decides which broker has which.
func newAgentRig(t *testing.T, fakes map[int32]*fakeBroker) *agentRig {
	t.Helper()
	// The brokers without an agent are at a port nobody listens to, which refuses at once.
	over := map[int32]string{}
	for id := int32(1); id <= 12; id++ {
		over[id] = "127.0.0.1:1"
	}
	for id, f := range fakes {
		srv := httptest.NewServer(f)
		t.Cleanup(srv.Close)
		over[id] = hostPort(t, srv)
	}
	cfg := testConfig()
	cfg.Metrics = &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: 7071}, Brokers: over}
	return &agentRig{rig: newRigWith(t, cfg), brokers: fakes}
}

// newRigWith is newRig with the configuration of the cluster.
func newRigWith(t *testing.T, cfg config.Cluster) *rig {
	t.Helper()
	clk := clock.NewManual(start)
	src, err := sim.New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, ctx: context.Background(), clk: clk, cfg: cfg, dir: t.TempDir(), sim: src}
	r.open()
	t.Cleanup(func() { r.hist.Close() })
	return r
}

// read takes a capture, then reads the agents once and lets a minute pass.
func (a *agentRig) read() {
	a.t.Helper()
	a.coll.CollectTopology(a.ctx)
	a.coll.CollectBrokerAgents(a.ctx)
	a.clk.Advance(time.Minute)
}

func (a *agentRig) broker(id int32) BrokerAgent {
	a.t.Helper()
	for _, b := range a.coll.Agents().Brokers {
		if b.Name == strconv.Itoa(int(id)) {
			return b
		}
	}
	a.t.Fatalf("no agent for broker %d", id)
	return BrokerAgent{}
}

func TestTheAgentsOfTheBrokersGiveRatesAndFeedTheSeries(t *testing.T) {
	r := newAgentRig(t, map[int32]*fakeBroker{1: {pool: "broker", idleFactor: 6e10 * 0.9}, 2: {pool: "broker", idleFactor: 6e10 * 0.5, noCPU: true}})
	r.read()
	// The first reading has the gauges, and no rate yet.
	b := r.broker(1)
	if !b.OK || b.Values[brokermetrics.NetworkIdle] != 0.9 || b.Values[brokermetrics.ProduceP99] != 12 {
		t.Fatalf("first reading: %+v", b)
	}
	// One reading of the network threads is not a mean yet (under IdleSamples).
	if b.NetIdleN != 1 || b.NetIdleN >= IdleSamples {
		t.Errorf("network idle after one reading: %v over %d", b.NetIdle, b.NetIdleN)
	}
	if _, ok := b.Values[brokermetrics.BytesIn]; ok {
		t.Errorf("a rate from a single reading: %v", b.Values[brokermetrics.BytesIn])
	}
	r.read()
	r.read()
	b = r.broker(1)
	for m, want := range map[brokermetrics.Metric]float64{
		brokermetrics.BytesIn: 1000, brokermetrics.BytesOut: 3000, brokermetrics.MessagesIn: 10, brokermetrics.IsrShrinks: 1.0 / 60,
		brokermetrics.RequestHandlerIdle: 0.9, brokermetrics.ProcessCPU: 0.25,
	} {
		if got, ok := b.Values[m]; !ok || math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v (%v), want %v", m, got, ok, want)
		}
	}
	if !b.Controller || !b.OK || b.Error != "" || len(b.Missing) != 0 { // broker 1 votes in the quorum of the simulated cluster
		t.Errorf("state: %+v", b.AgentState)
	}
	if b.IdleN != 2 || math.Abs(b.Idle-0.9) > 1e-9 {
		t.Errorf("idle mean %v over %d readings", b.Idle, b.IdleN)
	}
	if b.NetIdleN != 3 || math.Abs(b.NetIdle-0.9) > 1e-9 {
		t.Errorf("network idle mean %v over %d readings", b.NetIdle, b.NetIdleN)
	}
	// Broker 2 says what it lacks.
	if m := r.broker(2).Missing; !slices.Equal(m, []string{"process_cpu"}) {
		t.Errorf("missing %v", m)
	}
	// A broker that has no agent is silent, with the reason.
	if b := r.broker(3); b.OK || !b.Tried || b.Error == "" || b.Since == 0 {
		t.Errorf("broker 3: %+v", b.AgentState)
	}

	// The series: a value a minute, in thousandths, read back from the store as well.
	from, to := start.Unix(), start.Add(5*time.Minute).Unix()
	got, err := r.coll.Series(r.ctx, KindBrokerMetric, BrokerSeriesKey(1, brokermetrics.BytesIn), StepCoarse, from, to)
	if err != nil {
		t.Fatal(err)
	}
	pts := got.Points(from, to)
	if len(pts) != 2 || pts[0].V != 1000*MetricScale || pts[1].V != 1000*MetricScale {
		t.Errorf("minute series: %+v", pts)
	}
	coarse, err := r.coll.Series(r.ctx, KindBrokerMetric, BrokerSeriesKey(1, brokermetrics.NetworkIdle), StepAgg, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if pts := coarse.Points(from, to); len(pts) != 1 || pts[0].V != 900 {
		t.Errorf("five minutes series: %+v", pts)
	}
	// They survive a restart.
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.open()
	got, err = r.coll.Series(r.ctx, KindBrokerMetric, BrokerSeriesKey(1, brokermetrics.BytesIn), StepCoarse, from, to)
	if err != nil || len(got.Points(from, to)) != 2 {
		t.Errorf("after a restart: %v %+v", err, got.Points(from, to))
	}
}

func TestAnAgentThatGoesSilentSaysSinceWhenAndComesBack(t *testing.T) {
	f := &fakeBroker{pool: "broker", idleFactor: 6e10}
	r := newAgentRig(t, map[int32]*fakeBroker{1: f})
	r.read()
	if !r.broker(1).OK || r.broker(1).Since != 0 {
		t.Fatalf("%+v", r.broker(1).AgentState)
	}
	f.mu.Lock()
	f.down = true
	f.mu.Unlock()
	r.read()
	went := r.clk.Now().Add(-time.Minute).UnixMilli()
	b := r.broker(1)
	if b.OK || !strings.Contains(b.Error, "500") || b.Since != went {
		t.Errorf("silent: %+v (went %d)", b.AgentState, went)
	}
	// Still silent a minute later: the silence started at the first failure.
	r.read()
	if b := r.broker(1); b.OK || b.Since != went {
		t.Errorf("still silent: %+v", b.AgentState)
	}
	// It keeps what it said last, with the reason it is silent.
	if r.broker(1).Values[brokermetrics.NetworkIdle] != 0.9 {
		t.Error("the last values are gone")
	}
	f.mu.Lock()
	f.down = false
	f.mu.Unlock()
	r.read()
	if b := r.broker(1); !b.OK || b.Since != 0 || b.Error != "" {
		t.Errorf("back: %+v", b.AgentState)
	}
}

// Kafka 3.9 has one counter for the request handler threads of every pool of the JVM:
// the one of a node that is a controller too adds the idle time of two pools.
func TestTheIdleTimeOfACombinedNodeLosesTheControllerPool(t *testing.T) {
	r := newAgentRig(t, map[int32]*fakeBroker{
		1: {pool: "all", idleFactor: 2 * 6e10 * 0.8},                  // 3.9: broker and controller in one JVM (a voter of the simulated quorum)
		2: {pool: "all", idleFactor: 6e10 * 0.8},                      // 3.9: a broker alone
		3: {pool: "broker", idleFactor: 6e10 * 0.8, controller: true}, // 4.x: the broker's own pool
		4: {pool: "all", idleFactor: 2 * 6e10, controller: true},      // exports the controller gauge, and is no voter of the quorum: the quorum decides
		5: {pool: "all", idleFactor: 5 * 6e10},                        // an impossible figure
	})
	r.read()
	r.read()
	for id, want := range map[int32]float64{1: 0.6, 2: 0.8, 3: 0.8, 4: 1, 5: 1} {
		if got := r.broker(id).Values[brokermetrics.RequestHandlerIdle]; math.Abs(got-want) > 1e-9 {
			t.Errorf("broker %d: idle %v, want %v (controller %v)", id, got, want, r.broker(id).Controller)
		}
	}
	if !r.broker(1).Controller || r.broker(2).Controller {
		t.Error("the voters of the quorum are the controllers")
	}
	// The quorum is known: a node that exports the gauge of the controller without being a voter is no controller.
	if r.broker(4).Controller || r.broker(3).Controller {
		t.Error("only the voters of a known quorum are controllers")
	}
}

func TestACorruptedCAMakesEveryReadingFailWithTheReason(t *testing.T) {
	cfg := testConfig()
	cfg.Metrics = &config.Metrics{Source: config.MetricsJolokia, Agent: config.Agent{Port: 8778, Scheme: "https", TLS: config.ClientTLS{CAFile: "/nonexistent/ca.pem"}}}
	r := newRigWith(t, cfg)
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectBrokerAgents(r.ctx)
	for _, b := range r.coll.Agents().Brokers {
		if b.OK || !strings.Contains(b.Error, "metrics.tls.ca_file") {
			t.Fatalf("%+v", b.AgentState)
		}
	}
}

func TestWithoutTheSectionsNothingIsRead(t *testing.T) {
	r := newRig(t)
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectBrokerAgents(r.ctx)
	r.coll.CollectHostAgents(r.ctx)
	if a := r.coll.Agents(); a.BrokersOn || a.HostsOn || len(a.Brokers) != 0 || len(a.Hosts) != 0 {
		t.Errorf("%+v", a)
	}
	got, err := r.coll.Series(r.ctx, KindBrokerMetric, "1|bytes_in", StepCoarse, start.Unix(), start.Add(time.Hour).Unix())
	if err != nil || len(got.Points(start.Unix(), start.Add(time.Hour).Unix())) != 0 {
		t.Errorf("%v %+v", err, got)
	}
}

// nodeExporter serves, in turn, the two real answers recorded in internal/hostmetrics.
func nodeExporter(t *testing.T) *httptest.Server {
	t.Helper()
	var pages [2][]byte
	for i, f := range []string{"node-exporter-a.txt", "node-exporter-b.txt"} {
		data, err := os.ReadFile("../hostmetrics/testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		pages[i] = data
	}
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n := calls
		calls++
		mu.Unlock()
		w.Write(pages[min(n, 1)])
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTheHostsAreReadAndLinkedToTheirBrokers(t *testing.T) {
	srv := nodeExporter(t)
	host, port, _ := net.SplitHostPort(hostPort(t, srv))
	cfg := testConfig()
	// The map of the cluster names three machines of four brokers: the hosts are those, and
	// the address of one of them is overridden to reach the fake agent.
	cfg.Hosts = config.Hosts{
		Map:   map[int32]string{1: "kafka-a", 2: "kafka-a", 3: "kafka-a", 4: "kafka-a", 5: "kafka-b", 6: "kafka-b", 7: "kafka-b", 8: "kafka-b", 9: "kafka-c", 10: "kafka-c", 11: "kafka-c", 12: "kafka-c"},
		Agent: config.Agent{Port: 9100},
		Names: map[string]string{"kafka-a": net.JoinHostPort(host, port), "kafka-b": "127.0.0.1:1", "kafka-c": "127.0.0.1:1"},
	}
	r := newRigWith(t, cfg)
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectHostAgents(r.ctx)
	r.clk.Advance(time.Minute)
	r.coll.CollectHostAgents(r.ctx)
	a := r.coll.Agents()
	if !a.HostsOn || len(a.Hosts) != 3 {
		t.Fatalf("%+v", a)
	}
	h := a.Hosts[0]
	if h.Name != "kafka-a" || !h.OK || !slices.Equal(h.Brokers, []int32{1, 2, 3, 4}) {
		t.Fatalf("kafka-a: %+v", h)
	}
	// The other machines have no agent at their name: silent, with the reason.
	for _, h := range a.Hosts[1:] {
		if h.OK || h.Error == "" || h.Address != "http://127.0.0.1:1" {
			t.Errorf("%s: %+v", h.Name, h.AgentState)
		}
	}
	v := h.Values
	if busy := v[hostmetrics.Key{Metric: hostmetrics.CPUBusy}]; busy <= 0 || busy >= 1 {
		t.Errorf("cpu busy %v", busy)
	}
	if used := v[hostmetrics.Key{Metric: HostMemoryUsed}]; used <= 0 || used >= 1 {
		t.Errorf("memory used %v", used)
	}
	var fs int
	for k, x := range v {
		if k.Metric == HostFSUsed {
			fs++
			if x < 0 || x > 1 {
				t.Errorf("%s used %v", k.Item, x)
			}
		}
	}
	if fs == 0 {
		t.Error("no file system")
	}
	if _, raw := v[hostmetrics.Key{Metric: hostmetrics.CPUBusySeconds}]; raw {
		t.Error("the raw seconds of the CPU are not a value")
	}
	// A series for each: one name per host, metric and item.
	from, to := start.Unix(), start.Add(5*time.Minute).Unix()
	b, err := r.coll.Series(r.ctx, KindHostMetric, HostSeriesKey("kafka-a", hostmetrics.Key{Metric: hostmetrics.CPUBusy}), StepCoarse, from, to)
	if err != nil || len(b.Points(from, to)) != 1 {
		t.Errorf("cpu series: %v %+v", err, b.Points(from, to))
	}
	if name, k, ok := SplitHostKey(HostSeriesKey("kafka-a", hostmetrics.Key{Metric: HostFSUsed, Item: "/a|b"})); !ok || name != "kafka-a" || k.Metric != HostFSUsed || k.Item != "/a|b" {
		t.Errorf("split: %v %v %v", name, k, ok)
	}
}

// A Run starts the loops of the agents only where the configuration asks for them, and
// stops them with the others.
func TestRunReadsTheAgentsAndStops(t *testing.T) {
	f := &fakeBroker{pool: "broker", idleFactor: 6e10}
	cfg := testConfig()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	cfg.Metrics = &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: 1}, Brokers: map[int32]string{1: hostPort(t, srv)}}
	r := newRigWith(t, cfg)
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() {
		r.coll.Run(ctx)
		close(done)
	}()
	deadline := time.Now().Add(20 * time.Second)
	for {
		// The loop waits for the capture, which Run has taken, then reads at once.
		if b := r.coll.Agents().Brokers; len(b) > 0 && b[0].Name == "1" && b[0].OK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no reading: %+v", r.coll.Agents())
		}
		r.clk.Advance(time.Second)
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("Run does not stop")
	}
}

// The address of an agent is the host the broker announces and the port of the section; that of a
// host is the host its first broker announces, whatever the map calls the machine; an override wins.
// The address that is shown never holds a credential.
func TestTheAddressesOfTheAgents(t *testing.T) {
	cfg := testConfig()
	cfg.Metrics = &config.Metrics{
		Source:  config.MetricsJolokia,
		Agent:   config.Agent{Port: 7071, Scheme: "https", Path: "/jolokia/", Username: "koncierge", Password: "s3cret"},
		Brokers: map[int32]string{2: "other.example:9404"},
	}
	cfg.Hosts = config.Hosts{
		Map:   map[int32]string{1: "rack1-m1", 2: "rack1-m1", 3: "rack1-m1", 4: "rack1-m1", 5: "m2", 6: "m2", 7: "m2", 8: "m2"},
		Agent: config.Agent{Port: 9100, Username: "koncierge", Password: "s3cret"},
		Names: map[string]string{"m2": "10.1.2.3:9200"},
	}
	r := newRigWith(t, cfg)
	r.coll.CollectTopology(r.ctx)
	topo := r.coll.Latest().Topology
	brokers := r.coll.brokerTargets(topo)
	if len(brokers) != 12 {
		t.Fatalf("%d targets", len(brokers))
	}
	one, two := brokers[0], brokers[1]
	if one.ep.Host != "kafka-a" || one.ep.Port != 7071 || one.ep.Scheme != "https" || one.ep.Path != "/jolokia/" || one.ep.Username != "koncierge" || one.ep.Timeout != AgentTimeout {
		t.Errorf("broker 1: %+v", one.ep)
	}
	if two.ep.Host != "other.example" || two.ep.Port != 9404 {
		t.Errorf("broker 2 has its own address: %+v", two.ep)
	}
	hosts := r.coll.hostTargets(topo)
	byKey := map[string]agentTarget{}
	for _, h := range hosts {
		byKey[h.key] = h
	}
	if h := byKey["rack1-m1"]; h.ep.Host != "kafka-a" || h.ep.Port != 9100 || len(h.brokers) != 4 {
		t.Errorf("rack1-m1 is read at the host its first broker announces: %+v", h)
	}
	if h := byKey["m2"]; h.ep.Host != "10.1.2.3" || h.ep.Port != 9200 {
		t.Errorf("m2 has its own address: %+v", h.ep)
	}
	for _, tg := range append(brokers, hosts...) {
		if strings.Contains(tg.addr, "koncierge") || strings.Contains(tg.addr, "s3cret") || strings.Contains(tg.addr, "@") {
			t.Errorf("a credential in %q", tg.addr)
		}
	}
	if brokers[0].addr != "https://kafka-a:7071/jolokia/" {
		t.Errorf("address %q", brokers[0].addr)
	}
}
