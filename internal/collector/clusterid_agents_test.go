package collector

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"math"
	"net"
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
	"koncierge/internal/kafkaclient"
	"koncierge/internal/promtext"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The agents of the brokers and of the hosts, and the reading of the certificates, go through the guard of the id as
// the cycles of Kafka do (B8c): nothing is kept of what they read before the id is confirmed after the reading, nothing is
// read while the state of the cluster change lasts, and what they remember of past readings starts over when it ends. One
// difference, wanted: an id that cannot be read admits them, since a Kafka that is mute is what they must outlive.

// agentWorld is the machines at the addresses of the cluster: they answer for the cluster that the address is at (the
// twin), the first one with counters that move at a thousand a second, the second with a marker and counters of another
// order. Readings are one at a time, and the address may move at the start of the next one.
type agentWorld struct {
	tw     *twin
	clk    clock.Clock
	mu     sync.Mutex
	reads  int
	inRead func()
}

// enter counts a reading, runs the hook once, and says whether the machines are the second cluster's.
func (w *agentWorld) enter() (onB bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reads++
	if h := w.inRead; h != nil {
		w.inRead = nil
		h()
	}
	w.tw.mu.Lock()
	defer w.tw.mu.Unlock()
	return w.tw.onB
}

func (w *agentWorld) count() int { w.mu.Lock(); defer w.mu.Unlock(); return w.reads }

func (w *agentWorld) arm(f func()) { w.mu.Lock(); w.inRead = f; w.mu.Unlock() }

// probeBytes is the counter that the hosts have, whose rate is what the tests look at.
var probeBytes = hostmetrics.Key{Metric: "probe_bytes", Item: "eth0"}

type worldBrokers struct{ *agentWorld }

func (w worldBrokers) Read(context.Context, promtext.Endpoint) (brokermetrics.Sample, error) {
	onB := w.enter()
	now := w.clk.Now()
	if onB {
		return brokermetrics.Sample{At: now, Source: brokermetrics.SourcePrometheus,
			Gauges: map[brokermetrics.Metric]float64{marker + "gauge": 7}, Counters: map[brokermetrics.Metric]float64{brokermetrics.BytesIn: 9e12}}, nil
	}
	return brokermetrics.Sample{At: now, Source: brokermetrics.SourcePrometheus,
		Gauges:   map[brokermetrics.Metric]float64{brokermetrics.NetworkIdle: 0.9},
		Counters: map[brokermetrics.Metric]float64{brokermetrics.BytesIn: float64(now.Sub(start)/time.Second) * 1000}}, nil
}

type worldHosts struct{ *agentWorld }

func (w worldHosts) Read(context.Context, promtext.Endpoint) (hostmetrics.Sample, error) {
	onB := w.enter()
	now := w.clk.Now()
	if onB {
		return hostmetrics.Sample{At: now, Gauges: map[hostmetrics.Key]float64{{Metric: marker + "gauge", Item: marker + "disk"}: 7},
			Counters: map[hostmetrics.Key]float64{probeBytes: 9e12}}, nil
	}
	return hostmetrics.Sample{At: now, Gauges: map[hostmetrics.Key]float64{{Metric: hostmetrics.MemoryTotal}: 100, {Metric: hostmetrics.MemoryAvailable}: 50},
		Counters: map[hostmetrics.Key]float64{probeBytes: float64(now.Sub(start)/time.Second) * 1000}}, nil
}

// agentsOnTwin is a collector on the twin whose agents and hosts are read in the agentWorld.
type agentsOnTwin struct {
	*rig
	tw     *twin
	brk    *agentWorld
	hst    *agentWorld
	rounds int
}

func newAgentsOnTwin(t *testing.T) *agentsOnTwin {
	t.Helper()
	r := newRig(t)
	tw := newTwin(r)
	a := &agentsOnTwin{rig: r, tw: tw, brk: &agentWorld{tw: tw, clk: r.clk}, hst: &agentWorld{tw: tw, clk: r.clk}}
	cfg := r.cfg
	cfg.Metrics = &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Sim: true}}
	cfg.Hosts = config.Hosts{Agent: config.Agent{Sim: true}}
	r.coll = New(cfg, tw, r.hist, Options{Clock: r.clk, BrokerReader: worldBrokers{a.brk}, HostReader: worldHosts{a.hst}})
	return a
}

