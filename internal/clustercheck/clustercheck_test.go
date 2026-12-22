package clustercheck

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

func closedAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := l.Addr().String()
	l.Close()
	return a
}

func TestAddresses(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := Addresses(context.Background(), []string{l.Addr().String(), closedAddr(t), "no-such-host.invalid:9092", "nocolon"})
	want := []string{StateOK, StateRefused, StateUnknownHost, StateInvalid}
	for i, w := range want {
		if got[i].State != w {
			t.Errorf("%s: state %q, want %q (%s)", got[i].Address, got[i].State, w, got[i].Cause)
		}
	}
}

func fake(t *testing.T, opts ...kfake.Opt) *kfake.Cluster {
	t.Helper()
	fc, err := kfake.NewCluster(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	return fc
}

func TestSecurityPlain(t *testing.T) {
	fc := fake(t, kfake.NumBrokers(3))
	res := Security(context.Background(), config.Cluster{ID: "f", Bootstrap: fc.ListenAddrs()}, "")
	if res.Connection == nil || res.Connection.State != ConnOK || len(res.Brokers) != 3 {
		t.Fatalf("%+v", res)
	}
	for _, b := range res.Brokers {
		if b.State != BrokerOK {
			t.Errorf("broker %d: %s %s", b.ID, b.State, b.Cause)
		}
	}
}

func TestSecurityUnreadableFileStopsBeforeConnection(t *testing.T) {
	fc := fake(t, kfake.NumBrokers(1))
	dir := t.TempDir()
	res := Security(context.Background(), config.Cluster{ID: "f", Bootstrap: fc.ListenAddrs(),
		TLS: config.TLS{Enabled: true, CAFile: filepath.Join(dir, "missing.pem")}}, dir)
	if len(res.Files) != 1 || res.Files[0].State != FileUnreadable || res.Connection != nil || res.Brokers != nil {
		t.Fatalf("%+v", res)
	}
}

func TestSecurityExpiredCertificate(t *testing.T) {
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "koncierge"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert := filepath.Join(dir, "c.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	res := Security(context.Background(), config.Cluster{ID: "f", Bootstrap: []string{closedAddr(t)}, TLS: config.TLS{Enabled: true, CertFile: cert}}, dir)
	if len(res.Files) != 1 || res.Files[0].State != FileExpired || res.Files[0].Expires == nil || res.Files[0].Subject == "" || res.Connection != nil {
		t.Fatalf("%+v", res)
	}
}

func TestSecurityConnectionFailure(t *testing.T) {
	res := Security(context.Background(), config.Cluster{ID: "f", Bootstrap: []string{closedAddr(t)}}, "")
	if res.Connection == nil || res.Connection.State != ConnFailed || res.Connection.Cause == "" || res.Brokers != nil {
		t.Fatalf("%+v", res)
	}
}

// kfake always announces brokers that listen: the metadata is answered by hand, with one more broker at a closed port.
func TestSecurityAnnouncedBrokerUnreachable(t *testing.T) {
	fc := fake(t, kfake.NumBrokers(2))
	dead := closedAddr(t)
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.MetadataResponse)
		cid := "fake"
		resp.ClusterID = &cid
		for i, a := range append(fc.ListenAddrs(), dead) {
			host, port, _ := net.SplitHostPort(a)
			p, _ := strconv.Atoi(port)
			b := kmsg.NewMetadataResponseBroker()
			b.NodeID, b.Host, b.Port = int32(i), host, int32(p)
			resp.Brokers = append(resp.Brokers, b)
		}
		return resp, nil, true
	})
	res := Security(context.Background(), config.Cluster{ID: "f", Bootstrap: fc.ListenAddrs()}, "")
	if res.Connection == nil || res.Connection.State != ConnOK || len(res.Brokers) != 3 {
		t.Fatalf("%+v", res)
	}
	for _, b := range res.Brokers {
		want := BrokerOK
		if b.Address == dead {
			want = BrokerFailed
		}
		if b.State != want {
			t.Errorf("broker %d %s: %s", b.ID, b.Address, b.State)
		}
	}
}

func TestSecurityFileOutsideSecretsDir(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	ca := filepath.Join(out, "ca.pem")
	if err := os.WriteFile(ca, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Cluster{ID: "f", Bootstrap: []string{closedAddr(t)}, TLS: config.TLS{Enabled: true, CAFile: ca}}
	for _, dir := range []string{in, ""} {
		res := Security(context.Background(), cfg, dir)
		if len(res.Files) != 1 || res.Files[0].State != FileOutside || res.Files[0].ExpectedDir != dir || res.Connection != nil {
			t.Fatalf("dir %q: %+v", dir, res)
		}
	}
	res := Security(context.Background(), cfg, out)
	if len(res.Files) == 0 || res.Files[0].State == FileOutside {
		t.Fatalf("inside: %+v", res)
	}
}
