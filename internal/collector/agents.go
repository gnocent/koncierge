package collector

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/config"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/model"
	"koncierge/internal/promtext"
	"koncierge/internal/restclient"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The metrics that the agents of the brokers and of the hosts give are read in a loop of
// their own, next to the capture and the offsets and never in their way, and kept in the
// series like the others: a value per minute for the retention of the coarse series, the
// mean of each five minutes for that of the aggregates. A series is an integer: the
// values are kept in thousandths (MetricScale), a rate or a ratio included.
const (
	// KindBrokerMetric is the metric of a broker, keyed "<broker>|<metric>", the metric
	// being a name of internal/brokermetrics: a gauge as read, a counter as its rate per
	// second, the idle time of the request handlers as a ratio.
	KindBrokerMetric = "broker_metric"
	// KindHostMetric is the metric of a host, keyed "<host>|<metric>|<item>", the metric
	// being a name of internal/hostmetrics or one of the two below, the item the mount
	// point, the disk or the interface ("" for the host as a whole).
	KindHostMetric = "host_metric"

	// HostMemoryUsed is the share of the memory that is not available, 0 to 1.
	HostMemoryUsed hostmetrics.Metric = "memory_used_ratio"
	// HostFSUsed is the share of a file system that is used, as df says it: what is used
	// over what is used plus what a user can still use. 0 to 1, by mount point.
	HostFSUsed hostmetrics.Metric = "fs_used_ratio"

	// AgentEvery is the period of the readings of the agents.
	AgentEvery = time.Minute
	// AgentTimeout bounds the call to one agent.
	AgentTimeout = 10 * time.Second
	// AgentConcurrency is how many agents are called at the same time.
	AgentConcurrency = 16
	// agentBudget bounds a whole round: an agent that was not reached in time is silent.
	agentBudget = 50 * time.Second
	// MetricScale is the factor between a value and the integer kept in a series.
	MetricScale = 1000

	// IdleWindow is the span over which the idle time of the request handlers is
	// averaged, and IdleSamples the fewest readings in it that make a mean: one noisy
	// minute is not a saturation.
	IdleWindow  = 5 * time.Minute
	IdleSamples = 3
)

// AgentState is what is known of the agent of a broker or of a host: whether the last
// reading came, since when it does not, and what the page lacked.
type AgentState struct {
	// Name is the id of the broker, or the name of the host as the map shows it.
	Name string `json:"name"`
	// Address is where the agent is read, without any credential.
	Address string `json:"address"`
	// Tried says that a reading was attempted; OK that the last one came.
	Tried bool `json:"tried"`
	OK    bool `json:"ok"`
	// At is the date of the last attempt, OKAt that of the last reading that came, Since
	// that of the first failure of the current silence (all in ms, 0 when none).
	At    int64 `json:"at,omitempty"`
	OKAt  int64 `json:"ok_at,omitempty"`
	Since int64 `json:"since,omitempty"`
	// Error is why the last reading failed. Denied says that the agent refused the
	// credentials (401 or 403).
	Error  string `json:"error,omitempty"`
	Denied bool   `json:"denied,omitempty"`
	// Missing lists the metrics that the page of the last reading that came did not hold:
	// for a broker those that every broker has (the controller metrics and the election
	// meter of ZooKeeper are not asked of all of them).
	Missing []string `json:"missing,omitempty"`
}

func (s *AgentState) fail(at int64, err error) {
	if s.OK || !s.Tried {
		s.Since = at
	}
	s.Tried, s.OK, s.At = true, false, at
	s.Error, s.Denied = err.Error(), errors.Is(err, promtext.ErrUnauthorized)
}

func (s *AgentState) succeed(at int64, missing []string) {
	s.Tried, s.OK, s.At, s.OKAt, s.Since = true, true, at, at, 0
	s.Error, s.Denied, s.Missing = "", false, missing
}