// round is a minute: a topology (which tells the state), the agents of the brokers, those of the hosts, and the flush.
func (a *agentsOnTwin) round() {
	a.clk.Advance(time.Minute)
	a.coll.CollectTopology(a.ctx)
	a.coll.CollectBrokerAgents(a.ctx)
	a.coll.CollectHostAgents(a.ctx)
	a.coll.flush(a.ctx)
	a.rounds++
}

// rates gives the rate of the counter of a broker and of a host, when the last reading has one.
func (a *agentsOnTwin) rates() (broker, host float64, okB, okH bool) {
	ag := a.coll.Agents()
	if len(ag.Brokers) > 0 {
		broker, okB = ag.Brokers[0].Values[brokermetrics.BytesIn]
	}
	if len(ag.Hosts) > 0 {
		host, okH = ag.Hosts[0].Values[probeBytes]
	}
	return
}

// readingDates gives the date of the last reading of every agent that came.
func (a *agentsOnTwin) readingDates() (out []int64) {
	ag := a.coll.Agents()
	for _, b := range ag.Brokers {
		out = append(out, b.ValuesAt)
	}
	for _, h := range ag.Hosts {
		out = append(out, h.ValuesAt)
	}
	return out
}

// agentHolds lists what the collector serves or remembers of its agents that holds a text: the values served, the previous
// readings the rates come from, the means, and the keys of the buffers of the series.
func agentHolds(c *Cluster, text string) []string {
	var found []string
	has := func(where, s string) {
		if strings.Contains(s, text) {
			found = append(found, where)
		}
	}
	ag := c.Agents()
	for _, b := range ag.Brokers {
		j, _ := json.Marshal(b)
		has("served broker", string(j))
	}
	for _, h := range ag.Hosts {
		j, _ := json.Marshal(h)
		has("served host", string(j))
		for k := range h.Values {
			has("served host values", string(k.Metric)+"|"+k.Item)
		}
	}
	c.agents.mu.RLock()
	for _, rec := range c.agents.brokers {
		j, _ := json.Marshal(rec.prev)
		has("previous reading of a broker", string(j))
	}
	for _, rec := range c.agents.hosts {
		j, _ := json.Marshal(rec.prev.Counters)
		has("previous reading of a host", string(j))
		for k := range rec.prev.Gauges {
			has("previous reading of a host", string(k.Metric)+"|"+k.Item)
		}
	}
	for k := range c.agents.means {
		has("means", k)
	}
	c.agents.mu.RUnlock()
	c.bufMu.RLock()
	for name, b := range map[string]*series.Buffer{"bm60": c.bm60, "bm300": c.bm300, "hm60": c.hm60, "hm300": c.hm300} {
		has("buffer "+name, strings.Join(b.Keys(), "\n"))
	}
	c.bufMu.RUnlock()
	return found
}

