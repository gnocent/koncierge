//go:build bench

package recette

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/store"
)

// secureTool runs a Kafka tool as a superuser, through the plaintext listener
// inside the container.
func secureTool(t *testing.T, name string, args ...string) string {
	t.Helper()
	cmd := append([]string{"exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-secure", "/opt/kafka/bin/" + name, "--bootstrap-server", "localhost:9095"}, args...)
	out, err := exec.Command("docker", cmd...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

func secureACL(t *testing.T, args ...string) {
	t.Helper()
	secureTool(t, "kafka-acls.sh", append([]string{"--add", "--allow-principal", "User:watch"}, args...)...)
}

// TestSecuredCluster is the oracle of the refusals, which a fake broker cannot
// be: a real Kafka with SASL, TLS and ACL. `koncierge check` names the rights
// missing, the collection keeps what it may read, and a right withdrawn is not
// a topic deleted.
func TestSecuredCluster(t *testing.T) {
	up := exec.Command("bash", "../banc-consoles/secure/up.sh")
	if out, err := up.CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		exec.Command("docker", "compose", "-f", "../banc-consoles/secure/compose.yaml", "down", "-v").Run()
	})

	for _, topic := range []string{"ok-one", "ok-two", "half-one", "no-one"} {
		secureTool(t, "kafka-topics.sh", "--create", "--topic", topic, "--partitions", "2", "--replication-factor", "1")
	}
	secureACL(t, "--operation", "Describe", "--cluster")
	secureACL(t, "--operation", "Describe", "--operation", "DescribeConfigs", "--topic", "ok-", "--resource-pattern-type", "prefixed")
	secureACL(t, "--operation", "Describe", "--topic", "half-", "--resource-pattern-type", "prefixed")

	ca, err := filepath.Abs("../banc-consoles/secure/certs/ca.pem")
	if err != nil {
		t.Fatal(err)
	}
	cluster := fmt.Sprintf(`  - id: secure
    name: Secure
    bootstrap: [localhost:29393]
    sasl: {mechanism: PLAIN, username: watch, password: watch-banc}
    tls: {enabled: true, ca_file: %s}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    messages: {enabled: false}
`, ca)
	cfg := filepath.Join(t.TempDir(), "check.yaml")
	if err := os.WriteFile(cfg, []byte("clusters:\n"+cluster), 0o600); err != nil {
		t.Fatal(err)
	}
	check := exec.Command(binary, "check", "-config", cfg)
	out, err := check.CombinedOutput()
	if code := check.ProcessState.ExitCode(); code != 1 {
		t.Fatalf("check: exit %d, %v\n%s", code, err, out)
	}
	report := string(out)
	t.Logf("koncierge check:\n%s", report)
	for _, want := range []string{"ok      connection", "ok      topics", "denied  topic configurations", "denied  broker configurations", "ok      log dirs", "ok      reassignments", "rights missing:", "DescribeConfigs on the topics", "DescribeConfigs on the cluster"} {
		if !strings.Contains(report, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(report, "no-one") {
		t.Errorf("a topic out of reach is named:\n%s", report)
	}

	// Open to actions, it says what the placement takes.
	if err := os.WriteFile(cfg, []byte("clusters:\n"+cluster+"    actions: {enabled: true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, _ := exec.Command(binary, "check", "-config", cfg).CombinedOutput(); !strings.Contains(string(out), "denied  placement") {
		t.Errorf("no word on the placement:\n%s", out)
	}

	// The collection keeps what it may read.
	s := start(t, "auth:\n  mode: none\n", cluster)
	c := s.client()
	var sum summary
	waitFor(t, "the first reading", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/secure/summary", &sum) == 200 && sum.Counts.Topics > 0
	})
	if sum.Counts.Topics != 3 {
		t.Errorf("topics: %+v", sum.Counts)
	}
	joined := strings.Join(sum.Errors, "|")
	if !strings.Contains(joined, "topic configs: 1 refused") || strings.Contains(joined, "half-one") {
		t.Errorf("errors: %v", sum.Errors)
	}

	// A group refused is one group less: the principal sees both by its
	// Describe on the cluster, and may describe one.
	secureACL(t, "--operation", "Describe", "--group", "ok-", "--resource-pattern-type", "prefixed")
	for _, group := range []string{"ok-group", "no-group"} {
		consumer := exec.Command("docker", "exec", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-secure", "timeout", "60", "/opt/kafka/bin/kafka-console-consumer.sh",
			"--bootstrap-server", "localhost:9095", "--topic", "ok-one", "--group", group)
		if err := consumer.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			consumer.Process.Kill()
			consumer.Wait()
		})
	}
	var group struct {
		Summary struct {
			Members int `json:"members"`
		} `json:"summary"`
	}
	waitFor(t, "the member of the group allowed", 40*time.Second, func() bool {
		return c.get("/api/v1/clusters/secure/groups/ok-group", &group) == 200 && group.Summary.Members == 1
	})
	waitFor(t, "the group refused", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/secure/summary", &sum) == 200 && strings.Contains(strings.Join(sum.Errors, "|"), "members: 1 refused")
	})

	// A right withdrawn is not a topic deleted.
	begin := time.Now()
	secureTool(t, "kafka-acls.sh", "--remove", "--force", "--allow-principal", "User:watch", "--operation", "Describe", "--topic", "half-", "--resource-pattern-type", "prefixed")
	waitFor(t, "the topic out of reach", 30*time.Second, func() bool {
		return c.get("/api/v1/clusters/secure/summary", &sum) == 200 && strings.Contains(strings.Join(sum.Errors, "|"), "not authorized")
	})
	secureTool(t, "kafka-topics.sh", "--delete", "--topic", "ok-two")
	var events struct {
		Items []store.Event `json:"items"`
	}
	path := fmt.Sprintf("/api/v1/clusters/secure/events?from=%d&to=%d&types=topic_deleted", begin.UnixMilli(), time.Now().Add(time.Minute).UnixMilli())
	waitFor(t, "the deletion of a topic", 30*time.Second, func() bool {
		return c.get(path, &events) == 200 && len(events.Items) > 0
	})
	if status := c.get(path, &events); status != 200 {
		t.Fatalf("events: %d", status)
	}
	for _, e := range events.Items {
		if e.Subject != "ok-two" {
			b, _ := json.Marshal(e)
			t.Errorf("deleted, the journal says: %s", b)
		}
	}
}
