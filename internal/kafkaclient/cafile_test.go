package kafkaclient

import (
	"context"
	"crypto/tls"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/config"
)

// swapServer is a broker in TLS whose certificate can be changed while it listens: the broker that
// restarts with a certificate of a new authority.
type swapServer struct {
	addr string
	cert atomic.Pointer[tls.Certificate]
}

func newSwapServer(t *testing.T, p *pki) *swapServer {
	t.Helper()
	s := &swapServer{}
	c := p.serving()
	s.cert.Store(&c)
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return s.cert.Load(), nil }}
	s.addr, _ = tlsServer(t, cfg)
	return s
}

func (s *swapServer) serveWith(p *pki) {
	c := p.serving()
	s.cert.Store(&c)
}

// writeCA replaces the file of authorities, with a modification date of its own.
func writeCA(t *testing.T, file string, at time.Time, data []byte) {
	t.Helper()
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
}

// dialOnce makes the handshake of the dialer of the cluster with the broker, as a new connection does.
func dialOnce(tc *tls.Config, addr string) error {
	conn, err := heardDialerSeen(time.Second, tc, nil)(context.Background(), "tcp", addr)
	if err == nil {
		conn.Close()
	}
	return err
}

// The authority replaced on disk judges the next handshake, with no restart: the brokers that present a
// certificate of the new authority are refused until the file holds it, the old and the new together
// (the rotation as the operator does it) serve both, and the new one alone refuses the old. The
// standard verification stays whole: an authority that is not in the file, or a wrong name, is refused.
func TestAuthorityReplacedOnDiskJudgesTheNextHandshake(t *testing.T) {
	for name, skip := range map[string]bool{"host name checked": false, "skip_hostname_verify": true} {
		t.Run(name, func(t *testing.T) {
			oldPKI := newPKI(t, days(3650), days(365), days(60))
			newer := newPKI(t, days(3650), days(365), days(60))
			stranger := newPKI(t, days(3650), days(365), days(60))
			srv := newSwapServer(t, oldPKI)
			file := oldPKI.write(t, "ca.pem", pemOf(oldPKI.root))
			at := time.Now().Add(-time.Hour)
			writeCA(t, file, at, pemOf(oldPKI.root))
			tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: file, SkipHostnameVerify: skip})
			if err != nil {
				t.Fatal(err)
			}
			tc.ServerName = "broker.example" // the name of the leaf, not the address dialed
			if err := dialOnce(tc, srv.addr); err != nil {
				t.Fatalf("the authority of the file: %v", err)
			}

			srv.serveWith(newer)
			if err := dialOnce(tc, srv.addr); err == nil {
				t.Fatal("a certificate of an authority that the file does not hold was accepted")
			}
			writeCA(t, file, at.Add(time.Second), append(pemOf(oldPKI.root), pemOf(newer.root)...))
			if err := dialOnce(tc, srv.addr); err != nil {
				t.Fatalf("old and new authorities in the file: %v", err)
			}
			srv.serveWith(oldPKI)
			if err := dialOnce(tc, srv.addr); err != nil {
				t.Fatalf("old and new authorities, a broker not renewed yet: %v", err)
			}
			writeCA(t, file, at.Add(2*time.Second), pemOf(newer.root))
			if err := dialOnce(tc, srv.addr); err == nil {
				t.Fatal("the old authority is gone from the file and still accepted")
			}
			srv.serveWith(newer)
			if err := dialOnce(tc, srv.addr); err != nil {
				t.Fatalf("the new authority alone: %v", err)
			}

			srv.serveWith(stranger)
			if err := dialOnce(tc, srv.addr); err == nil {
				t.Fatal("an unknown authority was accepted after a reload")
			}
			srv.serveWith(newer)
			if !skip {
				tc.ServerName = "other.example"
				if err := dialOnce(tc, srv.addr); err == nil {
					t.Fatal("a wrong host name was accepted after a reload")
				}
			}
		})
	}
}