// A cluster is replaced at the address and comes back: the machines of the brokers and of the hosts answer for it, and
// nothing they said of the second is left. Three ways to leave: the address moves between two cycles, in the middle of the
// reading of the agents of the brokers, in the middle of the reading of those of the hosts. While the state lasts no
// machine is read and no file is touched; on the return no rate is worked out between a reading from before the state and
// one from after it.
func TestARoundTripOfTheAddressKeepsNothingOfTheAgentsOfTheSecondCluster(t *testing.T) {
	a := newAgentsOnTwin(t)
	r, tw, ctx := a.rig, a.tw, a.ctx
	nonGap := func() (n int) {
		for _, e := range r.journal() {
			if e.Type != store.EvCollectionGap {
				n++
			}
		}
		return n
	}
	healthy := func(n int) {
		t.Helper()
		for range n {
			a.round()
		}
		b, h, okB, okH := a.rates()
		if a.coll.ClusterChange() != nil || r.hist.Suspended() || !okB || !okH || math.Abs(b-1000) > 1e-6 || math.Abs(h-1000) > 1e-6 {
			t.Fatalf("the first cluster is not healthy: state %+v, rates %v %v (%v %v)", a.coll.ClusterChange(), b, h, okB, okH)
		}
	}
	a.coll.CollectTopology(ctx)
	healthy(3)
	events := nonGap()
	if got := agentHolds(a.coll, marker); len(got) != 0 {
		t.Fatalf("the marker is in the agents of the first cluster alone: %v", got)
	}

	for _, ph := range []struct {
		name  string
		start func()
	}{
		{"between two cycles", func() { tw.move(true); a.clk.Advance(time.Minute); a.coll.CollectTopology(ctx) }},
		{"inside the reading of the brokers", func() { a.brk.arm(func() { tw.move(true) }); a.round() }},
		{"inside the reading of the hosts", func() { a.hst.arm(func() { tw.move(true) }); a.round() }},
	} {
		healthy(2)
		ph.start()
		if ch := a.coll.ClusterChange(); ch == nil || ch.Received != "other-second" || !r.hist.Suspended() {
			t.Fatalf("%s: the state is not held: %+v", ph.name, ch)
		}
		if got := agentHolds(a.coll, marker); len(got) != 0 {
			t.Errorf("%s: what was read of the second cluster is kept: %v", ph.name, got)
		}
		// While the state lasts: no machine is read, no file moves, what is served stays.
		disk, brokerReads, hostReads, dates := files(t, r.hist.Dir()), a.brk.count(), a.hst.count(), a.readingDates()
		for range 3 {
			a.round()
		}
		if got := files(t, r.hist.Dir()); got != disk {
			t.Errorf("%s: a file of the history changed while the state lasts", ph.name)
		}
		if a.brk.count() != brokerReads || a.hst.count() != hostReads {
			t.Errorf("%s: the machines were read while the state lasts: brokers %d to %d, hosts %d to %d", ph.name, brokerReads, a.brk.count(), hostReads, a.hst.count())
		}
		if got := a.readingDates(); !slices.Equal(got, dates) {
			t.Errorf("%s: what is served changed while the state lasts: %v then %v", ph.name, dates, got)
		}

		// The return: the first reading after it has no rate (nothing to take it from), the next has one.
		tw.move(false)
		a.round()
		if a.coll.ClusterChange() != nil || r.hist.Suspended() {
			t.Fatalf("%s: the state did not end", ph.name)
		}
		if b, h, okB, okH := a.rates(); okB || okH {
			t.Errorf("%s: a rate was worked out between a reading from before the state and one from after it: %v %v", ph.name, b, h)
		}
		a.round()
		if b, h, okB, okH := a.rates(); !okB || !okH || math.Abs(b-1000) > 1e-6 || math.Abs(h-1000) > 1e-6 {
			t.Errorf("%s: the second reading after the return has no rate: %v %v (%v %v)", ph.name, b, h, okB, okH)
		}
		if got := agentHolds(a.coll, marker); len(got) != 0 {
			t.Errorf("%s: after the return the collector holds something of the second cluster: %v", ph.name, got)
		}
		a.coll.flush(ctx)
		if got := historyHolds(t, r.hist.Dir(), marker); len(got) != 0 {
			t.Errorf("%s: the history holds the second cluster: %v", ph.name, got)
		}
	}
	if n := nonGap(); n != events {
		t.Errorf("%d events were born of the round trips: %+v", n-events, r.journal())
	}
}

