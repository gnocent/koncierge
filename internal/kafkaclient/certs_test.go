package kafkaclient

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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"koncierge/internal/config"
)

// pki is a root, an intermediate and a leaf, each with the end of validity the test chose.
type pki struct {
	root, inter, leaf          *x509.Certificate
	rootKey, interKey, leafKey *ecdsa.PrivateKey
	dir                        string
}

func newCert(t *testing.T, cn string, notAfter time.Time, ca bool, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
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
	} else {
		tpl.DNSNames = []string{cn + ".example"} // never the name the tests dial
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

func newPKI(t *testing.T, rootEnd, interEnd, leafEnd time.Time) *pki {
	t.Helper()
	p := &pki{dir: t.TempDir()}
	p.root, p.rootKey = newCert(t, "Test Root", rootEnd, true, nil, nil)
	p.inter, p.interKey = newCert(t, "Test Intermediate", interEnd, true, p.root, p.rootKey)
	p.leaf, p.leafKey = newCert(t, "broker", leafEnd, false, p.inter, p.interKey)
	return p
}

func days(n int) time.Time { return time.Now().Add(time.Duration(n) * 24 * time.Hour) }

func pemOf(certs ...*x509.Certificate) []byte {
	var out []byte
	for _, c := range certs {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	return out
}

func (p *pki) write(t *testing.T, name string, data []byte) string {
	t.Helper()
	f := filepath.Join(p.dir, name)
	if err := os.WriteFile(f, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// serving is the certificate a server presents: the leaf and its intermediate.
func (p *pki) serving() tls.Certificate {
	return tls.Certificate{Certificate: [][]byte{p.leaf.Raw, p.inter.Raw}, PrivateKey: p.leafKey}
}

// clientFiles writes the leaf as a client certificate with its chain, and its key.
func (p *pki) clientFiles(t *testing.T) (cert, key string) {
	t.Helper()
	k, err := x509.MarshalPKCS8PrivateKey(p.leafKey)
	if err != nil {
		t.Fatal(err)
	}
	return p.write(t, "client.pem", pemOf(p.leaf, p.inter)), p.write(t, "client.key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k}))
}

// tlsServer serves TLS on a local port; clients counts the client certificates it was shown.
func tlsServer(t *testing.T, cfg *tls.Config) (addr string, clients *atomic.Int32) {
	t.Helper()
	clients = new(atomic.Int32)
	cfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) > 0 {
			clients.Add(1)
		}
		return nil
	}
	return listening(t, func(c net.Conn) {
		conn := tls.Server(c, cfg)
		if conn.Handshake() == nil {
			conn.Read(make([]byte, 1)) // the client's side of a TLS 1.3 refusal arrives here
		}
	}), clients
}

func TestExpiryGivesTheCertificateThatEndsFirst(t *testing.T) {
	p := newPKI(t, days(3650), days(10), days(60))
	chain := []*x509.Certificate{p.leaf, p.inter, p.root}
	e, ok := Expiry(chain)
	if !ok || e.Role != RoleIntermediate || e.Subject != "CN=Test Intermediate" || !e.NotAfter.Equal(p.inter.NotAfter) {
		t.Fatalf("intermediate closer than the leaf: %+v %v", e, ok)
	}
	if e, _ := Expiry(chain[:1]); e.Role != RoleLeaf {
		t.Fatalf("one leaf: %+v", e)
	}
	q := newPKI(t, days(5), days(100), days(60))
	if e, _ := Expiry([]*x509.Certificate{q.leaf, q.inter, q.root}); e.Role != RoleRoot || e.Subject != "CN=Test Root" {
		t.Fatalf("root closest: %+v", e)
	}
	if _, ok := Expiry(nil); ok {
		t.Fatal("an empty chain has no expiry")
	}
}

func TestProbeCertReadsTheChainTheServerPresents(t *testing.T) {
	p := newPKI(t, days(3650), days(10), days(60))
	addr, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{p.serving()}, MinVersion: tls.VersionTLS12})
	ca := p.write(t, "ca.pem", pemOf(p.root))
	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: ca})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ProbeCert(context.Background(), addr, tc, 5*time.Second)
	if err != nil || got.HandshakeErr != nil {
		t.Fatalf("probe: %v, %v", err, got.HandshakeErr)
	}
	// 127.0.0.1 is not a name of the leaf: the probe judges the chain, not the host name.
	if !got.Verified || got.VerifyErr != nil || len(got.Chain) != 3 {
		t.Fatalf("verified: %v %v, chain of %d", got.Verified, got.VerifyErr, len(got.Chain))
	}
	if got.Nearest.Role != RoleIntermediate || !got.Nearest.NotAfter.Equal(p.inter.NotAfter) {
		t.Fatalf("nearest: %+v", got.Nearest)
	}
}