// What the standard verification refuses stays refused after a reload: a certificate of a trusted authority that has
// expired is, whether or not the host name is checked.
func TestAnExpiredServerCertificateIsRefusedAfterAReload(t *testing.T) {
	for name, skip := range map[string]bool{"host name checked": false, "skip_hostname_verify": true} {
		t.Run(name, func(t *testing.T) {
			oldPKI := newPKI(t, days(3650), days(365), days(60))
			expired := newPKI(t, days(3650), days(365), days(-1))
			srv := newSwapServer(t, oldPKI)
			file := oldPKI.write(t, "ca.pem", pemOf(oldPKI.root))
			at := time.Now().Add(-time.Hour)
			writeCA(t, file, at, pemOf(oldPKI.root))
			tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: file, SkipHostnameVerify: skip})
			if err != nil {
				t.Fatal(err)
			}
			tc.ServerName = "broker.example"
			if err := dialOnce(tc, srv.addr); err != nil {
				t.Fatalf("the authority of the file: %v", err)
			}
			writeCA(t, file, at.Add(time.Second), append(pemOf(oldPKI.root), pemOf(expired.root)...)) // the authority that signed it is trusted now
			srv.serveWith(expired)
			if err := dialOnce(tc, srv.addr); err == nil || !strings.Contains(err.Error(), "expired") {
				t.Fatalf("an expired certificate of a trusted authority after a reload: %v, want it refused as expired", err)
			}
			srv.serveWith(oldPKI)
			if err := dialOnce(tc, srv.addr); err != nil {
				t.Fatalf("a valid certificate after the refusal: %v", err)
			}
		})
	}
}

// The probes of the certificates read the file as the handshakes do.
func TestProbeCertUsesTheAuthoritiesOfTheFileAsItIsNow(t *testing.T) {
	oldPKI := newPKI(t, days(3650), days(365), days(60))
	newer := newPKI(t, days(3650), days(365), days(60))
	srv := newSwapServer(t, newer)
	file := oldPKI.write(t, "ca.pem", pemOf(oldPKI.root))
	at := time.Now().Add(-time.Hour)
	writeCA(t, file, at, pemOf(oldPKI.root))
	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: file})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ProbeCert(context.Background(), srv.addr, tc, 5*time.Second)
	if err != nil || got.Verified {
		t.Fatalf("before: %v, verified %v", err, got.Verified)
	}
	writeCA(t, file, at.Add(time.Second), pemOf(newer.root))
	if got, err = ProbeCert(context.Background(), srv.addr, tc, 5*time.Second); err != nil || !got.Verified {
		t.Fatalf("after: %v, verified %v", err, got.Verified)
	}
}

// A file that cannot be read or that holds no authority leaves the previous ones in place and says so
// once; the next good file is taken.
func TestUnreadableAuthorityFileKeepsThePreviousPool(t *testing.T) {
	oldPKI := newPKI(t, days(3650), days(365), days(60))
	newer := newPKI(t, days(3650), days(365), days(60))
	srv := newSwapServer(t, oldPKI)
	file := oldPKI.write(t, "ca.pem", pemOf(oldPKI.root))
	at := time.Now().Add(-time.Hour)
	writeCA(t, file, at, pemOf(oldPKI.root))
	tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: file})
	if err != nil {
		t.Fatal(err)
	}
	tc.ServerName = "broker.example"
	log := logs(t)
	for i, bad := range [][]byte{nil, []byte("not a certificate\n")} {
		writeCA(t, file, at.Add(time.Duration(i+1)*time.Second), bad)
		for range 3 {
			if err := dialOnce(tc, srv.addr); err != nil {
				t.Fatalf("a bad file (%q) lost the previous authorities: %v", bad, err)
			}
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := dialOnce(tc, srv.addr); err != nil {
		t.Fatalf("a file that is gone lost the previous authorities: %v", err)
	}
	if n := strings.Count(log.String(), "previous authorities stay in use"); n != 3 {
		t.Fatalf("the log says it %d times, want once per state of the file (3): %s", n, log)
	}
	srv.serveWith(newer)
	writeCA(t, file, at.Add(10*time.Second), pemOf(newer.root))
	if err := dialOnce(tc, srv.addr); err != nil {
		t.Fatalf("the file repaired: %v", err)
	}
}

// A file of authorities that cannot be read at the start is a configuration error, as before.
func TestAuthorityFileUnreadableAtStartIsRefused(t *testing.T) {
	p := newPKI(t, days(3650), days(365), days(60))
	for name, data := range map[string][]byte{"empty": nil, "not PEM": []byte("-----BEGIN nothing")} {
		if _, err := TLSConfig(config.TLS{Enabled: true, CAFile: p.write(t, name+".pem", data)}); err == nil {
			t.Fatalf("%s: the start went through", name)
		}
	}
}