// BrokerAgent is the agent of a broker and its latest values.
type BrokerAgent struct {
	AgentState
	// Controller says that the node is a controller too: a voter of the quorum, or, where the
	// quorum is not known, a node whose active_controller gauge is above 0. Kafka 3.9 then counts
	// the idle time of two pools in one counter.
	Controller bool `json:"controller,omitempty"`
	// Version is the patch that the agent says ("3.9.1"), "" when it does not; read by the versions (releases.go), not served.
	Version string `json:"-"`
	// ValuesAt is the date of Values, in ms. Values are the latest reading: the gauges as
	// read, the counters as rates per second (from the second reading), the idle time of
	// the request handlers as a ratio from 0 to 1.
	ValuesAt int64                            `json:"values_at,omitempty"`
	Values   map[brokermetrics.Metric]float64 `json:"values,omitempty"`
	// ProduceCalls are the Produce requests a second between the last two readings (the count behind produce_mean_ms; the lots also
	// count the commits of offsets); nil when one of them is missing or the counter went back. Not served, no series.
	ProduceCalls *float64 `json:"-"`
	// Idle is the mean of the idle time of the request handlers over IdleWindow, and
	// IdleN the readings it is made of; under IdleSamples it is not a mean yet.
	Idle  float64 `json:"idle,omitempty"`
	IdleN int     `json:"idle_n,omitempty"`
	// NetIdle and NetIdleN are the same for the network threads.
	NetIdle  float64 `json:"net_idle,omitempty"`
	NetIdleN int     `json:"net_idle_n,omitempty"`
}

// HostAgent is the agent of a host (its node_exporter) and its latest values.
type HostAgent struct {
	AgentState
	// Brokers are the brokers that run on the host.
	Brokers  []int32                     `json:"brokers"`
	ValuesAt int64                       `json:"values_at,omitempty"`
	Values   map[hostmetrics.Key]float64 `json:"-"`
}

// Agents is the state of the agents of a cluster: nothing is read, and the lists are
// empty, where the configuration has no section for them.
type Agents struct {
	// BrokersOn and HostsOn say that the cluster reads them; Source is the kind of agent of
	// the brokers (prometheus or jolokia).
	BrokersOn bool
	HostsOn   bool
	Source    string
	Brokers   []BrokerAgent
	Hosts     []HostAgent
}

type idlePoint struct {
	at int64 // seconds
	v  float64
}

type brokerRec struct {
	BrokerAgent
	prev brokermetrics.Sample
	idle []idlePoint
	net  []idlePoint
	// topicsProblem is the last failure of the reading by topic, kept to say it once.
	topicsProblem string
}

type hostRec struct {
	HostAgent
	prev hostmetrics.Sample
}

// agentStore holds the state of the agents.
type agentStore struct {
	mu      sync.RWMutex
	brokers map[int32]*brokerRec
	hosts   map[string]*hostRec

	brokerRd brokermetrics.Reader
	hostRd   hostmetrics.Reader
	// The transports of the agents, or why one could not be built.
	brokerTLS, hostTLS       *restclient.TLSSource // the TLS settings of the agents, whose authorities are followed on disk
	brokerTLSErr, hostTLSErr error

	// means holds the running mean of the slice of five minutes of each series.
	means map[string]*slotMean

	// lots holds the counters of the topics read at the brokers (topic_lots.go).
	lots *lotsStore
}

type slotMean struct {
	slot int64
	sum  float64
	n    int
	// val is the lowest or the highest value of the slot, for the metrics that are not a mean.
	val float64
}

// AgentFold says how the readings of a minute become the point of five minutes of a series of an agent.
type AgentFold uint8

const (
	// AgentPeak keeps the worst: the highest value (a lag, a queue, a percentile, a processor, a count of partitions).
	AgentPeak AgentFold = iota
	// AgentMean keeps the mean: the rates, which a sum over members adds up.
	AgentMean
	// AgentLow keeps the lowest: what is worse when it falls (free threads).
	AgentLow
)

// AgentFoldOf says how the series of a kind and a key ("<broker>|<metric>", "<host>|<metric>|<item>") is folded: the
// one place that knows the sense of each metric, for the points of five minutes and for the columns of a chart.
func AgentFoldOf(kind, key string) AgentFold {
	parts := strings.SplitN(key, "|", 3)
	if len(parts) < 2 {
		return AgentPeak
	}
	switch kind {
	case KindBrokerMetric:
		switch m := brokermetrics.Metric(parts[1]); {
		case brokermetrics.IsRate(m):
			return AgentMean
		case brokermetrics.IsLow(m):
			return AgentLow
		}
	case KindHostMetric:
		if hostmetrics.IsRate(hostmetrics.Metric(parts[1])) {
			return AgentMean
		}
	}
	return AgentPeak
}