func TestProbeCertReadsAnExpiredOrUnknownChainWithoutFailing(t *testing.T) {
	p := newPKI(t, days(3650), days(365), days(-1)) // the leaf ended yesterday
	addr, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{p.serving()}, MinVersion: tls.VersionTLS12})
	ca := p.write(t, "ca.pem", pemOf(p.root))
	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: ca})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ProbeCert(context.Background(), addr, tc, 5*time.Second)
	if err != nil {
		t.Fatalf("an expired certificate is a reading, not a failure: %v", err)
	}
	if got.Verified || got.VerifyErr == nil || got.Nearest.Role != RoleLeaf || !got.Nearest.NotAfter.Equal(p.leaf.NotAfter) || !got.Nearest.NotAfter.Before(time.Now()) {
		t.Fatalf("expired leaf: %+v", got)
	}
	// an authority the configuration does not know, and no configuration at all
	q := newPKI(t, days(3650), days(30), days(60))
	addr, _ = tlsServer(t, &tls.Config{Certificates: []tls.Certificate{q.serving()}, MinVersion: tls.VersionTLS12})
	for _, cfg := range []*tls.Config{tc, nil} {
		got, err = ProbeCert(context.Background(), addr, cfg, 5*time.Second)
		if err != nil || got.Verified || got.Nearest.Role != RoleIntermediate || len(got.Chain) != 2 {
			t.Fatalf("unknown authority: %v, %+v", err, got)
		}
	}
}

func TestProbeCertOnAServerThatDoesNotAnswer(t *testing.T) {
	if _, err := ProbeCert(context.Background(), "127.0.0.1:1", nil, time.Second); err == nil {
		t.Fatal("a closed port is an error")
	}
	silent := listening(t, func(c net.Conn) { time.Sleep(3 * time.Second) })
	start := time.Now()
	if _, err := ProbeCert(context.Background(), silent, nil, 300*time.Millisecond); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("a silent server is an error within the delay: %v after %v", err, time.Since(start))
	}
	clear := listening(t, func(c net.Conn) { c.Write([]byte("not tls at all, this is clear text\r\n")); c.Close() })
	if _, err := ProbeCert(context.Background(), clear, nil, time.Second); err == nil {
		t.Fatal("a server in clear text shows no certificate")
	}
}

// A server that asks for a client certificate: refused in TLS 1.2 when none is given, but the
// chain it showed is read all the same; with the certificate configured, it is presented.
func TestProbeCertOnAListenerThatRequiresAClientCertificate(t *testing.T) {
	p := newPKI(t, days(3650), days(10), days(60))
	ca := p.write(t, "ca.pem", pemOf(p.root))
	for _, version := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		addr, clients := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{p.serving()}, MinVersion: version, MaxVersion: version, ClientAuth: tls.RequireAnyClientCert})

		bare, err := TLSConfig(config.TLS{Enabled: true, CAFile: ca})
		if err != nil {
			t.Fatal(err)
		}
		got, err := ProbeCert(context.Background(), addr, bare, 5*time.Second)
		if err != nil || !got.Verified || got.Nearest.Role != RoleIntermediate {
			t.Fatalf("v%x without certificate: %v, %+v", version, err, got)
		}
		if version == tls.VersionTLS12 && got.HandshakeErr == nil {
			t.Fatalf("TLS 1.2 refuses the handshake, the probe says why")
		}
		if clients.Load() != 0 {
			t.Fatalf("v%x: a client certificate came from nowhere", version)
		}

		cert, key := p.clientFiles(t)
		with, err := TLSConfig(config.TLS{Enabled: true, CAFile: ca, CertFile: cert, KeyFile: key})
		if err != nil {
			t.Fatal(err)
		}
		got, err = ProbeCert(context.Background(), addr, with, 5*time.Second)
		if err != nil || got.HandshakeErr != nil || !got.Verified {
			t.Fatalf("v%x with certificate: %v, %+v", version, err, got)
		}
		// in TLS 1.3 the server reads the certificate after the client has done with the handshake
		for i := 0; i < 100 && clients.Load() == 0; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		if clients.Load() != 1 {
			t.Fatalf("v%x: the client certificate was not presented (%d)", version, clients.Load())
		}
	}
}

