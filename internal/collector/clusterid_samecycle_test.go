package collector

import (
	"context"
	"crypto/tls"
	"net"
	"sync"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/config"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/offsetstream"
	"koncierge/internal/promtext"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The generation of the guard (B8f): a cycle that began on the first cluster, whose reading met the second, and during
// which another cycle raised the state and lowered it (the address went to the second cluster and came back), is not admitted
// by the confirmation that follows, which says "the same id" since the first cluster answers again. The tests below play it
// for each cycle: nothing the cycle read of the second cluster is kept.

// afterTwin is the twin whose reads run a hook once they have read the cluster that answers at the address: the address
// may move, and the state rise and fall, between the reading of a cycle and its confirmation.
type afterTwin struct {
	*twin
	after func(kind string)
}

func (w *afterTwin) done(kind string) {
	if h := w.after; h != nil {
		h(kind)
	}
}

// Topology gives what the cluster at the address has, with the id that the first request of the cycle got: the first cluster's.
func (w *afterTwin) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := w.twin.Topology(ctx)
	if err != nil {
		return nil, err
	}
	t.ClusterID = w.twin.ids[0]
	w.done("topology")
	return t, nil
}

func (w *afterTwin) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	s, err := w.twin.Offsets(ctx, topics, groups)
	w.done("offsets")
	return s, err
}

func (w *afterTwin) ACLs(ctx context.Context) ([]security.ACL, error) {
	a, err := w.twin.ACLs(ctx)
	w.done("acls")
	return a, err
}

func (w *afterTwin) Features(ctx context.Context) (*kafkaclient.Features, error) {
	f, err := w.twin.Features(ctx)
	w.done("features")
	return f, err
}

// tripBrokers and tripHosts read the agents one at a time: the first reading goes to the cluster that pre moved the address
// to, and after it the hook runs.
type tripBrokers struct {
	worldBrokers
	mu         sync.Mutex
	pre, after func()
}

func (w *tripBrokers) Read(ctx context.Context, ep promtext.Endpoint) (brokermetrics.Sample, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if p := w.pre; p != nil {
		w.pre = nil
		p()
	}
	s, err := w.worldBrokers.Read(ctx, ep)
	if f := w.after; f != nil {
		w.after = nil
		f()
	}
	return s, err
}

type tripHosts struct {
	worldHosts
	mu         sync.Mutex
	pre, after func()
}

func (w *tripHosts) Read(ctx context.Context, ep promtext.Endpoint) (hostmetrics.Sample, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if p := w.pre; p != nil {
		w.pre = nil
		p()
	}
	s, err := w.worldHosts.Read(ctx, ep)
	if f := w.after; f != nil {
		w.after = nil
		f()
	}
	return s, err
}

// A cycle that begins on the first cluster, reads the second, and whose confirmation says "the same id" because the first
// answers again after another cycle raised the state and lowered it, keeps nothing of what it read: for each cycle that reads
// (topology, offsets, ACLs, features, commits, agents of the brokers, agents of the hosts). The certificates have their own test.
func TestAWholeRoundTripInsideOneCycleKeepsNothingOfTheSecondCluster(t *testing.T) {
	for _, k := range []string{"topology", "offsets", "acls", "features", "commits", "agents of the brokers", "agents of the hosts"} {
		t.Run(k, func(t *testing.T) { roundTripInsideOneCycle(t, k) })
	}
}

