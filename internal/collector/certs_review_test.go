package collector

import (
	"bytes"
	"context"
	"crypto/x509"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// atAddresses is a source whose first brokers are where the test says (servers of its own).
type atAddresses struct {
	source.Source
	addrs []string
}

func (a atAddresses) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := a.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	for i, addr := range a.addrs {
		h, p, _ := net.SplitHostPort(addr)
		n, _ := strconv.Atoi(p)
		topo.Brokers[i].Host, topo.Brokers[i].Port = h, int32(n)
	}
	return topo, nil
}

// A broker that the first topology shows, out of the bootstrap addresses, is probed as soon as the
// topology is read, not at the next hour: the first reading went to the bootstrap addresses alone, and
// its certificate may be what keeps the ordinary connection from ever succeeding. A broker already read
// is not probed again.
func TestABrokerOutOfTheBootstrapIsProbedAtTheFirstTopology(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	good := newChain(t, inDays(3650), inDays(300))
	expired := newChain(t, inDays(3650), inDays(-1))
	a, _ := good.serve(t)
	b, _ := expired.serve(t)
	ca := pemFile(t, t.TempDir(), "ca.pem", good.root, expired.root)
	clk := clock.NewManual(start)
	s, err := sim.New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Cluster{ID: "certs-late", Bootstrap: []string{a}, TLS: config.TLS{Enabled: true, CAFile: ca},
		Collect:   config.Collect{TopologyInterval: 30 * time.Second},
		Retention: testConfig().Retention}
	hist, err := store.OpenHistory(ctx, t.TempDir(), cfg.ID, clk, cfg.Retention)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist.Close() })
	c := New(cfg, atAddresses{Source: s, addrs: []string{a, b}}, hist, Options{Clock: clk})
	wait := c.startCerts(ctx)
	defer func() { cancel(); wait() }()
	waitFor(t, "the first reading", func() bool { _, ok := find(t, c, CertBroker, a); return ok })
	clk.BlockUntil(1)
	if _, ok := find(t, c, CertBroker, b); ok {
		t.Fatal("b is read before the topology shows it")
	}
	clk.Advance(time.Minute) // far from the next hour
	c.CollectTopology(ctx)
	waitFor(t, "the reading of b", func() bool { _, ok := find(t, c, CertBroker, b); return ok })
	sb, _ := find(t, c, CertBroker, b)
	if !sb.NotAfter.Equal(expired.leaf.NotAfter) || !sb.ReadAt.Equal(start.Add(time.Minute)) {
		t.Errorf("b: %+v", sb)
	}
	if sa, _ := find(t, c, CertBroker, a); !sa.ReadAt.Equal(start) {
		t.Errorf("a was probed again within its hour: %+v", sa)
	}
	// A second topology with the same brokers wakes nothing.
	clk.Advance(time.Minute)
	c.CollectTopology(ctx)
	time.Sleep(100 * time.Millisecond)
	if sb, _ = find(t, c, CertBroker, b); !sb.ReadAt.Equal(start.Add(time.Minute)) {
		t.Errorf("b was probed again within its hour: %+v", sb)
	}
}

func authorityEntry(t *testing.T, c *Cluster, file string) (CertState, bool) {
	t.Helper()
	return find(t, c, CertAuthority, file)
}

// A file of authorities that holds the old root and the new one during a rotation, or a bundle with expired
// roots, is judged by the authority that the servers stand on: the old root, expired, signs nothing that
// was read.
func TestAFileOfAuthoritiesIsJudgedByTheAuthoritiesThatServe(t *testing.T) {
	old := newChain(t, inDays(-5), inDays(300)) // its root has ended
	fresh := newChain(t, inDays(3650), inDays(300))
	addr, _ := fresh.serve(t)
	dir := t.TempDir()
	ca := pemFile(t, dir, "ca.pem", old.root, fresh.root)
	c := certCluster(t, config.Cluster{Bootstrap: []string{addr}, TLS: config.TLS{Enabled: true, CAFile: ca}})
	c.readCerts(context.Background())
	s, ok := authorityEntry(t, c, ca)
	if !ok || !s.NotAfter.Equal(fresh.root.NotAfter) || s.Soft {
		t.Fatalf("the file is judged by the root that serves: %+v %v", s, ok)
	}

	// The server stands on the old root, which has ended: that is a problem of the file, and a real one.
	signedByOld := newChain(t, inDays(-5), inDays(300))
	addr2, _ := signedByOld.serve(t)
	ca2 := pemFile(t, dir, "ca2.pem", signedByOld.root, fresh.root)
	c2 := certCluster(t, config.Cluster{ID: "certs-old-root", Bootstrap: []string{addr2}, TLS: config.TLS{Enabled: true, CAFile: ca2}})
	c2.readCerts(context.Background())
	if s, ok := authorityEntry(t, c2, ca2); !ok || !s.NotAfter.Equal(signedByOld.root.NotAfter) || s.Soft {
		t.Fatalf("a root that serves has ended: %+v %v", s, ok)
	}
}

