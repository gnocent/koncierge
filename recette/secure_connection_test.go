//go:build bench

package recette

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/clustercheck"
	"koncierge/internal/config"
	"koncierge/internal/security"
)

// What the assistant "Add a cluster" gives to copy (clustercheck.Commands, and the steps of Jolokia of its screen), on a real
// Kafka: the account is made by its command, the connection tried by the tool of Kafka with the file as it is given, and the
// agent reads with the file that restricts it.

// outside runs a text in a shell that has the tools of Kafka, on the network of the machine, where the addresses that the broker
// announces are reached as a person reaches them. other.name is another name of this machine, which the certificate does not say.
func (b *secureBench) outside(dir, text string) (string, error) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	certs := filepath.Dir(b.ca)
	c := exec.CommandContext(ctx, "docker", "run", "--rm", "-i", "--network", "host", "--add-host", "other.name:127.0.0.1",
		"-v", dir+":"+dir, "-v", certs+":"+certs+":ro", "-w", dir, "--entrypoint", "bash", env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"))
	c.Stdin = strings.NewReader("export PATH=$PATH:/opt/kafka/bin\n" + text + "\n")
	out, err := c.CombinedOutput()
	return string(out), err
}

func TestConnectionCommandsOnARealKafka(t *testing.T) {
	b := secureUp(t)
	t.Logf("fact: image %s", env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"))
	in := func(name string) string { return filepath.Join(filepath.Dir(b.ca), name) }

	// The directory of the person. The stores of Java are made here: Koncierge reads them too, and the bench has none.
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"pkcs12", "-export", "-in", in("koncierge.crt"), "-inkey", in("koncierge.key"), "-certfile", b.ca, "-passout", "pass:store-1", "-out", filepath.Join(dir, "k.p12")},
		{"pkcs12", "-export", "-nokeys", "-in", b.ca, "-jdktrust", "anyExtendedKeyUsage", "-passout", "pass:store-1", "-out", filepath.Join(dir, "t.p12")},
	} {
		if out, err := exec.Command("openssl", args...).CombinedOutput(); err != nil {
			t.Fatalf("openssl %v: %v\n%s", args, err, out)
		}
	}

	// Accounts whose name and password hold all that the two files write otherwise: a quote, a backslash, an accent.
	const user, accented, written, inClient = `ko"n\ci e`, "koncié", `p"a\\ss \u00e9`, `p\\"a\\\\ss \u00e9`
	scram := config.Cluster{Bootstrap: []string{secureBroker}, SASL: config.SASL{Mechanism: "SCRAM-SHA-512", Username: user}, TLS: config.TLS{Enabled: true, CAFile: b.ca}}
	for _, name := range []string{user, accented} {
		account := scram
		account.SASL.Username = name
		account.Bootstrap = []string{"localhost:9095"} // the listener of the administrator, inside the container
		made, err := clustercheck.Commands(account)
		if err != nil {
			t.Fatal(err)
		}
		b.paste(made.Account.Command, map[string]string{security.AccountFile: strings.Replace(made.Account.File, security.PasswordPlaceholder, written, 1) + "\n"})
	}

	with := func(c config.Cluster, change func(*config.Cluster)) config.Cluster { change(&c); return c }
	plain := with(scram, func(c *config.Cluster) { c.SASL = config.SASL{Mechanism: "PLAIN", Username: "admin"} })
	mtls := config.Cluster{Bootstrap: []string{mtlsBroker}, TLS: config.TLS{Enabled: true, CAFile: b.ca, CertFile: in("koncierge.crt"), KeyFile: in("koncierge.key")}}
	named := with(plain, func(c *config.Cluster) {
		c.Bootstrap = []string{strings.Replace(secureBroker, "localhost", "other.name", 1)}
	})
	for _, tc := range []struct {
		name     string
		cfg      config.Cluster
		password string
		in       bool
	}{
		{"a SCRAM account with a quote and a backslash, an accent in its password", scram, inClient, true},
		// Kafka makes the account, then refuses its name at the login: the message of SCRAM holds ASCII only.
		{"an accent in the name of a SCRAM account", with(scram, func(c *config.Cluster) { c.SASL.Username = accented }), inClient, false},
		{"the same with another password", scram, "nothing-like-it", false},
		{"the same with its password as it is typed", scram, `p"a\ss é`, false},
		{"PLAIN", plain, "admin-banc", true},
		{"a client certificate", mtls, "", true},
		{"no certificate where one is asked for", with(mtls, func(c *config.Cluster) { c.TLS.CertFile, c.TLS.KeyFile = "", "" }), "", false},
		{"stores of Java", with(mtls, func(c *config.Cluster) {
			c.TLS = config.TLS{Enabled: true, TruststoreFile: filepath.Join(dir, "t.p12"), KeystoreFile: filepath.Join(dir, "k.p12")}
		}), "store-1", true},
		{"a name that the certificate does not say", named, "admin-banc", false},
		{"the same, the name not checked", with(named, func(c *config.Cluster) { c.TLS.SkipHostnameVerify = true }), "admin-banc", true},
		{"no authority given, one of ours", with(plain, func(c *config.Cluster) { c.TLS.CAFile = "" }), "admin-banc", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b.t = t
			made, err := clustercheck.Commands(tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			c := made.Connection
			file := strings.ReplaceAll(c.File, security.PasswordPlaceholder, tc.password)
			if err := os.WriteFile(filepath.Join(dir, "client.properties"), []byte(file+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			text := c.Command
			if c.Prepare != "" {
				text = c.Prepare + "\n" + text
			}
			out, err := b.outside(dir, text)
			if got := err == nil && strings.Contains(out, "Produce(0)"); got != tc.in {
				t.Errorf("the tool connects: %v, want %v (%v)\n%s\n---\n%s\n---\n%.1500s", got, tc.in, err, text, file, out)
			}
			if !tc.in {
				for _, line := range strings.Split(out, "\n") {
					if strings.Contains(line, "Exception") || strings.Contains(line, "ERROR") {
						t.Logf("fact: %s: %.200s", tc.name, strings.TrimSpace(line))
						break
					}
				}
			}
		})
	}
}

// jolokiaAccess is the file of the step 2 of Jolokia, as the assistant shows it, with the address of Koncierge.
func jolokiaAccess(koncierge string) string {
	return "<restrict>\n  <remote><host>" + koncierge + "</host></remote>\n  <commands><command>read</command></commands>\n</restrict>\n"
}

func TestJolokiaRestrictedOnARealKafka(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	jar := "jolokia-agent-2.6.3.jar"
	if strings.Contains(image, ":3.") {
		jar = "jolokia-agent-1.7.2.jar"
	}
	t.Logf("fact: image %s, %s", image, jar)
	agents := colAgentsDir(t)
	gateway, err := exec.Command("docker", "network", "inspect", "bridge", "-f", "{{(index .IPAM.Config 0).Gateway}}").Output()
	if err != nil {
		t.Fatal(err)
	}
	const name, port = "kc-jolokia", 29778
	down := func() { exec.Command("docker", "rm", "-fv", name).Run() }
	up := func(koncierge string) {
		t.Helper()
		down()
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "jolokia-access.xml"), []byte(jolokiaAccess(koncierge)), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("docker", "run", "-d", "--name", name, "-p", fmt.Sprintf("127.0.0.1:%d:8778", port), "-e", "KAFKA_HEAP_OPTS=-Xms256m -Xmx256m",
			"-v", filepath.Join(agents, jar)+":/opt/jolokia/jolokia-agent.jar:ro", "-v", filepath.Join(dir, "jolokia-access.xml")+":/opt/jolokia/jolokia-access.xml:ro",
			"-e", "KAFKA_OPTS=-javaagent:/opt/jolokia/jolokia-agent.jar=port=8778,host=0.0.0.0,policyLocation=file:///opt/jolokia/jolokia-access.xml", image).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	t.Cleanup(down)
	rd := brokermetrics.NewJolokia(brokermetrics.Options{})
	read := func() (brokermetrics.Sample, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return rd.Read(ctx, brokermetrics.Endpoint{Scheme: "http", Host: "127.0.0.1", Port: port, Timeout: 5 * time.Second})
	}
	post := func(body string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("http://127.0.0.1:%d/jolokia/", port), bytes.NewReader([]byte(body)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "error " + err.Error()
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Sprintf("HTTP %d %s", resp.StatusCode, out)
	}

	up(strings.TrimSpace(string(gateway)))
	var s brokermetrics.Sample
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
		if s, err = read(); err == nil && s.Diag.Entries > 20 {
			break
		}
	}
	if err != nil || s.Diag.Entries <= 20 {
		t.Fatalf("Koncierge does not read the agent: %v, %d reads answered", err, s.Diag.Entries)
	}
	t.Logf("fact: from the address of the file, %d reads answered", s.Diag.Entries)
	for what, body := range map[string]string{
		"write":  `{"type":"write","mbean":"java.lang:type=Memory","attribute":"Verbose","value":true}`,
		"exec":   `{"type":"exec","mbean":"java.lang:type=Memory","operation":"gc"}`,
		"list":   `{"type":"list"}`,
		"search": `{"type":"search","mbean":"java.lang:*"}`,
	} {
		if got := post(body); !strings.Contains(got, `"status":403`) {
			t.Errorf("%s is not refused: %.300s", what, got)
		}
	}
	if got := post(`{"type":"read","mbean":"java.lang:type=Memory","attribute":"Verbose"}`); !strings.Contains(got, `"value":false`) {
		t.Errorf("the refused write went through: %.300s", got)
	}

	up("10.9.9.9") // Koncierge is another machine
	refused := ""
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
		if refused = post(`{"type":"read","mbean":"java.lang:type=Memory","attribute":"Verbose"}`); !strings.HasPrefix(refused, "error ") {
			break
		}
	}
	if _, err := read(); err == nil || strings.Contains(refused, `"value"`) {
		t.Errorf("a machine that the file does not name reads the agent: %v, %.300s", err, refused)
	} else {
		t.Logf("fact: from another machine: %.160s", refused)
	}
}
