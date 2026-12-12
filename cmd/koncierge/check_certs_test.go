package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
)

// certNow is the clock of these tests: a whole second, so that "10 days" is exactly ten days.
var certNow = time.Now().Truncate(time.Second)

func fixClock(t *testing.T) {
	t.Helper()
	old := checkNow
	checkNow = func() time.Time { return certNow }
	t.Cleanup(func() { checkNow = old })
}

func inDays(n int) time.Time { return certNow.Add(time.Duration(n) * 24 * time.Hour) }

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

type testCert struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func mkCert(t *testing.T, cn string, end time.Time, parent *testCert) testCert {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<40))
	tpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn}, NotBefore: certNow.Add(-400 * 24 * time.Hour), NotAfter: end,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	signer, signerKey := tpl, key
	if parent == nil || strings.HasSuffix(cn, "CA") {
		tpl.IsCA, tpl.KeyUsage = true, x509.KeyUsageCertSign|x509.KeyUsageDigitalSignature
	}
	if parent != nil {
		signer, signerKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, signer, &key.PublicKey, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return testCert{c, key}
}

// chainOf is a root, an intermediate and a leaf (names "Root CA", "Inter CA", cn) that end when told.
type chainOf struct{ root, inter, leaf testCert }

func mkChain(t *testing.T, cn string, rootEnd, interEnd, leafEnd time.Time) chainOf {
	t.Helper()
	root := mkCert(t, "Root CA", rootEnd, nil)
	inter := mkCert(t, "Inter CA", interEnd, &root)
	return chainOf{root, inter, mkCert(t, cn, leafEnd, &inter)}
}

func pemFile(t *testing.T, name string, certs ...*x509.Certificate) string {
	t.Helper()
	var b []byte
	for _, c := range certs {
		b = append(b, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	f := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// clientFiles writes the leaf of a chain as a client certificate (with its intermediate) and its key.
func (c chainOf) clientFiles(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	k, _ := x509.MarshalPKCS8PrivateKey(c.leaf.key)
	keyFile = filepath.Join(t.TempDir(), "client.key")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k}), 0o600); err != nil {
		t.Fatal(err)
	}
	return pemFile(t, "client.crt", c.leaf.cert, c.inter.cert), keyFile
}

func (c chainOf) serving() tls.Certificate {
	return tls.Certificate{Certificate: [][]byte{c.leaf.cert.Raw, c.inter.cert.Raw}, PrivateKey: c.leaf.key}
}

// tlsListener serves the certificate and does nothing else.
func tlsListener(t *testing.T, cert tls.Certificate) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	return ln.Addr().String()
}

func certLines(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, " certificate ") {
			lines = append(lines, l)
		}
	}
	return lines
}

