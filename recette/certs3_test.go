//go:build bench

package recette

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// The certificates on three brokers (v21, T10.10 and T10.9), on a real Kafka, 3.9.2 and 4.4.0: the bench
// banc-consoles/secure/compose.certs3.yaml (three KRaft brokers, a TLS listener each that demands a client
// certificate, a keystore each). The certificates are made here, in Go, in a temporary directory.
//
//	T10.10  each broker has a certificate of its own, with another end (5, 12 and 25 days): Koncierge, which
//	        is given the first broker only, reads all three, and cert_expiring names each with its end
//	        (and koncierge check too)
//	T10.9   the authority is replaced: the three brokers are reloaded with certificates of a new authority,
//	        the connections are cut and the collection breaks while the authority file of Koncierge is the
//	        old one (the control); the file is then replaced on disk, first with the old and the new
//	        authority, then with the new one alone, the connections are cut, and nothing is restarted: the
//	        collection resumes in bounded time and no collection_failed lasts.
//
// The image is KC_KAFKA_IMAGE (recette/pass-certs.sh three plays 3.9.2 and 4.4.0).

const (
	certs3Compose = "../banc-consoles/secure/compose.certs3.yaml"
	certs3Topic   = "certs3-t"
)

// certs3Addr is the address that broker n (1 to 3) announces: a relay of the test, in front of its listener.
func certs3Addr(n int) string { return fmt.Sprintf("localhost:%d", 29590+n) }

// certs3Real is the listener of broker n, published by the bench.
func certs3Real(n int) string { return fmt.Sprintf("127.0.0.1:%d", 29580+n) }

func certs3Env(secrets string) []string { return append(os.Environ(), "KC_CERTS_DIR="+secrets) }

