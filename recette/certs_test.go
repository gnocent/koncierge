//go:build bench

package recette

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/diag"
	"koncierge/internal/kafkaclient"
)

// Criterion 7 and 8 of the v17 (the certificates), on a real Kafka: the bench banc-consoles/secure/compose.certs.yaml
// (one broker, six TLS listeners that demand a client certificate, a keystore each). The certificates are made
// here, in Go, with the end of validity of each case, in a temporary directory: the certificates of the shared
// bench (certs/, made by up.sh) are not touched. Each case has its listener and its Koncierge, and they run
// together (the waits are long and independent):
//
//	a  broker certificate of 20 days: cert_expiring warn, the broker named, the right end, before any cut;
//	   reloaded by kafka-configs --alter at 3 days: severe, with no restart of Koncierge if the handshakes
//	   of its connections show it (the cadence of the reading of the certificates, an hour, has no setting)
//	b  chain root > intermediate > leaf where the intermediate ends before the leaf: the intermediate is told
//	c1 client certificate of 3 days: severe, the object is the client certificate
//	c2 client certificate that ENDS while Koncierge runs, replaced on disk, then the connections are cut (a
//	   TCP relay in front of the listener): Koncierge goes on by itself, with no restart
//	d  broker certificate already expired when Koncierge starts: /issues answers 200 with reading=false,
//	   collection_failed and cert_expiring; koncierge check says failed, expired since, exit 1
//	e  messages read on a cluster that refuses the new connections (certificate ended, the connections made
//	   before it still alive): 502 cluster_unreachable, not 200 with an empty list
//	f  koncierge check on a healthy listener: the ends read are those of openssl x509 -enddate
//
// The image is KC_KAFKA_IMAGE (recette/pass-certs.sh plays 3.9.2 and 4.4.0).

const (
	certsContainer = "kafka-certs"
	certsCompose   = "../banc-consoles/secure/compose.certs.yaml"

	certsA     = "localhost:29561"
	certsB     = "localhost:29562"
	certsCReal = "127.0.0.1:29563" // the listener of c2
	certsC     = "localhost:29573" // the relay in front of it, which the broker announces
	certsD     = "localhost:29564"
	certsE     = "localhost:29565"
	certsF     = "localhost:29566"

	certsDay = 24 * time.Hour
)

// --- the certificates

type certsPKI struct {
	t       *testing.T
	root    *certsIssued
	counter int64
	mu      sync.Mutex
}

type certsIssued struct {
	cert *x509.Certificate
	der  []byte
	key  *rsa.PrivateKey
}

func newCertsPKI(t *testing.T) *certsPKI { return newCertsPKIAs(t, "kc-certs-root-ca") }

// newCertsPKIAs makes a root authority of that name (a second one, for a rotation, must not share it).
func newCertsPKIAs(t *testing.T, name string) *certsPKI {
	t.Helper()
	p := &certsPKI{t: t}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(3650 * certsDay),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	p.root = &certsIssued{cert, der, key}
	return p
}

// issue makes a certificate signed by parent (the root when nil): kind is "server" (localhost, 127.0.0.1),
// "client" or "ca" (an intermediate authority).
func (p *certsPKI) issue(cn, kind string, notBefore, notAfter time.Time, parent *certsIssued) *certsIssued {
	p.t.Helper()
	if parent == nil {
		parent = p.root
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		p.t.Fatal(err)
	}
	p.mu.Lock()
	p.counter++
	serial := p.counter + 100
	p.mu.Unlock()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: cn}, NotBefore: notBefore, NotAfter: notAfter}
	switch kind {
	case "server":
		tmpl.DNSNames = []string{"localhost"}
		tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
		tmpl.KeyUsage = x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	case "client":
		tmpl.KeyUsage = x509.KeyUsageDigitalSignature
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	case "ca":
		tmpl.IsCA, tmpl.BasicConstraintsValid = true, true
		tmpl.KeyUsage = x509.KeyUsageCertSign | x509.KeyUsageCRLSign
	default:
		p.t.Fatalf("kind %s", kind)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent.cert, &key.PublicKey, parent.key)
	if err != nil {
		p.t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		p.t.Fatal(err)
	}
	return &certsIssued{cert, der, key}
}

func certsWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func certsPEM(typ string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der})
}

func (c *certsIssued) keyPEM(t *testing.T) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(c.key)
	if err != nil {
		t.Fatal(err)
	}
	return certsPEM("PRIVATE KEY", der)
}

// writeKeystore writes the PEM keystore of Kafka: the key, the leaf, then the intermediates.
func (p *certsPKI) writeKeystore(path string, leaf *certsIssued, chain ...*certsIssued) {
	p.t.Helper()
	out := append(leaf.keyPEM(p.t), certsPEM("CERTIFICATE", leaf.der)...)
	for _, c := range chain {
		out = append(out, certsPEM("CERTIFICATE", c.der)...)
	}
	certsWrite(p.t, path, out)
}

// certsClientFiles are the files of the client certificate that a Koncierge presents.
type certsClientFiles struct{ crt, key string }

// writeClient writes a client certificate and its key in dir (by a file beside it that is then renamed, so
// that a reader never sees half a file).
func (p *certsPKI) writeClient(dir string, c *certsIssued) certsClientFiles {
	p.t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		p.t.Fatal(err)
	}
	f := certsClientFiles{filepath.Join(dir, "koncierge.crt"), filepath.Join(dir, "koncierge.key")}
	p.replaceClient(f, c)
	return f
}

// replaceClient puts a certificate where one was: the key and then the certificate, each by a rename.
func (p *certsPKI) replaceClient(f certsClientFiles, c *certsIssued) {
	p.t.Helper()
	for _, w := range []struct {
		path string
		data []byte
	}{{f.key, c.keyPEM(p.t)}, {f.crt, certsPEM("CERTIFICATE", c.der)}} {
		certsWrite(p.t, w.path+".new", w.data)
		if err := os.Rename(w.path+".new", w.path); err != nil {
			p.t.Fatal(err)
		}
	}
}

// --- the bench

// certsBench is the broker with its six listeners and the directory of its keystores.
type certsBench struct {
	t       *testing.T
	pki     *certsPKI
	secrets string // the directory that the container mounts: ca.pem and the keystores
	work    string // the files of the Koncierge of each case
	ca      string
}

// certsEnv is the environment of the commands of docker compose.
func certsEnv(secrets string) []string {
	return append(os.Environ(), "KC_CERTS_DIR="+secrets)
}

func certsUp(t *testing.T, secrets string) {
	t.Helper()
	down := func() {
		cmd := exec.Command("docker", "compose", "-f", certsCompose, "down", "-v")
		cmd.Env = certsEnv(secrets)
		cmd.Run()
	}
	down()
	t.Cleanup(down)
	up := exec.Command("docker", "compose", "-f", certsCompose, "up", "-d", "--wait")
	up.Env = certsEnv(secrets)
	if out, err := up.CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
}

// tool runs a Kafka tool of the container through the plaintext listener; it gives the error to the caller.
func (b *certsBench) tool(stdin, name string, args ...string) (string, error) {
	cmd := exec.Command("docker", append([]string{"exec", "-i", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", certsContainer, "/opt/kafka/bin/" + name, "--bootstrap-server", "localhost:9095"}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (b *certsBench) mustTool(stdin, name string, args ...string) string {
	b.t.Helper()
	out, err := b.tool(stdin, name, args...)
	if err != nil {
		b.t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

// reload has Kafka read again the keystore of a listener (the same path, its file changed): no restart.
func (b *certsBench) reload(listener string) {
	b.t.Helper()
	b.mustTool("", "kafka-configs.sh", "--alter", "--entity-type", "brokers", "--entity-name", "1",
		"--add-config", "listener.name."+listener+".ssl.keystore.location=/secrets/"+listener+".pem")
}

// presented dials a listener with the client certificate of the bench and gives the end of the leaf that it presents.
func (b *certsBench) presented(addr string, client *certsIssued) (time.Time, error) {
	cfg := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{client.der}, PrivateKey: client.key}}}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, cfg)
	if err != nil {
		return time.Time{}, err
	}
	defer conn.Close()
	return conn.ConnectionState().PeerCertificates[0].NotAfter, nil
}

// refuses says whether a listener refuses a new connection: a handshake that verifies the chain and
// presents a good client certificate.
func (b *certsBench) refuses(addr string, client *certsIssued) error {
	pool := x509.NewCertPool()
	pool.AddCert(b.pki.root.cert)
	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{client.der}, PrivateKey: client.key}}}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, cfg)
	if err != nil {
		return err
	}
	conn.Close()
	return nil
}