// newAgents builds the readers the configuration asks for, unless the caller gives
// its own (a simulated cluster, a test). A transport that cannot be built (a CA file)
// does not stop the cluster: every reading fails with the reason.
func newAgents(cfg config.Cluster, o Options) *agentStore {
	a := &agentStore{brokers: map[int32]*brokerRec{}, hosts: map[string]*hostRec{}, means: map[string]*slotMean{}, lots: newLotsStore()}
	if m := cfg.Metrics; m != nil {
		a.brokerRd = o.BrokerReader
		if a.brokerRd == nil && !m.Sim {
			a.brokerTLS, a.brokerTLSErr = restclient.NewTLSSource("metrics", m.TLS)
			bo := brokermetrics.Options{Clock: o.Clock}
			if m.Source == config.MetricsJolokia {
				a.brokerRd = brokermetrics.NewJolokia(bo)
			} else {
				a.brokerRd = brokermetrics.NewPrometheus(bo)
			}
		}
	}
	if h := cfg.Hosts; h.ReadsHosts() {
		a.hostRd = o.HostReader
		if a.hostRd == nil && !h.Sim {
			a.hostTLS, a.hostTLSErr = restclient.NewTLSSource("hosts", h.TLS)
			a.hostRd = hostmetrics.NewNodeExporter(hostmetrics.Options{Clock: o.Clock})
		}
	}
	return a
}

// restart makes the references of the calculations start over, as at the start: the last sample of each agent, which
// the rates are taken from, is forgotten, so that no rate is worked out between a reading from before the state of the
// cluster change and one from after it (the counters of a machine that was replaced have no relation to the ones before).
// What is left: the values served and the series (readings admitted, of the cluster of the history, and stale
// like those of a cluster that does not answer), the means of the idle time and of the slices of five minutes (the
// same readings, in a window that ends by itself).
func (a *agentStore) restart() {
	a.lots.reset()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.brokers {
		r.prev = brokermetrics.Sample{}
	}
	for _, r := range a.hosts {
		r.prev = hostmetrics.Sample{}
	}
}

func (a *agentStore) close() {
	for _, r := range []any{a.brokerRd, a.hostRd} {
		if c, ok := r.(interface{ Close() }); ok {
			c.Close()
		}
	}
}

// agentTarget is an agent to read: its name, the endpoint, and why it cannot be.
type agentTarget struct {
	key     string
	id      int32
	brokers []int32 // the brokers of a host
	ep      promtext.Endpoint
	addr    string
	err     string
}

// splitAddress cuts a host:port that the configuration validated.
func splitAddress(addr string) (string, int) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr, 0
	}
	n, _ := strconv.Atoi(port)
	return host, n
}

func agentEndpoint(a config.Agent, tc *tls.Config, host string, port int) promtext.Endpoint {
	return promtext.Endpoint{Scheme: a.Scheme, Host: host, Port: port, Path: a.Path, Username: a.Username, Password: a.Password, TLS: tc, Timeout: AgentTimeout}
}

// brokerTargets lists the agents of the brokers a capture names: the host of the broker
// and the port of the section, or the address that overrides them.
func (c *Cluster) brokerTargets(topo *source.Topology) []agentTarget {
	m := c.cfg.Metrics
	out := make([]agentTarget, 0, len(topo.Brokers))
	tc := c.agents.brokerTLS.Config() // a new one when the file of authorities changed: a new transport then
	for _, b := range topo.Brokers {
		t := agentTarget{key: strconv.Itoa(int(b.ID)), id: b.ID}
		host, port := b.Host, m.Port
		if over, ok := m.Brokers[b.ID]; ok {
			host, port = splitAddress(over)
		}
		if m.Sim {
			host, port = b.Host, int(b.Port)
		}
		if host == "" {
			t.err = "the broker announces no host name: give its address in metrics.brokers"
		}
		t.ep = agentEndpoint(m.Agent, tc, host, port)
		t.ep.TLSSeen = c.agentCertSeen("agent:brokers", net.JoinHostPort(host, strconv.Itoa(port)), tc)
		t.addr = t.ep.URL()
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b agentTarget) int { return cmp.Compare(a.id, b.id) })
	return out
}

