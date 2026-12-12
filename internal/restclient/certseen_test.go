package restclient_test

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/restclient"
)

type noted struct {
	mu    sync.Mutex
	addrs []string
	ends  []time.Time
}

func (n *noted) seen(addr string, chain func() []*x509.Certificate) {
	e, _ := kafkaclient.Expiry(chain())
	n.mu.Lock()
	defer n.mu.Unlock()
	n.addrs = append(n.addrs, addr)
	n.ends = append(n.ends, e.NotAfter)
}

func (n *noted) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.addrs)
}

func get(t *testing.T, c *restclient.Client) {
	t.Helper()
	if status, _, err := c.Do(context.Background(), http.MethodGet, "/", nil); err != nil || status != 200 {
		t.Fatalf("answer: %d %v", status, err)
	}
}

// An https answer notes the end of its chain, with no request of its own, with the chain of the standard
// verification and with the one that skip_hostname_verify rebuilds; once a minute by address.
func TestAnAnswerNotesItsCertificateOncePerMinute(t *testing.T) {
	addr, ca, end := httpsService(t, time.Now().Add(20*24*time.Hour))
	o := options("https://" + addr)
	o.TLS = config.ClientTLS{CAFile: ca, SkipHostnameVerify: true}
	c, err := restclient.New(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	var n noted
	c.OnCert(n.seen)
	get(t, c)
	get(t, c)
	if n.count() != 1 || n.addrs[0] != addr || !n.ends[0].Equal(end) {
		t.Fatalf("one note of the leaf expected: %v %v (want %s %s)", n.addrs, n.ends, addr, end)
	}
	defer restclient.SetCertSeenEvery(0)()
	get(t, c)
	if n.count() != 2 {
		t.Fatalf("an address that is due is noted again: %d", n.count())
	}
}

// The standard verification keeps the chain in resp.TLS: it is the one that is noted.
func TestAnAnswerNotesTheChainOfTheStandardVerification(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	ca := writeCA(t, srv.Certificate())
	o := options(srv.URL)
	o.TLS = config.ClientTLS{CAFile: ca}
	c, err := restclient.New(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	var n noted
	c.OnCert(n.seen)
	get(t, c)
	if n.count() != 1 || !n.ends[0].Equal(srv.Certificate().NotAfter) {
		t.Fatalf("noted %v, want %s", n.ends, srv.Certificate().NotAfter)
	}
}

// A service in clear has no certificate: nothing is noted. Without a watch an https answer costs nothing.
func TestAServiceInClearNotesNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer srv.Close()
	c, err := restclient.New(options(srv.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	var n noted
	c.OnCert(n.seen)
	get(t, c)
	if n.count() != 0 {
		t.Fatalf("nothing to note in clear: %v", n.addrs)
	}
	c.OnCert(nil)
}

// writeCA writes the certificate that a test server presents as the file of the authorities.
func writeCA(t *testing.T, c *x509.Certificate) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(f, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}