// The lines of a cluster in TLS: its client certificate and its authorities (files), its brokers (a
// handshake each), in the form of the other lines. The state is ok beyond the threshold, warn under it,
// failed once the certificate has ended; the nearest certificate of the chain is named when it is not the leaf.
func TestCheckCertificateLines(t *testing.T) {
	fixClock(t)
	far := mkChain(t, "client", inDays(3650), inDays(2000), inDays(106))
	certFile, keyFile := far.clientFiles(t)

	near := mkChain(t, "broker1", inDays(3650), inDays(20), inDays(90)) // the intermediate ends first
	gone := mkChain(t, "broker2", inDays(3650), inDays(3000), inDays(-5))
	fine := mkChain(t, "broker3", inDays(3650), inDays(3000), inDays(200))
	// the three servers are signed by their own chain: one authority file per chain, all trusted
	pool := pemFile(t, "pool.pem", near.root.cert, gone.root.cert, fine.root.cert)
	a1, a2, a3 := tlsListener(t, near.serving()), tlsListener(t, gone.serving()), tlsListener(t, fine.serving())

	c := config.Cluster{ID: "c", TLS: config.TLS{Enabled: true, CAFile: pool, CertFile: certFile, KeyFile: keyFile, SkipHostnameVerify: true}}
	var out bytes.Buffer
	if ok := checkCertificates(context.Background(), c, []string{a1, a2, a3}, config.Certificates{}, &out); ok {
		t.Fatal("an expired certificate makes the check fail")
	}
	want := []string{
		fmt.Sprintf("  ok      certificate            client file %s: CN=client, expires %s (106 d)", certFile, day(inDays(106))),
		fmt.Sprintf("  ok      certificate            authority file %s: root CN=Root CA, expires %s (3650 d)", pool, day(inDays(3650))),
		fmt.Sprintf("  warn    certificate            broker %s: intermediate CN=Inter CA, expires %s (20 d)", a1, day(inDays(20))),
		fmt.Sprintf("  failed  certificate            broker %s: CN=broker2, expired since %s (5 d ago)", a2, day(inDays(-5))),
		fmt.Sprintf("  ok      certificate            broker %s: CN=broker3, expires %s (200 d)", a3, day(inDays(200))),
	}
	got := certLines(out.String())
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// the threshold is the one of alerts.certificates.warn
	out.Reset()
	w := config.Span(15 * 24 * time.Hour)
	s := config.Span(5 * 24 * time.Hour)
	checkCertificates(context.Background(), c, []string{a1}, config.Certificates{Warn: &w, Severe: &s}, &out)
	if got := out.String(); !strings.Contains(got, "  ok      certificate            broker "+a1) {
		t.Fatalf("20 days is not under a threshold of 15:\n%s", got)
	}
}

