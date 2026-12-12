package kafkaclient

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"

	"koncierge/internal/config"
)

// mtlsServer asks for a client certificate and keeps the subject of the last one it was shown.
type mtlsServer struct {
	addr string
	mu   sync.Mutex
	last string
	n    int
}

func (s *mtlsServer) lastCN() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func newMTLSServer(t *testing.T, p *pki) *mtlsServer {
	t.Helper()
	s := &mtlsServer{}
	cfg := &tls.Config{Certificates: []tls.Certificate{p.serving()}, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12, ClientAuth: tls.RequireAnyClientCert}
	cfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
		c, err := x509.ParseCertificate(raw[0])
		if err != nil {
			return err
		}
		s.mu.Lock()
		s.last, s.n = c.Subject.CommonName, s.n+1
		s.mu.Unlock()
		return nil
	}
	s.addr = listening(t, func(c net.Conn) {
		conn := tls.Server(c, cfg)
		if conn.Handshake() == nil {
			conn.Close()
		}
	})
	return s
}

// shake makes one handshake with the configuration of the cluster and gives the subject the
// server saw (TLS 1.2: the server has read the certificate when the client's handshake ends).
func (s *mtlsServer) shake(t *testing.T, tc *tls.Config) string {
	t.Helper()
	conn, err := tls.Dial("tcp", s.addr, tc)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	return s.lastCN()
}

// clientCert is a certificate for a client, signed by the intermediate of the pki.
type clientCert struct {
	cert *x509.Certificate
	key  any
}

func (p *pki) client(t *testing.T, cn string, end time.Time) clientCert {
	t.Helper()
	c, k := newCert(t, cn, end, false, p.inter, p.interKey)
	return clientCert{c, k}
}

