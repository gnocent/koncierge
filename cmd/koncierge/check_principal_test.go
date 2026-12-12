package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
)

// clientCertFile writes a certificate whose subject has letters out of ASCII, and gives its path.
func clientCertFile(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "appli-b", OrganizationalUnit: []string{"Apps"}, Organization: []string{"Société Générale"}, Country: []string{"FR"}},
		NotBefore:    time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}, &x509.Certificate{SerialNumber: big.NewInt(2)}, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "client.crt")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A cluster reached by a certificate shows its principal key beside the subject of the certificate;
// without the key it warns, and says what to write; any other cluster says nothing.
func TestCheckShowsThePrincipalBesideTheCertificate(t *testing.T) {
	cert := clientCertFile(t)
	tls := config.TLS{Enabled: true, CertFile: cert, KeyFile: "unused.key"}
	const subject = "CN=appli-b,OU=Apps,O=Société Générale,C=FR"

	var out bytes.Buffer
	checkPrincipal(config.Cluster{ID: "a", TLS: tls, Principal: "User:" + subject}, &out)
	if got := out.String(); !strings.Contains(got, "ok      principal") || !strings.Contains(got, "principal User:"+subject+";") || !strings.Contains(got, ": "+subject+"\n") {
		t.Errorf("with the key:\n%s", got)
	}

	out.Reset()
	checkPrincipal(config.Cluster{ID: "a", TLS: tls}, &out)
	if got := out.String(); !strings.HasPrefix(got, "  warn    principal") || !strings.Contains(got, "no principal key: set principal") || !strings.Contains(got, subject) {
		t.Errorf("without the key:\n%s", got)
	}

	out.Reset()
	checkPrincipal(config.Cluster{ID: "a", TLS: config.TLS{Enabled: true, CertFile: filepath.Join(t.TempDir(), "absent.crt"), KeyFile: "k"}}, &out)
	if got := out.String(); !strings.Contains(got, "warn    principal") || !strings.Contains(got, "unreadable") {
		t.Errorf("a certificate that cannot be read:\n%s", got)
	}

	for name, c := range map[string]config.Cluster{
		"SASL":      {SASL: config.SASL{Mechanism: "PLAIN", Username: "u"}, TLS: tls},
		"TLS alone": {TLS: config.TLS{Enabled: true, CAFile: "ca.pem"}},
		"plaintext": {},
	} {
		out.Reset()
		checkPrincipal(c, &out)
		if out.Len() != 0 {
			t.Errorf("%s: %q", name, out.String())
		}
	}
}

// koncierge check refuses a cluster reached by a certificate whose security actions are open and
// that has no principal key, before it reads any cluster, and says what to set.
func TestCheckRefusesSecurityActionsByCertificateWithoutAPrincipal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "koncierge.yaml")
	src := "clusters:\n  - id: a\n    bootstrap: [a:9092]\n    tls: {enabled: true, cert_file: c.crt, key_file: c.key}\n    actions: {enabled: true, security: true}\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	if code != 1 || !strings.Contains(errs.String(), "invalid configuration") || !strings.Contains(errs.String(), "principal") || out.Len() != 0 {
		t.Errorf("exit %d\nout: %s\nerr: %s", code, out.String(), errs.String())
	}
}