// With skip_hostname_verify the standard verification is out and VerifiedChains is empty:
// VerifiedChain gives the chain Verify builds, and the connection still goes by the same rules.
func TestVerifiedChainWithSkipHostnameVerify(t *testing.T) {
	p := newPKI(t, days(3650), days(10), days(60))
	addr, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{p.serving()}, MinVersion: tls.VersionTLS12})
	ca := p.write(t, "ca.pem", pemOf(p.root))

	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: ca, SkipHostnameVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := tls.Dial("tcp", addr, tc)
	if err != nil {
		t.Fatalf("a valid chain stays accepted: %v", err)
	}
	defer conn.Close()
	cs := conn.ConnectionState()
	if len(cs.VerifiedChains) != 0 {
		t.Fatalf("Go leaves VerifiedChains empty here: %d", len(cs.VerifiedChains))
	}
	chain := VerifiedChain(cs, tc.RootCAs)
	if len(chain) != 3 || !chain[2].Equal(p.root) {
		t.Fatalf("chain: %d certificates", len(chain))
	}
	if e, _ := Expiry(chain); e.Role != RoleIntermediate {
		t.Fatalf("nearest: %+v", e)
	}

	// without the option, the name of the leaf does not fit 127.0.0.1: refused, no chain to keep
	strict, err := TLSConfig(config.TLS{Enabled: true, CAFile: ca})
	if err != nil {
		t.Fatal(err)
	}
	if c, err := tls.Dial("tcp", addr, strict); err == nil {
		c.Close()
		t.Fatal("the host name must be checked")
	}

	// an unknown authority, or an expired chain, stays refused
	other := p.write(t, "other.pem", pemOf(newPKI(t, days(3650), days(10), days(60)).root))
	tc, _ = TLSConfig(config.TLS{Enabled: true, CAFile: other, SkipHostnameVerify: true})
	if c, err := tls.Dial("tcp", addr, tc); err == nil {
		c.Close()
		t.Fatal("an unknown authority must be refused")
	}
	e := newPKI(t, days(3650), days(10), days(-1))
	addr, _ = tlsServer(t, &tls.Config{Certificates: []tls.Certificate{e.serving()}, MinVersion: tls.VersionTLS12})
	tc, _ = TLSConfig(config.TLS{Enabled: true, CAFile: e.write(t, "ca.pem", pemOf(e.root)), SkipHostnameVerify: true})
	if c, err := tls.Dial("tcp", addr, tc); err == nil {
		c.Close()
		t.Fatal("an expired chain must be refused")
	}
}