// put writes the certificate and key files, with a modification date of its own (the next
// second after `at`, so that two writes are two states even on a coarse clock).
func (p *pki) putPEM(t *testing.T, c clientCert, certFile, keyFile string, at time.Time) {
	t.Helper()
	k, err := x509.MarshalPKCS8PrivateKey(c.key)
	if err != nil {
		t.Fatal(err)
	}
	for f, data := range map[string][]byte{certFile: pemOf(c.cert, p.inter), keyFile: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k})} {
		if err := os.WriteFile(f, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// logs collects what slog writes while the test runs.
func logs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&lockedWriter{w: &b}, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &b
}

type lockedWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func TestClientCertificateReplacedOnDiskIsPresentedByTheNextHandshake(t *testing.T) {
	p := newPKI(t, days(3650), days(365), days(60))
	srv := newMTLSServer(t, p)
	certFile, keyFile := filepath.Join(p.dir, "c.pem"), filepath.Join(p.dir, "c.key")
	t0 := time.Now().Add(-time.Hour)
	p.putPEM(t, p.client(t, "old", days(1)), certFile, keyFile, t0)
	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: p.write(t, "ca.pem", pemOf(p.root)), CertFile: certFile, KeyFile: keyFile, SkipHostnameVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := srv.shake(t, tc); got != "old" {
		t.Fatalf("first handshake presented %q", got)
	}
	p.putPEM(t, p.client(t, "renewed", days(90)), certFile, keyFile, t0.Add(time.Minute))
	if got := srv.shake(t, tc); got != "renewed" {
		t.Fatalf("after the renewal the handshake presented %q", got)
	}
	// ProbeCert, which clones the configuration, presents the certificate that is current
	p.putPEM(t, p.client(t, "renewed-again", days(90)), certFile, keyFile, t0.Add(2*time.Minute))
	if _, err := ProbeCert(context.Background(), srv.addr, tc, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := srv.lastCN(); got != "renewed-again" {
		t.Fatalf("the probe presented %q", got)
	}
}

// A file that cannot be read, or a certificate that does not go with the key (the renewal is half
// written), leaves the previous certificate in use, with one line of log for that state of the
// files, and the repaired file is taken at the next handshake.
func TestClientCertificateCorruptedIsKeptAndLoggedOnceThenRepaired(t *testing.T) {
	p := newPKI(t, days(3650), days(365), days(60))
	srv := newMTLSServer(t, p)
	certFile, keyFile := filepath.Join(p.dir, "c.pem"), filepath.Join(p.dir, "c.key")
	t0 := time.Now().Add(-time.Hour)
	p.putPEM(t, p.client(t, "old", days(1)), certFile, keyFile, t0)
	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: p.write(t, "ca.pem", pemOf(p.root)), CertFile: certFile, KeyFile: keyFile, SkipHostnameVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	out := logs(t)

	// unreadable
	if err := os.WriteFile(certFile, []byte("-----BEGIN CERTIFI"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(certFile, t0.Add(time.Minute), t0.Add(time.Minute))
	for i := 0; i < 3; i++ {
		if got := srv.shake(t, tc); got != "old" {
			t.Fatalf("corrupted file: handshake %d presented %q", i, got)
		}
	}
	if n := strings.Count(out.String(), "level=WARN"); n != 1 {
		t.Fatalf("one warning for a state of the files, got %d:\n%s", n, out)
	}

	// a certificate that does not go with the key: another state, another line
	p.putPEM(t, p.client(t, "mismatch", days(90)), certFile, filepath.Join(p.dir, "other.key"), t0.Add(2*time.Minute))
	os.Chtimes(certFile, t0.Add(2*time.Minute), t0.Add(2*time.Minute))
	if got := srv.shake(t, tc); got != "old" {
		t.Fatalf("mismatched key: handshake presented %q", got)
	}
	srv.shake(t, tc)
	if n := strings.Count(out.String(), "level=WARN"); n != 2 {
		t.Fatalf("one more warning for the new state, got %d:\n%s", n, out)
	}

	// repaired
	p.putPEM(t, p.client(t, "repaired", days(90)), certFile, keyFile, t0.Add(3*time.Minute))
	if got := srv.shake(t, tc); got != "repaired" {
		t.Fatalf("repaired file: handshake presented %q", got)
	}
	if n := strings.Count(out.String(), "level=WARN"); n != 2 {
		t.Fatalf("a repair is no warning, got %d:\n%s", n, out)
	}
}

func TestClientCertificateIsReadAgainOnlyWhenTheFilesChange(t *testing.T) {
	p := newPKI(t, days(3650), days(365), days(60))
	certFile, keyFile := filepath.Join(p.dir, "c.pem"), filepath.Join(p.dir, "c.key")
	t0 := time.Now().Add(-time.Hour)
	p.putPEM(t, p.client(t, "one", days(30)), certFile, keyFile, t0)
	rl, err := NewCertReloader("test", []string{certFile, keyFile}, func() (tls.Certificate, error) { return tls.LoadX509KeyPair(certFile, keyFile) })
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		rl.Certificate()
	}
	if rl.Loads() != 1 {
		t.Fatalf("nothing changed: %d loads", rl.Loads())
	}
	// the key alone changes (same size, new date): it is a change
	os.Chtimes(keyFile, t0.Add(time.Minute), t0.Add(time.Minute))
	rl.Certificate()
	rl.Certificate()
	if rl.Loads() != 2 {
		t.Fatalf("one change: %d loads", rl.Loads())
	}
}

func TestClientCertificateMissingAtStartIsAConfigurationError(t *testing.T) {
	p := newPKI(t, days(3650), days(365), days(60))
	if _, err := TLSConfig(config.TLS{Enabled: true, CertFile: filepath.Join(p.dir, "absent.pem"), KeyFile: filepath.Join(p.dir, "absent.key")}); err == nil {
		t.Fatal("a certificate that is not there at start is refused")
	}
	bad := p.write(t, "bad.pem", []byte("nothing"))
	if _, err := TLSConfig(config.TLS{Enabled: true, CertFile: bad, KeyFile: bad}); err == nil {
		t.Fatal("a certificate that cannot be read at start is refused")
	}
	if _, err := TLSConfig(config.TLS{Enabled: true, KeystoreFile: bad, KeystorePassword: "x"}); err == nil {
		t.Fatal("a keystore that cannot be read at start is refused")
	}
}

func TestClientKeystoreReplacedOnDiskIsPresentedByTheNextHandshake(t *testing.T) {
	p := newPKI(t, days(3650), days(365), days(60))
	srv := newMTLSServer(t, p)
	store := filepath.Join(p.dir, "client.p12")
	t0 := time.Now().Add(-time.Hour)
	put := func(cn string, at time.Time) {
		c := p.client(t, cn, days(60))
		data, err := pkcs12.Modern.Encode(c.key, c.cert, []*x509.Certificate{p.inter, p.root}, "secret")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store, data, 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(store, at, at)
	}
	put("old", t0)
	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: p.write(t, "ca.pem", pemOf(p.root)), KeystoreFile: store, KeystorePassword: "secret", SkipHostnameVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := srv.shake(t, tc); got != "old" {
		t.Fatalf("first handshake presented %q", got)
	}
	put("renewed", t0.Add(time.Minute))
	if got := srv.shake(t, tc); got != "renewed" {
		t.Fatalf("after the renewal the handshake presented %q", got)
	}
	// a store that is not one, then the right one again
	if err := os.WriteFile(store, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(store, t0.Add(2*time.Minute), t0.Add(2*time.Minute))
	if got := srv.shake(t, tc); got != "renewed" {
		t.Fatalf("corrupted store: handshake presented %q", got)
	}
	put("repaired", t0.Add(3*time.Minute))
	if got := srv.shake(t, tc); got != "repaired" {
		t.Fatalf("repaired store: handshake presented %q", got)
	}
}

// Many handshakes at once while the files are replaced: always a whole certificate (run with -race).
func TestClientCertificateConcurrentHandshakes(t *testing.T) {
	p := newPKI(t, days(3650), days(365), days(60))
	srv := newMTLSServer(t, p)
	certFile, keyFile := filepath.Join(p.dir, "c.pem"), filepath.Join(p.dir, "c.key")
	t0 := time.Now().Add(-time.Hour)
	p.putPEM(t, p.client(t, "gen0", days(30)), certFile, keyFile, t0)
	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: p.write(t, "ca.pem", pemOf(p.root)), CertFile: certFile, KeyFile: keyFile, SkipHostnameVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	logs(t)
	var failed atomic.Int32
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				conn, err := tls.Dial("tcp", srv.addr, tc)
				if err != nil {
					failed.Add(1)
					continue
				}
				conn.Close()
			}
		}()
	}
	for i := 1; i <= 5; i++ {
		p.putPEM(t, p.client(t, "gen"+string(rune('0'+i)), days(30)), certFile, keyFile, t0.Add(time.Duration(i)*time.Minute))
		time.Sleep(5 * time.Millisecond)
	}
	wg.Wait()
	// a handshake that met a certificate half replaced (new certificate, old key) kept the old
	// pair; none may fail
	if failed.Load() != 0 {
		t.Fatalf("%d handshakes failed", failed.Load())
	}
	if got := srv.shake(t, tc); got != "gen5" {
		t.Fatalf("the last handshake presented %q", got)
	}
}
