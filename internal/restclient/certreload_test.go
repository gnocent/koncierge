package restclient_test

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
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/restclient"
)

// mtlsService is an https service that asks for a client certificate and answers with its
// common name, on a connection it closes so that every request is a new handshake. A client
// certificate is signed by the root, whose file is ca.
type mtlsService struct {
	addr, ca string
	dir      string
	root     *x509.Certificate
	rootKey  *ecdsa.PrivateKey
	t        *testing.T
}

func newMTLSService(t *testing.T) *mtlsService {
	t.Helper()
	s := &mtlsService{t: t, dir: t.TempDir()}
	mk := func(cn string, ca bool, parent *x509.Certificate, pk *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		serial, _ := rand.Int(rand.Reader, big.NewInt(1<<40))
		tpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour),
			IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
		if !ca {
			tpl.DNSNames = []string{"service.example"}
		}
		if parent == nil {
			parent, pk = tpl, key
		}
		der, err := x509.CreateCertificate(rand.Reader, tpl, parent, &key.PublicKey, pk)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := x509.ParseCertificate(der)
		return c, key
	}
	s.root, s.rootKey = mk("Root", true, nil, nil)
	leaf, leafKey := mk("service", false, s.root, s.rootKey)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		w.Write([]byte(r.TLS.PeerCertificates[0].Subject.CommonName))
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf.Raw}, PrivateKey: leafKey}},
		ClientAuth: tls.RequireAnyClientCert, MaxVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	s.ca = filepath.Join(s.dir, "ca.pem")
	if err := os.WriteFile(s.ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.root.Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(srv.URL)
	s.addr = u.Host
	return s
}

// put writes a client certificate named cn, with a modification date of `at`.
func (s *mtlsService) put(cn, certFile, keyFile string, at time.Time) {
	s.t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<40))
	tpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(60 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, s.root, &key.PublicKey, s.rootKey)
	if err != nil {
		s.t.Fatal(err)
	}
	k, _ := x509.MarshalPKCS8PrivateKey(key)
	for f, data := range map[string][]byte{
		certFile: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		keyFile:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k}),
	} {
		if err := os.WriteFile(f, data, 0o600); err != nil {
			s.t.Fatal(err)
		}
		os.Chtimes(f, at, at)
	}
}

func (s *mtlsService) get(c *restclient.Client) (string, error) {
	status, data, err := c.Do(context.Background(), http.MethodGet, "/", nil)
	if err == nil && status != 200 {
		s.t.Fatalf("status %d", status)
	}
	return string(data), err
}

func TestClientCertificateOfTheServiceIsReadAgainWhenTheFilesChange(t *testing.T) {
	s := newMTLSService(t)
	certFile, keyFile := filepath.Join(s.dir, "c.pem"), filepath.Join(s.dir, "c.key")
	t0 := time.Now().Add(-time.Hour)
	s.put("old", certFile, keyFile, t0)
	o := options("https://" + s.addr)
	o.TLS = config.ClientTLS{CAFile: s.ca, CertFile: certFile, KeyFile: keyFile, SkipHostnameVerify: true}
	c, err := restclient.New(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.get(c); err != nil || got != "old" {
		t.Fatalf("first request: %q %v", got, err)
	}
	if got, err := s.get(c); err != nil || got != "old" {
		t.Fatalf("nothing changed: %q %v", got, err)
	}
	s.put("renewed", certFile, keyFile, t0.Add(time.Minute))
	if got, err := s.get(c); err != nil || got != "renewed" {
		t.Fatalf("after the renewal: %q %v", got, err)
	}

	// a corrupted file: the previous certificate stays, the repaired one is taken
	if err := os.WriteFile(certFile, []byte("-----BEGIN CERTIFI"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(certFile, t0.Add(2*time.Minute), t0.Add(2*time.Minute))
	for i := 0; i < 2; i++ {
		if got, err := s.get(c); err != nil || got != "renewed" {
			t.Fatalf("corrupted file: %q %v", got, err)
		}
	}
	s.put("repaired", certFile, keyFile, t0.Add(3*time.Minute))
	if got, err := s.get(c); err != nil || got != "repaired" {
		t.Fatalf("repaired file: %q %v", got, err)
	}
}

func TestClientCertificateOfTheServiceMissingAtStartIsAnError(t *testing.T) {
	o := options("https://127.0.0.1:1")
	o.TLS = config.ClientTLS{CertFile: filepath.Join(t.TempDir(), "absent.pem"), KeyFile: filepath.Join(t.TempDir(), "absent.key")}
	if _, err := restclient.New(o, nil); err == nil {
		t.Fatal("a certificate that is not there at start is refused")
	}
}

// Requests at once while the files are replaced: none fails (run with -race).
func TestClientCertificateOfTheServiceConcurrentRequests(t *testing.T) {
	s := newMTLSService(t)
	certFile, keyFile := filepath.Join(s.dir, "c.pem"), filepath.Join(s.dir, "c.key")
	t0 := time.Now().Add(-time.Hour)
	s.put("gen0", certFile, keyFile, t0)
	o := options("https://" + s.addr)
	o.TLS = config.ClientTLS{CAFile: s.ca, CertFile: certFile, KeyFile: keyFile, SkipHostnameVerify: true}
	c, err := restclient.New(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	var failed atomic.Int32
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				if _, err := s.get(c); err != nil {
					failed.Add(1)
				}
			}
		}()
	}
	for i := 1; i <= 5; i++ {
		s.put("gen"+string(rune('0'+i)), certFile, keyFile, t0.Add(time.Duration(i)*time.Minute))
		time.Sleep(5 * time.Millisecond)
	}
	wg.Wait()
	if failed.Load() != 0 {
		t.Fatalf("%d requests failed", failed.Load())
	}
	if got, err := s.get(c); err != nil || got != "gen5" {
		t.Fatalf("the last request presented %q %v", got, err)
	}
}