// A Kafka that does not answer takes nothing from the agents: the id cannot be read for several minutes, the cluster is
// not in the state of the change, and the metrics of the brokers and of the hosts go on, rates included. The cycles of
// Kafka skip theirs meanwhile (what tells that the id is really unreadable).
func TestAMuteKafkaTakesNothingFromTheAgents(t *testing.T) {
	a := newAgentsOnTwin(t)
	r, tw := a.rig, a.tw
	a.coll.CollectTopology(a.ctx)
	for range 3 {
		a.round()
	}
	tw.mu.Lock()
	tw.idErr = errors.New("no broker answers")
	tw.mu.Unlock()
	for range 4 {
		a.round()
	}
	now := r.clk.Now().UnixMilli()
	b, h, okB, okH := a.rates()
	if !okB || !okH || math.Abs(b-1000) > 1e-6 || math.Abs(h-1000) > 1e-6 {
		t.Errorf("the rates of the agents while Kafka is mute: %v %v (%v %v)", b, h, okB, okH)
	}
	for _, d := range a.readingDates() {
		if d != now {
			t.Errorf("the last reading of an agent is of %d, not of the last round (%d)", d, now)
		}
	}
	if hl := r.coll.Health(); hl.LastTopologyOK || !strings.Contains(hl.TopologyError, "cluster id") || r.coll.ClusterChange() != nil || r.hist.Suspended() {
		t.Errorf("Kafka is not mute for the collector: %+v", hl)
	}
	// What was read is in the series, flushed to the history.
	ag := r.coll.Agents()
	from, to := start.Unix(), r.clk.Now().Unix()
	blk, err := r.coll.Series(a.ctx, KindHostMetric, HostSeriesKey(ag.Hosts[0].Name, probeBytes), StepCoarse, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(blk.Points(from, to+1)); n < 6 {
		t.Errorf("%d points of a host metric over seven minutes, three of them with Kafka mute", n)
	}
}

// movingChain is a TLS address that shows the certificate of the cluster that the address is at, counts the handshakes it
// has, and may move the address when one comes.
type movingChain struct {
	addr    string
	tw      *twin
	mu      sync.Mutex
	hellos  int
	onHello func()
}

func (m *movingChain) count() int { m.mu.Lock(); defer m.mu.Unlock(); return m.hellos }

func serveMoving(t *testing.T, tw *twin, chains [2]*chain) *movingChain {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := &movingChain{addr: ln.Addr().String(), tw: tw}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		m.mu.Lock()
		m.hellos++
		hook := m.onHello
		m.onHello = nil
		m.mu.Unlock()
		if hook != nil {
			hook()
		}
		tw.mu.Lock()
		i := 0
		if tw.onB {
			i = 1
		}
		tw.mu.Unlock()
		ch := chains[i]
		return &tls.Certificate{Certificate: [][]byte{ch.leaf.Raw}, PrivateKey: ch.leafKey}, nil
	}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				conn := tls.Server(c, cfg)
				if conn.Handshake() == nil {
					conn.SetReadDeadline(time.Now().Add(time.Second))
					conn.Read(make([]byte, 1))
				}
			}()
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return m
}

// atTLS is the twin whose only broker is the TLS address, the others being at ports that refuse at once.
type atTLS struct {
	*twin
	addr string
}

func (s atTLS) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.twin.Topology(ctx)
	if err != nil {
		return nil, err
	}
	host, port, _ := net.SplitHostPort(s.addr)
	n, _ := strconv.Atoi(port)
	for i := range topo.Brokers {
		topo.Brokers[i].Host, topo.Brokers[i].Port = "127.0.0.1", int32(1+i)
	}
	topo.Brokers[0].Host, topo.Brokers[0].Port = host, int32(n)
	return topo, nil
}

// certsOnTwin is a collector that reads the certificate of an address that belongs to the twin.
func certsOnTwin(t *testing.T, name string, first, second *chain) (*rig, *twin, *movingChain, *Cluster) {
	t.Helper()
	r := newRig(t)
	tw := newTwin(r)
	m := serveMoving(t, tw, [2]*chain{first, second})
	cfg := r.cfg
	cfg.ID, cfg.Sim, cfg.Bootstrap = "certs-"+name, "", []string{m.addr}
	cfg.TLS = config.TLS{Enabled: true, CAFile: pemFile(t, t.TempDir(), "ca.pem", first.root, second.root)}
	c := New(cfg, atTLS{twin: tw, addr: m.addr}, r.hist, Options{Clock: r.clk})
	return r, tw, m, c
}

func otherChain(t *testing.T) *chain {
	t.Helper()
	root, rootKey := mkCert(t, "Other Root", inDays(3650), true, nil, nil)
	leaf, leafKey := mkCert(t, marker+"broker", inDays(30), false, root, rootKey)
	return &chain{root: root, leaf: leaf, leafKey: leafKey, dir: t.TempDir()}
}

