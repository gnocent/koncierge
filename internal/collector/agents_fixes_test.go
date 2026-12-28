package collector

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/config"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/source"
)

// idleSamples are two readings, a minute apart, of a Kafka 3.9 node whose counter adds the idle time of
// two pools: it climbs by 1.6 a second. gauge is the value of active_controller, nil when the node has none.
func idleSamples(gauge *float64) (brokermetrics.Sample, brokermetrics.Sample) {
	at := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	sample := func(at time.Time, idleNs float64) brokermetrics.Sample {
		s := brokermetrics.Sample{
			At: at, Source: brokermetrics.SourcePrometheus, AllPools: true,
			Gauges:   map[brokermetrics.Metric]float64{},
			Counters: map[brokermetrics.Metric]float64{brokermetrics.RequestHandlerIdle: idleNs},
		}
		if gauge != nil {
			s.Gauges[brokermetrics.ActiveController] = *gauge
		}
		return s
	}
	return sample(at, 0), sample(at.Add(time.Minute), 1.6*60e9)
}

func ptr(v float64) *float64 { return &v }

// Only a voter of the quorum is a node that is a controller too. The gauge active_controller says it where
// the quorum is not known, and then only above 0: a broker that is no controller exports no such gauge, a
// controller that is not the active one exports 0.
func TestOnlyAVoterOfTheQuorumHalvesTheIdleTimeOfThe39Counter(t *testing.T) {
	for _, c := range []struct {
		name       string
		quorum     *source.Quorum
		gauge      *float64
		controller bool
		idle       float64 // 1.6 a second: the pool of the controller is taken off, 0.6; with a known quorum that says no controller, cut to 1
	}{
		{"a voter", &source.Quorum{Voters: []int32{7, 8}}, nil, true, 0.6},
		{"a voter with the gauge at 0", &source.Quorum{Voters: []int32{7}}, ptr(0), true, 0.6},
		{"no voter, the gauge at 0", &source.Quorum{Voters: []int32{1, 2}}, ptr(0), false, 1},
		{"no voter, a gauge above 0 that the quorum contradicts", &source.Quorum{Voters: []int32{1, 2}}, ptr(1), false, 1},
		{"no quorum known, the gauge at 0", nil, ptr(0), false, 0.6},
		{"no quorum known, no gauge", nil, nil, false, 0.6},
		{"no quorum known, the gauge at 1", nil, ptr(1), true, 0.6},
		{"a quorum without voters is not known", &source.Quorum{}, ptr(1), true, 0.6},
		{"a quorum without voters is not known, the gauge at 0", &source.Quorum{}, ptr(0), false, 0.6},
	} {
		topo := &source.Topology{Quorum: c.quorum}
		a, b := idleSamples(c.gauge)
		rec := &brokerRec{}
		absorbBroker(rec, topo, 7, a)
		absorbBroker(rec, topo, 7, b)
		if rec.Controller != c.controller {
			t.Errorf("%s: controller %v, want %v", c.name, rec.Controller, c.controller)
		}
		if got := rec.Values[brokermetrics.RequestHandlerIdle]; math.Abs(got-c.idle) > 1e-9 {
			t.Errorf("%s: idle %v, want %v", c.name, got, c.idle)
		}
	}
}

// blocking is an agent that does not answer, until the caller gives up.
func blocking(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)
	return hostPort(t, srv)
}

// agentsConfig points every broker and every machine of the simulated cluster at one address.
func agentsConfig(addr string) config.Cluster {
	cfg := testConfig()
	brokers := map[int32]string{}
	for id := int32(1); id <= 12; id++ {
		brokers[id] = addr
	}
	cfg.Metrics = &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: 1}, Brokers: brokers}
	cfg.Hosts = config.Hosts{
		Map:   map[int32]string{1: "kafka-a", 2: "kafka-a", 3: "kafka-a", 4: "kafka-a", 5: "kafka-b", 6: "kafka-b", 7: "kafka-b", 8: "kafka-b", 9: "kafka-c", 10: "kafka-c", 11: "kafka-c", 12: "kafka-c"},
		Agent: config.Agent{Port: 9100},
		Names: map[string]string{"kafka-a": addr, "kafka-b": addr, "kafka-c": addr},
	}
	return cfg
}