// ping makes one Kafka request with a client certificate through a listener; the error says whether the broker took it.
func (b *certsBench) ping(addr string, client *certsIssued) error {
	pool := x509.NewCertPool()
	pool.AddCert(b.pki.root.cert)
	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{client.der}, PrivateKey: client.key}}}
	cl, err := kgo.NewClient(kgo.SeedBrokers(addr), kgo.DialTLSConfig(cfg), kgo.ClientID("recette-certs-ping"))
	if err != nil {
		return err
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return cl.Ping(ctx)
}

// --- a TCP relay, which a test cuts to end the connections as a restart of the broker would

type certsRelay struct {
	ln       net.Listener
	target   string
	mu       sync.Mutex
	conns    map[net.Conn]bool
	accepted int
}

func newCertsRelay(t *testing.T, listen, target string) *certsRelay {
	t.Helper()
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		t.Fatal(err)
	}
	r := &certsRelay{ln: ln, target: target, conns: map[net.Conn]bool{}}
	t.Cleanup(func() { ln.Close(); r.cut() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := net.DialTimeout("tcp", target, 5*time.Second)
			if err != nil {
				c.Close()
				continue
			}
			r.mu.Lock()
			r.accepted++
			r.conns[c], r.conns[up] = true, true
			r.mu.Unlock()
			go func() { io.Copy(up, c); up.Close(); c.Close() }()
			go func() { io.Copy(c, up); up.Close(); c.Close() }()
		}
	}()
	return r
}

// cut closes every connection that goes through the relay; it goes on accepting new ones.
func (r *certsRelay) cut() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for c := range r.conns {
		c.Close()
	}
	r.conns = map[net.Conn]bool{}
}

func (r *certsRelay) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.accepted
}

// --- Koncierge

