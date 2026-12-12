package kafkaclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// versionsOnly takes the connections of a broker that answers the versions
// right and then says nothing to the SASL, or to anything else: it reads the
// requests that follow and drops them, until the connection ends. A non-nil
// tlsCfg serves it in TLS. It gives the address and the number of connections
// taken.
func versionsOnly(t *testing.T, tlsCfg *tls.Config) (string, func() int) {
	t.Helper()
	var mu sync.Mutex
	taken := 0
	addr := listening(t, func(conn net.Conn) {
		mu.Lock()
		taken++
		mu.Unlock()
		if tlsCfg != nil {
			conn = tls.Server(conn, tlsCfg)
		}
		for {
			var size [4]byte
			if _, err := io.ReadFull(conn, size[:]); err != nil {
				return
			}
			body := make([]byte, binary.BigEndian.Uint32(size[:]))
			if _, err := io.ReadFull(conn, body); err != nil {
				return
			}
			key, version, corr := int16(binary.BigEndian.Uint16(body)), int16(binary.BigEndian.Uint16(body[2:])), body[4:8]
			if key != int16(kmsg.ApiVersions) {
				continue // the silence
			}
			resp := kmsg.NewPtrApiVersionsResponse()
			resp.Version = version
			if version > 3 {
				resp.Version, resp.ErrorCode = 0, 35 // UNSUPPORTED_VERSION, the way a broker says it
			}
			for _, k := range []struct{ key, max int16 }{{18, 3}, {17, 1}, {36, 2}, {3, 12}, {32, 4}} {
				ak := kmsg.NewApiVersionsResponseApiKey()
				ak.ApiKey, ak.MaxVersion = k.key, k.max
				resp.ApiKeys = append(resp.ApiKeys, ak)
			}
			out := binary.BigEndian.AppendUint32(nil, 0)
			out = append(out, corr...)
			out = resp.AppendTo(out)
			binary.BigEndian.PutUint32(out, uint32(len(out)-4))
			if _, err := conn.Write(out); err != nil {
				return
			}
		}
	})
	return addr, func() int { mu.Lock(); defer mu.Unlock(); return taken }
}

// testCert makes a certificate for 127.0.0.1, its own authority, and writes it as the CA file.
func testCert(t *testing.T) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "broker"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, file
}

// saslClient is a client of the configuration the cluster would have, with SASL,
// in clear or in TLS, and the wait of a connection for the handshake that is given.
func saslClient(t *testing.T, tlsOn bool, heard time.Duration) (*Client, func() int) {
	t.Helper()
	cfg := config.Cluster{ClientID: "test", SASL: config.SASL{Mechanism: "PLAIN", Username: "u", Password: "p"}}
	var serving *tls.Config
	if tlsOn {
		cert, ca := testCert(t)
		serving = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		cfg.TLS = config.TLS{Enabled: true, CAFile: ca}
	}
	addr, taken := versionsOnly(t, serving)
	cfg.Bootstrap = []string{addr}
	opts, err := options(cfg, heard)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := kgo.NewClient(opts...) // the options hold a dialer, and no DialTLSConfig next to it
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return &Client{cl: cl, adm: kadm.NewClient(cl), cfg: cfg, meter: &meter{brokers: map[int32]*BrokerLoad{}}}, taken
}

// within fails the test if the call takes more than max.
func within(t *testing.T, max time.Duration, what string, call func() error) error {
	t.Helper()
	start := time.Now()
	err := call()
	if took := time.Since(start); took > max {
		t.Errorf("%s waited %s, not under %s: %v", what, took.Round(time.Millisecond), max, err)
	}
	return err
}