// A delay that ran out is not a stop: agents that do not answer before it are silent, with that reason,
// and the cluster is not told to have no broker to read.
func TestAgentsThatDoNotAnswerBeforeTheDeadlineAreSilent(t *testing.T) {
	cfg := agentsConfig(blocking(t))
	r := newRigWith(t, cfg)
	r.coll.CollectTopology(r.ctx)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	a := Probe(ctx, cfg, r.coll.Latest().Topology)
	if len(a.Brokers) != 12 || len(a.Hosts) != 3 {
		t.Fatalf("%d brokers and %d hosts listed", len(a.Brokers), len(a.Hosts))
	}
	for _, b := range a.Brokers {
		if b.OK || !b.Tried || !strings.Contains(b.Error, "deadline") {
			t.Fatalf("broker %s: %+v", b.Name, b.AgentState)
		}
	}
	for _, h := range a.Hosts {
		if h.OK || !h.Tried || !strings.Contains(h.Error, "deadline") {
			t.Fatalf("host %s: %+v", h.Name, h.AgentState)
		}
	}
}

// A stop is not a silence: nothing is written about agents that were interrupted by it.
func TestAStopWritesNothingAboutTheAgents(t *testing.T) {
	cfg := agentsConfig(blocking(t))
	r := newRigWith(t, cfg)
	r.coll.CollectTopology(r.ctx)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	r.coll.CollectBrokerAgents(ctx)
	r.coll.CollectHostAgents(ctx)
	if a := r.coll.Agents(); len(a.Brokers) != 0 || len(a.Hosts) != 0 {
		t.Errorf("%d brokers and %d hosts written after a stop", len(a.Brokers), len(a.Hosts))
	}
}

// Series that stop coming leave nothing behind: a broker that left, a disk or an interface that
// disappeared, a host that is gone. What is still being filled in its slice stays.
func TestTheMeansOfTheSeriesThatStoppedAreForgotten(t *testing.T) {
	r := newRig(t)
	c := r.coll
	count := func() int {
		c.bufMu.Lock()
		defer c.bufMu.Unlock()
		return len(c.agents.means)
	}
	t0 := start.Unix()
	c.putAgents(KindBrokerMetric, []put{{"1|bytes_in", t0, 1}, {"2|bytes_in", t0, 1}})
	c.putAgents(KindHostMetric, []put{{"h|fs_used_ratio|/data", t0, 0.5}, {"h|net_receive_bytes|eth1", t0, 1}, {"gone|cpu_busy|", t0, 0.1}})
	if n := count(); n != 5 {
		t.Fatalf("%d means", n)
	}
	// A minute later, in the same slice of five minutes: those not seen in this round are kept, since their slice goes on.
	c.putAgents(KindBrokerMetric, []put{{"1|bytes_in", t0 + 60, 3}})
	if n := count(); n != 5 {
		t.Errorf("%d means in the same slice", n)
	}
	// Ten minutes later, only some of the series come again.
	c.putAgents(KindBrokerMetric, []put{{"1|bytes_in", t0 + 600, 1}})
	c.putAgents(KindHostMetric, []put{{"h|fs_used_ratio|/data", t0 + 600, 0.5}})
	c.bufMu.Lock()
	var left []string
	for k := range c.agents.means {
		left = append(left, k)
	}
	c.bufMu.Unlock()
	if len(left) != 2 {
		t.Errorf("means left: %v", left)
	}
	// The series that came again go on with a mean of their own slice.
	got, err := c.Series(r.ctx, KindBrokerMetric, "1|bytes_in", StepAgg, t0, t0+900)
	if err != nil {
		t.Fatal(err)
	}
	if pts := got.Points(t0, t0+900); len(pts) != 2 || pts[0].V != 2*MetricScale || pts[1].V != 1*MetricScale {
		t.Errorf("five minutes series: %+v", pts)
	}
}