func TestFileExpiry(t *testing.T) {
	p := newPKI(t, days(3650), days(10), days(60))

	// a client certificate with its chain, and the key beside it that is not read
	cert, _ := p.clientFiles(t)
	got, err := FileExpiry(cert, "")
	if err != nil || len(got) != 2 || got[0].Role != RoleIntermediate || got[1].Role != RoleLeaf || !got[0].NotAfter.Before(got[1].NotAfter) {
		t.Fatalf("pem chain: %+v %v", got, err)
	}
	// authorities
	got, err = FileExpiry(p.write(t, "ca.pem", pemOf(p.inter, p.root)), "")
	if err != nil || len(got) != 2 || got[0].Role != RoleIntermediate || got[1].Role != RoleRoot {
		t.Fatalf("authorities: %+v %v", got, err)
	}
	// keystore: key, leaf and chain
	ks, err := pkcs12.Modern.Encode(p.leafKey, p.leaf, []*x509.Certificate{p.inter, p.root}, "secret")
	if err != nil {
		t.Fatal(err)
	}
	got, err = FileExpiry(p.write(t, "keystore.p12", ks), "secret")
	if err != nil || len(got) != 3 || got[0].Subject != "CN=Test Intermediate" || got[2].Role != RoleRoot {
		t.Fatalf("keystore: %+v %v", got, err)
	}
	// truststore
	ts, err := pkcs12.Modern.EncodeTrustStore([]*x509.Certificate{p.inter, p.root}, "secret")
	if err != nil {
		t.Fatal(err)
	}
	got, err = FileExpiry(p.write(t, "truststore.p12", ts), "secret")
	if err != nil || len(got) != 2 || got[0].Role != RoleIntermediate {
		t.Fatalf("truststore: %+v %v", got, err)
	}
	// wrong password, no certificate, no file, JKS
	if _, err := FileExpiry(p.write(t, "keystore.p12", ks), "wrong"); err == nil {
		t.Fatal("wrong password")
	}
	if _, err := FileExpiry(p.write(t, "empty.pem", []byte("-----BEGIN PRIVATE KEY-----\n-----END PRIVATE KEY-----\n")), ""); err == nil {
		t.Fatal("no certificate")
	}
	if _, err := FileExpiry(filepath.Join(p.dir, "none.pem"), ""); err == nil {
		t.Fatal("no file")
	}
	if _, err := FileExpiry(p.write(t, "store.jks", []byte{0xFE, 0xED, 0xFE, 0xED, 0, 0}), ""); err == nil || !strings.Contains(err.Error(), "JKS") {
		t.Fatalf("jks: %v", err)
	}
}

// A server whose certificate has two paths (an authority renewed next to the one that is ending)
// stands on the one that lasts: the first chain that Verify gives is not the one that is kept.
func TestTheBestChainIsTheOneWhoseNearestEndIsTheFarthest(t *testing.T) {
	p := newPKI(t, days(5), days(2000), days(400)) // the old root ends in 5 days
	newRoot, newRootKey := newCert(t, "New Root", days(3650), true, nil, nil)
	// The intermediate again, with the same key, signed by the new root.
	tpl := *p.inter
	cross, err := x509.CreateCertificate(rand.Reader, &tpl, newRoot, p.inter.PublicKey, newRootKey)
	if err != nil {
		t.Fatal(err)
	}
	crossCert, err := x509.ParseCertificate(cross)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(p.root)
	roots.AddCert(newRoot)
	for _, order := range [][]*x509.Certificate{{p.leaf, p.inter, crossCert}, {p.leaf, crossCert, p.inter}} {
		chain, err := verifyChain(roots, order)
		if err != nil {
			t.Fatal(err)
		}
		if got := chain[len(chain)-1]; !got.Equal(newRoot) {
			t.Errorf("the chain stands on %s, not on the new root", got.Subject)
		}
		if e, _ := Expiry(chain); !e.NotAfter.Equal(p.leaf.NotAfter) {
			t.Errorf("the nearest end is %s", e.NotAfter)
		}
	}
}

// The authorities of a file that a chain stands on, and those that no chain needs.
func TestServingGivesTheAuthoritiesOfTheChains(t *testing.T) {
	old := newPKI(t, days(-3), days(2000), days(400))
	fresh := newPKI(t, days(3650), days(2000), days(400))
	other, _ := newCert(t, "Another Root", days(10), true, nil, nil)
	file := []CertExpiry{expiryOf(old.root, RoleRoot), expiryOf(fresh.root, RoleRoot), expiryOf(other, RoleRoot)}
	// A server that shows its chain without the root (what a server does): the root signs the top.
	got := Serving(file, []*x509.Certificate{fresh.inter})
	if len(got) != 1 || !got[0].Cert.Equal(fresh.root) {
		t.Errorf("one chain on the new root: %+v", got)
	}
	// A chain that ends on the root itself.
	got = Serving(file, []*x509.Certificate{old.root, fresh.root})
	if len(got) != 2 || !got[0].Cert.Equal(old.root) {
		t.Errorf("two chains: %+v", got)
	}
	if len(Serving(file, nil)) != 0 {
		t.Error("no chain, no authority")
	}
}
