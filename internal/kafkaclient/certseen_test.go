package kafkaclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
)

type seenCert struct {
	addr string
	e    CertExpiry
}

func watchOf(t *testing.T, id string) (got func() []seenCert) {
	t.Helper()
	var mu sync.Mutex
	var seen []seenCert
	stop := WatchCerts(id, func(addr string, e CertExpiry) {
		mu.Lock()
		seen = append(seen, seenCert{addr, e})
		mu.Unlock()
	})
	t.Cleanup(stop)
	return func() []seenCert {
		mu.Lock()
		defer mu.Unlock()
		return append([]seenCert(nil), seen...)
	}
}

// An ordinary handshake that succeeds tells the watch of the nearest certificate of the verified chain,
// with the host name checked or not; a handshake that fails tells nothing, and a cluster that is not
// watched is not told of anything.
func TestAHandshakeNotesTheChainItSaw(t *testing.T) {
	p := newPKI(t, days(3650), days(10), days(60))
	srv := &tls.Config{Certificates: []tls.Certificate{p.serving()}, MinVersion: tls.VersionTLS12}
	addr, _ := tlsServer(t, srv)
	roots := x509.NewCertPool()
	roots.AddCert(p.root)
	for name, skip := range map[string]bool{"host name checked": false, "skip_hostname_verify": true} {
		t.Run(name, func(t *testing.T) {
			id := "seen-" + name
			got := watchOf(t, id)
			caFile := p.write(t, "ca.pem", pemOf(p.root))
			tc, err := TLSConfig(config.TLS{Enabled: true, CAFile: caFile, SkipHostnameVerify: skip})
			if err != nil {
				t.Fatal(err)
			}
			if !skip {
				tc.ServerName = "broker.example" // the leaf's name, not the address dialed
			}
			conn, err := heardDialerSeen(time.Second, tc, seenFor(id))(context.Background(), "tcp", addr)
			if err != nil {
				t.Fatal(err)
			}
			conn.Close()
			seen := got()
			if len(seen) != 1 || seen[0].addr != addr || seen[0].e.Role != RoleIntermediate || !seen[0].e.NotAfter.Equal(p.inter.NotAfter) {
				t.Fatalf("seen: %+v", seen)
			}
		})
	}
	t.Run("refused chain", func(t *testing.T) {
		got := watchOf(t, "seen-refused")
		tc := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: x509.NewCertPool()} // no authority: refused
		if _, err := heardDialerSeen(time.Second, tc, seenFor("seen-refused"))(context.Background(), "tcp", addr); err == nil {
			t.Fatal("the handshake went through")
		}
		if seen := got(); len(seen) != 0 {
			t.Fatalf("seen: %+v", seen)
		}
	})
	t.Run("not watched", func(t *testing.T) {
		tc := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: "broker.example"}
		conn, err := heardDialerSeen(time.Second, tc, seenFor("nobody"))(context.Background(), "tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		conn.Close()
	})
}

// Only the watch of the cluster whose dialer shook hands is told.
func TestOnlyTheWatchOfTheClusterIsTold(t *testing.T) {
	p := newPKI(t, days(3650), days(100), days(60))
	addr, _ := tlsServer(t, &tls.Config{Certificates: []tls.Certificate{p.serving()}, MinVersion: tls.VersionTLS12})
	got := watchOf(t, "options-a")
	other := watchOf(t, "options-b")
	cfg := config.Cluster{ID: "options-a", Bootstrap: []string{addr}, TLS: config.TLS{Enabled: true, CAFile: p.write(t, "ca.pem", pemOf(p.root)), SkipHostnameVerify: true}}
	tc, err := TLSConfig(cfg.TLS)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := heardDialerSeen(time.Second, tc, seenFor(cfg.ID))(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if n, m := len(got()), len(other()); n != 1 || m != 0 {
		t.Fatalf("a: %d, b: %d", n, m)
	}
}
