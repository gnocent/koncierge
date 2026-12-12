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
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/restclient"
)

// authority is a root and a leaf for 127.0.0.1 that it signed.
type authority struct {
	root *x509.Certificate
	leaf tls.Certificate
}

func newAuthority(t *testing.T) authority {
	t.Helper()
	return newAuthorityFor(t, "127.0.0.1", time.Now().Add(90*24*time.Hour))
}

// newAuthorityFor is an authority whose leaf is for the address ip and ends at leafEnd.
func newAuthorityFor(t *testing.T, ip string, leafEnd time.Time) authority {
	t.Helper()
	mk := func(cn string, ca bool, parent *x509.Certificate, pk *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		serial, _ := rand.Int(rand.Reader, big.NewInt(1<<40))
		end := time.Now().Add(90 * 24 * time.Hour)
		if !ca {
			end = leafEnd
		}
		tpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: end,
			IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		if !ca {
			tpl.IPAddresses = []net.IP{net.ParseIP(ip)}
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
	root, rootKey := mk("Root", true, nil, nil)
	leaf, leafKey := mk("service", false, root, rootKey)
	return authority{root, tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: leafKey}}
}

func rootsPEM(as ...authority) []byte {
	var out []byte
	for _, a := range as {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: a.root.Raw})...)
	}
	return out
}

// writeFile replaces a file, with a modification date of its own.
func writeFile(t *testing.T, file string, at time.Time, data []byte) {
	t.Helper()
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
}

// swapService is an https service whose certificate can be changed while it listens, as a service that
// restarts with the certificate of a new authority.
type swapService struct {
	*httptest.Server
	addr string
	cert atomic.Pointer[tls.Certificate]
}

func newSwapService(t *testing.T, a authority) *swapService {
	t.Helper()
	s := &swapService{}
	s.serveWith(a)
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	// the server of httptest gives itself a certificate when there is none, and keeps it over GetCertificate
	s.TLS = &tls.Config{Certificates: []tls.Certificate{a.leaf}, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{Certificates: []tls.Certificate{*s.cert.Load()}}, nil
	}}
	s.StartTLS()
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	s.addr = u.Host
	return s
}

func (s *swapService) serveWith(a authority) { c := a.leaf; s.cert.Store(&c) }

// The authority replaced on disk judges the next connections of the client, with no restart, whether the
// client is the one of a registry (a transport that is rebuilt) or the configuration of an agent.
func TestAuthorityReplacedOnDiskJudgesTheNextConnections(t *testing.T) {
	for name, skip := range map[string]bool{"host name checked": false, "skip_hostname_verify": true} {
		t.Run(name, func(t *testing.T) {
			oldA, newA, stranger := newAuthority(t), newAuthority(t), newAuthority(t)
			srv := newSwapService(t, oldA)
			file := filepath.Join(t.TempDir(), "ca.pem")
			at := time.Now().Add(-time.Hour)
			writeFile(t, file, at, rootsPEM(oldA))
			o := options("https://" + srv.addr)
			o.TLS = config.ClientTLS{CAFile: file, SkipHostnameVerify: skip}
			c, err := restclient.New(o, nil)
			if err != nil {
				t.Fatal(err)
			}
			get := func() error {
				srv.CloseClientConnections() // a new connection, so a new handshake
				status, _, err := c.Do(context.Background(), http.MethodGet, "/", nil)
				if err == nil && status != 200 {
					t.Fatalf("status %d", status)
				}
				return err
			}
			if err := get(); err != nil {
				t.Fatalf("the authority of the file: %v", err)
			}

			srv.serveWith(newA)
			if err := get(); err == nil {
				t.Fatal("a certificate of an authority that the file does not hold was accepted")
			}
			writeFile(t, file, at.Add(time.Second), append(rootsPEM(oldA), rootsPEM(newA)...))
			if err := get(); err != nil {
				t.Fatalf("old and new authorities in the file: %v", err)
			}
			writeFile(t, file, at.Add(2*time.Second), rootsPEM(newA))
			if err := get(); err != nil {
				t.Fatalf("the new authority alone: %v", err)
			}
			srv.serveWith(oldA)
			if err := get(); err == nil {
				t.Fatal("the old authority is gone from the file and still accepted")
			}
			srv.serveWith(stranger)
			if err := get(); err == nil {
				t.Fatal("an unknown authority was accepted after a reload")
			}
		})
	}
}