// certs3Tool runs a Kafka tool in the container of broker 1 through its plaintext listener.
func certs3Tool(stdin, name string, args ...string) (string, error) {
	cmd := exec.Command("docker", append([]string{"exec", "-i", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-certs3-1", "/opt/kafka/bin/" + name, "--bootstrap-server", "localhost:9095"}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// certs3Reload has broker n read again its keystore (the same path, its file changed): no restart.
func certs3Reload(t *testing.T, n int) {
	t.Helper()
	out, err := certs3Tool("", "kafka-configs.sh", "--alter", "--entity-type", "brokers", "--entity-name", fmt.Sprint(n),
		"--add-config", fmt.Sprintf("listener.name.tls.ssl.keystore.location=/secrets/b%d.pem", n))
	if err != nil {
		t.Fatalf("reload of broker %d: %v\n%s", n, err, out)
	}
}

// certs3Verifies says whether a handshake with a client certificate, that verifies the chain of the
// server against an authority, goes through.
func certs3Verifies(addr string, root *certsIssued, client *certsIssued) error {
	pool := x509.NewCertPool()
	pool.AddCert(root.cert)
	cfg := &tls.Config{RootCAs: pool, ServerName: "localhost", MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{client.der}, PrivateKey: client.key}}}
	conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", addr, cfg)
	if err != nil {
		return err
	}
	conn.Close()
	return nil
}

func TestCerts3OnARealKafka(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	t.Logf("fact: image %s", image)
	root := t.TempDir()
	secrets, work := filepath.Join(root, "secrets"), filepath.Join(root, "kc")
	for _, d := range []string{secrets, work} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	pki := newCertsPKI(t)
	now := time.Now().Truncate(time.Second)
	from := now.Add(-time.Hour)
	// The authority file of Koncierge is its own copy: replacing it never touches the trust of the brokers.
	kcCA := filepath.Join(work, "ca.pem")
	certsWrite(t, kcCA, certsPEM("CERTIFICATE", pki.root.der))
	certsWrite(t, filepath.Join(secrets, "trust.pem"), certsPEM("CERTIFICATE", pki.root.der))
	b := &certsBench{t: t, pki: pki, secrets: secrets, work: work, ca: kcCA}

	// Koncierge signs in as CN=koncierge, a super user of the bench.
	client := pki.issue("koncierge", "client", from, now.Add(90*certsDay), nil)
	files := pki.writeClient(filepath.Join(work, "ok"), client)

	// One certificate for each broker, with an end of its own.
	days := []time.Duration{5, 12, 25}
	leaves := make([]*certsIssued, 3)
	for i := range leaves {
		leaves[i] = pki.issue("localhost", "server", from, now.Add(days[i]*certsDay), nil)
		pki.writeKeystore(filepath.Join(secrets, fmt.Sprintf("b%d.pem", i+1)), leaves[i])
	}

	started := time.Now()
	down := func() {
		cmd := exec.Command("docker", "compose", "-f", certs3Compose, "down", "-v", "--remove-orphans")
		cmd.Env = certs3Env(secrets)
		cmd.Run()
	}
	down()
	t.Cleanup(down)
	up := exec.Command("docker", "compose", "-f", certs3Compose, "up", "-d", "--wait")
	up.Env = certs3Env(secrets)
	if out, err := up.CombinedOutput(); err != nil {
		var logs strings.Builder
		for n := 1; n <= 3; n++ {
			l, _ := exec.Command("docker", "logs", "--tail", "25", fmt.Sprintf("kafka-certs3-%d", n)).CombinedOutput()
			fmt.Fprintf(&logs, "--- kafka-certs3-%d\n%s", n, l)
		}
		t.Fatalf("up: %v\n%s\n%s", err, out, logs.String())
	}
	waitFor(t, "the three brokers to take a topic of replication factor 3", 150*time.Second, func() bool {
		_, err := certs3Tool("", "kafka-topics.sh", "--create", "--if-not-exists", "--topic", certs3Topic, "--partitions", "1", "--replication-factor", "3")
		return err == nil
	})
	var lines strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&lines, "message-%d\n", i)
	}
	if out, err := certs3Tool(lines.String(), "kafka-console-producer.sh", "--topic", certs3Topic); err != nil {
		t.Fatalf("produce: %v\n%s", err, out)
	}
	t.Logf("fact: the bench of three brokers is up with its topic after %s", time.Since(started).Round(time.Second))

	relays := make([]*certsRelay, 3)
	for i := range relays {
		relays[i] = newCertsRelay(t, fmt.Sprintf("127.0.0.1:%d", 29591+i), certs3Real(i+1))
	}
	cut := func() {
		for _, r := range relays {
			r.cut()
		}
	}
	accepted := func() (n int) {
		for _, r := range relays {
			n += r.count()
		}
		return n
	}

	// Koncierge knows the first broker only.
	cluster := b.cluster("three", certs3Addr(1), files, true)
	s := start(t, "auth:\n  mode: none\n", cluster)
	c := s.client()
	began := time.Now()
	certsFirstReading(t, c, "three")

	// ---- T10.10: every broker is read, and named with its own end
	t.Run("one_cert_expiring_per_broker", func(t *testing.T) {
		var a certsIssues
		waitFor(t, "cert_expiring on the three brokers", 90*time.Second, func() bool {
			_, a = certsGetIssues(c, "three")
			return certItem(a, certs3Addr(1)) != nil && certItem(a, certs3Addr(2)) != nil && certItem(a, certs3Addr(3)) != nil
		})
		t.Logf("fact: three: the three brokers are told %s after the start (Koncierge was given %s only)", time.Since(began).Round(time.Second), certs3Addr(1))
		iss := a.kind(diag.KindCertExpiring)
		if len(iss.Items) != 3 || iss.Severity != diag.Severe {
			t.Errorf("three: %d objects, severity %s, want 3 objects (one per broker), severe (the first ends in 5 days): %+v", len(iss.Items), iss.Severity, iss.Items)
		}
		for i := range leaves {
			it := certItem(a, certs3Addr(i+1))
			if it == nil {
				continue
			}
			wantSevere := days[i] < 7
			if it.Source != "broker" || it.NotAfter != leaves[i].cert.NotAfter.UnixMilli() || it.Severe != wantSevere || it.Expired || it.Group != nil {
				t.Errorf("three: broker %d: object %+v, want a broker ending %d (%s), severe %v, alone", i+1, *it, leaves[i].cert.NotAfter.UnixMilli(), leaves[i].cert.NotAfter, wantSevere)
			}
			t.Logf("fact: three: broker %d (%s): %s, ends %s (%d days)", i+1, certs3Addr(i+1), it.Subject, time.UnixMilli(it.NotAfter).UTC().Format(time.RFC3339), days[i])
		}
		// Sorted by end, the nearest first.
		for i, it := range iss.Items {
			if i < 3 && it.Name != certs3Addr(i+1) {
				t.Errorf("three: object %d is %s, want %s (nearest end first)", i, it.Name, certs3Addr(i+1))
			}
		}
		// koncierge check says the same, one line per broker.
		out, code := certsCheck(t, cluster)
		t.Logf("koncierge check on three (exit %d):\n%s", code, out)
		for i := range leaves {
			re := regexp.MustCompile(`(?m)^ +\w+ +certificate +broker ` + regexp.QuoteMeta(certs3Addr(i+1)) + `: .*expires (\d{4}-\d{2}-\d{2}) `)
			m := re.FindStringSubmatch(out)
			if m == nil {
				t.Errorf("three: check has no line for broker %d (%s)", i+1, certs3Addr(i+1))
			} else if want := leaves[i].cert.NotAfter.UTC().Format("2006-01-02"); m[1] != want {
				t.Errorf("three: check says broker %d expires %s, want %s", i+1, m[1], want)
			}
		}
	})

	// ---- T10.9: the authority is replaced, nothing is restarted
	t.Run("authority_replaced_without_restart", func(t *testing.T) {
		healthy := func(since time.Time) bool {
			var sum summary
			_, a := certsGetIssues(c, "three")
			return !a.collectionBroken() && c.get("/api/v1/clusters/three/summary", &sum) == 200 && sum.At > since.UnixMilli() && len(sum.Errors) == 0
		}
		path := "/api/v1/clusters/three/topics/" + certs3Topic + "/messages?partition=0&limit=50"
		var msgs struct {
			Items []struct{} `json:"items"`
		}
		if !healthy(began) || c.get(path, &msgs) != 200 {
			t.Fatalf("three: not healthy before the change")
		}

		// The new authority signs new certificates (90 days) for the three brokers, which are reloaded.
		pki2 := newCertsPKIAs(t, "kc-certs3-root-ca-2")
		for i := range leaves {
			leaf := pki2.issue("localhost", "server", from, now.Add(90*certsDay), nil)
			pki2.writeKeystore(filepath.Join(secrets, fmt.Sprintf("b%d.pem", i+1)), leaf)
			certs3Reload(t, i+1)
		}
		waitFor(t, "the brokers to present the certificates of the new authority", 60*time.Second, func() bool {
			for i := range leaves {
				if certs3Verifies(certs3Real(i+1), pki2.root, client) != nil {
					return false
				}
			}
			return true
		})
		if err := certs3Verifies(certs3Real(1), pki.root, client); err == nil {
			t.Fatalf("three: a broker still verifies against the old authority: the bench does not prove anything")
		}
		t.Logf("fact: three: the three brokers present a certificate of the new authority, reloaded by kafka-configs, no restart")

		// Before any cut: what Koncierge, which holds its connections, makes of the new certificates.
		time.Sleep(15 * time.Second)
		_, pre := certsGetIssues(c, "three")
		t.Logf("fact: three: 15 s after the reload, before any cut: collection broken %v (problems %s)", pre.collectionBroken(), pre.kinds())

		// The connections that Koncierge holds are cut: its next ones meet the new certificates, and its
		// authority file is still the old one.
		cutAt := time.Now()
		before := accepted()
		cut()
		var a certsIssues
		var sum summary
		waitFor(t, "the collection to break with the old authority file", 90*time.Second, func() bool {
			_, a = certsGetIssues(c, "three")
			return a.collectionBroken() || (c.get("/api/v1/clusters/three/summary", &sum) == 200 && len(sum.Errors) > 0)
		})
		t.Logf("fact: three: with the old authority file, the collection breaks %s after the cut (%d new connections through the relays; problems %s)",
			time.Since(cutAt).Round(time.Second), accepted()-before, a.kinds())
		if st, raw := c.do("GET", path, nil); st != 502 {
			t.Errorf("three: the read of messages with the old authority file answers %d %s, want 502 cluster_unreachable", st, strings.TrimSpace(string(raw)))
		} else {
			t.Logf("fact: three: the read of messages answers %d: %s", st, strings.TrimSpace(string(raw)))
		}

		// The authority file of Koncierge is replaced on disk, as an operator rotates an authority: first a file
		// that holds the old and the new one (the brokers that present the old certificate are still judged),
		// then the new one alone. Each time a file beside it, then a rename, and the connections are cut, so
		// that none is left that could carry on with the old trust: the collection must resume with no
		// restart, in bounded time, and no collection_failed may last.
		const resumeWithin = 150 * time.Second
		replaceAndResume := func(what string, ders ...[]byte) {
			var pemBytes []byte
			for _, der := range ders {
				pemBytes = append(pemBytes, certsPEM("CERTIFICATE", der)...)
			}
			certsWrite(t, kcCA+".new", pemBytes)
			if err := os.Rename(kcCA+".new", kcCA); err != nil {
				t.Fatal(err)
			}
			replaced := time.Now()
			cut()
			recovered := false
			for end := replaced.Add(resumeWithin); time.Now().Before(end); time.Sleep(2 * time.Second) {
				if healthy(replaced) {
					if st := c.get(path, &msgs); st == 200 && len(msgs.Items) > 0 {
						recovered = true
						break
					}
				}
			}
			_, a = certsGetIssues(c, "three")
			if !recovered {
				t.Fatalf("three: %s: %s after the replacement of the authority file and a cut, the collection is still broken, with no restart (problems %s); the log of Koncierge ends with: %s",
					what, resumeWithin, a.kinds(), tail(s.log.String(), 400))
			}
			t.Logf("fact: three: %s: the collection resumes with no restart, healthy %s after the replacement", what, time.Since(replaced).Round(time.Second))
			// no collection_failed may last once it resumed
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
				if _, a = certsGetIssues(c, "three"); a.collectionBroken() || !healthy(replaced) {
					t.Fatalf("three: %s: the collection broke again after it resumed (problems %s)", what, a.kinds())
				}
			}
		}
		replaceAndResume("old and new authorities in the file", pki.root.der, pki2.root.der)
		replaceAndResume("the new authority alone", pki2.root.der)
	})
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = "..." + s[len(s)-n:]
	}
	return strings.ReplaceAll(s, "\n", " | ")
}