// A broker that answers the versions and says nothing to the SASL holds a call
// for the wait of a connection, not for the read timeout of the client (10 s,
// and again on a new connection), whether it is in clear or in TLS.
func TestASaslThatFallsSilentAfterTheVersionsEndsWithTheWait(t *testing.T) {
	for name, tlsOn := range map[string]bool{"clear": false, "tls": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cl, _ := saslClient(t, tlsOn, 400*time.Millisecond)
			err := within(t, 4*time.Second, "the metadata", func() error { _, err := cl.Metadata(context.Background()); return err })
			if err == nil {
				t.Fatal("a broker that said nothing to the SASL answered")
			}
			var ne net.Error
			if !errors.As(err, &ne) || !ne.Timeout() {
				t.Errorf("a timeout is expected: %v", err)
			}
		})
	}
}

// The end of the step reaches the SASL too: the connection ends with the context
// of the request that opened it, with the delay of the context.
func TestASaslThatFallsSilentEndsWithTheStep(t *testing.T) {
	for name, tlsOn := range map[string]bool{"clear": false, "tls": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cl, _ := saslClient(t, tlsOn, time.Minute)
			ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
			defer cancel()
			err := within(t, 4*time.Second, "the metadata", func() error { _, err := cl.Metadata(ctx); return err })
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("the delay of the step is expected: %v", err)
			}
		})
	}
}

// Three requests that pile up on a broker that fell silent, the ones the client
// makes of its own included, cost the wait of a connection together, not one
// read timeout each: a cycle that makes them stays within its budget.
func TestRequestsPiledOnASilentBrokerStayWithinTheBudget(t *testing.T) {
	for name, tlsOn := range map[string]bool{"clear": false, "tls": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cl, _ := saslClient(t, tlsOn, 400*time.Millisecond)
			var wg sync.WaitGroup
			errs := make([]error, 3)
			start := time.Now()
			for i, call := range []func(context.Context) error{
				func(ctx context.Context) error { _, err := cl.Metadata(ctx); return err },
				func(ctx context.Context) error { _, err := cl.Quorum(ctx); return err },
				func(ctx context.Context) error { _, err := cl.Reassignments(ctx); return err },
			} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					errs[i] = call(context.Background())
				}()
			}
			wg.Wait()
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("three requests waited %s", took.Round(time.Millisecond))
			}
			for i, err := range errs {
				if err == nil {
					t.Errorf("request %d answered", i)
				}
			}
		})
	}
}

// The watch reads the key of what is written, however it is cut: a request of
// the handshake leaves the limit in place, the first of the others gives the
// connection to the client, whose deadlines then stand.
func TestTheLimitHoldsUntilTheFirstRequestOutOfTheHandshake(t *testing.T) {
	frame := func(key int16) []byte {
		out := binary.BigEndian.AppendUint32(nil, 10)
		out = binary.BigEndian.AppendUint16(out, uint16(key))
		return append(out, make([]byte, 8)...) // version, correlation, no client id
	}
	addr := listening(t, func(conn net.Conn) { io.Copy(io.Discard, conn) })
	conn, err := heardDialer(300*time.Millisecond)(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := conn.(*heardConn)
	for _, key := range []int16{apiVersions, apiSaslHandshake, apiSaslAuthenticate} {
		f := frame(key)
		conn.Write(f[:3]) // cut in the size, then in the key
		conn.Write(f[3:5])
		conn.Write(f[5:])
		conn.SetReadDeadline(time.Now().Add(time.Hour))
		if !c.bounded() {
			t.Fatalf("key %d freed the connection", key)
		}
	}
	conn.SetReadDeadline(time.Now().Add(time.Hour))
	start := time.Now()
	if _, err := conn.Read(make([]byte, 1)); err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("a silent handshake is not bounded: %v after %s", err, time.Since(start))
	}
	conn.Write(frame(3)) // Metadata
	if c.bounded() {
		t.Error("the first request out of the handshake did not free the connection")
	}
	conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	_, err = conn.Read(make([]byte, 1))
	var temporary interface{ Temporary() bool }
	if !errors.As(err, &temporary) || !temporary.Temporary() {
		t.Errorf("the connection of the client changed its errors: %v", err)
	}
}