// roundTripInsideOneCycle plays the round trip inside the cycle k, on a collector of its own.
func roundTripInsideOneCycle(t *testing.T, k string) {
	r := newRig(t)
	tw := newTwin(r)
	src := &afterTwin{twin: tw}
	fs := newFakeStream(offsetstream.Live)
	ms := &movingStream{fakeStream: fs}
	brk, hst := &agentWorld{tw: tw, clk: r.clk}, &agentWorld{tw: tw, clk: r.clk}
	tb, th := &tripBrokers{worldBrokers: worldBrokers{brk}}, &tripHosts{worldHosts: worldHosts{hst}}
	cfg := r.cfg
	cfg.Metrics = &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Sim: true}}
	cfg.Hosts = config.Hosts{Agent: config.Agent{Sim: true}}
	r.coll = New(cfg, src, r.hist, Options{Clock: r.clk, OffsetStream: ms, BrokerReader: tb, HostReader: th})
	c, ctx := r.coll, r.ctx

	var group string
	var commits uint64
	cycles := func() {
		c.CollectFeatures(ctx)
		c.CollectTopology(ctx)
		c.CollectOffsets(ctx)
		c.CollectACLs(ctx)
		c.CollectCommits(ctx)
		c.CollectBrokerAgents(ctx)
		c.CollectHostAgents(ctx)
	}
	round := func() {
		r.clk.Advance(30 * time.Second)
		commits += 10
		fs.total(group, commits, false)
		cycles()
		c.flush(ctx)
		c.prune(ctx, r.clk.Now())
	}
	healthy := func(n int) {
		t.Helper()
		for range n {
			round()
		}
		if h := c.Health(); c.ClusterChange() != nil || !h.LastTopologyOK || !h.LastOffsetsOK || h.StoreError != "" || r.hist.Suspended() {
			t.Fatalf("the first cluster is not healthy: %+v, suspended %v", h, r.hist.Suspended())
		}
	}
	c.CollectTopology(ctx)
	group = c.Latest().Topology.Groups[0].Name
	healthy(4)
	nonGap := func() (n int) {
		for _, e := range r.journal() {
			if e.Type != store.EvCollectionGap {
				n++
			}
		}
		return n
	}
	events := nonGap()
	if got := append(memoryHolds(c, tw, marker), agentHolds(c, marker)...); len(got) != 0 {
		t.Fatalf("the marker is in the memory of the first cluster alone: %v", got)
	}

	// trip is what happens during the cycle, once it has read the second cluster: another cycle sees the id of the second
	// cluster and raises the state; the first cluster answers again; the topology cycle sees it and lowers the state. The
	// two cycles that would read what the lowering reads again (topology, features) have it lowered directly.
	var kind string
	trip := func() {
		t.Helper()
		c.CollectFeatures(ctx)
		if c.ClusterChange() == nil {
			t.Errorf("(%s) the other cycle did not raise the state", kind)
		}
		tw.move(false)
		if kind == "topology" || kind == "features" {
			c.leaveChange(ctx)
		} else {
			c.CollectTopology(ctx)
		}
		if c.ClusterChange() != nil || r.hist.Suspended() {
			t.Errorf("(%s) the state was not lowered", kind)
		}
	}
	// moveAt has the second cluster answer the reading of that kind, then runs trip after it.
	moveAt := func(k string) {
		tw.before = func(got string) {
			if got == k {
				tw.before = nil
				tw.move(true)
			}
		}
		src.after = func(got string) {
			if got == k {
				src.after = nil
				trip()
			}
		}
	}
	run := map[string]func(){
		"topology": func() { moveAt("topology"); c.CollectTopology(ctx) },
		"offsets":  func() { moveAt("offsets"); c.CollectOffsets(ctx) },
		"acls":     func() { moveAt("acls"); c.CollectACLs(ctx) },
		"features": func() { moveAt("features"); c.CollectFeatures(ctx) },
		"commits": func() {
			// No boundary taken yet (as at the start): the track that the exit starts over is then the track the cycle began
			// with, and only the generation tells that a transition came meanwhile.
			c.commitsMu.Lock()
			c.commitTrack = commitTrack{}
			c.commitsMu.Unlock()
			ms.hook = func() {
				fs.total(group, 9_000_000, false) // what the stream reads of the second cluster
				tw.move(true)
				trip()
			}
			c.CollectCommits(ctx)
		},
		"agents of the brokers": func() {
			tb.pre, tb.after = func() { tw.move(true) }, trip
			c.CollectBrokerAgents(ctx)
		},
		"agents of the hosts": func() {
			th.pre, th.after = func() { tw.move(true) }, trip
			c.CollectHostAgents(ctx)
		},
	}
	kind = k
	healthy(2)
	served := c.Latest()
	r.clk.Advance(30 * time.Second)
	commits += 10
	fs.total(group, commits, false)
	run[k]()
	if tb.after != nil || th.after != nil || src.after != nil || ms.hook != nil {
		t.Fatalf("(%s) the address did not move during the cycle", k)
	}
	if c.ClusterChange() != nil || r.hist.Suspended() {
		t.Fatalf("(%s) the state stands after the round trip", k)
	}
	if got := append(memoryHolds(c, tw, marker), agentHolds(c, marker)...); len(got) != 0 {
		t.Errorf("(%s) the cycle kept what it read of the second cluster: %v", k, got)
	}
	switch k {
	case "topology":
		if snap := c.Latest(); snap.Topology != served.Topology {
			t.Errorf("(topology) the reading of the second cluster is served")
		}
	case "offsets":
		if snap := c.Latest(); snap.Offsets != served.Offsets || snap.Previous != served.Previous {
			t.Errorf("(offsets) the sample of the second cluster is served")
		}
	case "features":
		if c.featuresRead.Load() {
			t.Errorf("(features) the features are said to be read, the source forgot them")
		}
	case "commits":
		c.commitsMu.Lock()
		track := c.commitTrack
		c.commitsMu.Unlock()
		if track.total != nil || track.at != 0 {
			t.Errorf("(commits) the boundary was kept: %+v", track)
		}
		if pts := commitPoints(t, r, group); len(pts) > 0 && pts[len(pts)-1].V >= 1_000_000*MetricScale {
			t.Errorf("(commits) a slice of the second cluster is counted: %+v", pts[len(pts)-1])
		}
	}
	healthy(2)
	if got := append(memoryHolds(c, tw, marker), agentHolds(c, marker)...); len(got) != 0 {
		t.Errorf("(%s) after two more rounds the collector holds something of the second cluster: %v", k, got)
	}
	if n := nonGap(); n != events {
		t.Errorf("(%s) %d events were born of the round trip: %+v", k, n-events, r.journal())
	}
	if evs := r.aclEvents(); len(evs) != 0 {
		t.Errorf("(%s) events of ACLs after the round trip: %+v", k, evs)
	}
	c.flush(ctx)
	if got := historyHolds(t, r.hist.Dir(), marker); len(got) != 0 {
		t.Errorf("(%s) the history holds the second cluster: %v", k, got)
	}
}

