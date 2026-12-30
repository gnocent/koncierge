package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

func checkConfig(t *testing.T, cluster string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "koncierge.yaml")
	if err := os.WriteFile(path, []byte("clusters:\n"+cluster), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckRestrictedAccount(t *testing.T) {
	allow := func(res kmsg.ACLResourceType, name string, pattern kmsg.ACLResourcePatternType, op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: res, Name: name, Pattern: pattern, Operation: op, Allow: true}
	}
	const prefixed, literal = kmsg.ACLResourcePatternTypePrefixed, kmsg.ACLResourcePatternTypeLiteral
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("PLAIN", "root", "root"),
		kfake.User("PLAIN", "watch", "watch",
			allow(kmsg.ACLResourceTypeCluster, "kafka-cluster", literal, kmsg.ACLOperationDescribe),
			allow(kmsg.ACLResourceTypeTopic, "a", prefixed, kmsg.ACLOperationDescribe)),
		kfake.SeedTopics(1, "a1", "a2"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	path := checkConfig(t, fmt.Sprintf(`  - id: restricted
    bootstrap: [%s]
    sasl: {mechanism: PLAIN, username: watch, password: watch}
    messages: {enabled: false}
`, fc.ListenAddrs()[0]))
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	if code != 1 {
		t.Fatalf("exit %d\n%s%s", code, out.String(), errs.String())
	}
	for _, want := range []string{"denied  topic configurations", "denied  broker configurations", "rights missing:", "DescribeConfigs on the topics", "DescribeConfigs on the cluster", "one cycle:"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in\n%s", want, out.String())
		}
	}
}

// A right refused past the sample of the check: the cycle reads every object,
// and sees it.
func TestCheckRefusedPastTheSample(t *testing.T) {
	allow := func(res kmsg.ACLResourceType, name string, pattern kmsg.ACLResourcePatternType, op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: res, Name: name, Pattern: pattern, Operation: op, Allow: true}
	}
	const prefixed, literal = kmsg.ACLResourcePatternTypePrefixed, kmsg.ACLResourcePatternTypeLiteral
	names := []string{"z"}
	for i := range 201 {
		names = append(names, fmt.Sprintf("a%03d", i))
	}
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("PLAIN", "root", "root"),
		kfake.User("PLAIN", "watch", "watch",
			allow(kmsg.ACLResourceTypeCluster, "kafka-cluster", literal, kmsg.ACLOperationDescribe),
			allow(kmsg.ACLResourceTypeCluster, "kafka-cluster", literal, kmsg.ACLOperationDescribeConfigs),
			allow(kmsg.ACLResourceTypeTopic, "a", prefixed, kmsg.ACLOperationDescribeConfigs),
			allow(kmsg.ACLResourceTypeTopic, "a", prefixed, kmsg.ACLOperationDescribe),
			allow(kmsg.ACLResourceTypeTopic, "z", literal, kmsg.ACLOperationDescribe)),
		kfake.SeedTopics(1, names...))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	path := checkConfig(t, fmt.Sprintf(`  - id: restricted
    bootstrap: [%s]
    sasl: {mechanism: PLAIN, username: watch, password: watch}
    messages: {enabled: false}
`, fc.ListenAddrs()[0]))
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	if code != 1 || !strings.Contains(out.String(), "partial: topic configs") {
		t.Errorf("exit %d\n%s%s", code, out.String(), errs.String())
	}
}

func TestCheckAllowed(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	path := checkConfig(t, fmt.Sprintf("  - id: open\n    bootstrap: [%s]\n", fc.ListenAddrs()[0]))
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	if code != 0 || strings.Contains(out.String(), "rights missing") {
		t.Errorf("exit %d\n%s%s", code, out.String(), errs.String())
	}
}

func TestCheckUnreachable(t *testing.T) {
	path := checkConfig(t, "  - id: nowhere\n    bootstrap: [\"127.0.0.1:1\"]\n")
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	if code != 1 || !strings.Contains(out.String(), "failed") {
		t.Errorf("exit %d\n%s%s", code, out.String(), errs.String())
	}
}

func TestCheckUsage(t *testing.T) {
	path := checkConfig(t, "  - id: s\n    sim: small\n")
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{"check", "-config", path, "extra"}, func(string) string { return "" }, nil, &out, &errs); code != 2 {
		t.Errorf("an argument too many: %d", code)
	}
	if code := run(context.Background(), []string{"check", "-config", path, "-cluster", "nope"}, func(string) string { return "" }, nil, &out, &errs); code != 1 {
		t.Errorf("an unknown cluster: %d", code)
	}
	out.Reset()
	if code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs); code != 0 || !strings.Contains(out.String(), "simulated") {
		t.Errorf("a simulated cluster: %d %s", code, out.String())
	}
}