// An authority that no chain read stands on is no problem at all.
func TestAnAuthorityThatServesNothingIsLeftOut(t *testing.T) {
	old := newChain(t, inDays(-5), inDays(300))
	fresh := newChain(t, inDays(3650), inDays(300))
	addr, _ := fresh.serve(t)
	ca := pemFile(t, t.TempDir(), "old.pem", old.root) // the file holds only the unused one: the chain is not verified
	c := certCluster(t, config.Cluster{Bootstrap: []string{addr}, TLS: config.TLS{Enabled: true, CAFile: ca}})
	c.readCerts(context.Background())
	if s, ok := authorityEntry(t, c, ca); ok {
		t.Fatalf("an unused authority is kept: %+v", s)
	}
}

// While no server was read, nothing says which authority serves: the file is judged on its nearest end, as a
// warning at most.
func TestAFileOfAuthoritiesWithoutAServerReadIsSoft(t *testing.T) {
	old := newChain(t, inDays(-5), inDays(300))
	ca := pemFile(t, t.TempDir(), "ca.pem", old.root)
	c := certCluster(t, config.Cluster{Bootstrap: []string{"127.0.0.1:1"}, TLS: config.TLS{Enabled: true, CAFile: ca}})
	c.readCerts(context.Background())
	s, ok := authorityEntry(t, c, ca)
	if !ok || !s.NotAfter.Equal(old.root.NotAfter) || !s.Soft {
		t.Fatalf("%+v %v", s, ok)
	}
}

// An address that no broker announces (a virtual address, a balancer) and that shows the certificate of an
// announced broker is not one more certificate: the announced address is the one that is kept.
func TestAnAddressThatShowsTheCertificateOfABrokerIsNotCountedTwice(t *testing.T) {
	ch := newChain(t, inDays(3650), inDays(20))
	vip, _ := ch.serve(t)
	broker, _ := ch.serve(t)
	c := certCluster(t, config.Cluster{Bootstrap: []string{vip}, TLS: config.TLS{Enabled: true, CAFile: pemFile(t, ch.dir, "ca.pem", ch.root)}})
	ctx := context.Background()
	c.readCerts(ctx) // before the topology: the bootstrap address
	withTopology(c, broker)
	c.readCerts(ctx) // the bootstrap address is not announced: it goes at the second reading
	c.readCerts(ctx)
	// An ordinary connection to the bootstrap address notes its certificate again.
	seen, _ := kafkaclient.Expiry([]*x509.Certificate{ch.leaf, ch.root})
	c.noteHandshake(vip, seen)
	var brokers []string
	for _, s := range c.CertExpiries() {
		if s.Kind == CertBroker {
			brokers = append(brokers, s.Target)
		}
	}
	if len(brokers) != 1 || brokers[0] != broker {
		t.Fatalf("the brokers counted: %v, want only %s", brokers, broker)
	}
}

// A client certificate that cannot be read at the hour (a file being written) does not keep the probes from
// going: they read the chain of the server whether or not they present one. The reason is written once.
func TestAnUnreadableClientCertificateKeepsNoProbeBack(t *testing.T) {
	ch := newChain(t, inDays(3650), inDays(20))
	addr, _ := ch.serve(t)
	dir := t.TempDir()
	cert := filepath.Join(dir, "client.pem")
	if err := os.WriteFile(cert, []byte("half written"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs syncBuffer
	cfg := config.Cluster{ID: "certs-halfway", Bootstrap: []string{addr},
		TLS: config.TLS{Enabled: true, CAFile: pemFile(t, dir, "ca.pem", ch.root), CertFile: cert, KeyFile: filepath.Join(dir, "client.key")}}
	c := New(cfg, nil, nil, Options{Clock: clock.NewManual(start), Log: slog.New(slog.NewTextHandler(&logs, nil))})
	ctx := context.Background()
	c.readCerts(ctx)
	c.readCerts(ctx)
	if s, ok := find(t, c, CertBroker, addr); !ok || !s.NotAfter.Equal(ch.leaf.NotAfter) {
		t.Fatalf("no probe: %+v %v", s, ok)
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 {
		t.Errorf("%d warnings, want one:\n%s", n, logs.String())
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
