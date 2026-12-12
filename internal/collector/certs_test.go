package collector

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// chain is a root and a leaf with the ends of validity the test chose.
type chain struct {
	root, leaf *x509.Certificate
	leafKey    *ecdsa.PrivateKey
	dir        string
}

func mkCert(t *testing.T, cn string, notAfter time.Time, ca bool, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<40))
	tpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: notAfter,
		IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	if ca {
		tpl.KeyUsage |= x509.KeyUsageCertSign
	}
	if parent == nil {
		parent, parentKey = tpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c, key
}

func newChain(t *testing.T, rootEnd, leafEnd time.Time) *chain {
	t.Helper()
	root, rootKey := mkCert(t, "Test Root", rootEnd, true, nil, nil)
	leaf, leafKey := mkCert(t, "broker", leafEnd, false, root, rootKey)
	return &chain{root: root, leaf: leaf, leafKey: leafKey, dir: t.TempDir()}
}

func inDays(n int) time.Time { return time.Now().Add(time.Duration(n) * 24 * time.Hour) }

func pemFile(t *testing.T, dir, name string, certs ...*x509.Certificate) string {
	t.Helper()
	var data []byte
	for _, c := range certs {
		data = append(data, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	f := filepath.Join(dir, name)
	if err := os.WriteFile(f, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// serve answers TLS on a local port with the chain; the returned function stops it.
func (ch *chain) serve(t *testing.T) (addr string, stop func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{ch.leaf.Raw}, PrivateKey: ch.leafKey}}, MinVersion: tls.VersionTLS12}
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
	stop = func() { ln.Close() }
	t.Cleanup(stop)
	return ln.Addr().String(), stop
}

func certCluster(t *testing.T, cfg config.Cluster) *Cluster {
	t.Helper()
	if cfg.ID == "" {
		cfg.ID = "certs-" + t.Name()
	}
	return New(cfg, nil, nil, Options{Clock: clock.NewManual(start)})
}

func withTopology(c *Cluster, addrs ...string) {
	topo := &source.Topology{}
	for i, a := range addrs {
		h, p, _ := net.SplitHostPort(a)
		n, _ := strconv.Atoi(p)
		topo.Brokers = append(topo.Brokers, source.Broker{ID: int32(i + 1), Host: h, Port: int32(n)})
	}
	c.mu.Lock()
	c.latest.Topology = topo
	c.mu.Unlock()
}

func find(t *testing.T, c *Cluster, kind, target string) (CertState, bool) {
	t.Helper()
	for _, s := range c.CertExpiries() {
		if s.Kind == kind && s.Target == target {
			return s, true
		}
	}
	return CertState{}, false
}

// With no topology yet, the bootstrap addresses are probed, and a certificate that has expired is read
// all the same: it is why there is no first topology.
func TestWithoutATopologyTheBootstrapAddressesAreProbed(t *testing.T) {
	ch := newChain(t, inDays(3650), inDays(-1))
	addr, _ := ch.serve(t)
	c := certCluster(t, config.Cluster{Bootstrap: []string{addr}, TLS: config.TLS{Enabled: true, CAFile: pemFile(t, ch.dir, "ca.pem", ch.root)}})
	c.readCerts(context.Background())
	s, ok := find(t, c, CertBroker, addr)
	if !ok {
		t.Fatalf("no reading: %+v", c.CertExpiries())
	}
	if s.Role != "leaf" || s.Subject != "CN=broker" || !s.NotAfter.Equal(ch.leaf.NotAfter) || s.Verified || !s.ReadAt.Equal(start) {
		t.Fatalf("expired leaf: %+v", s)
	}
}

// The first reading does not wait for the first topology: the loop reads at once, and again after its interval.
func TestTheLoopReadsAtOnceAndEveryInterval(t *testing.T) {
	ch := newChain(t, inDays(3650), inDays(30))
	addr, _ := ch.serve(t)
	clk := clock.NewManual(start)
	cfg := config.Cluster{ID: "certs-loop", Bootstrap: []string{addr}, TLS: config.TLS{Enabled: true, CAFile: pemFile(t, ch.dir, "ca.pem", ch.root)}}
	c := New(cfg, nil, nil, Options{Clock: clk})
	ctx, cancel := context.WithCancel(context.Background())
	wait := c.startCerts(ctx)
	defer func() { cancel(); wait() }()
	waitFor(t, "the first reading", func() bool { s, ok := find(t, c, CertBroker, addr); return ok && s.Verified && s.ReadAt.Equal(start) })
	clk.BlockUntil(1) // the loop waits for its next reading
	clk.Advance(certsEvery)
	waitFor(t, "the second reading", func() bool { s, _ := find(t, c, CertBroker, addr); return s.ReadAt.Equal(start.Add(certsEvery)) })
}

// A silent target keeps its last reading; a broker out of the topology goes at the second reading.
func TestASilentTargetKeepsItsReadingAndAGoneBrokerIsRemoved(t *testing.T) {
	ch := newChain(t, inDays(3650), inDays(30))
	a, _ := ch.serve(t)
	b, stopB := ch.serve(t)
	c := certCluster(t, config.Cluster{Bootstrap: []string{a}, TLS: config.TLS{Enabled: true, CAFile: pemFile(t, ch.dir, "ca.pem", ch.root)}})
	withTopology(c, a, b)
	ctx := context.Background()
	c.readCerts(ctx)
	first, ok := find(t, c, CertBroker, b)
	if !ok || !first.Verified {
		t.Fatalf("broker b: %+v", c.CertExpiries())
	}
	stopB() // b falls silent, and stays in the topology
	manual := c.clk.(*clock.Manual)
	manual.Advance(time.Hour)
	c.readCerts(ctx)
	if s, ok := find(t, c, CertBroker, b); !ok || !s.ReadAt.Equal(first.ReadAt) || !s.NotAfter.Equal(first.NotAfter) {
		t.Fatalf("silent broker lost its reading: %+v %v", s, ok)
	}
	if s, _ := find(t, c, CertBroker, a); !s.ReadAt.Equal(first.ReadAt.Add(time.Hour)) {
		t.Fatalf("a answered: %+v", s)
	}
	withTopology(c, a) // b left the topology
	c.readCerts(ctx)
	if _, ok := find(t, c, CertBroker, b); !ok {
		t.Fatal("removed at the first reading that misses it")
	}
	c.readCerts(ctx)
	if _, ok := find(t, c, CertBroker, b); ok {
		t.Fatal("still there after more than one reading")
	}
	if _, ok := find(t, c, CertBroker, a); !ok {
		t.Fatal("the broker still in the topology went")
	}
}

// A cluster without TLS is not probed and has no state.
func TestAClusterWithoutTLSIsNotProbed(t *testing.T) {
	var accepted atomic.Int32
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			c.Close()
		}
	}()
	c := certCluster(t, config.Cluster{Bootstrap: []string{ln.Addr().String()}})
	withTopology(c, ln.Addr().String())
	c.readCerts(context.Background())
	if got := c.startCerts(context.Background()); got == nil {
		t.Fatal("no wait function")
	}
	time.Sleep(100 * time.Millisecond)
	if n := accepted.Load(); n != 0 || len(c.CertExpiries()) != 0 {
		t.Fatalf("%d connections, %+v", n, c.CertExpiries())
	}
	if c.readsCerts() {
		t.Fatal("reads certificates")
	}
	// the same for a simulated cluster, whatever it declares
	sim := certCluster(t, config.Cluster{Sim: "small", TLS: config.TLS{Enabled: true}})
	if sim.readsCerts() {
		t.Fatal("a simulated cluster reads certificates")
	}
}

