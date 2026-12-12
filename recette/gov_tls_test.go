//go:build bench

package recette

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The directory over TLS (T9.3 of the v21): Koncierge signs a person in through a
// real OpenLDAP that listens on LDAPS and, on the plain port, offers StartTLS, with
// a certificate that an authority of the bench signed (made by openssl, as the
// mini-bench banc-consoles/secure does). The image koncierge-banc-ldap is the one
// of the clear recipe, not rebuilt: the certificates and banc-consoles/ldap/
// slapd.tls.conf are mounted and the command of the container adds ldaps:/// to
// the listeners. The oracle is the directory: slapd answers on 636 to ldapwhoami
// with the authority; Koncierge is judged by whether a
// login of the directory is let in or refused.
//
// The configuration is that of the clear recipe (TestGovernanceOnARealKafka):
// one broker of the mini-bench, and the accounts alice (operator) and bob
// (reader) that the image carries.

const govTLSName = "kc-ldap-gov-tls"

// govTLSFiles makes the authority of the bench, the certificate of the directory
// (names: localhost, the container, 127.0.0.1) and an authority that nobody
// trusts, in a temporary directory.
func govTLSFiles(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("openssl", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("openssl %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	run("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "ca.key", "-out", "ca.pem", "-subj", "/CN=koncierge-banc-ca", "-days", "2")
	run("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "other-ca.key", "-out", "other-ca.pem", "-subj", "/CN=nobody-trusts-this-ca", "-days", "2")
	run("genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048", "-out", "server.key")
	run("req", "-new", "-key", "server.key", "-out", "server.csr", "-subj", "/CN="+govTLSName)
	if err := os.WriteFile(filepath.Join(dir, "san.ext"), []byte("subjectAltName=DNS:localhost,DNS:"+govTLSName+",IP:127.0.0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("x509", "-req", "-in", "server.csr", "-CA", "ca.pem", "-CAkey", "ca.key", "-CAcreateserial", "-out", "server.crt", "-days", "2", "-extfile", "san.ext")
	// slapd runs as root in the container; the files are readable all the same.
	for _, f := range []string{"ca.pem", "other-ca.pem", "server.key", "server.crt"} {
		if err := os.Chmod(filepath.Join(dir, f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// freePort asks the machine for a local port that nobody listens on.
func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
}

// govLDAPTLSUp starts the directory with TLS in a container of its own (never
// the one of the main bench, nor the one of the clear recipe) and returns the
// published ports of LDAP (389, StartTLS) and of LDAPS (636). The image is
// started as it is: its entrypoint runs with the TLS configuration and the two
// listeners instead of the clear ones.
func govLDAPTLSUp(t *testing.T, certs string) (ldapPort, ldapsPort string) {
	t.Helper()
	down := func() { exec.Command("docker", "rm", "-f", "-v", govTLSName).Run() }
	down()
	t.Cleanup(down)
	ldapPort, ldapsPort = freePort(t), freePort(t)
	tlsConf, err := filepath.Abs("../banc-consoles/ldap/slapd.tls.conf")
	if err != nil {
		t.Fatal(err)
	}
	script := `sed 's|slapd -f /banc/slapd.conf -h "ldap:///"|slapd -f /banc/slapd.tls.conf -h "ldap:/// ldaps:///"|' /banc/entrypoint.sh | sh`
	args := []string{"run", "-d", "--pull", "never", "--name", govTLSName, "--hostname", govTLSName,
		"-p", "127.0.0.1:" + ldapPort + ":389", "-p", "127.0.0.1:" + ldapsPort + ":636",
		"-v", tlsConf + ":/banc/slapd.tls.conf:ro",
		"-v", filepath.Join(certs, "ca.pem") + ":/banc/tls/ca.pem:ro",
		"-v", filepath.Join(certs, "server.crt") + ":/banc/tls/server.crt:ro",
		"-v", filepath.Join(certs, "server.key") + ":/banc/tls/server.key:ro",
		"--entrypoint", "sh", "koncierge-banc-ldap", "-c", script}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("docker run %s: %v\n%s", govTLSName, err, out)
	}
	whoami := func(url string, extra ...string) error {
		cmd := exec.Command("docker", append(append([]string{"exec"}, extra...), govTLSName, "ldapwhoami", "-x", "-H", url,
			"-D", "cn=koncierge,ou=services,"+govBase, "-w", "koncierge-banc")...)
		return cmd.Run()
	}
	waitFor(t, "the directory to answer", 90*time.Second, func() bool { return whoami("ldap://localhost") == nil })
	// The oracle: slapd itself, from inside, over LDAPS with the authority of the bench
	// (ldapwhoami checks the certificate against the name of the container, which is its hostname) and with StartTLS.
	ca := []string{"-e", "LDAPTLS_CACERT=/banc/tls/ca.pem"}
	if err := whoami("ldaps://"+govTLSName, ca...); err != nil {
		logs, _ := exec.Command("docker", "logs", govTLSName).CombinedOutput()
		t.Fatalf("slapd does not answer on LDAPS: %v\n%s", err, logs)
	}
	t.Logf("fact: slapd of the image answers on ldaps:///, with the certificate that the bench made (OpenSSL, no rebuild of the image)")
	if out, err := exec.Command("docker", "exec", "-e", "LDAPTLS_CACERT=/banc/tls/ca.pem", govTLSName, "ldapwhoami", "-x", "-ZZ", "-H", "ldap://"+govTLSName,
		"-D", "cn=koncierge,ou=services,"+govBase, "-w", "koncierge-banc").CombinedOutput(); err != nil {
		t.Fatalf("slapd does not answer with StartTLS: %v\n%s", err, out)
	}
	return ldapPort, ldapsPort
}

func govTLSAuth(url string, startTLS bool, caFile string) string {
	ca := ""
	if caFile != "" {
		ca = "    ca_file: " + caFile + "\n"
	}
	return fmt.Sprintf(`auth:
  mode: ldap
  ldap:
    url: %s
    start_tls: %t
%s    bind_dn: cn=koncierge,ou=services,%s
    bind_password: koncierge-banc
    user_base_dn: ou=people,%s
    group_base_dn: ou=groups,%s
    operator_groups: ["cn=koncierge-operators,ou=groups,%s"]
    reader_groups: ["cn=koncierge-readers,ou=groups,%s"]
`, url, startTLS, ca, govBase, govBase, govBase, govBase, govBase)
}

// TestGovernanceLDAPTLS signs people in through the directory over LDAPS and over
// StartTLS, and shows what Koncierge does with an authority it does not know.
func TestGovernanceLDAPTLS(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	t.Logf("fact: image %s", image)
	b := secureUp(t)
	certs := govTLSFiles(t)
	ldapPort, ldapsPort := govLDAPTLSUp(t, certs)
	ca, other := filepath.Join(certs, "ca.pem"), filepath.Join(certs, "other-ca.pem")
	cluster := fmt.Sprintf(`  - id: gov
    name: gov
    bootstrap: [%s]
    sasl: {mechanism: PLAIN, username: admin, password: admin-banc}
    tls: {enabled: true, ca_file: %s}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
`, secureBroker, b.ca)
	ldaps := "ldaps://127.0.0.1:" + ldapsPort
	startTLS := "ldap://127.0.0.1:" + ldapPort

	// A login of the directory, and what the session reads on the real cluster.
	signsIn := func(t *testing.T, s *server) {
		t.Helper()
		c := s.client()
		if status, role := c.login("alice", "alice-banc"); status != 200 || role != "operator" {
			t.Fatalf("alice (operator group) signs in: %d %s", status, role)
		}
		if status, role := s.client().login("bob", "bob-banc"); status != 200 || role != "reader" {
			t.Errorf("bob (reader group) signs in: %d %s", status, role)
		}
		if status, _ := s.client().login("alice", "not-the-password"); status != 401 {
			t.Errorf("alice with a wrong password: %d, want 401 (the directory answered, over TLS)", status)
		}
		var sum summary
		waitFor(t, "the cluster to be read for alice", 60*time.Second, func() bool {
			return c.get("/api/v1/clusters/gov/summary", &sum) == 200 && sum.Live
		})
	}
	// A login that the directory cannot be reached for: what the person sees, and
	// what the server logs (read once the server is stopped).
	refused := func(t *testing.T, name string, s *server) {
		t.Helper()
		status, body := s.client().do(http.MethodPost, "/api/v1/login", map[string]string{"name": "alice", "password": "alice-banc"})
		if status != 503 || !strings.Contains(string(body), "directory_unavailable") {
			t.Errorf("alice with an unknown authority: %d %s, want 503 directory_unavailable", status, body)
		}
		s.cmd.Process.Kill()
		s.cmd.Wait()
		line := ""
		for _, l := range strings.Split(s.log.String(), "\n") {
			if strings.Contains(l, "LDAP authentication unavailable") {
				line = l
				break
			}
		}
		if !strings.Contains(line, "x509") {
			t.Errorf("the log of the server does not name the certificate: %q", line)
		}
		if i := strings.Index(line, "err="); i >= 0 {
			line = line[i:]
		}
		t.Logf("fact: %s: the person reads %d %s; the server logs %s", name, status, strings.TrimSpace(string(body)), line)
	}

	t.Run("ldaps", func(t *testing.T) {
		signsIn(t, start(t, govTLSAuth(ldaps, false, ca), cluster))
	})
	t.Run("starttls", func(t *testing.T) {
		signsIn(t, start(t, govTLSAuth(startTLS, true, ca), cluster))
	})
	t.Run("ldaps, unknown authority", func(t *testing.T) {
		refused(t, "ldaps with another authority", start(t, govTLSAuth(ldaps, false, other), cluster))
	})
	t.Run("starttls, unknown authority", func(t *testing.T) {
		refused(t, "StartTLS with another authority", start(t, govTLSAuth(startTLS, true, other), cluster))
	})
	t.Run("ldaps, no authority given", func(t *testing.T) {
		refused(t, "ldaps without ca_file", start(t, govTLSAuth(ldaps, false, ""), cluster))
	})
	t.Run("starttls, no authority given", func(t *testing.T) {
		refused(t, "StartTLS without ca_file", start(t, govTLSAuth(startTLS, true, ""), cluster))
	})
}