// holdsMarker says whether a certificate of the state served is the second cluster's.
func holdsMarker(c *Cluster) bool {
	for _, s := range c.CertExpiries() {
		if strings.Contains(s.Subject, marker) || strings.Contains(s.Target, marker) {
			return true
		}
	}
	return false
}

// The certificates of the addresses of the cluster go through the guard: while the state lasts none is probed (the
// reading of the hour finds the state and leaves), and when it ends they are all read again at once, not an hour later; the
// readings that were kept before are not trusted.
func TestARoundTripOfTheAddressReadsNoCertificateWhileTheStateLasts(t *testing.T) {
	first, second := newChain(t, inDays(3650), inDays(30)), otherChain(t)
	r, tw, m, c := certsOnTwin(t, "loop", first, second)
	ctx, cancel := context.WithCancel(context.Background())
	wait := c.startCerts(ctx)
	defer func() { cancel(); wait() }()
	waitFor(t, "the first reading", func() bool { s, ok := find(t, c, CertBroker, m.addr); return ok && s.Verified })
	c.CollectTopology(ctx) // the history keeps the id of the first cluster
	if s, _ := find(t, c, CertBroker, m.addr); s.Subject != "CN=broker" {
		t.Fatalf("the first reading: %+v", s)
	}

	tw.move(true)
	r.clk.Advance(30 * time.Second)
	c.CollectTopology(ctx)
	if c.ClusterChange() == nil {
		t.Fatal("the state is not held")
	}
	hellos := m.count()
	r.clk.Advance(certsEvery) // the hour: the loop reads, and finds the state
	time.Sleep(150 * time.Millisecond)
	if n := m.count(); n != hellos {
		t.Errorf("%d handshakes while the state lasts", n-hellos)
	}
	if s, _ := find(t, c, CertBroker, m.addr); s.Subject != "CN=broker" || holdsMarker(c) {
		t.Errorf("while the state lasts: %+v", s)
	}
	// An ordinary connection to the other cluster notes no chain either.
	c.noteHandshake(m.addr, kafkaclient.CertExpiry{Subject: "CN=" + marker + "broker", Role: "leaf", NotAfter: second.leaf.NotAfter, Cert: second.leaf, Top: second.root})
	if holdsMarker(c) {
		t.Error("a handshake of the second cluster is kept while the state lasts")
	}

	tw.move(false)
	r.clk.Advance(30 * time.Second)
	c.CollectTopology(ctx) // the state ends: the certificates are read again, at once
	if c.ClusterChange() != nil {
		t.Fatal("the state did not end")
	}
	now := r.clk.Now()
	waitFor(t, "the reading that follows the return", func() bool { s, ok := find(t, c, CertBroker, m.addr); return ok && s.ReadAt.Equal(now) })
	if s, _ := find(t, c, CertBroker, m.addr); s.Subject != "CN=broker" || holdsMarker(c) {
		t.Errorf("after the return: %+v", s)
	}
}

// The address moves between the probe of a certificate and the confirmation of the id: the chain read is the second
// cluster's, it is not kept, and the state is raised by the reading itself. On the return what the addresses showed before
// is not trusted either: it has to be read again.
func TestACertificateReadAsTheAddressMovesIsNotKept(t *testing.T) {
	first, second := newChain(t, inDays(3650), inDays(30)), otherChain(t)
	r, tw, m, c := certsOnTwin(t, "moving", first, second)
	ctx := context.Background()
	c.CollectTopology(ctx)
	c.readCerts(ctx)
	before, ok := find(t, c, CertBroker, m.addr)
	if !ok || before.Subject != "CN=broker" {
		t.Fatalf("the first reading: %+v", before)
	}

	r.clk.Advance(time.Hour)
	m.mu.Lock()
	m.onHello = func() { tw.move(true) }
	m.mu.Unlock()
	c.readCerts(ctx)
	if ch := c.ClusterChange(); ch == nil || ch.Received != "other-second" {
		t.Fatalf("the reading did not see the other cluster: %+v", ch)
	}
	if s, _ := find(t, c, CertBroker, m.addr); holdsMarker(c) || !s.ReadAt.Equal(before.ReadAt) {
		t.Errorf("the chain of the second cluster was kept: %+v", s)
	}

	tw.move(false)
	r.clk.Advance(time.Minute)
	c.CollectTopology(ctx)
	if c.ClusterChange() != nil {
		t.Fatal("the state did not end")
	}
	if s, ok := find(t, c, CertBroker, m.addr); ok {
		t.Errorf("a reading from before the state is still there: %+v", s)
	}
	c.readCerts(ctx)
	if s, ok := find(t, c, CertBroker, m.addr); !ok || s.Subject != "CN=broker" || !s.ReadAt.Equal(r.clk.Now()) {
		t.Errorf("after the return: %+v", s)
	}
}