// hostTargets lists the machines of the brokers of a capture, grouped as the map groups
// them. The node_exporter of a machine is at the host name its first broker announces and
// the port of the section, unless hosts.names gives its address.
func (c *Cluster) hostTargets(topo *source.Topology) []agentTarget {
	h := c.cfg.Hosts
	brokers := make([]model.Broker, 0, len(topo.Brokers))
	for _, b := range topo.Brokers {
		brokers = append(brokers, model.Broker{ID: b.ID, Host: b.Host, Port: b.Port, Rack: b.Rack})
	}
	grouped, _ := model.GroupBrokers(brokers, h)
	byName := map[string]*agentTarget{}
	var out []*agentTarget
	tc := c.agents.hostTLS.Config() // a new one when the file of authorities changed: a new transport then
	for _, b := range grouped {
		t := byName[b.Machine]
		if t == nil {
			t = &agentTarget{key: b.Machine}
			host, port := b.Host, h.Port
			if over, ok := h.Names[b.Machine]; ok {
				host, port = splitAddress(over)
			}
			if h.Sim {
				host, port = b.Host, int(b.Port)
			}
			if host == "" {
				t.err = "the host has no name to reach: give its address in hosts.names"
			}
			t.ep = agentEndpoint(h.Agent, tc, host, port)
			t.ep.TLSSeen = c.agentCertSeen("agent:hosts", net.JoinHostPort(host, strconv.Itoa(port)), tc)
			t.addr = t.ep.URL()
			byName[b.Machine] = t
			out = append(out, t)
		}
		t.brokers = append(t.brokers, b.ID)
	}
	slices.SortFunc(out, func(a, b *agentTarget) int { return cmp.Compare(a.key, b.key) })
	res := make([]agentTarget, len(out))
	for i, t := range out {
		res[i] = *t
	}
	return res
}

// agentLoop reads the agents once the capture has named the brokers, then every minute
// from the start of the last reading: a round that is long does not push the next one back.
func (c *Cluster) agentLoop(ctx context.Context, read func(context.Context)) {
	for c.Latest().Topology == nil {
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(time.Second):
		}
	}
	for {
		start := c.clk.Now()
		c.guard(ctx, read)
		wait := max(AgentEvery-c.clk.Now().Sub(start), time.Second)
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(wait):
		}
	}
}

// stopped says that the caller gave up: the readings that it interrupted say nothing about the agents. A
// delay that ran out is not that: an agent that did not answer before it is silent.
func stopped(ctx context.Context) bool { return errors.Is(ctx.Err(), context.Canceled) }

// CollectBrokerAgents reads the agent of every broker of the latest capture, once.
func (c *Cluster) CollectBrokerAgents(ctx context.Context) {
	gen, changed := c.begin() // before anything is read: see admit
	topo := c.Latest().Topology
	a := c.agents
	if topo == nil || c.cfg.Metrics == nil || changed { // nothing is asked of the machines of another cluster
		return
	}
	targets := c.brokerTargets(topo)
	results := map[int32]brokermetrics.Result{}
	var asked map[int32][]string
	var more bool
	if a.brokerRd != nil && a.brokerTLSErr == nil {
		eps := make(map[int32]promtext.Endpoint, len(targets))
		for _, t := range targets {
			if t.err == "" {
				eps[t.id] = t.ep
			}
		}
		rctx, cancel := context.WithTimeout(ctx, agentBudget)
		asked, more = c.writtenTopics(topo)
		results = brokermetrics.ReadAllTopics(rctx, a.brokerRd, eps, asked, AgentConcurrency)
		cancel()
		if stopped(ctx) {
			return
		}
	}
	// Nothing is kept before the id is confirmed after the reading (see admitReading for what differs from the cycles of Kafka).
	if !c.admitReading(ctx, gen) {
		return
	}
	at := c.clk.Now()
	read := map[int32]brokermetrics.Sample{}
	for id, r := range results {
		if r.Err == nil {
			read[id] = r.Sample
		}
	}
	a.lots.absorb(at, asked, read)
	a.lots.setMore(more)
	a.mu.Lock()
	keep := map[int32]bool{}
	var puts []put
	for _, t := range targets {
		keep[t.id] = true
		rec := a.brokers[t.id]
		if rec == nil {
			rec = &brokerRec{}
			rec.Name = t.key
			a.brokers[t.id] = rec
		}
		rec.Address = t.addr
		res, read := results[t.id]
		switch {
		case t.err != "":
			rec.fail(at.UnixMilli(), errors.New(t.err))
		case a.brokerTLSErr != nil:
			rec.fail(at.UnixMilli(), a.brokerTLSErr)
		case a.brokerRd == nil:
			rec.fail(at.UnixMilli(), errors.New("no reader for the simulated agents"))
		case !read:
			rec.fail(at.UnixMilli(), errors.New("not read"))
		case res.Err != nil:
			rec.fail(at.UnixMilli(), res.Err)
		default:
			puts = append(puts, absorbBroker(rec, topo, t.id, res.Sample)...)
			c.noteTopicsProblem(rec, t.id, res.Sample.TopicsProblem)
		}
	}
	for id := range a.brokers { // a broker that left the capture is the lost broker's business
		if !keep[id] {
			delete(a.brokers, id)
		}
	}
	a.mu.Unlock()
	c.putAgents(KindBrokerMetric, puts)
}