// A cluster without TLS has no line, and a server that shows nothing is a failed line.
func TestCheckCertificatesWithoutTLSAndWithASilentBroker(t *testing.T) {
	fixClock(t)
	var out bytes.Buffer
	if !checkCertificates(context.Background(), config.Cluster{ID: "plain", Bootstrap: []string{"127.0.0.1:1"}}, []string{"127.0.0.1:1"}, config.Certificates{}, &out) || out.Len() != 0 {
		t.Fatalf("a cluster without TLS: %q", out.String())
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close() // nobody there
	ch := mkChain(t, "x", inDays(3650), inDays(3000), inDays(200))
	c := config.Cluster{ID: "c", TLS: config.TLS{Enabled: true, CAFile: pemFile(t, "ca.pem", ch.root.cert)}}
	if checkCertificates(context.Background(), c, []string{addr}, config.Certificates{}, &out) {
		t.Fatal("a broker that does not answer is a failure")
	}
	if got := out.String(); !strings.Contains(got, "  failed  certificate            broker "+addr+": no certificate read: ") {
		t.Fatalf("%s", got)
	}
}

// The controllers, the registry and Connect in https: one line each, with the files of their own settings.
func TestCheckCertificatesOfTheControllersAndTheEcosystem(t *testing.T) {
	fixClock(t)
	ch := mkChain(t, "svc", inDays(3650), inDays(3000), inDays(12))
	addr := tlsListener(t, ch.serving())
	ca := pemFile(t, "ca.pem", ch.root.cert)
	c := config.Cluster{ID: "c",
		Controller:     &config.Controller{Addresses: []string{addr}, TLS: config.TLS{Enabled: true, CAFile: ca, SkipHostnameVerify: true}},
		SchemaRegistry: &config.SchemaRegistry{URLs: []string{"https://" + addr, "http://plain:8081"}, TLS: config.ClientTLS{CAFile: ca, SkipHostnameVerify: true}},
		Connect:        []config.Connect{{Name: "main", URLs: []string{"https://" + addr}, TLS: config.ClientTLS{CAFile: ca, SkipHostnameVerify: true}}},
	}
	var out bytes.Buffer
	checkCertificates(context.Background(), c, nil, config.Certificates{}, &out)
	got := out.String()
	for _, want := range []string{
		fmt.Sprintf("authority file %s (controller): root CN=Root CA", ca),
		fmt.Sprintf("authority file %s (registry): root CN=Root CA", ca),
		fmt.Sprintf("authority file %s (connect:main): root CN=Root CA", ca),
		fmt.Sprintf("  warn    certificate            controller %s: CN=svc, expires %s (12 d)", addr, day(inDays(12))),
		fmt.Sprintf("  warn    certificate            schema registry %s: CN=svc, expires %s (12 d)", addr, day(inDays(12))),
		fmt.Sprintf("  warn    certificate            connect main %s: CN=svc, expires %s (12 d)", addr, day(inDays(12))),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if n := len(certLines(got)); n != 6 {
		t.Errorf("%d lines (the http address has none):\n%s", n, got)
	}
}

// The certificate that Koncierge serves is told once, out of any cluster, and only when it serves HTTPS.
func TestCheckServerCertificate(t *testing.T) {
	fixClock(t)
	var out bytes.Buffer
	if !checkServerCertificate(config.Server{}, config.Certificates{}, &out) || out.Len() != 0 {
		t.Fatalf("a server in http has no line: %q", out.String())
	}
	soon := mkChain(t, "koncierge", inDays(3650), inDays(3000), inDays(9))
	f := pemFile(t, "server.crt", soon.leaf.cert, soon.inter.cert)
	if !checkServerCertificate(config.Server{TLS: config.ServerTLS{CertFile: f, KeyFile: "k"}}, config.Certificates{}, &out) {
		t.Fatal("warn does not fail the check")
	}
	want := fmt.Sprintf("server\n  warn    certificate            https file %s: CN=koncierge, expires %s (9 d)\n", f, day(inDays(9)))
	if out.String() != want {
		t.Fatalf("got %q\nwant %q", out.String(), want)
	}
	out.Reset()
	gone := mkChain(t, "koncierge", inDays(3650), inDays(3000), inDays(-2))
	f = pemFile(t, "gone.crt", gone.leaf.cert)
	if checkServerCertificate(config.Server{TLS: config.ServerTLS{CertFile: f, KeyFile: "k"}}, config.Certificates{}, &out) {
		t.Fatal("an expired certificate fails the check")
	}
	if !strings.Contains(out.String(), "  failed  certificate") || !strings.Contains(out.String(), "expired since "+day(inDays(-2))+" (2 d ago)") {
		t.Fatalf("%q", out.String())
	}
	out.Reset()
	if checkServerCertificate(config.Server{TLS: config.ServerTLS{CertFile: filepath.Join(t.TempDir(), "absent.crt"), KeyFile: "k"}}, config.Certificates{}, &out) || !strings.Contains(out.String(), "unreadable") {
		t.Fatalf("an unreadable file: %q", out.String())
	}
}

// The principal line no longer says ok for a client certificate that has ended, the one it has just read.
func TestCheckPrincipalFailsForAnExpiredCertificate(t *testing.T) {
	fixClock(t)
	for _, tc := range []struct {
		end   time.Time
		state string
		ok    bool
	}{{inDays(40), "ok      ", true}, {inDays(3), "ok      ", true}, {inDays(-3), "failed  ", false}} {
		ch := mkChain(t, "appli", inDays(3650), inDays(3000), tc.end)
		certFile := pemFile(t, "c.crt", ch.leaf.cert)
		var out bytes.Buffer
		ok := checkPrincipal(config.Cluster{ID: "a", Principal: "User:CN=appli", TLS: config.TLS{Enabled: true, CertFile: certFile, KeyFile: "k"}}, &out)
		got := out.String()
		if ok != tc.ok || !strings.HasPrefix(got, "  "+tc.state+"principal") {
			t.Errorf("end %s: ok=%v\n%s", day(tc.end), ok, got)
		}
		if !tc.ok && !strings.Contains(got, "expired since "+day(tc.end)+" (3 d ago)") {
			t.Errorf("the line says since when:\n%s", got)
		}
		if tc.ok && strings.Contains(got, "expire") {
			t.Errorf("a certificate that has not ended adds nothing:\n%s", got)
		}
	}
}

// With kfake in TLS, whole: the certificate lines come among those of the cluster and the exit code
// follows them. A broker certificate that ends within the threshold is a warning (exit 0); one that
// has ended makes the connection fail and the line says why (exit 1).
func TestCheckRunWithCertificates(t *testing.T) {
	near := mkChain(t, "broker", inDays(3650), inDays(3000), inDays(11))
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"), kfake.TLS(&tls.Config{Certificates: []tls.Certificate{near.serving()}}))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	ca := pemFile(t, "ca.pem", near.root.cert)
	cluster := func(addr, extra string) string {
		return fmt.Sprintf("  - id: secure\n    bootstrap: [%s]\n    messages: {enabled: false}\n    tls: {enabled: true, ca_file: %s, skip_hostname_verify: true}\n%s", addr, ca, extra)
	}
	// real clock here: the certificate is really valid and really 11 days from its end
	code, out := checkRun(t, cluster(fc.ListenAddrs()[0], ""))
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if !regexp.MustCompile(`(?m)^  warn    certificate            broker 127\.0\.0\.1:\d+: CN=broker, expires \d{4}-\d\d-\d\d \((10|11) d\)$`).MatchString(out) {
		t.Fatalf("the broker line:\n%s", out)
	}
	if !regexp.MustCompile(`(?m)^  ok      certificate            authority file \S+: root CN=Root CA, expires `).MatchString(out) {
		t.Fatalf("the authority line:\n%s", out)
	}

	gone := mkChain(t, "broker", inDays(3650), inDays(3000), inDays(-5))
	ec, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.TLS(&tls.Config{Certificates: []tls.Certificate{gone.serving()}}))
	if err != nil {
		t.Fatal(err)
	}
	defer ec.Close()
	ca = pemFile(t, "ca2.pem", gone.root.cert)
	code, out = checkRun(t, cluster(ec.ListenAddrs()[0], ""))
	if code != 1 || !strings.Contains(out, "failed  certificate            broker 127.0.0.1:") || !strings.Contains(out, "expired since "+day(inDays(-5))+" (5 d ago)") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

// The certificate of the server is in the output of check once, after the clusters, and a cluster
// without TLS adds no line of its own; -cluster leaves it out, as it leaves out the export.
func TestCheckRunTellsTheCertificateOfTheServerOnce(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	ch := mkChain(t, "koncierge", inDays(3650), inDays(3000), time.Now().Add(9*24*time.Hour+time.Hour))
	crt := pemFile(t, "server.crt", ch.leaf.cert)
	key := filepath.Join(t.TempDir(), "server.key")
	k, _ := x509.MarshalPKCS8PrivateKey(ch.leaf.key)
	os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k}), 0o600)
	cfg := filepath.Join(t.TempDir(), "koncierge.yaml")
	body := fmt.Sprintf("server:\n  tls: {cert_file: %s, key_file: %s}\nclusters:\n  - id: plain\n    bootstrap: [%s]\n    messages: {enabled: false}\n", crt, key, fc.ListenAddrs()[0])
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{"check", "-config", cfg}, func(string) string { return "" }, nil, &out, &errs); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errs.String())
	}
	if n := strings.Count(out.String(), " certificate "); n != 1 || !regexp.MustCompile(`(?m)^server\n  warn    certificate            https file \S+: CN=koncierge, expires \d{4}-\d\d-\d\d \(9 d\)$`).MatchString(out.String()) {
		t.Fatalf("%d certificate lines:\n%s", n, out.String())
	}
	out.Reset()
	if code := run(context.Background(), []string{"check", "-config", cfg, "-cluster", "plain"}, func(string) string { return "" }, nil, &out, &errs); code != 0 || strings.Contains(out.String(), " certificate ") {
		t.Fatalf("exit %d with -cluster:\n%s", code, out.String())
	}
}