// A Kafka that does not answer takes nothing from the reading of the certificates: the certificate that has expired
// is read while the id cannot be, which is the case it exists for.
func TestAMuteKafkaTakesNothingFromTheCertificates(t *testing.T) {
	expired := newChain(t, inDays(3650), inDays(-1))
	r, tw, m, c := certsOnTwin(t, "mute", expired, otherChain(t))
	ctx := context.Background()
	c.CollectTopology(ctx)
	tw.mu.Lock()
	tw.idErr = errors.New("no broker answers")
	tw.mu.Unlock()
	r.clk.Advance(time.Hour)
	for range 3 {
		c.readCerts(ctx)
		r.clk.Advance(time.Hour)
	}
	s, ok := find(t, c, CertBroker, m.addr)
	if !ok || !s.NotAfter.Equal(expired.leaf.NotAfter) || !s.ReadAt.Equal(r.clk.Now().Add(-time.Hour)) {
		t.Errorf("the expired certificate while Kafka is mute: %+v %v", s, ok)
	}
	if c.ClusterChange() != nil || r.hist.Suspended() {
		t.Errorf("a mute Kafka is not another cluster: %+v", c.ClusterChange())
	}
}

// The guard says when it has spoken: a collector that has not been told yet whether the address answers for the cluster of
// its history is awaiting, from the start to the first answer of the address, whichever it is. Nothing waits without an id
// kept (the first contact), nor when the answer is that there is none.
func TestTheGuardSaysWhenItHasSpoken(t *testing.T) {
	r := newRig(t)
	tw := newTwin(r)
	ctx := r.ctx
	fresh := func() *Cluster { return New(r.cfg, tw, r.hist, Options{Clock: r.clk}) }

	first := fresh()
	if first.AwaitingVerdict(ctx) {
		t.Error("awaiting on a first contact: no id is kept")
	}
	first.CollectTopology(ctx)
	if first.AwaitingVerdict(ctx) {
		t.Error("awaiting after the first contact")
	}

	restarted := fresh() // the history keeps "first"
	if !restarted.AwaitingVerdict(ctx) {
		t.Fatal("a restart does not await a verdict")
	}
	tw.mu.Lock()
	tw.idErr = errors.New("no broker answers")
	tw.mu.Unlock()
	restarted.CollectFeatures(ctx)
	if !restarted.AwaitingVerdict(ctx) {
		t.Error("an id that cannot be read is a verdict")
	}
	tw.mu.Lock()
	tw.idErr = nil
	tw.mu.Unlock()
	restarted.CollectFeatures(ctx)
	if restarted.AwaitingVerdict(ctx) {
		t.Error("still awaiting after the same id")
	}

	other := fresh()
	tw.move(true)
	other.CollectFeatures(ctx)
	if other.AwaitingVerdict(ctx) || other.ClusterChange() == nil {
		t.Errorf("another id: awaiting %v, state %+v", other.AwaitingVerdict(ctx), other.ClusterChange())
	}
	tw.move(false)

	silent := fresh()
	tw.ids[0] = ""
	silent.CollectFeatures(ctx)
	if silent.AwaitingVerdict(ctx) || silent.ClusterChange() != nil {
		t.Errorf("an id that is not given: awaiting %v, state %+v", silent.AwaitingVerdict(ctx), silent.ClusterChange())
	}
}