// exportCheck runs koncierge check on a simulated cluster and the given export
// section (indented under export:), and gives the exit code and what was written.
func exportCheck(t *testing.T, section string, args ...string) (int, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "koncierge.yaml")
	cfg := "export:\n" + section + "clusters:\n  - id: s\n    sim: small\n"
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := run(context.Background(), append([]string{"check", "-config", path}, args...), func(string) string { return "" }, nil, &out, &errs)
	return code, out.String() + errs.String()
}

// fakeOTLP answers 200 to the requests that carry the right X-Key header and 401
// to the others, and notes the paths it was asked.
func fakeOTLP(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if r.Header.Get("X-Key") != "right-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(paths)
	}
}

// fakeElastic answers its root with the given version to the requests that carry
// the right API key and 401 to the others.
func fakeElastic(t *testing.T, version string) (*httptest.Server, func() int) {
	t.Helper()
	var mu sync.Mutex
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		if r.Header.Get("Authorization") != "ApiKey right-key" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"type":"security_exception","reason":"missing authentication"}}`)
			return
		}
		fmt.Fprintf(w, `{"version":{"number":%q}}`, version)
	}))
	t.Cleanup(srv.Close)
	return srv, func() int {
		mu.Lock()
		defer mu.Unlock()
		return hits
	}
}

func TestCheckExportAnswers(t *testing.T) {
	otlp, paths := fakeOTLP(t)
	es, _ := fakeElastic(t, "8.19.0")
	code, out := exportCheck(t, fmt.Sprintf("  otlp: {url: \"%s\", headers: {X-Key: right-key}}\n  elastic: {urls: [\"%s\"], api_key: right-key}\n", otlp.URL, es.URL))
	if code != 0 {
		t.Errorf("exit %d\n%s", code, out)
	}
	for _, want := range []string{"export\n", "ok      otlp", "ok      elastic"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "failed") {
		t.Errorf("a failure in\n%s", out)
	}
	if got := paths(); !slices.Contains(got, "/v1/metrics") || !slices.Contains(got, "/v1/logs") {
		t.Errorf("the OTLP target was asked %v, want /v1/metrics and /v1/logs", got)
	}
}

// A target that refuses the credentials fails the check and names its kind;
// neither the secrets nor the addresses are written.
func TestCheckExportRefused(t *testing.T) {
	otlp, _ := fakeOTLP(t)
	es, _ := fakeElastic(t, "8.19.0")
	code, out := exportCheck(t, fmt.Sprintf("  otlp: {url: \"%s\", headers: {X-Key: wrong-otlp-secret}}\n  elastic: {urls: [\"%s\"], api_key: wrong-elastic-secret}\n", otlp.URL, es.URL))
	if code != 1 {
		t.Errorf("exit %d\n%s", code, out)
	}
	for _, want := range []string{"failed  otlp", "failed  elastic", "unauthorized"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	for _, leak := range []string{"wrong-otlp-secret", "wrong-elastic-secret", strings.TrimPrefix(otlp.URL, "http://"), strings.TrimPrefix(es.URL, "http://")} {
		if strings.Contains(out, leak) {
			t.Errorf("%q written in\n%s", leak, out)
		}
	}
}

// One target that answers does not hide the one that does not: the exit code
// says it, and the line of each tells what happened.
func TestCheckExportOneFails(t *testing.T) {
	otlp, _ := fakeOTLP(t)
	old, _ := fakeElastic(t, "7.17.9")
	code, out := exportCheck(t, fmt.Sprintf("  otlp: {url: \"%s\", headers: {X-Key: right-key}}\n  elastic: {urls: [\"%s\"], api_key: right-key}\n", otlp.URL, old.URL))
	if code != 1 || !strings.Contains(out, "ok      otlp") || !strings.Contains(out, "failed  elastic") || !strings.Contains(out, "version 8 or later") {
		t.Errorf("exit %d\n%s", code, out)
	}
	down := httptest.NewServer(http.NotFoundHandler())
	url := down.URL
	down.Close()
	code, out = exportCheck(t, fmt.Sprintf("  elastic: {urls: [\"%s\"]}\n", url))
	if code != 1 || !strings.Contains(out, "failed  elastic") || !strings.Contains(out, "connect") || strings.Contains(out, strings.TrimPrefix(url, "http://")) {
		t.Errorf("a target down: exit %d\n%s", code, out)
	}
}

// -cluster asks for one cluster, and a configuration without an export section
// has nothing to try: neither reaches a target.
func TestCheckExportNotTried(t *testing.T) {
	es, hits := fakeElastic(t, "8.19.0")
	section := fmt.Sprintf("  elastic: {urls: [\"%s\"], api_key: right-key}\n", es.URL)
	if code, out := exportCheck(t, section, "-cluster", "s"); code != 0 || strings.Contains(out, "elastic") || hits() != 0 {
		t.Errorf("-cluster: exit %d, %d requests\n%s", code, hits(), out)
	}
	path := checkConfig(t, "  - id: s\n    sim: small\n")
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs); code != 0 || strings.Contains(out.String(), "export") {
		t.Errorf("no export section: exit %d\n%s%s", code, out.String(), errs.String())
	}
}

// A rule of the alerts that is wrong makes the check fail before it reads any cluster, with the
// line that names the rule.
func TestCheckRefusesARuleThatIsWrong(t *testing.T) {
	path := filepath.Join(t.TempDir(), "koncierge.yaml")
	cfg := "clusters:\n  - id: a\n    sim: small\nalerts:\n  rules:\n    - {name: network-threads-busy, metric: broker.network_idle_ratio, op: \"<\", value: 0.3}\n"
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	if code != 1 || !strings.Contains(errs.String(), "network-threads-busy") || !strings.Contains(errs.String(), "broker.network_idle_ratio") || out.Len() != 0 {
		t.Errorf("exit %d\nout: %s\nerr: %s", code, out.String(), errs.String())
	}
}

// koncierge check refuses a wrong alerts.producer_silent and says which section.
func TestCheckRefusesAWrongProducerSilent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "koncierge.yaml")
	src := "alerts:\n  producer_silent:\n    topics:\n      - {match: \"(\", silence: 1h}\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	if code != 1 || !strings.Contains(errs.String(), "invalid configuration: ") && strings.Contains(errs.String(), ": alerts.producer_silent.topics[0].match") {
		t.Errorf("code %d: %s%s", code, out.String(), errs.String())
	}
}

// A hash rule without masking.hash_key_file is refused by check and by serve, with the rule and what to add.
func TestCheckAndServeRefuseAHashRuleWithoutAKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "koncierge.yaml")
	src := "clusters:\n  - id: a\n    sim: small\nmasking:\n  rules:\n    - {name: pii-email-hash, topics: [a], fields: [value.customer.email], method: hash}\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"check", "serve"} {
		var out, errs bytes.Buffer
		code := run(context.Background(), []string{sub, "-config", path}, func(string) string { return "" }, nil, &out, &errs)
		if code != 1 || !strings.Contains(errs.String(), "pii-email-hash") || !strings.Contains(errs.String(), "add masking.hash_key_file") || out.Len() != 0 {
			t.Errorf("%s: exit %d\nout: %s\nerr: %s", sub, code, out.String(), errs.String())
		}
	}
}

// mailCheck runs koncierge check on a configuration whose alerts.mail is section (indented by two).
func mailCheck(t *testing.T, section string) (int, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "koncierge.yaml")
	cfg := "alerts:\n  mail:\n" + section + "clusters:\n  - id: s\n    sim: small\n"
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	return code, out.String() + errs.String()
}

// A relay without STARTTLS is a warning, a failure when the configuration would refuse it, and a closed port a failure; a line says
// the relay and what it offers.
func TestCheckMailRelay(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				rd := bufio.NewReader(c)
				fmt.Fprint(c, "220 test\r\n")
				for {
					line, err := rd.ReadString('\n')
					if err != nil {
						return
					}
					if strings.HasPrefix(strings.ToUpper(line), "QUIT") {
						fmt.Fprint(c, "221 bye\r\n")
						return
					}
					fmt.Fprint(c, "250 ok\r\n")
				}
			}()
		}
	}()
	section := fmt.Sprintf("    addr: %s\n    from: k@example\n    to: [a@example]\n", addr)
	if code, out := mailCheck(t, section); code != 0 || !strings.Contains(out, "mail\n") || !strings.Contains(out, "warn    relay   "+addr+" offers no STARTTLS: mails leave in clear") {
		t.Errorf("no STARTTLS: exit %d\n%s", code, out)
	}
	if code, out := mailCheck(t, section+"    require_tls: true\n"); code != 1 || !strings.Contains(out, "failed  relay") || !strings.Contains(out, "alerts.mail.require_tls") || strings.Contains(out, "not tried again") {
		t.Errorf("require_tls: exit %d\n%s", code, out)
	}
	ln.Close()
	if code, out := mailCheck(t, section); code != 1 || !strings.Contains(out, "failed  relay") {
		t.Errorf("closed: exit %d\n%s", code, out)
	}
	if code, out := mailCheck(t, "    from: k@example\n"); code != 0 || strings.Contains(out, "relay") {
		t.Errorf("no addr: exit %d\n%s", code, out)
	}
}