// cluster is the YAML of a cluster that signs in with a client certificate. fast gives it the short
// cycles of the other tests; without it the cycles are the ordinary ones (30 s for the topology).
func (b *certsBench) cluster(id, addr string, files certsClientFiles, fast bool) string {
	collect := ""
	if fast {
		collect = "    collect: {topology_interval: 5s, offsets_interval: 5s, config_interval: 5s}\n"
	}
	return fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    tls: {enabled: true, ca_file: %s, cert_file: %s, key_file: %s}
    principal: "User:CN=koncierge"
%s`, id, id, addr, b.ca, files.crt, files.key, collect)
}

// certsIssues is the answer of /issues: reading is false while the cluster has not been read.
type certsIssues struct {
	Reading *bool        `json:"reading"`
	Items   []diag.Issue `json:"items"`
}

func (a certsIssues) kind(kind string) *diag.Issue {
	for i := range a.Items {
		if a.Items[i].Kind == kind {
			return &a.Items[i]
		}
	}
	return nil
}

func (a certsIssues) kinds() string {
	var k []string
	for _, i := range a.Items {
		k = append(k, i.Kind+"/"+i.Severity)
	}
	return strings.Join(k, ",")
}

// collectionBroken says that the collection has a problem of its own (failed or partial).
func (a certsIssues) collectionBroken() bool {
	return a.kind(diag.KindCollectionFailed) != nil || a.kind(diag.KindCollectionPartial) != nil
}

func certsGetIssues(c *client, id string) (int, certsIssues) {
	var a certsIssues
	status := c.get("/api/v1/clusters/"+id+"/issues", &a)
	return status, a
}

// certItem is the object of cert_expiring that is about a name (an address or a file), nil if none.
func certItem(a certsIssues, name string) *diag.Item {
	iss := a.kind(diag.KindCertExpiring)
	if iss == nil {
		return nil
	}
	for i := range iss.Items {
		if iss.Items[i].Name == name {
			return &iss.Items[i]
		}
	}
	return nil
}

// certsFirstReading waits until the cluster has been read.
func certsFirstReading(t *testing.T, c *client, id string) {
	t.Helper()
	var sum summary
	waitFor(t, "the first reading of "+id, 90*time.Second, func() bool {
		return c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200 && sum.Counts.Topics > 0
	})
}

// certsCheck runs koncierge check on a cluster and gives its output and exit code.
func certsCheck(t *testing.T, cluster string) (string, int) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "check.yaml")
	certsWrite(t, cfg, []byte("clusters:\n"+cluster))
	cmd := exec.Command(binary, "check", "-config", cfg)
	out, _ := cmd.CombinedOutput()
	return string(out), cmd.ProcessState.ExitCode()
}

// opensslEnd is the end of a certificate file as openssl x509 -enddate says it.
func opensslEnd(t *testing.T, file string) time.Time {
	t.Helper()
	out, err := exec.Command("openssl", "x509", "-enddate", "-noout", "-in", file).CombinedOutput()
	if err != nil {
		t.Fatalf("openssl %s: %v\n%s", file, err, out)
	}
	end, err := time.Parse("Jan _2 15:04:05 2006 MST", strings.TrimPrefix(strings.TrimSpace(string(out)), "notAfter="))
	if err != nil {
		t.Fatalf("openssl %s: %v: %s", file, err, out)
	}
	return end
}

func TestCertsOnARealKafka(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	t.Logf("fact: image %s", image)
	root := t.TempDir()
	b := &certsBench{t: t, pki: newCertsPKI(t), secrets: filepath.Join(root, "secrets"), work: filepath.Join(root, "kc")}
	for _, d := range []string{b.secrets, b.work} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	pki := b.pki
	now := time.Now().Truncate(time.Second)
	from := now.Add(-time.Hour)
	b.ca = filepath.Join(b.secrets, "ca.pem")
	certsWrite(t, b.ca, certsPEM("CERTIFICATE", pki.root.der))

	// The client certificates of Koncierge: a good one, and the one of c1 that ends in 3 days. All are CN=koncierge,
	// the super user of the bench.
	okClient := pki.issue("koncierge", "client", from, now.Add(90*certsDay), nil)
	okFiles := pki.writeClient(filepath.Join(b.work, "ok"), okClient)
	client3d := pki.issue("koncierge", "client", from, now.Add(3*certsDay), nil)
	files3d := pki.writeClient(filepath.Join(b.work, "c1"), client3d)

	// The keystores of the listeners.
	srv := func(name string, notBefore, notAfter time.Time) *certsIssued {
		c := pki.issue("localhost", "server", notBefore, notAfter, nil)
		pki.writeKeystore(filepath.Join(b.secrets, name+".pem"), c)
		return c
	}
	leafA := srv("tlsa", from, now.Add(20*certsDay))
	// B: root > intermediate (10 days) > leaf (60 days): the intermediate ends first.
	inter := pki.issue("kc-certs-intermediate-ca", "ca", from, now.Add(10*certsDay), nil)
	leafB := pki.issue("localhost", "server", from, now.Add(60*certsDay), inter)
	pki.writeKeystore(filepath.Join(b.secrets, "tlsb.pem"), leafB, inter)
	srv("tlsc", from, now.Add(90*certsDay))
	leafD := srv("tlsd", now.Add(-72*time.Hour), now.Add(-36*time.Hour)) // ended a day and a half ago
	srv("tlse", from, now.Add(certsDay))
	leafF := srv("tlsf", from, now.Add(90*certsDay))
	certsWrite(t, filepath.Join(b.secrets, "tlsf.crt"), certsPEM("CERTIFICATE", leafF.der))

	started := time.Now()
	certsUp(t, b.secrets)
	// The broker answers its own tools when its controller does.
	topic := "certs-t"
	waitFor(t, "the broker to take a topic", 90*time.Second, func() bool {
		_, err := b.tool("", "kafka-topics.sh", "--create", "--if-not-exists", "--topic", topic, "--partitions", "1", "--replication-factor", "1")
		return err == nil
	})
	var lines strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&lines, "message-%d\n", i)
	}
	b.mustTool(lines.String(), "kafka-console-producer.sh", "--topic", topic)
	t.Logf("fact: the bench is up with its topic after %s", time.Since(started).Round(time.Second))

	// ---- a: 20 days, then 3 days, with no cut
	t.Run("a_warn_then_severe", func(t *testing.T) {
		t.Parallel()
		s := start(t, "auth:\n  mode: none\n", b.cluster("a", certsA, okFiles, false))
		c := s.client()
		began := time.Now()
		certsFirstReading(t, c, "a")
		var a certsIssues
		waitFor(t, "cert_expiring on broker "+certsA, 60*time.Second, func() bool {
			_, a = certsGetIssues(c, "a")
			return certItem(a, certsA) != nil
		})
		t.Logf("fact: a: the warning is served %s after the start (first reading included)", time.Since(began).Round(time.Second))
		iss, it := a.kind(diag.KindCertExpiring), certItem(a, certsA)
		if iss.Severity != diag.Warn || it.Severe || it.Expired {
			t.Errorf("a at 20 days: severity %s, severe %v, expired %v, want a warning", iss.Severity, it.Severe, it.Expired)
		}
		if it.Source != "broker" || it.NotAfter != leafA.cert.NotAfter.UnixMilli() {
			t.Errorf("a at 20 days: object %+v, want a broker that ends %d (%s)", *it, leafA.cert.NotAfter.UnixMilli(), leafA.cert.NotAfter)
		}
		if a.collectionBroken() {
			t.Errorf("a: the collection has a problem before any cut: %s", a.kinds())
		}

		// The new certificate: the same subject and names, 3 days.
		srvNew := pki.issue("localhost", "server", from, now.Add(3*certsDay), nil)
		pki.writeKeystore(filepath.Join(b.secrets, "tlsa.pem"), srvNew)
		reloaded := time.Now()
		b.reload("tlsa")
		waitFor(t, "the broker to present the new certificate", 30*time.Second, func() bool {
			end, err := b.presented(certsA, okClient)
			return err == nil && end.Equal(srvNew.cert.NotAfter)
		})
		t.Logf("fact: a: Kafka reloaded the keystore %s after kafka-configs started", time.Since(reloaded).Round(100*time.Millisecond))

		// Severe at the next reading: the handshakes of the ordinary connections show the new end, so no
		// restart is needed if one comes (the topology request redials every 30 s).
		deadline := time.Now().Add(120 * time.Second)
		severe := func() bool {
			_, a = certsGetIssues(c, "a")
			if a.collectionBroken() {
				t.Errorf("a: the collection has a problem before any cut: %s", a.kinds())
			}
			it := certItem(a, certsA)
			return it != nil && it.Severe && it.NotAfter == srvNew.cert.NotAfter.UnixMilli()
		}
		for !severe() && time.Now().Before(deadline) {
			time.Sleep(time.Second)
		}
		restarted := false
		if !severe() {
			// The reading of the certificates is hourly and has no setting: a restart makes one.
			restarted = true
			t.Logf("fact: a: not severe 120 s after the reload, with no restart; Koncierge is restarted to make a reading")
			s = s.restart()
			c = s.client()
			waitFor(t, "severe after the restart", 60*time.Second, severe)
		}
		t.Logf("fact: a: severe %s after the reload (restart needed: %v)", time.Since(reloaded).Round(time.Second), restarted)
		iss, it = a.kind(diag.KindCertExpiring), certItem(a, certsA)
		if iss.Severity != diag.Severe || it.Expired || it.Source != "broker" {
			t.Errorf("a at 3 days: severity %s, object %+v", iss.Severity, *it)
		}
	})

	// ---- b: the intermediate ends before the leaf
	t.Run("b_intermediate_before_leaf", func(t *testing.T) {
		t.Parallel()
		s := start(t, "auth:\n  mode: none\n", b.cluster("b", certsB, okFiles, true))
		c := s.client()
		certsFirstReading(t, c, "b")
		var a certsIssues
		waitFor(t, "cert_expiring on broker "+certsB, 60*time.Second, func() bool {
			_, a = certsGetIssues(c, "b")
			return certItem(a, certsB) != nil
		})
		iss, it := a.kind(diag.KindCertExpiring), certItem(a, certsB)
		if it.Role != kafkaclient.RoleIntermediate || !strings.Contains(it.Subject, "kc-certs-intermediate-ca") {
			t.Errorf("b: the object says %q %q, want the intermediate (kc-certs-intermediate-ca)", it.Role, it.Subject)
		}
		if it.NotAfter != inter.cert.NotAfter.UnixMilli() || iss.Severity != diag.Warn {
			t.Errorf("b: end %d (want the intermediate's %d), severity %s (want warn at 10 days)", it.NotAfter, inter.cert.NotAfter.UnixMilli(), iss.Severity)
		}
		if leafB.cert.NotAfter.UnixMilli() == it.NotAfter {
			t.Errorf("b: the end given is the leaf's")
		}
		t.Logf("fact: b: the object is %s %s, ends %s (the leaf ends %s)", it.Role, it.Subject, time.UnixMilli(it.NotAfter).UTC().Format(time.RFC3339), leafB.cert.NotAfter.UTC().Format(time.RFC3339))
	})

	// ---- c1: the client certificate ends in 3 days
	t.Run("c1_client_certificate_3_days", func(t *testing.T) {
		t.Parallel()
		s := start(t, "auth:\n  mode: none\n", b.cluster("c1", certsF, files3d, true))
		c := s.client()
		certsFirstReading(t, c, "c1")
		var a certsIssues
		waitFor(t, "cert_expiring on the client certificate", 60*time.Second, func() bool {
			_, a = certsGetIssues(c, "c1")
			return certItem(a, files3d.crt) != nil
		})
		iss, it := a.kind(diag.KindCertExpiring), certItem(a, files3d.crt)
		if iss.Severity != diag.Severe || !it.Severe || it.Expired || it.Source != "client" || it.For != "cluster" {
			t.Errorf("c1: severity %s, object %+v, want a severe client certificate", iss.Severity, *it)
		}
		if it.NotAfter != client3d.cert.NotAfter.UnixMilli() {
			t.Errorf("c1: end %d, want %d", it.NotAfter, client3d.cert.NotAfter.UnixMilli())
		}
		if len(iss.Items) != 1 {
			t.Errorf("c1: %d objects, want only the client certificate (the broker's is far): %+v", len(iss.Items), iss.Items)
		}
	})

	// ---- c2: the client certificate ends during the run, is replaced on disk, the connections are cut
	t.Run("c2_client_certificate_ends_then_renewed", func(t *testing.T) {
		t.Parallel()
		relay := newCertsRelay(t, "127.0.0.1:29573", certsCReal)
		short := pki.issue("koncierge", "client", from, time.Now().Add(100*time.Second).Truncate(time.Second), nil)
		files := pki.writeClient(filepath.Join(b.work, "c2"), short)
		s := start(t, "auth:\n  mode: none\n", b.cluster("c2", certsC, files, true))
		c := s.client()
		certsFirstReading(t, c, "c2")
		if _, a := certsGetIssues(c, "c2"); a.collectionBroken() {
			t.Fatalf("c2: the collection has a problem before the end: %s", a.kinds())
		}
		// The end.
		if wait := time.Until(short.cert.NotAfter) + 3*time.Second; wait > 0 {
			time.Sleep(wait)
		}
		var a certsIssues
		waitFor(t, "the client certificate expired in the problems", 20*time.Second, func() bool {
			_, a = certsGetIssues(c, "c2")
			it := certItem(a, files.crt)
			return it != nil && it.Expired
		})
		// The broker refuses the new connections of that certificate (without which the proof would be empty).
		endedAt := relay.count()
		if err := b.ping(certsCReal, short); err == nil {
			t.Errorf("c2: the broker took a request from the client certificate that has ended")
		} else {
			t.Logf("fact: c2: a direct client with the ended certificate: %v", err)
		}
		// The connections that Koncierge holds go on (nothing is dialed in steady state: the failure shows only
		// at the next connection, which the cut below forces).
		time.Sleep(15 * time.Second)
		_, a = certsGetIssues(c, "c2")
		t.Logf("fact: c2: 15 s after the end, %d new connections through the relay, problems %s", relay.count()-endedAt, a.kinds())

		// The renewal, on disk only; then the connections that were open end.
		renewed := pki.issue("koncierge", "client", from, now.Add(90*certsDay), nil)
		pki.replaceClient(files, renewed)
		before := relay.count()
		cut := time.Now()
		relay.cut()
		t.Run("collection_recovers", func(t *testing.T) {
			var sum summary
			waitFor(t, "the collection to be healthy again, with no restart", 120*time.Second, func() bool {
				_, a = certsGetIssues(c, "c2")
				return !a.collectionBroken() && c.get("/api/v1/clusters/c2/summary", &sum) == 200 && sum.At > cut.UnixMilli() && len(sum.Errors) == 0
			})
			t.Logf("fact: c2: healthy %s after the cut (the relay took %d new connections), with Koncierge as it was started", time.Since(cut).Round(time.Second), relay.count()-before)
			if relay.count() == before {
				t.Errorf("c2: no new connection after the cut: the proof is empty")
			}
			// It is reading anew: a message produced now is read by the API.
			b.mustTool("after-the-renewal\n", "kafka-console-producer.sh", "--topic", topic)
			var out struct {
				Items []struct {
					Value struct {
						Text string `json:"text"`
					} `json:"value"`
				} `json:"items"`
			}
			waitFor(t, "the message produced after the renewal", 60*time.Second, func() bool {
				return c.get("/api/v1/clusters/c2/topics/"+topic+"/messages?partition=0&limit=100", &out) == 200 && len(out.Items) > 0 &&
					strings.Contains(out.Items[len(out.Items)-1].Value.Text, "after-the-renewal")
			})
		})
		// The problem about the certificate goes with the renewal.
		t.Run("cert_expiring_retired", func(t *testing.T) {
			retired := time.Now()
			for time.Now().Before(retired.Add(60*time.Second)) && certItem(a, files.crt) != nil {
				time.Sleep(2 * time.Second)
				_, a = certsGetIssues(c, "c2")
			}
			it := certItem(a, files.crt)
			if it == nil {
				t.Logf("fact: c2: cert_expiring about the client certificate gone %s after the healthy collection", time.Since(retired).Round(time.Second))
				return
			}
			t.Errorf("c2: 60 s after the renewal, with the connections remade by the new certificate and the collection healthy, cert_expiring still tells the client certificate as expired: {source %s, name %s, not_after %s, expired %v} (problems: %s)",
				it.Source, it.Name, time.UnixMilli(it.NotAfter).UTC().Format(time.RFC3339), it.Expired, a.kinds())
			// The cause that the product shows: the file is read at the start and then every hour; a restart reads it.
			s = s.restart()
			c = s.client()
			began := time.Now()
			waitFor(t, "cert_expiring to go after a restart", 60*time.Second, func() bool {
				status, a := certsGetIssues(c, "c2")
				return status == 200 && certItem(a, files.crt) == nil
			})
			t.Logf("fact: c2: after a restart of Koncierge the client certificate is read again and the problem goes (%s)", time.Since(began).Round(time.Second))
		})
	})

	// ---- d: the certificate of the broker has ended before Koncierge starts
	t.Run("d_expired_before_the_start", func(t *testing.T) {
		t.Parallel()
		cluster := b.cluster("d", certsD, okFiles, true)
		s := start(t, "auth:\n  mode: none\n", cluster)
		c := s.client()
		var a certsIssues
		var status int
		waitFor(t, "collection_failed and cert_expiring in /issues", 60*time.Second, func() bool {
			status, a = certsGetIssues(c, "d")
			return status == 200 && a.kind(diag.KindCollectionFailed) != nil && a.kind(diag.KindCertExpiring) != nil
		})
		if a.Reading == nil || *a.Reading {
			t.Errorf("d: reading %v, want false", a.Reading)
		}
		it := certItem(a, certsD)
		iss := a.kind(diag.KindCertExpiring)
		if it == nil || !it.Expired || !it.Severe || iss.Severity != diag.Severe || it.NotAfter != leafD.cert.NotAfter.UnixMilli() {
			t.Errorf("d: cert_expiring %+v (the broker's certificate ended %d)", iss, leafD.cert.NotAfter.UnixMilli())
		}
		t.Logf("fact: d: /issues 200, reading false, problems %s", a.kinds())
		if st := c.get("/api/v1/clusters/d/summary", nil); st != 503 {
			t.Errorf("d: the summary answers %d, want 503 no_reading", st)
		}

		out, code := certsCheck(t, cluster)
		t.Logf("koncierge check on d (exit %d):\n%s", code, out)
		line := regexp.MustCompile(`(?m)^  failed  certificate +broker ` + regexp.QuoteMeta(certsD) + `: CN=localhost, expired since \d{4}-\d{2}-\d{2} \(\d+ [hd] ago\)`)
		if !line.MatchString(out) {
			t.Errorf("d: no failed certificate line for the broker that says expired since")
		}
		if code != 1 {
			t.Errorf("d: check exits %d, want 1", code)
		}
	})

	// ---- e: a message read where the new connections are refused
	t.Run("e_messages_with_refused_connections", func(t *testing.T) {
		t.Parallel()
		s := start(t, "auth:\n  mode: none\n", b.cluster("e", certsE, okFiles, true))
		c := s.client()
		certsFirstReading(t, c, "e")
		path := "/api/v1/clusters/e/topics/" + topic + "/messages?partition=0&limit=50"
		var out struct {
			Items []struct{} `json:"items"`
		}
		if st := c.get(path, &out); st != 200 || len(out.Items) < 20 {
			t.Fatalf("e: before the end, the read gives %d with %d messages, want 200 with at least 20", st, len(out.Items))
		}
		// The broker's certificate ends in a minute (the connections of Koncierge are open).
		ending := pki.issue("localhost", "server", from, time.Now().Add(60*time.Second).Truncate(time.Second), nil)
		pki.writeKeystore(filepath.Join(b.secrets, "tlse.pem"), ending)
		b.reload("tlse")
		if wait := time.Until(ending.cert.NotAfter) + 3*time.Second; wait > 0 {
			time.Sleep(wait)
		}
		if err := b.refuses(certsE, okClient); err == nil || !strings.Contains(err.Error(), "expired") {
			t.Fatalf("e: the listener does not refuse because of the end of the certificate: %v", err)
		}
		begin := time.Now()
		status, raw := c.do("GET", path, nil)
		t.Logf("fact: e: the read answers %d in %s: %s", status, time.Since(begin).Round(100*time.Millisecond), strings.TrimSpace(string(raw)))
		if status != 502 || !strings.Contains(string(raw), "cluster_unreachable") {
			t.Errorf("e: the read answers %d %s, want 502 cluster_unreachable (the log has 20 messages)", status, raw)
		}
	})

	// ---- f: koncierge check on a healthy listener, against openssl
	t.Run("f_check_healthy", func(t *testing.T) {
		t.Parallel()
		out, code := certsCheck(t, b.cluster("f", certsF, okFiles, true))
		t.Logf("koncierge check on f (exit %d):\n%s", code, out)
		if code != 0 {
			t.Errorf("f: check exits %d, want 0", code)
		}
		type want struct {
			label string
			file  string
		}
		wants := []want{{"client file " + okFiles.crt, okFiles.crt}, {"authority file " + b.ca, b.ca}, {"broker " + certsF, filepath.Join(b.secrets, "tlsf.crt")}}
		for _, w := range wants {
			end := opensslEnd(t, w.file)
			re := regexp.MustCompile(`(?m)^  ok      certificate +` + regexp.QuoteMeta(w.label) + `: .*expires (\d{4}-\d{2}-\d{2}) \((\d+) d\)$`)
			m := re.FindStringSubmatch(out)
			if m == nil {
				t.Errorf("f: no ok line for %q", w.label)
				continue
			}
			days := int(time.Until(end) / certsDay)
			if m[1] != end.UTC().Format("2006-01-02") || m[2] != strconv.Itoa(days) {
				t.Errorf("f: %s: check says %s (%s d), openssl says %s (%d d)", w.label, m[1], m[2], end.UTC().Format("2006-01-02"), days)
			} else {
				t.Logf("fact: f: %s: %s (%d d), as openssl x509 -enddate (%s)", w.label, m[1], days, end.UTC().Format(time.RFC3339))
			}
		}
	})
}
