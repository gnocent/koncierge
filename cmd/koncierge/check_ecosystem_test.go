package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"

	connectfake "koncierge/internal/connect/fake"
	registryfake "koncierge/internal/registry/fake"
)

// checkRun runs koncierge check on a configuration and gives the exit code and what it wrote.
func checkRun(t *testing.T, cluster string) (int, string) {
	t.Helper()
	path := checkConfig(t, cluster)
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	return code, out.String() + errs.String()
}

// The registry and Connect are tried among the lines of the cluster: one line each, with
// their version and what they hold.
func TestCheckTriesTheRegistryAndConnect(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	reg := httptest.NewServer(registryfake.Demo())
	defer reg.Close()
	cn := httptest.NewServer(connectfake.Demo())
	defer cn.Close()
	code, out := checkRun(t, fmt.Sprintf(`  - id: eco
    bootstrap: [%s]
    schema_registry: {urls: ["%s"]}
    connect:
      - {name: main, urls: ["%s"]}
`, fc.ListenAddrs()[0], reg.URL, cn.URL))
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for pattern, what := range map[string]string{
		`(?m)^  ok +schema registry +version 7\.9\.1, 8 subjects \(`:          "the registry",
		`(?m)^  ok +connect main +version 3\.9\.0, 4 connectors, 1 failed \(`: "Connect, with the connector that failed",
		`(?s)messages .*schema registry .*connect main .*size: `:              "the lines among the others, before the cycle",
	} {
		if !regexp.MustCompile(pattern).MatchString(out) {
			t.Errorf("no line for %s in\n%s", what, out)
		}
	}

	// A cluster that declares neither has the lines it always had.
	code, plain := checkRun(t, fmt.Sprintf("  - id: eco\n    bootstrap: [%s]\n", fc.ListenAddrs()[0]))
	if code != 0 || strings.Contains(plain, "schema registry") || strings.Contains(plain, "connect ") {
		t.Errorf("exit %d\n%s", code, plain)
	}
}

// A registry or a Connect that does not answer fails the check and says which, while the
// other lines stay.
func TestCheckSaysWhichOfTheEcosystemDoesNotAnswer(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	cn := httptest.NewServer(connectfake.Demo())
	defer cn.Close()
	code, out := checkRun(t, fmt.Sprintf(`  - id: eco
    bootstrap: [%s]
    schema_registry: {urls: ["http://127.0.0.1:1"]}
    connect:
      - {name: main, urls: ["%s"]}
      - {name: gone, urls: ["http://127.0.0.1:1"]}
`, fc.ListenAddrs()[0], cn.URL))
	if code != 1 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if !regexp.MustCompile(`(?m)^  failed +schema registry +Schema Registry: no address answers`).MatchString(out) ||
		!regexp.MustCompile(`(?m)^  failed +connect gone +Kafka Connect: no address answers`).MatchString(out) ||
		!regexp.MustCompile(`(?m)^  ok +connect main `).MatchString(out) {
		t.Errorf("lines:\n%s", out)
	}
}
