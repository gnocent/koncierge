//go:build bench

package recette

import (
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

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// The policy refuses above 100 partitions: the internal topics (12, 25) must pass, or no group can join.
// The v33, lot R33, step 0: the facts of Kafka that the plan leans on (facts 2 to 6, 9 and 10), played on the bench of the
// offsets in the image KC_KAFKA_IMAGE (3.9.2 then 4.4.0), with a topic policy and a config policy compiled for the occasion
// (the bench is started here, with an override of the compose file). KC_R33_ONCE=1 adds the facts that do not depend on the
// version of Kafka: the registries (Confluent 7.9.1, Karapace 6.2.4) and a Connect worker (fact 6). Nothing is pulled.
// The facts are logged as "fact:" lines.
const r33Policy = `import java.util.*;
import java.nio.file.*;
import org.apache.kafka.common.errors.PolicyViolationException;
import org.apache.kafka.server.policy.*;
public class R33Policy implements CreateTopicPolicy, AlterConfigPolicy {
  public void configure(Map<String, ?> c) {}
  public void close() {}
  static void mark(String s) { try { Files.writeString(Paths.get("/policy/calls.log"), s + "\n", StandardOpenOption.CREATE, StandardOpenOption.APPEND); } catch (Exception e) {} }
  public void validate(CreateTopicPolicy.RequestMetadata r) throws PolicyViolationException {
    mark("create " + r.topic() + " parts=" + r.numPartitions());
    if (r.topic().startsWith("deny-") || (r.numPartitions() != null && r.numPartitions() > 100)) throw new PolicyViolationException("r33 policy: create refused for " + r.topic());
  }
  public void validate(AlterConfigPolicy.RequestMetadata r) throws PolicyViolationException {
    mark("alter " + r.resource() + " " + r.configs());
    if ("12345".equals(r.configs().get("retention.ms"))) throw new PolicyViolationException("r33 policy: alter refused for " + r.resource());
  }
}
`

func r33Docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func r33Raw(t *testing.T, cl *kgo.Client, req kmsg.Request) kmsg.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	resp, err := cl.Request(ctx, req)
	if err != nil {
		t.Fatalf("raw %T: %v", req, err)
	}
	return resp
}