// Each kind of agent has a budget of its own in the check: brokers that take all of theirs leave the hosts theirs.
func TestEachKindOfAgentHasItsOwnBudgetInTheCheck(t *testing.T) {
	defer func(was time.Duration) { probeBudget = was }(probeBudget)
	probeBudget = 300 * time.Millisecond
	fast := nodeExporter(t)
	cfg := agentsConfig(blocking(t))
	cfg.Hosts.Names = map[string]string{"kafka-a": hostPort(t, fast), "kafka-b": hostPort(t, fast), "kafka-c": hostPort(t, fast)}
	r := newRigWith(t, cfg)
	r.coll.CollectTopology(r.ctx)
	start := time.Now()
	a := Probe(context.Background(), cfg, r.coll.Latest().Topology)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the check took %s", took)
	}
	for _, b := range a.Brokers {
		if b.OK || !strings.Contains(b.Error, "deadline") {
			t.Errorf("broker %s: %+v", b.Name, b.AgentState)
		}
	}
	if len(a.Brokers) != 12 || len(a.Hosts) != 3 {
		t.Fatalf("%d brokers, %d hosts", len(a.Brokers), len(a.Hosts))
	}
	for _, h := range a.Hosts {
		if !h.OK {
			t.Errorf("host %s: %+v", h.Name, h.AgentState)
		}
	}
}

// The free blocks of a file system are kept next to its size and what is available: the export needs them.
func TestTheFreeBlocksOfAFileSystemAreKept(t *testing.T) {
	srv := nodeExporter(t)
	cfg := testConfig()
	cfg.Hosts = config.Hosts{Map: map[int32]string{1: "kafka-a"}, Agent: config.Agent{Port: 9100}, Names: map[string]string{"kafka-a": hostPort(t, srv)}}
	r := newRigWith(t, cfg)
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectHostAgents(r.ctx)
	var h HostAgent
	for _, x := range r.coll.Agents().Hosts {
		if x.Name == "kafka-a" {
			h = x
		}
	}
	mounts, withFree := 0, 0
	for k, used := range h.Values {
		if k.Metric != HostFSUsed {
			continue
		}
		mounts++
		freeKey := hostmetrics.Key{Metric: hostmetrics.FSFree, Item: k.Item}
		size, free, avail := h.Values[hostmetrics.Key{Metric: hostmetrics.FSSize, Item: k.Item}], h.Values[freeKey], h.Values[hostmetrics.Key{Metric: hostmetrics.FSAvail, Item: k.Item}]
		if _, ok := h.Values[freeKey]; !ok || free < 0 || free > size || avail > free {
			t.Errorf("%s: size %v, free %v (%v), available %v", k.Item, size, free, ok, avail)
		}
		if free > 0 {
			withFree++
		}
		// The share as df says it, with the blocks kept for root out of what is free.
		if want := (size - free) / (size - free + avail); math.Abs(used-want) > 1e-9 {
			t.Errorf("%s: used %v, df says %v", k.Item, used, want)
		}
	}
	if mounts == 0 || withFree == 0 {
		t.Errorf("%d file systems, %d with free blocks", mounts, withFree)
	}
}