// noteTopicsProblem logs the failure of the reading by topic of a broker when it appears or
// changes, and its end, never at every round.
func (c *Cluster) noteTopicsProblem(rec *brokerRec, id int32, problem string) {
	if problem == rec.topicsProblem {
		return
	}
	if problem != "" {
		c.log.Warn("the topics were not read at a broker", "broker", id, "problem", problem)
	} else {
		c.log.Info("the topics are read again at a broker", "broker", id)
	}
	rec.topicsProblem = problem
}

// put is a value to add to the series of an agent.
type put struct {
	key string
	t   int64
	v   float64
}

// absorbBroker takes a reading of a broker that came. It works on the record under the
// lock of the store.
func absorbBroker(rec *brokerRec, topo *source.Topology, id int32, s brokermetrics.Sample) []put {
	rec.Controller = isController(topo, id, s)
	rec.Version = s.Version
	vals := brokerValuesOf(rec.prev, s, rec.Controller && quorumKnown(topo), !quorumKnown(topo))
	rec.ProduceCalls = produceCallsOf(rec.prev, s)
	rec.prev = s
	missing := make([]string, 0, len(s.Missing))
	for _, m := range s.MissingRequired() {
		missing = append(missing, string(m))
	}
	at := s.At.UnixMilli()
	rec.succeed(at, missing)
	rec.ValuesAt, rec.Values = at, vals
	// The mean of the idle time of the last minutes.
	t := s.At.Unix()
	rec.idle, rec.Idle, rec.IdleN = idleMean(rec.idle, t, vals, brokermetrics.RequestHandlerIdle)
	rec.net, rec.NetIdle, rec.NetIdleN = idleMean(rec.net, t, vals, brokermetrics.NetworkIdle)
	puts := make([]put, 0, len(vals))
	for m, v := range vals {
		puts = append(puts, put{fmt.Sprintf("%d|%s", id, m), t, v})
	}
	return puts
}

// produceCallsOf is the Produce requests a second between two readings, nil when either is missing or the counter went back.
func produceCallsOf(prev, cur brokermetrics.Sample) *float64 {
	before, ok1 := prev.Counters[brokermetrics.ProduceMean]
	after, ok2 := cur.Counters[brokermetrics.ProduceMean]
	if prev.At.IsZero() || !cur.At.After(prev.At) || !ok1 || !ok2 || after < before {
		return nil
	}
	v := (after - before) / cur.At.Sub(prev.At).Seconds()
	return &v
}

// idleMean adds the reading of metric at t to the points of the last IdleWindow, and gives them
// with their mean and their number.
func idleMean(pts []idlePoint, t int64, vals map[brokermetrics.Metric]float64, metric brokermetrics.Metric) ([]idlePoint, float64, int) {
	if v, ok := vals[metric]; ok {
		pts = append(pts, idlePoint{t, v})
	}
	cut := t - int64(IdleWindow/time.Second)
	pts = slices.DeleteFunc(pts, func(p idlePoint) bool { return p.at <= cut })
	if len(pts) == 0 {
		return pts, 0, 0
	}
	sum := 0.0
	for _, p := range pts {
		sum += p.v
	}
	return pts, sum / float64(len(pts)), len(pts)
}