// The controllers are probed with their own TLS, whatever the cluster's.
func TestTheControllersAreProbedWithTheirOwnTLS(t *testing.T) {
	ch := newChain(t, inDays(3650), inDays(12))
	addr, _ := ch.serve(t)
	c := certCluster(t, config.Cluster{Bootstrap: []string{"127.0.0.1:1"},
		Controller: &config.Controller{Addresses: []string{addr}, TLS: config.TLS{Enabled: true, CAFile: pemFile(t, ch.dir, "ca.pem", ch.root)}}})
	c.readCerts(context.Background())
	s, ok := find(t, c, CertController, addr)
	if !ok || !s.Verified || !s.NotAfter.Equal(ch.leaf.NotAfter) {
		t.Fatalf("controller: %+v %v", s, ok)
	}
	if got := len(c.CertExpiries()); got != 2 { // the controller, and its authority file
		t.Fatalf("%d readings: %+v", got, c.CertExpiries())
	}
}

// The files of the configuration are read at each reading, and what replaced a file is seen.
func TestFilesAreReadAgainAfterTheyAreReplaced(t *testing.T) {
	old := newChain(t, inDays(3650), inDays(20))
	dir := t.TempDir()
	cert := pemFile(t, dir, "client.pem", old.leaf)
	ca := pemFile(t, dir, "ca.pem", old.root)
	reg := pemFile(t, dir, "registry-ca.pem", old.root)
	c := certCluster(t, config.Cluster{
		Bootstrap:      []string{"127.0.0.1:1"},
		TLS:            config.TLS{Enabled: true, CertFile: cert, CAFile: ca},
		SchemaRegistry: &config.SchemaRegistry{TLS: config.ClientTLS{CAFile: reg}},
	})
	ctx := context.Background()
	c.readCerts(ctx)
	got, ok := find(t, c, CertClient, cert)
	if !ok || got.For != "cluster" || got.Role != "leaf" || !got.NotAfter.Equal(old.leaf.NotAfter) {
		t.Fatalf("client file: %+v %v", got, ok)
	}
	if s, ok := find(t, c, CertAuthority, reg); !ok || s.For != "registry" || s.Role != "root" {
		t.Fatalf("registry authority: %+v %v", s, ok)
	}
	if _, ok := find(t, c, CertBroker, "127.0.0.1:1"); ok {
		t.Fatal("a broker that never answered has a reading")
	}
	renewed := newChain(t, inDays(3650), inDays(300))
	pemFile(t, dir, "client.pem", renewed.leaf)
	c.readCerts(ctx)
	if s, _ := find(t, c, CertClient, cert); !s.NotAfter.Equal(renewed.leaf.NotAfter) {
		t.Fatalf("file not read again: %+v", s)
	}
	os.Remove(cert) // a file that vanishes keeps its last reading
	c.readCerts(ctx)
	if s, ok := find(t, c, CertClient, cert); !ok || !s.NotAfter.Equal(renewed.leaf.NotAfter) {
		t.Fatalf("vanished file: %+v %v", s, ok)
	}
}

