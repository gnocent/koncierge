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
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/restclient"
)

// httpsService serves a certificate signed by a root, for a name that is not 127.0.0.1, and
// gives the address, the file of the root, and the end of the leaf.
func httpsService(t *testing.T, leafEnd time.Time) (addr, caFile string, end time.Time) {
	t.Helper()
	mk := func(cn string, end time.Time, ca bool, parent *x509.Certificate, pk *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		serial, _ := rand.Int(rand.Reader, big.NewInt(1<<40))
		tpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: end,
			IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		if !ca {
			tpl.DNSNames = []string{"registry.example"}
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
	root, rootKey := mk("Registry Root", time.Now().Add(3650*24*time.Hour), true, nil, nil)
	leaf, leafKey := mk("registry", leafEnd, false, root, rootKey)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leaf.Raw}, PrivateKey: leafKey}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	caFile = filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(srv.URL)
	return u.Host, caFile, leaf.NotAfter
}

// With skip_hostname_verify, resp.TLS has no VerifiedChains: the client gives the chain that
// verified the answer, for the expiry, and goes on accepting the valid and refusing the invalid.
func TestVerifiedChainWithSkipHostnameVerify(t *testing.T) {
	addr, ca, end := httpsService(t, time.Now().Add(20*24*time.Hour))
	o := options("https://" + addr)
	o.TLS = config.ClientTLS{CAFile: ca, SkipHostnameVerify: true}
	c, err := restclient.New(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	if status, data, err := c.Do(context.Background(), http.MethodGet, "/", nil); err != nil || status != 200 || string(data) != "ok" {
		t.Fatalf("a valid chain stays accepted: %d %s %v", status, data, err)
	}
	tc, err := restclient.TLSConfig("service", o.TLS)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := tls.Dial("tcp", addr, tc)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cs := conn.ConnectionState()
	chain := c.VerifiedChain(&cs)
	if e, ok := kafkaclient.Expiry(chain); !ok || len(chain) != 2 || e.Role != kafkaclient.RoleLeaf || !e.NotAfter.Equal(end) {
		t.Fatalf("chain of %d: %+v %v", len(chain), e, ok)
	}
	if c.VerifiedChain(nil) != nil {
		t.Fatal("a plain http answer has no chain")
	}

	// a chain of an authority the client does not know stays refused
	_, other, _ := httpsService(t, time.Now().Add(20*24*time.Hour))
	o.TLS.CAFile = other
	c, _ = restclient.New(o, nil)
	if _, _, err := c.Do(context.Background(), http.MethodGet, "/", nil); err == nil {
		t.Fatal("an unknown authority must be refused")
	}
	// an expired one too
	addr, ca, _ = httpsService(t, time.Now().Add(-time.Hour))
	o = options("https://" + addr)
	o.TLS = config.ClientTLS{CAFile: ca, SkipHostnameVerify: true}
	c, _ = restclient.New(o, nil)
	if _, _, err := c.Do(context.Background(), http.MethodGet, "/", nil); err == nil {
		t.Fatal("an expired chain must be refused")
	}
}