// After a restart an agent has not answered yet and has no state: the series kept know its metrics all the same.
func TestTheMetricsOfAHostAreKnownBySeriesAfterARestart(t *testing.T) {
	srv := nodeExporter(t)
	cfg := testConfig()
	cfg.Hosts = config.Hosts{Map: map[int32]string{1: "kafka-a", 2: "kafka-b"}, Agent: config.Agent{Port: 9100}, Names: map[string]string{"kafka-a": hostPort(t, srv), "kafka-b": "127.0.0.1:1"}}
	r := newRigWith(t, cfg)
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectHostAgents(r.ctx)
	r.clk.Advance(time.Minute)
	r.coll.CollectHostAgents(r.ctx)
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.open() // a restart: the state of the agents is gone, the series are not
	if a := r.coll.Agents(); len(a.Hosts) != 0 {
		t.Fatalf("%+v", a.Hosts)
	}
	from, to := start.Unix(), start.Add(5*time.Minute).Unix()
	keys, err := r.coll.HostMetricKeys(r.ctx, "kafka-a", StepCoarse, from, to)
	if err != nil {
		t.Fatal(err)
	}
	has := map[hostmetrics.Metric]map[string]bool{}
	for _, k := range keys {
		if has[k.Metric] == nil {
			has[k.Metric] = map[string]bool{}
		}
		has[k.Metric][k.Item] = true
	}
	for _, m := range []hostmetrics.Metric{hostmetrics.CPUBusy, hostmetrics.CPUCores, HostMemoryUsed, hostmetrics.MemoryTotal, HostFSUsed, hostmetrics.FSSize, hostmetrics.FSFree, hostmetrics.FSAvail, hostmetrics.DiskWritten, hostmetrics.NetReceived} {
		if len(has[m]) == 0 {
			t.Errorf("no series of %s among %d", m, len(keys))
		}
	}
	if len(has[HostFSUsed]) != len(has[hostmetrics.FSFree]) {
		t.Errorf("the mount points differ: %v, %v", has[HostFSUsed], has[hostmetrics.FSFree])
	}
	// Another host, and a host that never answered, have none; so does a window before the series.
	for _, c := range []struct {
		host     string
		from, to int64
	}{{"kafka-b", from, to}, {"kafka-aa", from, to}, {"kafka-a", from - 7200, from - 3600}} {
		if keys, err := r.coll.HostMetricKeys(r.ctx, c.host, StepCoarse, c.from, c.to); err != nil || len(keys) != 0 {
			t.Errorf("%s: %v %v", c.host, keys, err)
		}
	}
}

// A combined node whose controller is nearly free makes the counter climb by 1.04 a second: the broker
// has 0.04 of its threads free, not 0.52, and the problem of the pools can rise.
func TestACombinedNodeNearlySaturatedIsSeenSo(t *testing.T) {
	a, b := idleSamples(nil)
	b.Counters[brokermetrics.RequestHandlerIdle] = 1.04 * 60e9
	for name, topo := range map[string]*source.Topology{
		"a voter":       {Quorum: &source.Quorum{Voters: []int32{7}}},
		"quorum unread": {},
	} {
		rec := &brokerRec{}
		absorbBroker(rec, topo, 7, a)
		absorbBroker(rec, topo, 7, b)
		if got := rec.Values[brokermetrics.RequestHandlerIdle]; math.Abs(got-0.04) > 1e-9 {
			t.Errorf("%s: idle %v, want 0.04", name, got)
		}
	}
}

// A point of five minutes keeps what its metric is read by: the mean of a rate, the worst of a percentile, of a queue or
// of a count of partitions, the lowest of the free threads.
func TestAPointOfFiveMinutesKeepsWhatItsMetricIsReadBy(t *testing.T) {
	r := newRig(t)
	c := r.coll
	t0 := (start.Unix()/300 + 1) * 300
	keys := []string{"1|bytes_in", "1|produce_p99_ms", "1|request_handler_idle", "1|offline_partitions"}
	for i := 0; i < 5; i++ {
		idle, p99, off, in := 0.9, 10.0, 0.0, 100.0
		if i == 2 {
			idle, p99, off, in = 0.05, 500, 1, 200
		}
		c.putAgents(KindBrokerMetric, []put{{keys[0], t0 + int64(60*i), in}, {keys[1], t0 + int64(60*i), p99}, {keys[2], t0 + int64(60*i), idle}, {keys[3], t0 + int64(60*i), off}})
	}
	want := map[string]float64{keys[0]: 120, keys[1]: 500, keys[2]: 0.05, keys[3]: 1}
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	for k, w := range want {
		b, ok := c.bm300.Get(k)
		if !ok {
			t.Fatalf("%s: no series", k)
		}
		pts := b.Points(0, t0+600)
		if got := float64(pts[len(pts)-1].V) / MetricScale; math.Abs(got-w) > 1e-6 {
			t.Errorf("%s: %v, want %v", k, got, w)
		}
	}
}