// isController says that a broker is a controller too (KRaft combined mode). The quorum decides when
// it is known: a node is one if it votes in it. Where it is not, the gauge of the controller does: a
// broker that is no controller does not export it, a controller that is not the active one exports 0, so
// only a value above 0 tells.
func isController(topo *source.Topology, id int32, s brokermetrics.Sample) bool {
	if q := topo.Quorum; q != nil && len(q.Voters) > 0 {
		return slices.Contains(q.Voters, id)
	}
	return s.Gauges[brokermetrics.ActiveController] > 0
}

func quorumKnown(topo *source.Topology) bool {
	return topo != nil && topo.Quorum != nil && len(topo.Quorum.Voters) > 0
}

// twoPoolsAbove is the idle rate over which a counter of one pool is out of reach, jitter included (1.001 seen at rest).
const twoPoolsAbove = 1.02

// brokerValues gives the values of a broker from two readings: the gauges as read, and
// the rates of the counters. The idle time of the request handlers is a ratio: Kafka 3.9
// has one counter for the pools of every thread of the JVM, so a node that is a broker and
// a controller (KRaft combined mode) adds the idle time of two pools. The pool of the
// controller idles at most 1, so one is taken off: what is left is a floor of the idle time of
// the broker, which a halving would lift above 50 % for ever. The broker's own pool of Kafka
// 4.x needs nothing. The ratio is kept between 0 and 1. controller says that the quorum confirms the node.
func brokerValues(prev, cur brokermetrics.Sample, controller bool) map[brokermetrics.Metric]float64 {
	return brokerValuesOf(prev, cur, controller, false)
}

// brokerValuesOf is brokerValues where controller is what the quorum confirms, and, with the quorum
// not read, a counter that climbs by clearly more than 1 a second can only be the sum of two pools.
func brokerValuesOf(prev, cur brokermetrics.Sample, controller, quorumUnread bool) map[brokermetrics.Metric]float64 {
	out := make(map[brokermetrics.Metric]float64, len(cur.Gauges)+len(cur.Counters))
	maps.Copy(out, cur.Gauges)
	maps.Copy(out, brokermetrics.Rates(prev, cur).Values)
	if v, ok := out[brokermetrics.RequestHandlerIdle]; ok {
		// Only the quorum tells that a node is a controller: the gauge of the active controller of a
		// ZooKeeper cluster comes with one pool, and the jitter of a counter at rest gives 1.001. Short of
		// the quorum, a value clearly over 1 is the only sign of two pools.
		if cur.AllPools && (controller || (quorumUnread && v > twoPoolsAbove)) {
			v--
		}
		out[brokermetrics.RequestHandlerIdle] = min(max(v, 0), 1)
	}
	maps.Copy(out, brokermetrics.Derived(out))
	return out
}

// CollectHostAgents reads the agent of every host of the latest capture, once.
func (c *Cluster) CollectHostAgents(ctx context.Context) {
	gen, changed := c.begin() // before anything is read: see admit
	topo := c.Latest().Topology
	a := c.agents
	if topo == nil || !c.cfg.Hosts.ReadsHosts() || changed { // nothing is asked of the machines of another cluster
		return
	}
	targets := c.hostTargets(topo)
	results := map[string]hostmetrics.Result{}
	if a.hostRd != nil && a.hostTLSErr == nil {
		eps := make(map[string]promtext.Endpoint, len(targets))
		for _, t := range targets {
			if t.err == "" {
				eps[t.key] = t.ep
			}
		}
		rctx, cancel := context.WithTimeout(ctx, agentBudget)
		results = hostmetrics.ReadAll(rctx, a.hostRd, eps, AgentConcurrency)
		cancel()
		if stopped(ctx) {
			return
		}
	}
	if !c.admitReading(ctx, gen) {
		return
	}
	at := c.clk.Now()
	a.mu.Lock()
	keep := map[string]bool{}
	var puts []put
	for _, t := range targets {
		keep[t.key] = true
		rec := a.hosts[t.key]
		if rec == nil {
			rec = &hostRec{}
			rec.Name = t.key
			a.hosts[t.key] = rec
		}
		rec.Address, rec.Brokers = t.addr, t.brokers
		res, read := results[t.key]
		switch {
		case t.err != "":
			rec.fail(at.UnixMilli(), errors.New(t.err))
		case a.hostTLSErr != nil:
			rec.fail(at.UnixMilli(), a.hostTLSErr)
		case a.hostRd == nil:
			rec.fail(at.UnixMilli(), errors.New("no reader for the simulated agents"))
		case !read:
			rec.fail(at.UnixMilli(), errors.New("not read"))
		case res.Err != nil:
			rec.fail(at.UnixMilli(), res.Err)
		default:
			puts = append(puts, absorbHost(rec, res.Sample)...)
		}
	}
	for name := range a.hosts {
		if !keep[name] {
			delete(a.hosts, name)
		}
	}
	a.mu.Unlock()
	c.putAgents(KindHostMetric, puts)
}