// movingTLS is a TLS address that shows the certificate of the cluster the address is at; pre runs when a handshake comes,
// before the chain is chosen (the address may move there), and after once it is (the state may rise and fall before the
// handshake ends).
type movingTLS struct {
	addr       string
	mu         sync.Mutex
	pre, after func()
}

func serveMovingTLS(t *testing.T, tw *twin, chains [2]*chain) *movingTLS {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := &movingTLS{addr: ln.Addr().String()}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		m.mu.Lock()
		pre, after := m.pre, m.after
		m.pre, m.after = nil, nil
		m.mu.Unlock()
		if pre != nil {
			pre()
		}
		tw.mu.Lock()
		i := 0
		if tw.onB {
			i = 1
		}
		tw.mu.Unlock()
		ch := chains[i]
		if after != nil {
			after()
		}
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

// The same round trip inside the reading of the certificates: the handshake shows the chain of the second cluster, the state
// rises and falls before the probe ends, and the confirmation says "the same id": the chain is not kept.
func TestAWholeRoundTripInsideTheReadingOfTheCertificatesKeepsNothing(t *testing.T) {
	first, second := newChain(t, inDays(3650), inDays(30)), otherChain(t)
	r := newRig(t)
	tw := newTwin(r)
	m := serveMovingTLS(t, tw, [2]*chain{first, second})
	cfg := r.cfg
	cfg.ID, cfg.Sim, cfg.Bootstrap = "certs-samecycle", "", []string{m.addr}
	cfg.TLS = config.TLS{Enabled: true, CAFile: pemFile(t, t.TempDir(), "ca.pem", first.root, second.root)}
	c := New(cfg, atTLS{twin: tw, addr: m.addr}, r.hist, Options{Clock: r.clk})
	ctx := context.Background()
	c.CollectTopology(ctx) // the history keeps the id of the first cluster
	c.readCerts(ctx)
	before, ok := find(t, c, CertBroker, m.addr)
	if !ok || before.Subject != "CN=broker" {
		t.Fatalf("the first reading: %+v", before)
	}

	r.clk.Advance(time.Hour)
	m.mu.Lock()
	m.pre = func() { tw.move(true) }
	m.after = func() {
		c.CollectFeatures(ctx) // another cycle sees the other id and raises the state
		if c.ClusterChange() == nil {
			t.Error("the other cycle did not raise the state")
		}
		tw.move(false)
		c.CollectTopology(ctx) // and the first cluster is back: it lowers it
		if c.ClusterChange() != nil {
			t.Error("the state was not lowered")
		}
	}
	m.mu.Unlock()
	c.readCerts(ctx)
	m.mu.Lock()
	moved := m.after == nil
	m.mu.Unlock()
	if !moved {
		t.Fatal("the address did not move during the handshake")
	}
	if holdsMarker(c) {
		t.Errorf("the chain of the second cluster was kept: %+v", c.CertExpiries())
	}
	if c.ClusterChange() != nil || r.hist.Suspended() {
		t.Errorf("the state stands: %+v", c.ClusterChange())
	}
	r.clk.Advance(time.Minute)
	c.readCerts(ctx)
	if s, ok := find(t, c, CertBroker, m.addr); !ok || s.Subject != "CN=broker" || holdsMarker(c) {
		t.Errorf("after the round trip: %+v %v", s, ok)
	}
}

// The handshake that shows the id of the second cluster notes its certificate before the verdict: when the verdict raises
// the state, the entries of the addresses of the cluster noted after the last verdict "the same" are forgotten, and nothing
// is noted or read while the state lasts. What was noted before stays served, like the rest of the last reading of the first
// cluster.
func TestTheCertificateNotedByTheHandshakeOfTheSecondClusterIsForgottenWhenTheStateRises(t *testing.T) {
	first, second := newChain(t, inDays(3650), inDays(30)), otherChain(t)
	r, tw, m, c := certsOnTwin(t, "handshake", first, second)
	ctx := context.Background()
	c.CollectTopology(ctx)
	c.readCerts(ctx)
	if s, ok := find(t, c, CertBroker, m.addr); !ok || s.Subject != "CN=broker" {
		t.Fatalf("the first reading: %+v", s)
	}
	// Another broker of the first cluster, noted by an ordinary connection before the second cluster answers.
	const sibling = "sibling.example:9093"
	c.noteHandshake(sibling, kafkaclient.CertExpiry{Subject: "CN=broker", Role: "leaf", NotAfter: first.leaf.NotAfter, Cert: first.leaf, Top: first.root})
	if s, ok := find(t, c, CertBroker, sibling); !ok || s.Subject != "CN=broker" {
		t.Fatalf("the sibling was not noted: %+v", s)
	}

	// The connection of the client to the second cluster notes its chain, later: the state does not stand yet.
	r.clk.Advance(time.Second)
	tw.move(true)
	c.noteHandshake(m.addr, kafkaclient.CertExpiry{Subject: "CN=" + marker + "broker", Role: "leaf", NotAfter: second.leaf.NotAfter, Cert: second.leaf, Top: second.root})
	if !holdsMarker(c) {
		t.Fatal("the handshake was not noted before the verdict")
	}
	r.clk.Advance(30 * time.Second)
	c.CollectTopology(ctx) // the verdict
	if c.ClusterChange() == nil {
		t.Fatal("the state is not raised")
	}
	if holdsMarker(c) {
		t.Errorf("the certificate noted by the handshake of the second cluster is served while the state lasts: %+v", c.CertExpiries())
	}
	if s, ok := find(t, c, CertBroker, sibling); !ok || s.Subject != "CN=broker" {
		t.Errorf("a certificate of the first cluster noted before is no longer served while the state lasts: %+v %v", s, ok)
	}
	// The address that the second cluster's handshake replaced has none: an absence is better than a certificate that is not its own.
	if s, ok := find(t, c, CertBroker, m.addr); ok {
		t.Errorf("a certificate is served for the address the second cluster answered at: %+v", s)
	}
}

// A connection that notes the chain of the second cluster while a whole transition passes between its check and its note
// (the state rises and falls: the address went to the second cluster and came back) has the note forgotten: the check was made
// before the transition, and neither the state nor the verdict "the same" is there to show it afterwards, only the generation.
// The transition is made by the seam of the tests (betweenCheckAndNote).
func TestTheHandshakeNotedAcrossAWholeTransitionIsForgotten(t *testing.T) {
	first, second := newChain(t, inDays(3650), inDays(30)), otherChain(t)
	r, _, m, c := certsOnTwin(t, "across", first, second)
	ctx := context.Background()
	c.CollectTopology(ctx) // the history keeps the id of the first cluster
	c.readCerts(ctx)
	if s, ok := find(t, c, CertBroker, m.addr); !ok || s.Subject != "CN=broker" {
		t.Fatalf("the first reading: %+v", s)
	}
	r.clk.Advance(time.Second) // the note is dated after the last verdict "the same"
	gen, _ := c.begin()
	transitions := 0
	c.certs.betweenCheckAndNote = func() {
		transitions++
		c.enterChange(ctx, "kept", "other")
		if c.ClusterChange() == nil {
			t.Error("the state did not rise")
		}
		c.leaveChange(ctx)
	}
	c.noteHandshake(m.addr, kafkaclient.CertExpiry{Subject: "CN=" + marker + "broker", Role: "leaf", NotAfter: second.leaf.NotAfter, Cert: second.leaf, Top: second.root})
	if transitions != 1 {
		t.Fatalf("the transition was made %d times, want once", transitions)
	}
	if now, changed := c.begin(); now == gen || changed || c.hist.Suspended() {
		t.Fatalf("the state rose and fell between the check and the note: generation %d then %d, state %v, suspended %v", gen, now, changed, c.hist.Suspended())
	}
	if holdsMarker(c) {
		t.Errorf("the chain noted by a handshake across a whole transition is served: %+v", c.CertExpiries())
	}
	if s, ok := find(t, c, CertBroker, m.addr); ok {
		t.Errorf("a certificate is served for the address that the handshake across the transition noted: %+v", s)
	}
}