// The state is given by end of validity, the nearest first; an ordinary handshake notes its chain.
func TestTheStateIsSortedAndAHandshakeIsNoted(t *testing.T) {
	c := certCluster(t, config.Cluster{Bootstrap: []string{"b:9093"}, TLS: config.TLS{Enabled: true}})
	late, soon := inDays(200), inDays(9)
	c.noteHandshake("late:9093", kafkaclientExpiry("CN=late", late))
	c.noteHandshake("soon:9093", kafkaclientExpiry("CN=soon", soon))
	got := c.CertExpiries()
	if len(got) != 2 || got[0].Target != "soon:9093" || !got[0].Verified || got[0].Kind != CertBroker || !got[1].NotAfter.Equal(late) {
		t.Fatalf("%+v", got)
	}
}

func kafkaclientExpiry(subject string, end time.Time) kafkaclient.CertExpiry {
	return kafkaclient.CertExpiry{Subject: subject, Role: kafkaclient.RoleLeaf, NotAfter: end}
}

// The end of a file is read again as soon as the file changes, at the next cycle of the topology, without
// waiting for the hourly reading: an operator who has renewed an expired certificate sees the problem go.
// Nothing is read while the files stay as they are.
func TestAChangedFileIsReadAgainAtTheNextTopologyCycle(t *testing.T) {
	expired := newChain(t, inDays(3650), inDays(-2))
	dir := t.TempDir()
	cert := pemFile(t, dir, "client.pem", expired.leaf)
	ca := pemFile(t, dir, "ca.pem", expired.root)
	ctx := context.Background()
	clk := clock.NewManual(start)
	src, err := sim.New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Cluster{ID: "certs-cycle", Bootstrap: []string{"127.0.0.1:1"},
		TLS:       config.TLS{Enabled: true, CertFile: cert, CAFile: ca},
		Collect:   config.Collect{TopologyInterval: 30 * time.Second},
		Retention: testConfig().Retention}
	hist, err := store.OpenHistory(ctx, t.TempDir(), cfg.ID, clk, cfg.Retention)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist.Close() })
	c := New(cfg, src, hist, Options{Clock: clk})
	c.readCerts(ctx) // the reading of the start
	if s, ok := find(t, c, CertClient, cert); !ok || !s.NotAfter.Equal(expired.leaf.NotAfter) {
		t.Fatalf("expired client file: %+v %v", s, ok)
	}
	reads := func() int64 { return c.certs.fileReads.Load() }
	base := reads()

	// Nothing changed: a stat of each file, no reading.
	c.topologyCycle(ctx)
	c.topologyCycle(ctx)
	if got := reads(); got != base {
		t.Fatalf("%d files read with nothing changed", got-base)
	}

	// The certificate is renewed; the clock does not move (no hourly reading is due).
	renewed := newChain(t, inDays(3650), inDays(300))
	pemFile(t, dir, "client.pem", renewed.leaf)
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(cert, later, later); err != nil { // a coarse clock of the file system must not hide the change
		t.Fatal(err)
	}
	c.topologyCycle(ctx)
	s, _ := find(t, c, CertClient, cert)
	if !s.NotAfter.Equal(renewed.leaf.NotAfter) {
		t.Fatalf("one topology cycle after the renewal the client file ends %s, want %s", s.NotAfter, renewed.leaf.NotAfter)
	}
	if got := reads(); got != base+1 { // the client file only, not the authorities
		t.Fatalf("%d files read after one change, want 1", got-base)
	}
	c.topologyCycle(ctx)
	if got := reads(); got != base+1 {
		t.Fatalf("the file is read again with nothing changed (%d readings)", got-base)
	}

	// A file that cannot be read keeps its last reading, and is tried again at each cycle until it can.
	if err := os.WriteFile(cert, []byte("half written"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.topologyCycle(ctx)
	if s, _ := find(t, c, CertClient, cert); !s.NotAfter.Equal(renewed.leaf.NotAfter) {
		t.Fatalf("unreadable file: %+v", s)
	}
	again := newChain(t, inDays(3650), inDays(500))
	pemFile(t, dir, "client.pem", again.leaf)
	c.topologyCycle(ctx)
	if s, _ := find(t, c, CertClient, cert); !s.NotAfter.Equal(again.leaf.NotAfter) {
		t.Fatalf("file readable again: %+v", s)
	}

	// An authority file too.
	newRoot := newChain(t, inDays(400), inDays(30))
	pemFile(t, dir, "ca.pem", newRoot.root)
	later = later.Add(time.Minute)
	os.Chtimes(ca, later, later)
	c.topologyCycle(ctx)
	if s, _ := find(t, c, CertAuthority, ca); !s.NotAfter.Equal(newRoot.root.NotAfter) {
		t.Fatalf("authority file: %+v", s)
	}
}