func absorbHost(rec *hostRec, s hostmetrics.Sample) []put {
	vals := hostValues(rec.prev, s)
	rec.prev = s
	missing := make([]string, 0, len(s.Missing))
	for _, m := range s.Missing {
		missing = append(missing, string(m))
	}
	at := s.At.UnixMilli()
	rec.succeed(at, missing)
	rec.ValuesAt, rec.Values = at, vals
	t := s.At.Unix()
	puts := make([]put, 0, len(vals))
	for k, v := range vals {
		puts = append(puts, put{rec.Name + "|" + string(k.Metric) + "|" + k.Item, t, v})
	}
	return puts
}

// hostValues gives the values of a host from two readings: the gauges as read, the rates
// of the counters and the CPU busy ratio, and two ratios worked out from the gauges.
func hostValues(prev, cur hostmetrics.Sample) map[hostmetrics.Key]float64 {
	out := make(map[hostmetrics.Key]float64, len(cur.Gauges))
	maps.Copy(out, cur.Gauges)
	maps.Copy(out, hostmetrics.Rates(prev, cur).Values)
	if total, ok := cur.Gauges[hostmetrics.Key{Metric: hostmetrics.MemoryTotal}]; ok && total > 0 {
		if avail, ok := cur.Gauges[hostmetrics.Key{Metric: hostmetrics.MemoryAvailable}]; ok {
			out[hostmetrics.Key{Metric: HostMemoryUsed}] = min(max(1-avail/total, 0), 1)
		}
	}
	for k, size := range cur.Gauges {
		if k.Metric != hostmetrics.FSSize {
			continue
		}
		free, ok1 := cur.Gauges[hostmetrics.Key{Metric: hostmetrics.FSFree, Item: k.Item}]
		avail, ok2 := cur.Gauges[hostmetrics.Key{Metric: hostmetrics.FSAvail, Item: k.Item}]
		if ok1 && ok2 && size > 0 {
			used := size - free
			if used+avail > 0 {
				out[hostmetrics.Key{Metric: HostFSUsed, Item: k.Item}] = min(max(used/(used+avail), 0), 1)
			}
		}
	}
	return out
}

// putAgents adds the values of a round to the series of the minute and of the five minutes. A slice of five
// minutes keeps what its metric is read by (AgentFoldOf): the mean of a rate, the lowest of the free threads, the
// worst of the rest, so that a minute of trouble does not vanish into the slice.
func (c *Cluster) putAgents(kind string, puts []put) {
	fine, coarse := c.bm60, c.bm300
	if kind == KindHostMetric {
		fine, coarse = c.hm60, c.hm300
	}
	c.bufMu.Lock()
	defer c.bufMu.Unlock()
	// The slice of five minutes the round is in: that of its readings, or the clock's when it has none.
	current := c.clk.Now().Unix() / int64(StepAgg)
	if len(puts) > 0 {
		current = 0
	}
	for _, p := range puts {
		v := scaled(p.v)
		fine.Add(p.key, p.t, v)
		mk := kind + "|" + p.key
		m := c.agents.means[mk]
		slot := p.t / int64(StepAgg)
		if m == nil || m.slot != slot {
			m = &slotMean{slot: slot}
			c.agents.means[mk] = m
		}
		fold := AgentFoldOf(kind, p.key)
		switch {
		case m.n == 0, fold == AgentPeak && p.v > m.val, fold == AgentLow && p.v < m.val:
			m.val = p.v
		}
		m.sum += p.v
		m.n++
		if fold == AgentMean {
			coarse.Add(p.key, p.t, scaled(m.sum/float64(m.n)))
		} else {
			coarse.Add(p.key, p.t, scaled(m.val))
		}
		current = max(current, slot)
	}
	// The mean of a slice that is over is of no use: a series that goes on starts a new one, and one that
	// stopped (a broker that left, a disk or an interface that disappeared, a host that is gone) leaves nothing.
	for k, m := range c.agents.means {
		if m.slot < current && strings.HasPrefix(k, kind+"|") {
			delete(c.agents.means, k)
		}
	}
}