func r33Client(t *testing.T, id string, seeds []string, opts ...kgo.Opt) *kgo.Client {
	t.Helper()
	cl, err := kgo.NewClient(append([]kgo.Opt{kgo.SeedBrokers(seeds...), kgo.ClientID(id), kgo.DisableIdempotentWrite()}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

func r33Create(topic string, parts int32, rf int16, validate bool) *kmsg.CreateTopicsRequest {
	req := kmsg.NewPtrCreateTopicsRequest()
	req.ValidateOnly = validate
	req.TimeoutMillis = 20000
	ct := kmsg.NewCreateTopicsRequestTopic()
	ct.Topic, ct.NumPartitions, ct.ReplicationFactor = topic, parts, rf
	req.Topics = append(req.Topics, ct)
	return req
}

func r33CreateRes(t *testing.T, cl *kgo.Client, topic string, parts int32, rf int16, validate bool) string {
	res := r33Raw(t, cl, r33Create(topic, parts, rf, validate)).(*kmsg.CreateTopicsResponse)
	out := fmt.Sprintf("throttle=%dms", res.ThrottleMillis)
	for _, tp := range res.Topics {
		out += fmt.Sprintf(" code=%d msg=%q", tp.ErrorCode, str(tp.ErrorMessage))
	}
	return out
}

func r33Alter(t *testing.T, cl *kgo.Client, topic, key, val string, validate bool) string {
	req := kmsg.NewPtrIncrementalAlterConfigsRequest()
	req.ValidateOnly = validate
	rs := kmsg.NewIncrementalAlterConfigsRequestResource()
	rs.ResourceType, rs.ResourceName = kmsg.ConfigResourceTypeTopic, topic
	c := kmsg.NewIncrementalAlterConfigsRequestResourceConfig()
	c.Name, c.Value = key, &val
	rs.Configs = append(rs.Configs, c)
	req.Resources = append(req.Resources, rs)
	res := r33Raw(t, cl, req).(*kmsg.IncrementalAlterConfigsResponse)
	out := fmt.Sprintf("throttle=%dms", res.ThrottleMillis)
	for _, r := range res.Resources {
		out += fmt.Sprintf(" code=%d msg=%q", r.ErrorCode, str(r.ErrorMessage))
	}
	return out
}

func r33Meta(t *testing.T, cl *kgo.Client, topics ...string) string {
	req := kmsg.NewPtrMetadataRequest()
	if topics != nil {
		req.Topics = []kmsg.MetadataRequestTopic{}
		for _, n := range topics {
			mt := kmsg.NewMetadataRequestTopic()
			mt.Topic = kmsg.StringPtr(n)
			req.Topics = append(req.Topics, mt)
		}
	}
	res := r33Raw(t, cl, req).(*kmsg.MetadataResponse)
	var parts []string
	for _, tp := range res.Topics {
		parts = append(parts, fmt.Sprintf("%s:code=%d", str(tp.Topic), tp.ErrorCode))
	}
	return strings.Join(parts, " ")
}

func r33HTTP(t *testing.T, method, url, body string) string {
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/vnd.schemaregistry.v1+json")
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return "ERR " + err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1500))
	return fmt.Sprintf("HTTP %d %s", resp.StatusCode, strings.ReplaceAll(string(b), "\n", " "))
}

func r33Wait(t *testing.T, url string, d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(2 * time.Second) {
		if s := r33HTTP(t, "GET", url, ""); strings.HasPrefix(s, "HTTP 200") && !strings.Contains(s, "false") {
			return true
		}
	}
	return false
}

func TestR33FactsOfKafka(t *testing.T) {
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Minute)
	defer cancel()
	_ = ctx
	t.Logf("fact: image %s", image)

	// The policies, compiled against the clients of the image under test, by the JDK of the image of the registry.
	dir := t.TempDir()
	os.Chmod(dir, 0o777)
	os.WriteFile(filepath.Join(dir, "R33Policy.java"), []byte(r33Policy), 0o644)
	r33Docker(t, "run", "--rm", "--pull", "never", "--user", fmt.Sprint(os.Getuid()), "-v", dir+":/out", "--entrypoint", "sh", image, "-c", "cp /opt/kafka/libs/kafka-clients-*.jar /out/clients.jar")
	r33Docker(t, "run", "--rm", "--pull", "never", "--user", fmt.Sprint(os.Getuid()), "-v", dir+":/w", "--entrypoint", "sh", "confluentinc/cp-schema-registry:7.9.1",
		"-c", "mkdir -p /w/classes && /usr/lib/jvm/temurin-17-jdk/bin/javac --release 11 -cp /w/clients.jar -d /w/classes /w/R33Policy.java")
	os.Chmod(dir, 0o777)
	os.MkdirAll(filepath.Join(dir, "classes"), 0o777)
	var ov strings.Builder
	ov.WriteString("services:\n")
	for _, n := range []string{"n1", "n2", "n3", "n4"} {
		fmt.Fprintf(&ov, "  %s:\n    volumes: [\"%s:/policy\"]\n    environment:\n      CLASSPATH: /policy/classes\n      KAFKA_CREATE_TOPIC_POLICY_CLASS_NAME: R33Policy\n      KAFKA_ALTER_CONFIG_POLICY_CLASS_NAME: R33Policy\n", n, dir)
	}
	override := filepath.Join(dir, "override.yaml")
	os.WriteFile(override, []byte(ov.String()), 0o644)

	offsDown()
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "40", "kc-offsets-n1").CombinedOutput()
			t.Logf("docker logs n1:\n%s", out)
		}
		exec.Command("docker", "rm", "-f", "kc-r33-reg", "kc-r33-kar", "kc-r33-connect").Run()
		offsDown()
	})
	up := exec.Command("docker", "compose", "-f", offsCompose, "-f", override, "up", "-d", "--wait", "--pull", "never")
	up.Env = append(os.Environ(), "KC_KAFKA_IMAGE="+image)
	if out, err := up.CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	ready := false
	for range 60 {
		if exec.Command("docker", "exec", "kc-offsets-n1", "/opt/kafka/bin/kafka-topics.sh", "--bootstrap-server", "kc-offsets-n1:9092", "--create", "--if-not-exists", "--topic", "kc-r33-ready", "--partitions", "1", "--replication-factor", "4").Run() == nil {
			ready = true
			break
		}
		time.Sleep(2 * time.Second)
	}
	if !ready {
		t.Fatal("the four brokers are not all registered")
	}
	b := &offsBench{t: t, image: image}
	su := r33Client(t, "r33-su", offsPlain)
	lim := r33Client(t, "r33-limited", offsSASL, kgo.SASL(plain.Auth{User: "limited", Pass: "limited-banc"}.AsMechanism()))

	// Fact 2: Metadata and the right Describe on a topic.
	b.tool("kafka-topics.sh", "--create", "--topic", "r33-vis", "--partitions", "1", "--replication-factor", "3")
	b.tool("kafka-topics.sh", "--create", "--topic", "r33-hid", "--partitions", "1", "--replication-factor", "3")
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Describe", "--topic", "r33-vis")
	time.Sleep(2 * time.Second)
	t.Logf("fact: 2 limited (Describe on r33-vis only), Metadata without a list: %s", r33Meta(t, lim))
	t.Logf("fact: 2 limited, Metadata [r33-vis]: %s", r33Meta(t, lim, "r33-vis"))
	t.Logf("fact: 2 limited, Metadata [r33-hid] (exists, no Describe): %s", r33Meta(t, lim, "r33-hid"))
	t.Logf("fact: 2 limited, Metadata [r33-nope] (does not exist): %s", r33Meta(t, lim, "r33-nope"))
	t.Logf("fact: 2 super user, Metadata [r33-nope]: %s", r33Meta(t, su, "r33-nope"))

	// Fact 3: the policies in ValidateOnly (the policy refuses names deny-*, more than 100 partitions, retention.ms=12345).
	t.Logf("fact: 3 CreateTopics ValidateOnly deny-a: %s", r33CreateRes(t, su, "deny-a", 1, 3, true))
	t.Logf("fact: 3 CreateTopics ValidateOnly ok-a (100 partitions): %s", r33CreateRes(t, su, "ok-a", 100, 3, true))
	t.Logf("fact: 3 CreateTopics ValidateOnly ok-b (150 partitions): %s", r33CreateRes(t, su, "ok-b", 150, 3, true))
	t.Logf("fact: 3 CreateTopics ValidateOnly ok-c (RF 5, 4 brokers): %s", r33CreateRes(t, su, "ok-c", 1, 5, true))
	t.Logf("fact: 3 CreateTopics real deny-a: %s", r33CreateRes(t, su, "deny-a", 1, 3, false))
	t.Logf("fact: 3 topics present after (ok-a, deny-a must be absent): %s", r33Meta(t, su, "ok-a", "deny-a"))
	t.Logf("fact: 3 IncrementalAlterConfigs ValidateOnly retention.ms=12345 on r33-vis: %s", r33Alter(t, su, "r33-vis", "retention.ms", "12345", true))
	t.Logf("fact: 3 IncrementalAlterConfigs ValidateOnly retention.ms=54321: %s", r33Alter(t, su, "r33-vis", "retention.ms", "54321", true))
	t.Logf("fact: 3 IncrementalAlterConfigs real retention.ms=12345: %s", r33Alter(t, su, "r33-vis", "retention.ms", "12345", false))
	t.Logf("fact: 3 config of r33-vis after: %s", strings.TrimSpace(b.tool("kafka-configs.sh", "--describe", "--entity-type", "topics", "--entity-name", "r33-vis")))
	logs := r33Docker(t, "exec", "kc-offsets-n1", "cat", "/policy/calls.log")
	t.Logf("fact: 3 calls the policy received (every broker writes here):\n%s", logs)

	// Fact 4: CreatePartitions in ValidateOnly, the policy being loaded (it would refuse 20 partitions at creation).
	cp := func(count int32, assign []int32, validate bool) string {
		req := kmsg.NewPtrCreatePartitionsRequest()
		req.ValidateOnly = validate
		req.TimeoutMillis = 20000
		tp := kmsg.NewCreatePartitionsRequestTopic()
		tp.Topic, tp.Count = "r33-vis", count
		if assign != nil {
			a := kmsg.NewCreatePartitionsRequestTopicAssignment()
			a.Replicas = assign
			tp.Assignment = append(tp.Assignment, a)
		}
		req.Topics = append(req.Topics, tp)
		res := r33Raw(t, su, req).(*kmsg.CreatePartitionsResponse)
		out := fmt.Sprintf("throttle=%dms", res.ThrottleMillis)
		for _, r := range res.Topics {
			out += fmt.Sprintf(" code=%d msg=%q", r.ErrorCode, str(r.ErrorMessage))
		}
		return out
	}
	t.Logf("fact: 4 CreatePartitions ValidateOnly count=150 (the policy would refuse 150 at creation): %s", cp(150, nil, true))
	t.Logf("fact: 4 CreatePartitions ValidateOnly count=1 (not more): %s", cp(1, nil, true))
	t.Logf("fact: 4 CreatePartitions ValidateOnly count=2, replicas [9,1,2] (broker 9 absent): %s", cp(2, []int32{9, 1, 2}, true))
	t.Logf("fact: 4 CreatePartitions ValidateOnly count=2, replicas [1,2,3]: %s", cp(2, []int32{1, 2, 3}, true))
	t.Logf("fact: 4 partitions of r33-vis after: %s", strings.TrimSpace(b.tool("kafka-topics.sh", "--describe", "--topic", "r33-vis")))
	logs2 := r33Docker(t, "exec", "kc-offsets-n1", "cat", "/policy/calls.log")
	t.Logf("fact: 4 the log of the policy grew by %d lines during the CreatePartitions probes", strings.Count(logs2, "\n")-strings.Count(logs, "\n"))

	// Fact 5: AlterClientQuotas in ValidateOnly.
	quota := func(cl *kgo.Client, entity, key string, val float64, validate bool) string {
		req := kmsg.NewPtrAlterClientQuotasRequest()
		req.ValidateOnly = validate
		e := kmsg.NewAlterClientQuotasRequestEntry()
		ee := kmsg.NewAlterClientQuotasRequestEntryEntity()
		ee.Type, ee.Name = "client-id", kmsg.StringPtr(entity)
		e.Entity = append(e.Entity, ee)
		op := kmsg.NewAlterClientQuotasRequestEntryOp()
		op.Key, op.Value = key, val
		e.Ops = append(e.Ops, op)
		req.Entries = append(req.Entries, e)
		res := r33Raw(t, cl, req).(*kmsg.AlterClientQuotasResponse)
		out := fmt.Sprintf("throttle=%dms", res.ThrottleMillis)
		for _, r := range res.Entries {
			out += fmt.Sprintf(" code=%d msg=%q", r.ErrorCode, str(r.ErrorMessage))
		}
		return out
	}
	t.Logf("fact: 5 AlterClientQuotas ValidateOnly producer_byte_rate on r33-qa: %s", quota(su, "r33-qa", "producer_byte_rate", 1000, true))
	t.Logf("fact: 5 AlterClientQuotas ValidateOnly unknown key: %s", quota(su, "r33-qa", "no_such_quota", 1, true))
	t.Logf("fact: 5 quotas of r33-qa after (nothing expected): %q", strings.TrimSpace(b.tool("kafka-configs.sh", "--describe", "--entity-type", "clients", "--entity-name", "r33-qa")))
	t.Logf("fact: 5 AlterClientQuotas real: %s", quota(su, "r33-qa", "producer_byte_rate", 1000, false))
	t.Logf("fact: 5 quotas of r33-qa after the real one: %q", strings.TrimSpace(b.tool("kafka-configs.sh", "--describe", "--entity-type", "clients", "--entity-name", "r33-qa")))

	// Fact 10 (and 5, throttling): the quota of the mutations of the controller (KIP-599).
	for _, c := range []string{"r33-qv", "r33-qr"} {
		b.tool("kafka-configs.sh", "--alter", "--entity-type", "clients", "--entity-name", c, "--add-config", "controller_mutation_rate=1")
	}
	time.Sleep(2 * time.Second)
	qv := r33Client(t, "r33-qv", offsPlain)
	qr := r33Client(t, "r33-qr", offsPlain)
	var seq []string
	for i := range 12 { // 12 x 5 partitions to blank (ValidateOnly), the quota is 1 per second
		seq = append(seq, r33CreateRes(t, qv, fmt.Sprintf("q-v%d", i), 5, 3, true))
	}
	t.Logf("fact: 10 12 CreateTopics ValidateOnly (5 partitions each) by a client with controller_mutation_rate=1:\n  %s", strings.Join(seq, "\n  "))
	t.Logf("fact: 10 then a real one (1 partition) by the same client: %s", r33CreateRes(t, qv, "q-real-after-blank", 1, 3, false))
	t.Logf("fact: 10 AlterClientQuotas ValidateOnly by the same client: %s", quota(qv, "r33-qa", "producer_byte_rate", 1000, true))
	seq = nil
	for i := range 12 {
		seq = append(seq, r33CreateRes(t, qr, fmt.Sprintf("q-r%d", i), 5, 3, false))
	}
	t.Logf("fact: 10 control: 12 real CreateTopics (5 partitions each) by the other client:\n  %s", strings.Join(seq, "\n  "))
	t.Logf("fact: 5 AlterClientQuotas (quota key of a client) real by the throttled client qr: %s", quota(qr, "r33-qb", "producer_byte_rate", 1000, false))

	if os.Getenv("KC_R33_ONCE") != "1" {
		return
	}
	// Fact 9: the registries, on the network of the bench.
	net := "kc-offsets_default"
	r33Docker(t, "run", "-d", "--pull", "never", "--name", "kc-r33-reg", "--network", net, "-p", "127.0.0.1:28901:8081",
		"-e", "SCHEMA_REGISTRY_HOST_NAME=kc-r33-reg", "-e", "SCHEMA_REGISTRY_LISTENERS=http://0.0.0.0:8081",
		"-e", "SCHEMA_REGISTRY_KAFKASTORE_BOOTSTRAP_SERVERS=kc-offsets-n1:9092", "-e", "SCHEMA_REGISTRY_KAFKASTORE_TOPIC_REPLICATION_FACTOR=3",
		"-e", "SCHEMA_REGISTRY_HEAP_OPTS=-Xms128m -Xmx256m", "confluentinc/cp-schema-registry:7.9.1")
	r33Docker(t, "run", "-d", "--pull", "never", "--name", "kc-r33-kar", "--network", net, "-p", "127.0.0.1:28902:8081",
		"-e", "KARAPACE_ADVERTISED_HOSTNAME=kc-r33-kar", "-e", "KARAPACE_ADVERTISED_PORT=8081", "-e", "KARAPACE_BOOTSTRAP_URI=kc-offsets-n1:9092",
		"-e", "KARAPACE_HOST=0.0.0.0", "-e", "KARAPACE_PORT=8081", "-e", "KARAPACE_CLIENT_ID=kc-r33-kar", "-e", "KARAPACE_GROUP_ID=kc-r33-kar",
		"-e", "KARAPACE_MASTER_ELIGIBILITY=true", "-e", "KARAPACE_TOPIC_NAME=_schemas_r33", "-e", "KARAPACE_REPLICATION_FACTOR=3",
		"ghcr.io/aiven-open/karapace:6.2.4", "python3", "-m", "karapace")
	reg, kar := "http://127.0.0.1:28901", "http://127.0.0.1:28902"
	if !r33Wait(t, reg+"/subjects", 90*time.Second) {
		t.Logf("fact: 9 Confluent 7.9.1 did not answer in 90 s")
	}
	if !r33Wait(t, kar+"/master_available", 90*time.Second) {
		t.Logf("fact: 9 Karapace 6.2.4 did not become master in 90 s")
	}
	sc := func(name string) string {
		return fmt.Sprintf(`{"schema":"{\"type\":\"record\",\"name\":\"%s\",\"fields\":[{\"name\":\"a\",\"type\":\"string\"}]}"}`, name)
	}
	for _, p := range []struct{ n, u string }{{"confluent", reg}, {"karapace", kar}} {
		t.Logf("fact: 9 %s GET /contexts: %s", p.n, r33HTTP(t, "GET", p.u+"/contexts", ""))
		t.Logf("fact: 9 %s register in the default context (subject s-def): %s", p.n, r33HTTP(t, "POST", p.u+"/subjects/s-def/versions", sc("Def")))
		t.Logf("fact: 9 %s register in a context (subject :.ctx1:s-ctx): %s", p.n, r33HTTP(t, "POST", p.u+"/subjects/:.ctx1:s-ctx/versions", sc("Ctx")))
		t.Logf("fact: 9 %s GET /subjects: %s", p.n, r33HTTP(t, "GET", p.u+"/subjects", ""))
		t.Logf("fact: 9 %s GET /subjects?subjectPrefix=:*: : %s", p.n, r33HTTP(t, "GET", p.u+"/subjects?subjectPrefix=:*:", ""))
		t.Logf("fact: 9 %s GET /subjects?subjectPrefix=:.ctx1: : %s", p.n, r33HTTP(t, "GET", p.u+"/subjects?subjectPrefix=:.ctx1:", ""))
		for _, id := range []string{"1", "2"} {
			t.Logf("fact: 9 %s GET /schemas/ids/%s: %s", p.n, id, r33HTTP(t, "GET", p.u+"/schemas/ids/"+id, ""))
			t.Logf("fact: 9 %s GET /schemas/ids/%s?subject=:.ctx1:s-ctx: %s", p.n, id, r33HTTP(t, "GET", p.u+"/schemas/ids/"+id+"?subject=:.ctx1:s-ctx", ""))
			t.Logf("fact: 9 %s GET /schemas/ids/%s?subject=:.nope:s-ctx: %s", p.n, id, r33HTTP(t, "GET", p.u+"/schemas/ids/"+id+"?subject=:.nope:s-ctx", ""))
			t.Logf("fact: 9 %s GET /schemas/ids/%s/versions?subject=:.ctx1:s-ctx: %s", p.n, id, r33HTTP(t, "GET", p.u+"/schemas/ids/"+id+"/versions?subject=:.ctx1:s-ctx", ""))
		}
		ref := `{"schema":"{\"type\":\"record\",\"name\":\"Ref\",\"fields\":[{\"name\":\"c\",\"type\":\"Ctx\"}]}","references":[{"name":"Ctx","subject":":.ctx1:s-ctx","version":1}]}`
		t.Logf("fact: 9 %s register with a reference to :.ctx1:s-ctx, in the context .ctx1: %s", p.n, r33HTTP(t, "POST", p.u+"/subjects/:.ctx1:s-ref/versions", ref))
		ref2 := strings.Replace(ref, ":.ctx1:s-ctx", "s-def", 1)
		ref2 = strings.Replace(ref2, "Ctx", "Def", 2)
		t.Logf("fact: 9 %s register in .ctx1 with an unqualified reference (s-def, default context): %s", p.n, r33HTTP(t, "POST", p.u+"/subjects/:.ctx1:s-ref2/versions", ref2))
		t.Logf("fact: 9 %s GET /subjects: %s", p.n, r33HTTP(t, "GET", p.u+"/subjects", ""))
		t.Logf("fact: 9 %s GET /subjects/:.ctx1:s-ref/versions/1: %s", p.n, r33HTTP(t, "GET", p.u+"/subjects/:.ctx1:s-ref/versions/1", ""))
	}

	// Fact 6: the plugins of a Connect worker, with and without connectorsOnly.
	r33Docker(t, "run", "-d", "--pull", "never", "--name", "kc-r33-connect", "--network", net, "-p", "127.0.0.1:28903:8083",
		"-e", "BOOTSTRAP_SERVERS=kc-offsets-n1:9092", "-e", "GROUP_ID=kc-r33", "-e", "CONFIG_STORAGE_TOPIC=r33_cfg", "-e", "OFFSET_STORAGE_TOPIC=r33_off", "-e", "STATUS_STORAGE_TOPIC=r33_sta",
		"-e", "CONFIG_STORAGE_REPLICATION_FACTOR=3", "-e", "OFFSET_STORAGE_REPLICATION_FACTOR=3", "-e", "STATUS_STORAGE_REPLICATION_FACTOR=3",
		"-e", "HEAP_OPTS=-Xms128m -Xmx384m", "quay.io/debezium/connect:3.3")
	cn := "http://127.0.0.1:28903"
	ok := false
	for end := time.Now().Add(120 * time.Second); time.Now().Before(end); time.Sleep(3 * time.Second) {
		if strings.HasPrefix(r33HTTP(t, "GET", cn+"/", ""), "HTTP 200") {
			ok = true
			break
		}
	}
	if !ok {
		t.Logf("fact: 6 the Connect worker did not answer in 120 s")
		return
	}
	for _, q := range []string{"connectorsOnly=true", "connectorsOnly=false"} {
		out := r33HTTP(t, "GET", cn+"/connector-plugins?"+q, "")
		full, _ := exec.Command("curl", "-s", cn+"/connector-plugins?"+q).Output()
		s := string(full)
		t.Logf("fact: 6 GET /connector-plugins?%s: %d bytes, %d \"version\":\"undefined\", %d \"version\":\"null\", %d \"version\":\"\", %d entries; first: %.300s", q, len(s), strings.Count(s, `"version":"undefined"`), strings.Count(s, `"version":"null"`), strings.Count(s, `"version":""`), strings.Count(s, `"class"`), out)
		for _, line := range strings.Split(strings.ReplaceAll(s, "},{", "}\n{"), "\n") {
			if strings.Contains(line, `"undefined"`) || strings.Contains(line, `"version":null`) || !strings.Contains(line, `"version"`) {
				t.Logf("fact: 6 no declared version (%s): %.200s", q, line)
				break
			}
		}
	}
}