// What the standard verification refuses stays refused after a reload: a certificate of a trusted authority that has
// expired, or that is for another address than the one dialed (unless the host name is not to be checked).
func TestAfterAReloadAnExpiredCertificateAndAWrongHostNameAreRefused(t *testing.T) {
	for name, skip := range map[string]bool{"host name checked": false, "skip_hostname_verify": true} {
		t.Run(name, func(t *testing.T) {
			oldA := newAuthority(t)
			expired := newAuthorityFor(t, "127.0.0.1", time.Now().Add(-time.Hour))
			elsewhere := newAuthorityFor(t, "10.9.8.7", time.Now().Add(90*24*time.Hour))
			srv := newSwapService(t, oldA)
			file := filepath.Join(t.TempDir(), "ca.pem")
			at := time.Now().Add(-time.Hour)
			writeFile(t, file, at, rootsPEM(oldA))
			o := options("https://" + srv.addr)
			o.TLS = config.ClientTLS{CAFile: file, SkipHostnameVerify: skip}
			c, err := restclient.New(o, nil)
			if err != nil {
				t.Fatal(err)
			}
			get := func() error {
				srv.CloseClientConnections()
				_, _, err := c.Do(context.Background(), http.MethodGet, "/", nil)
				return err
			}
			if err := get(); err != nil {
				t.Fatalf("the authority of the file: %v", err)
			}
			writeFile(t, file, at.Add(time.Second), append(rootsPEM(oldA), rootsPEM(expired, elsewhere)...)) // all three are trusted now
			srv.serveWith(expired)
			if err := get(); err == nil || !strings.Contains(err.Error(), "expired") {
				t.Fatalf("an expired certificate after a reload: %v, want it refused as expired", err)
			}
			srv.serveWith(elsewhere)
			err = get()
			if (err == nil) != skip || (err != nil && !strings.Contains(err.Error(), "valid for")) {
				t.Fatalf("a certificate for another address, skip_hostname_verify %v: %v", skip, err)
			}
		})
	}
}

// A file that is empty, not PEM or gone leaves the previous authorities in place.
func TestUnreadableAuthorityFileKeepsThePreviousAuthorities(t *testing.T) {
	a := newAuthority(t)
	srv := newSwapService(t, a)
	file := filepath.Join(t.TempDir(), "ca.pem")
	at := time.Now().Add(-time.Hour)
	writeFile(t, file, at, rootsPEM(a))
	o := options("https://" + srv.addr)
	o.TLS = config.ClientTLS{CAFile: file}
	c, err := restclient.New(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	get := func() error {
		srv.CloseClientConnections()
		_, _, err := c.Do(context.Background(), http.MethodGet, "/", nil)
		return err
	}
	for i, bad := range [][]byte{nil, []byte("not a certificate\n")} {
		writeFile(t, file, at.Add(time.Duration(i+1)*time.Second), bad)
		if err := get(); err != nil {
			t.Fatalf("a bad file (%q) lost the previous authorities: %v", bad, err)
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := get(); err != nil {
		t.Fatalf("a file that is gone lost the previous authorities: %v", err)
	}
}

// The configuration of an agent is the same one while the file does not change, and a new one, with the
// new authorities, once it did (the fetcher of the agents keeps a transport for each).
func TestTLSSourceGivesANewConfigurationWhenTheFileChanges(t *testing.T) {
	a, b := newAuthority(t), newAuthority(t)
	file := filepath.Join(t.TempDir(), "ca.pem")
	at := time.Now().Add(-time.Hour)
	writeFile(t, file, at, rootsPEM(a))
	src, err := restclient.NewTLSSource("agent", config.ClientTLS{CAFile: file})
	if err != nil {
		t.Fatal(err)
	}
	first := src.Config()
	if src.Config() != first {
		t.Fatal("the file did not change: the configuration must be the same")
	}
	writeFile(t, file, at.Add(time.Second), rootsPEM(b))
	second := src.Config()
	if second == first || second.RootCAs.Equal(first.RootCAs) {
		t.Fatal("the file changed: the configuration must hold the new authorities")
	}
	if !second.RootCAs.Equal(src.Roots()) {
		t.Fatal("Roots is the pool of the last configuration")
	}
	if tc, err := restclient.TLSConfig("agent", config.ClientTLS{CAFile: file}); err != nil || tc.RootCAs == nil {
		t.Fatalf("TLSConfig: %v", err)
	}
}