func scaled(v float64) int64 { return int64(math.Round(v * MetricScale)) }

// Agents gives the state of the agents, as a copy.
func (c *Cluster) Agents() Agents {
	out := Agents{BrokersOn: c.cfg.Metrics != nil, HostsOn: c.cfg.Hosts.ReadsHosts()}
	if m := c.cfg.Metrics; m != nil {
		out.Source = m.Source
		if out.Source == "" {
			out.Source = config.MetricsPrometheus
		}
	}
	a := c.agents
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, id := range slices.Sorted(maps.Keys(a.brokers)) {
		r := a.brokers[id]
		b := r.BrokerAgent
		b.Missing = slices.Clone(b.Missing)
		b.Values = maps.Clone(b.Values)
		out.Brokers = append(out.Brokers, b)
	}
	for _, name := range slices.Sorted(maps.Keys(a.hosts)) {
		r := a.hosts[name]
		h := r.HostAgent
		h.Missing = slices.Clone(h.Missing)
		h.Brokers = slices.Clone(h.Brokers)
		h.Values = maps.Clone(h.Values)
		out.Hosts = append(out.Hosts, h)
	}
	return out
}

// Probe reads the agents of a cluster once, from the brokers a capture names, and says
// what each answered: for `koncierge check`. Nothing is kept. One reading has the gauges
// and the list of the metrics the agent lacks, not the rates.
//
// The brokers and the hosts each have a budget of their own, so that agents that do not answer on one side
// do not take the other's time. An agent that did not answer within its budget is silent, and is listed so.
func Probe(ctx context.Context, cfg config.Cluster, topo *source.Topology) Agents {
	c := New(cfg, nil, nil, Options{})
	c.latest.Topology = topo
	for _, read := range []func(context.Context){c.CollectBrokerAgents, c.CollectHostAgents} {
		own, cancel := context.WithTimeout(ctx, probeBudget)
		read(own)
		cancel()
	}
	c.agents.close()
	return c.Agents()
}

// probeBudget bounds the reading of the agents of one kind by Probe.
var probeBudget = 40 * time.Second

// HostMetricKeys lists the metrics of a host that the series kept have a point of in [from, to] (seconds), at
// the step asked: the mount points, disks and interfaces it had, whether or not its agent has answered since
// the start of Koncierge, and whether or not it is still read.
func (c *Cluster) HostMetricKeys(ctx context.Context, host string, step int32, from, to int64) ([]hostmetrics.Key, error) {
	prefix := host + "|"
	seen := map[hostmetrics.Key]bool{}
	err := c.EachBlock(ctx, KindHostMetric, step, from, to, func(key string, b series.Block) {
		if !strings.HasPrefix(key, prefix) || len(b.Points(from, to+1)) == 0 {
			return
		}
		if name, k, ok := SplitHostKey(key); ok && name == host {
			seen[k] = true
		}
	})
	if err != nil {
		return nil, err
	}
	return slices.Collect(maps.Keys(seen)), nil
}

// BrokerSeriesKey is the key of the series of a metric of a broker.
func BrokerSeriesKey(broker int32, m brokermetrics.Metric) string {
	return strconv.Itoa(int(broker)) + "|" + string(m)
}

// HostSeriesKey is the key of the series of a metric of a host.
func HostSeriesKey(host string, k hostmetrics.Key) string {
	return host + "|" + string(k.Metric) + "|" + k.Item
}

// SplitHostKey cuts the key of a series of a host.
func SplitHostKey(key string) (host string, k hostmetrics.Key, ok bool) {
	parts := strings.SplitN(key, "|", 3)
	if len(parts) != 3 {
		return "", hostmetrics.Key{}, false
	}
	return parts[0], hostmetrics.Key{Metric: hostmetrics.Metric(parts[1]), Item: parts[2]}, true
}

// newAgentBuffers makes the buffers of the series of the agents.
func (c *Cluster) newAgentBuffers() {
	c.bm60, c.bm300 = series.NewBuffer(StepCoarse, spanHour), series.NewBuffer(StepAgg, spanDay)
	c.hm60, c.hm300 = series.NewBuffer(StepCoarse, spanHour), series.NewBuffer(StepAgg, spanDay)
}
