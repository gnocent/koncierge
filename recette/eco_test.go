//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Criteria 2 to 6 of the v8 on a real ecosystem: the mini-bench banc-consoles/eco (one Kafka
// broker, the Schema Registry of Confluent, one Kafka Connect worker with the FileStream
// connectors). The image of Kafka and of Connect is KC_KAFKA_IMAGE
// (recette/pass-eco.sh plays 3.9.2 and 4.4.0). The oracles are the ecosystem itself:
//   - the REST API of the registry and of Connect, asked without Koncierge;
//   - the producers of the registry (kafka-avro-console-producer,
//     kafka-protobuf-console-producer, kafka-json-schema-console-producer), which write the
//     messages in the wire format of Confluent;
//   - the tools of Kafka (kafka-console-consumer.sh, kafka-console-producer.sh), and a client
//     of franz-go that reads the partitions by itself.
//
// The facts that the run finds out are logged as "fact: ..." lines.

const (
	ecoBroker     = "localhost:29493"
	ecoConnect    = "http://127.0.0.1:28583"
	ecoCompose    = "../banc-consoles/eco/compose.yaml"
	ecoComposeV15 = "../banc-consoles/eco/compose-v15.yaml"

	// The secrets of the settings of the connectors: no answer of Koncierge, no file of its
	// data directory and no notification may hold them.
	ecoSecretSource = "Source-Secret-8d41f0"
	ecoSecretSink   = "Sink-Token-c2e97a"
)

// The Schema Registry that Koncierge reads and writes: the one of Confluent, or Karapace when the
// environment says KC_REGISTRY=karapace (banc-consoles/eco/compose-v15.yaml). The console producers and
// consumers of the registry image (registry-eco) are given the address of it on the network of the bench.
var (
	ecoKarapace          = os.Getenv("KC_REGISTRY") == "karapace"
	ecoRegistry          = ecoRegistryURL("http://127.0.0.1:28581", "http://127.0.0.1:28584")
	ecoToolsRegistry     = ecoRegistryURL("http://localhost:8081", "http://karapace-eco:8081")
	ecoRegistryContainer = ecoRegistryURL("registry-eco", "karapace-eco")
)

func ecoRegistryURL(confluent, karapace string) string {
	if ecoKarapace {
		return karapace
	}
	return confluent
}

var (
	ecoAvroV1 = `{"type":"record","name":"Order","namespace":"eco","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"note","type":["null","string"],"default":null}]}`
	ecoAvroV2 = `{"type":"record","name":"Order","namespace":"eco","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"note","type":["null","string"],"default":null},{"name":"channel","type":"string","default":"web"}]}`
	ecoAvroNo = `{"type":"record","name":"Order","namespace":"eco","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"note","type":["null","string"],"default":null},{"name":"channel","type":"string","default":"web"},{"name":"region","type":"string"}]}`
	ecoAvroOk = `{"type":"record","name":"Order","namespace":"eco","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"note","type":["null","string"],"default":null},{"name":"channel","type":"string","default":"web"},{"name":"tags","type":{"type":"array","items":"string"},"default":[]}]}`

	ecoMoneyProto   = "syntax = \"proto3\";\npackage eco;\nmessage Money {\n  string currency = 1;\n  int32 units = 2;\n}\n"
	ecoPaymentProto = "syntax = \"proto3\";\npackage eco;\nimport \"eco-common.proto\";\nmessage Payment {\n  string id = 1;\n  eco.Money amount = 2;\n}\n"
	ecoPaymentNo    = "syntax = \"proto3\";\npackage eco;\nimport \"eco-common.proto\";\nmessage Payment {\n  int32 id = 1;\n  eco.Money amount = 2;\n}\n"
	ecoPaymentOk    = "syntax = \"proto3\";\npackage eco;\nimport \"eco-common.proto\";\nmessage Payment {\n  string id = 1;\n  eco.Money amount = 2;\n  string note = 3;\n}\n"

	ecoJSONSchema = `{"type":"object","properties":{"session":{"type":"string"},"page":{"type":"string"},"ms":{"type":"integer"}},"required":["session"]}`
	ecoJSONNext   = `{"type":"object","properties":{"session":{"type":"string"},"page":{"type":"string"},"ms":{"type":"integer"},"agent":{"type":"string"}},"required":["session"]}`
	ecoLateAvro   = `{"type":"record","name":"Late","namespace":"eco","fields":[{"name":"n","type":"int"}]}`
)

// --- the bench ------------------------------------------------------------------------

// ecoBench is the mini-bench and the clients that write to Kafka and read it back by themselves.
type ecoBench struct {
	t     *testing.T
	image string
	prod  *kgo.Client // writes to the partition a record names
	adm   *kadm.Client
}

func ecoDown() {
	exec.Command("docker", "compose", "-f", ecoCompose, "-f", ecoComposeV15, "down", "-v", "--remove-orphans").Run()
}

// ecoUp starts the mini-bench (a bench left by an earlier run is removed first) and removes
// it at the end of the test.
func ecoUp(t *testing.T) *ecoBench {
	t.Helper()
	ecoDown()
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range slices.Compact([]string{"connect-eco", "registry-eco", ecoRegistryContainer}) {
				out, _ := exec.Command("docker", "logs", "--tail", "25", c).CombinedOutput()
				t.Logf("docker logs %s:\n%s", c, out)
			}
		}
		ecoDown()
	})
	if out, err := exec.Command("bash", "../banc-consoles/eco/up.sh").CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	prod, err := kgo.NewClient(kgo.SeedBrokers(ecoBroker), kgo.ClientID("recette-eco"), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	return &ecoBench{t: t, image: env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0"), prod: prod, adm: kadm.NewClient(prod)}
}

// docker runs the docker client, feeding it stdin, and gives what it wrote.
func (b *ecoBench) docker(stdin string, args ...string) string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		b.t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// kafkaTool runs a tool of Kafka in the broker's container, on the network of the bench.
func (b *ecoBench) kafkaTool(stdin, name string, args ...string) string {
	b.t.Helper()
	cmd := []string{"exec"}
	if stdin != "" {
		cmd = append(cmd, "-i")
	}
	cmd = append(cmd, "kafka-eco", "/opt/kafka/bin/"+name, "--bootstrap-server", "kafka-eco:9092")
	return b.docker(stdin, append(cmd, args...)...)
}

// registryProduce writes lines (JSON, as the console producers read them) with one of the
// producers of the registry, run in its container.
func (b *ecoBench) registryProduce(tool, topic string, props map[string]string, lines ...string) {
	b.t.Helper()
	args := []string{"exec", "-i", "-e", "KAFKA_HEAP_OPTS=-Xmx256m", "registry-eco", tool,
		"--bootstrap-server", "kafka-eco:9092", "--topic", topic, "--property", "schema.registry.url=" + ecoToolsRegistry}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "--property", k+"="+props[k])
	}
	b.docker(strings.Join(lines, "\n")+"\n", args...)
}

func (b *ecoBench) topic(name string, partitions int32) {
	b.t.Helper()
	r, err := b.adm.CreateTopic(context.Background(), partitions, 1, nil, name)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		b.t.Fatalf("create topic %s: %v", name, err)
	}
}

// ecoHTTP calls a REST API of the bench, without Koncierge.
func ecoHTTP(t *testing.T, method, url, contentType string, body any) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

const ecoRegistryType = "application/vnd.schemaregistry.v1+json"

// register puts a schema into the registry, and gives its identifier.
func (b *ecoBench) register(subject, typ, schema string, refs ...map[string]any) int {
	b.t.Helper()
	body := map[string]any{"schema": schema, "schemaType": typ}
	if len(refs) > 0 {
		body["references"] = refs
	}
	status, raw := ecoHTTP(b.t, "POST", ecoRegistry+"/subjects/"+subject+"/versions", ecoRegistryType, body)
	var out struct {
		ID int `json:"id"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil || out.ID == 0 {
		b.t.Fatalf("register %s: %d %s", subject, status, raw)
	}
	return out.ID
}

// fetch reads a partition from its start to its end, with a client of its own.
func (b *ecoBench) fetch(topic string, partition int32) []*kgo.Record {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ends, err := b.adm.ListEndOffsets(ctx, topic)
	if err != nil {
		b.t.Fatal(err)
	}
	end, ok := ends.Lookup(topic, partition)
	if !ok || end.Err != nil {
		b.t.Fatalf("end of %s/%d: %+v", topic, partition, end)
	}
	if end.Offset == 0 {
		return nil
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(ecoBroker), kgo.ClientID("recette-eco-read"),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().AtStart()}}))
	if err != nil {
		b.t.Fatal(err)
	}
	defer cl.Close()
	var out []*kgo.Record
	for ctx.Err() == nil {
		fetches := cl.PollFetches(ctx)
		if err := fetches.Err0(); err != nil && ctx.Err() == nil {
			b.t.Fatalf("read %s/%d: %v", topic, partition, err)
		}
		done := false
		fetches.EachRecord(func(r *kgo.Record) {
			out = append(out, r)
			done = done || r.Offset+1 >= end.Offset
		})
		if done {
			return out
		}
	}
	b.t.Fatalf("read %s/%d: only %d of %d messages", topic, partition, len(out), end.Offset)
	return nil
}

// total counts the messages that a topic holds, by its end offsets (nothing is deleted on the bench).
func (b *ecoBench) total(topic string) int64 {
	b.t.Helper()
	ends, err := b.adm.ListEndOffsets(context.Background(), topic)
	if err != nil {
		b.t.Fatal(err)
	}
	var n int64
	ends.Each(func(o kadm.ListedOffset) { n += o.Offset })
	return n
}

// fill writes n messages to each partition of a topic: the key tells the partition and one of
// five numbers, the value is JSON that tells its place and whether it is to keep, two headers
// (one of them binary) are on each.
func (b *ecoBench) fill(topic string, partitions, n, valueSize int) {
	b.t.Helper()
	pad := strings.Repeat("x", valueSize)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failure error
	for p := range partitions {
		for i := range n {
			kind := "drop"
			if i%2 == 0 {
				kind = "keep"
			}
			rec := &kgo.Record{
				Topic: topic, Partition: int32(p), Key: fmt.Appendf(nil, "k%d-%d", p, i%5),
				Value:   fmt.Appendf(nil, `{"p":%d,"i":%d,"kind":"%s","pad":"%s"}`, p, i, kind, pad),
				Headers: []kgo.RecordHeader{{Key: "trace", Value: fmt.Appendf(nil, "t-%d-%d", p, i)}, {Key: "raw", Value: []byte{0xff, 0x00, byte(0x41 + i%26)}}},
			}
			wg.Add(1)
			b.prod.Produce(context.Background(), rec, func(_ *kgo.Record, err error) {
				defer wg.Done()
				if err != nil {
					mu.Lock()
					failure = err
					mu.Unlock()
				}
			})
		}
	}
	wg.Wait()
	if failure != nil {
		b.t.Fatalf("fill %s: %v", topic, failure)
	}
}

// --- Koncierge, over its API -------------------------------------------------------------

// ecoHooks keeps what the webhook of the alerts receives.
type ecoHooks struct {
	mu   sync.Mutex
	got  []ecoHook
	srv  *httptest.Server
	body [][]byte
}

type ecoHook struct {
	Cluster string `json:"cluster"`
	Kind    string `json:"kind"`
	Phase   string `json:"phase"`
	Subject string `json:"subject"`
}

func ecoWebhook(t *testing.T) *ecoHooks {
	h := &ecoHooks{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var n ecoHook
		json.Unmarshal(raw, &n)
		h.mu.Lock()
		h.got = append(h.got, n)
		h.body = append(h.body, raw)
		h.mu.Unlock()
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *ecoHooks) has(kind, phase, subject string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.ContainsFunc(h.got, func(n ecoHook) bool {
		return n.Cluster == "eco" && n.Kind == kind && n.Phase == phase && n.Subject == subject
	})
}

// ecoRun is one run of the test: Koncierge, signed in to the bench.
type ecoRun struct {
	t     *testing.T
	b     *ecoBench
	s     *server
	c     *client
	tap   *tap
	hooks *ecoHooks
	image string
}

func ecoCluster(id, actions string) string {
	return fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    schema_registry: {urls: ["%s"]}
    connect:
      - {name: eco, urls: ["%s"]}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    actions: %s
`, id, id, ecoBroker, ecoRegistry, ecoConnect, actions)
}

func (r *ecoRun) path(rest string) string { return "/api/v1/clusters/eco" + rest }

func (r *ecoRun) getJSON(path string, v any) {
	r.t.Helper()
	if status := r.c.get(path, v); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
}

// plan previews an action on a cluster.
func (r *ecoRun) plan(cluster string, a action) (int, actionPlan) {
	r.t.Helper()
	status, raw := r.c.do("POST", "/api/v1/clusters/"+cluster+"/actions/plan", a)
	var p actionPlan
	if status == 200 {
		if err := json.Unmarshal(raw, &p); err != nil {
			r.t.Fatal(err)
		}
	}
	return status, p
}

// execute runs what a plan showed, as the interface does.
func (r *ecoRun) execute(cluster string, a action, p actionPlan) (int, []byte) {
	r.t.Helper()
	body := action{"fingerprint": p.Fingerprint}
	if p.ExecutionToken != "" { // a message.produce runs once: the token of its preview
		body["execution_token"] = p.ExecutionToken
	}
	if p.Confirm != "" {
		body["confirm"] = p.Confirm
	}
	for k, v := range a {
		body[k] = v
	}
	return r.c.do("POST", "/api/v1/clusters/"+cluster+"/actions/execute", body)
}

// apply previews an action on the cluster eco, requires that nothing blocks it and runs it.
func (r *ecoRun) apply(a action) (actionPlan, []byte) {
	r.t.Helper()
	// Kafka Connect answers 500 "a rebalance is expected" to a change while its workers share the tasks out
	// again after the previous one: the operator runs it again, so does the test, for 30 s at most.
	deadline := time.Now().Add(30 * time.Second)
	for {
		status, p := r.plan("eco", a)
		if status != 200 || len(p.Blockers) != 0 {
			r.t.Fatalf("plan %v: %d, blocked by %+v", a, status, p.Blockers)
		}
		status, raw := r.execute("eco", a, p)
		if status == 502 && strings.Contains(string(raw), "rebalance is expected") && time.Now().Before(deadline) {
			r.t.Logf("execute %v: %d %s, run again", a["kind"], status, raw)
			time.Sleep(2 * time.Second)
			continue
		}
		if status != 200 {
			r.t.Fatalf("execute %v: %d %s", a, status, raw)
		}
		return p, raw
	}
}

type ecoSchemaRef struct {
	Subject string `json:"subject"`
	Version int    `json:"version"`
	ID      int    `json:"id"`
	Type    string `json:"type"`
}

type ecoShown struct {
	Text      string        `json:"text"`
	Format    string        `json:"format"`
	Size      int           `json:"size"`
	Schema    *ecoSchemaRef `json:"schema"`
	Undecoded string        `json:"undecoded"`
}

type ecoMessage struct {
	Partition int32             `json:"partition"`
	Offset    int64             `json:"offset"`
	Key       ecoShown          `json:"key"`
	Value     ecoShown          `json:"value"`
	Headers   map[string]string `json:"headers"`
}

// messages reads a page of a partition through Koncierge.
func (r *ecoRun) messages(topic string, partition int32, query string) []ecoMessage {
	r.t.Helper()
	var out struct {
		Items []ecoMessage `json:"items"`
	}
	r.getJSON(r.path(fmt.Sprintf("/topics/%s/messages?partition=%d&limit=200&%s", topic, partition, query)), &out)
	return out.Items
}

// sameJSON requires that two texts are the same JSON value.
func ecoSameJSON(t *testing.T, what, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Errorf("%s is not JSON: %v\n%s", what, err, got)
		return
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("%s: the expected value is not JSON: %v", what, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s:\n  Koncierge decodes %s\n  was produced    %s", what, strings.Join(strings.Fields(got), " "), want)
	}
}

// --- the run ------------------------------------------------------------------------------

// TestEcosystemOnARealKafka plays the criteria of the ecosystem on a real bench.
func TestEcosystemOnARealKafka(t *testing.T) {
	b := ecoUp(t)
	t.Logf("fact: image %s, Schema Registry %s, Connect %s", b.image, ecoRegistryVersion(t), ecoConnectVersion(t))

	// The bench before Koncierge reads anything: topics, schemas, the messages that the
	// producers of the registry write. The connectors come later, once Koncierge runs.
	for _, tp := range []struct {
		name  string
		parts int32
	}{{"eco-avro", 1}, {"eco-proto", 1}, {"eco-json", 1}, {"eco-unknown", 1}, {"eco-avro-late", 1}, {"eco-lines", 1}} {
		b.topic(tp.name, tp.parts)
	}
	b.produceEncoded()

	hooks := ecoWebhook(t)
	top := fmt.Sprintf("auth:\n  mode: none\nalerts:\n  min_duration: 1s\n  webhook: {url: %s}\n", hooks.srv.URL)
	clusters := ecoCluster("eco", "{enabled: true}") + ecoCluster("eco-ro", "{enabled: false}")
	s := start(t, top, clusters)
	c := s.client()
	c.http.Timeout = 2 * time.Minute
	tp := &tap{next: http.DefaultTransport}
	c.http.Transport = tp
	r := &ecoRun{t: t, b: b, s: s, c: c, tap: tp, hooks: hooks, image: b.image}
	var sum summary
	waitFor(t, "the first reading", 60*time.Second, func() bool {
		return c.get(r.path("/summary"), &sum) == 200 && sum.Counts.Topics >= 6
	})

	r.registryAndDecoding()
	r.compatibility()
	r.connectSeen()
	r.connectFails()
	r.connectPauses()
	r.replays()
	r.replayTransactions()
	r.replayCompaction()
	r.connectHeals()
	r.checkAndRegistryDown()
	r.noLeaks()
}

func ecoRegistryVersion(t *testing.T) string {
	if ecoKarapace { // it has no route that says its version: the image is the answer
		return "Karapace (" + env("KC_KARAPACE_IMAGE", "ghcr.io/aiven-open/karapace:6.2.4") + ")"
	}
	status, raw := ecoHTTP(t, "GET", ecoRegistry+"/v1/metadata/version", "", nil)
	var out struct {
		Version string `json:"version"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("version of the registry: %d %s", status, raw)
	}
	return out.Version
}

func ecoConnectVersion(t *testing.T) string {
	status, raw := ecoHTTP(t, "GET", ecoConnect+"/", "", nil)
	var out struct {
		Version string `json:"version"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("version of Connect: %d %s", status, raw)
	}
	return out.Version
}

// produceEncoded registers the schemas and writes the messages with the tools of the registry.
func (b *ecoBench) produceEncoded() {
	b.t.Helper()
	// Avro, key and value: version 1, then version 2 (a field added, with a default).
	avro := map[string]string{"key.schema": `{"type":"string"}`, "parse.key": "true", "key.separator": "|"}
	avro["value.schema"] = ecoAvroV1
	b.registryProduce("kafka-avro-console-producer", "eco-avro", avro,
		`"alice"|{"id":"O-1001","customer":"alice","amount":12.5,"note":{"string":"gift"}}`,
		`"bob"|{"id":"O-1002","customer":"bob","amount":3.0,"note":null}`)
	avro["value.schema"] = ecoAvroV2
	b.registryProduce("kafka-avro-console-producer", "eco-avro", avro,
		`"carol"|{"id":"O-1003","customer":"carol","amount":99.0,"note":null,"channel":"app"}`)

	// Protobuf with a reference: the registry registers both, the producer writes with the id.
	common := b.register("eco-common.proto", "PROTOBUF", ecoMoneyProto)
	id := b.register("eco-proto-value", "PROTOBUF", ecoPaymentProto, map[string]any{"name": "eco-common.proto", "subject": "eco-common.proto", "version": 1})
	b.t.Logf("fact: Protobuf schemas registered: eco-common.proto id %d, eco-proto-value id %d (one reference)", common, id)
	b.registryProduce("kafka-protobuf-console-producer", "eco-proto", map[string]string{"value.schema.id": strconv.Itoa(id), "auto.register.schemas": "false"},
		`{"id":"P-1","amount":{"currency":"EUR","units":42}}`,
		`{"id":"P-2","amount":{"currency":"USD","units":7}}`)

	// JSON Schema.
	b.registryProduce("kafka-json-schema-console-producer", "eco-json", map[string]string{"value.schema": ecoJSONSchema},
		`{"session":"s-1","page":"/home","ms":120}`,
		`{"session":"s-2","page":"/cart","ms":45}`)

	// A schema that nothing reads before the registry stops.
	b.registryProduce("kafka-avro-console-producer", "eco-avro-late", map[string]string{"value.schema": ecoLateAvro}, `{"n":1}`, `{"n":2}`)

	// An identifier that the registry does not have, in the wire format.
	unknown := append([]byte{0, 0, 0, 0x27, 0x0f}, []byte("junk")...) // id 9999
	if err := b.prod.ProduceSync(context.Background(), &kgo.Record{Topic: "eco-unknown", Partition: 0, Value: unknown}).FirstErr(); err != nil {
		b.t.Fatal(err)
	}
}

// --- criteria 2 and 3: the registry, and the messages decoded -------------------------------

type ecoSubject struct {
	Subject    string `json:"subject"`
	Type       string `json:"type"`
	Version    int    `json:"version"`
	ID         int    `json:"id"`
	Level      string `json:"level"`
	Versions   int    `json:"versions"` // the list tells how many versions (v34 D5); the detail keeps their numbers
	References []struct {
		Name    string `json:"name"`
		Subject string `json:"subject"`
		Version int    `json:"version"`
	} `json:"references"`
	LevelOf struct {
		Subject   string `json:"subject"`
		Global    string `json:"global"`
		Effective string `json:"effective"`
	} `json:"level_of"`
}

func (r *ecoRun) registryAndDecoding() {
	t, b := r.t, r.b
	t.Logf("--- criteria 2 and 3: the registry, the messages decoded")

	// The messages, produced by the tools of the registry, read in JSON.
	avro := r.messages("eco-avro", 0, "")
	wantAvro := []struct {
		key, value string
		version    int
	}{
		{`"alice"`, `{"id":"O-1001","customer":"alice","amount":12.5,"note":"gift"}`, 1},
		{`"bob"`, `{"id":"O-1002","customer":"bob","amount":3,"note":null}`, 1},
		{`"carol"`, `{"id":"O-1003","customer":"carol","amount":99,"note":null,"channel":"app"}`, 2},
	}
	if len(avro) != len(wantAvro) {
		t.Fatalf("eco-avro: %d messages, wanted %d", len(avro), len(wantAvro))
	}
	ids := map[int]int{}
	for i, w := range wantAvro {
		m := avro[i]
		ecoSameJSON(t, fmt.Sprintf("Avro value at offset %d", i), m.Value.Text, w.value)
		ecoSameJSON(t, fmt.Sprintf("Avro key at offset %d", i), m.Key.Text, w.key)
		if m.Value.Schema == nil || m.Value.Schema.Type != "AVRO" || m.Value.Schema.Subject != "eco-avro-value" || m.Value.Schema.Version != w.version || m.Value.Format != "json" {
			t.Errorf("Avro value at offset %d: schema %+v format %s", i, m.Value.Schema, m.Value.Format)
		} else {
			ids[w.version] = m.Value.Schema.ID
		}
		if m.Key.Schema == nil || m.Key.Schema.Subject != "eco-avro-key" || m.Key.Schema.Type != "AVRO" {
			t.Errorf("Avro key at offset %d: schema %+v", i, m.Key.Schema)
		}
	}
	t.Logf("fact: Avro, key and value, decoded to the JSON that was produced; the union [null, string] is shown as the plain value; schema ids %v", ids)
	if ids[1] == 0 || ids[2] == 0 || ids[1] == ids[2] {
		t.Errorf("the two versions of the schema share an identifier: %v", ids)
	}

	proto := r.messages("eco-proto", 0, "")
	wantProto := []string{`{"id":"P-1","amount":{"currency":"EUR","units":42}}`, `{"id":"P-2","amount":{"currency":"USD","units":7}}`}
	if len(proto) != 2 {
		t.Fatalf("eco-proto: %d messages", len(proto))
	}
	for i, w := range wantProto {
		ecoSameJSON(t, fmt.Sprintf("Protobuf value at offset %d", i), proto[i].Value.Text, w)
		if s := proto[i].Value.Schema; s == nil || s.Type != "PROTOBUF" || s.Subject != "eco-proto-value" || s.Version != 1 {
			t.Errorf("Protobuf value at offset %d: schema %+v", i, s)
		}
	}
	// The format that the real serializer writes: the magic byte, the identifier, the index of the message, the payload.
	raw := b.fetch("eco-proto", 0)[0].Value
	id := int(raw[1])<<24 | int(raw[2])<<16 | int(raw[3])<<8 | int(raw[4])
	if raw[0] != 0 || proto[0].Value.Schema == nil || id != proto[0].Value.Schema.ID || raw[5] != 0 {
		t.Errorf("the wire format of Protobuf is not the one Koncierge reads: % x", raw[:min(len(raw), 12)])
	}
	t.Logf("fact: Protobuf wire format written by kafka-protobuf-console-producer, as Koncierge reads it: byte 0 = %d (magic), bytes 1-4 = id %d, byte 5 = %d (the index array [0], written as the single byte 0 for the first message of the file), then the payload (% x...)", raw[0], id, raw[5], raw[6:min(len(raw), 12)])
	t.Logf("fact: Protobuf with a reference: eco-proto-value imports eco-common.proto, resolved through the registry to decode eco.Money")

	jsonMsgs := r.messages("eco-json", 0, "")
	wantJSON := []string{`{"session":"s-1","page":"/home","ms":120}`, `{"session":"s-2","page":"/cart","ms":45}`}
	if len(jsonMsgs) != 2 {
		t.Fatalf("eco-json: %d messages", len(jsonMsgs))
	}
	for i, w := range wantJSON {
		ecoSameJSON(t, fmt.Sprintf("JSON Schema value at offset %d", i), jsonMsgs[i].Value.Text, w)
		if s := jsonMsgs[i].Value.Schema; s == nil || s.Type != "JSON" || s.Subject != "eco-json-value" {
			t.Errorf("JSON Schema value at offset %d: schema %+v", i, s)
		}
	}

	// A search on a field name or a value of the decoded text finds the message (the bytes of Avro hold neither names nor text of Protobuf's).
	for _, q := range []struct {
		query, topic string
		offset       int64
	}{
		{"value=O-1003", "eco-avro", 2}, {"value=channel", "eco-avro", 2}, {"key=bob", "eco-avro", 1}, {"value=USD", "eco-proto", 1}, {"value=%2Fcart", "eco-json", 1},
	} {
		found := r.messages(q.topic, 0, q.query)
		if len(found) != 1 || found[0].Offset != q.offset {
			t.Errorf("search %s on %s: %d messages found, wanted offset %d", q.query, q.topic, len(found), q.offset)
		}
	}

	// An identifier the registry does not have: the bytes in hexadecimal, and the reason.
	unknown := r.messages("eco-unknown", 0, "")
	if len(unknown) != 1 || unknown[0].Value.Undecoded == "" || unknown[0].Value.Format != "binary" || unknown[0].Value.Text == "" || unknown[0].Value.Size != 9 {
		t.Errorf("an unknown identifier: %+v", unknown)
	} else {
		t.Logf("fact: an identifier that the registry does not have (9999) is shown in hexadecimal with the reason %q", unknown[0].Value.Undecoded)
	}

	// --- criterion 2: the subjects, versions, types, references and levels equal the API of the registry.
	status, rawNames := ecoHTTP(t, "GET", ecoRegistry+"/subjects", "", nil)
	var names []string
	if status != 200 || json.Unmarshal(rawNames, &names) != nil {
		t.Fatalf("subjects of the registry: %d %s", status, rawNames)
	}
	sort.Strings(names)
	var list struct {
		Total       int    `json:"total"`
		GlobalLevel string `json:"global_level"`
		Items       []ecoSubject
	}
	r.getJSON(r.path("/schemas?limit=500"), &list)
	var listed []string
	for _, it := range list.Items {
		listed = append(listed, it.Subject)
	}
	if !slices.Equal(listed, names) || list.Total != len(names) {
		t.Errorf("subjects: Koncierge lists %v, the registry %v", listed, names)
	}
	_, rawGlobal := ecoHTTP(t, "GET", ecoRegistry+"/config", "", nil)
	var global struct {
		Level string `json:"compatibilityLevel"`
	}
	json.Unmarshal(rawGlobal, &global)
	if list.GlobalLevel != global.Level {
		t.Errorf("global level: Koncierge says %q, the registry %q", list.GlobalLevel, global.Level)
	}
	for _, name := range names {
		var reg struct {
			Subject    string `json:"subject"`
			Version    int    `json:"version"`
			ID         int    `json:"id"`
			SchemaType string `json:"schemaType"`
			Schema     string `json:"schema"`
			References []struct {
				Name    string `json:"name"`
				Subject string `json:"subject"`
				Version int    `json:"version"`
			} `json:"references"`
		}
		_, rawLatest := ecoHTTP(t, "GET", ecoRegistry+"/subjects/"+name+"/versions/latest", "", nil)
		json.Unmarshal(rawLatest, &reg)
		if reg.SchemaType == "" {
			reg.SchemaType = "AVRO"
		}
		var regVersions []int
		_, rawVersions := ecoHTTP(t, "GET", ecoRegistry+"/subjects/"+name+"/versions", "", nil)
		json.Unmarshal(rawVersions, &regVersions)
		_, rawLevel := ecoHTTP(t, "GET", ecoRegistry+"/config/"+name+"?defaultToGlobal=true", "", nil)
		var level struct {
			Level string `json:"compatibilityLevel"`
		}
		json.Unmarshal(rawLevel, &level)

		var subj struct {
			Type       string `json:"type"`
			Versions   []int  `json:"versions"`
			Version    int    `json:"version"`
			ID         int    `json:"id"`
			References []struct {
				Name    string `json:"name"`
				Subject string `json:"subject"`
				Version int    `json:"version"`
			} `json:"references"`
			Level struct {
				Effective string `json:"effective"`
			} `json:"level"`
		}
		r.getJSON(r.path("/schemas/"+name), &subj)
		var item ecoSubject
		for _, it := range list.Items {
			if it.Subject == name {
				item = it
			}
		}
		if subj.Type != reg.SchemaType || item.Type != reg.SchemaType || subj.Version != reg.Version || item.Version != reg.Version || subj.ID != reg.ID || item.ID != reg.ID ||
			!slices.Equal(subj.Versions, regVersions) || subj.Level.Effective != level.Level || item.Level != level.Level {
			t.Errorf("subject %s: Koncierge %+v / %+v, the registry %+v versions %v level %q", name, item, subj, reg, regVersions, level.Level)
		}
		if len(subj.References) != len(reg.References) {
			t.Errorf("subject %s: %d references, the registry %d", name, len(subj.References), len(reg.References))
		}
		for i := range reg.References {
			if i < len(subj.References) && subj.References[i] != reg.References[i] {
				t.Errorf("subject %s reference %d: %+v, the registry %+v", name, i, subj.References[i], reg.References[i])
			}
		}
		var one struct {
			Schema    string `json:"schema"`
			Formatted string `json:"formatted"`
			Type      string `json:"type"`
		}
		r.getJSON(r.path("/schemas/"+name+"/versions/latest"), &one)
		if one.Schema != reg.Schema || one.Formatted == "" || one.Type != reg.SchemaType {
			t.Errorf("subject %s, last version: the schema is not the one of the registry", name)
		}
	}
	t.Logf("fact: %d subjects, their versions, types, references and levels read the same through Koncierge and through the registry", len(names))

	// The difference of two versions of an Avro subject names the field that was added.
	var v1, v2 struct {
		Formatted string `json:"formatted"`
	}
	r.getJSON(r.path("/schemas/eco-avro-value/versions/1"), &v1)
	r.getJSON(r.path("/schemas/eco-avro-value/versions/2"), &v2)
	var added []string
	old := strings.Split(v1.Formatted, "\n")
	for _, line := range strings.Split(v2.Formatted, "\n") {
		if !slices.Contains(old, line) {
			added = append(added, strings.TrimSpace(line))
		}
	}
	if !strings.Contains(strings.Join(added, " "), `"channel"`) || strings.Contains(strings.Join(added, " "), `"customer"`) {
		t.Errorf("the lines added from version 1 to version 2: %q", added)
	}
	t.Logf("fact: between the versions 1 and 2 of eco-avro-value, the lines added are %q", added)

	// From a topic: the subjects of its key and of its value.
	var ts struct {
		Items []struct {
			Role    string `json:"role"`
			Subject string `json:"subject"`
			Version int    `json:"version"`
		} `json:"items"`
	}
	r.getJSON(r.path("/topics/eco-avro/schemas"), &ts)
	if len(ts.Items) != 2 || ts.Items[0].Role != "key" || ts.Items[0].Subject != "eco-avro-key" || ts.Items[1].Role != "value" || ts.Items[1].Subject != "eco-avro-value" || ts.Items[1].Version != 2 {
		t.Errorf("the subjects of the topic: %+v", ts.Items)
	}
}

// --- criteria 3 and 4: the compatibility ----------------------------------------------------

type ecoCompat struct {
	Compatible bool     `json:"compatible"`
	Messages   []string `json:"messages"`
	Level      string   `json:"level"`
	Note       string   `json:"note"`
}

// test asks Koncierge whether a schema is compatible with the last version of a subject, and the registry itself.
func (r *ecoRun) testSchema(subject, typ, schema string, refs []map[string]any) (ecoCompat, ecoCompat) {
	r.t.Helper()
	body := map[string]any{"schema": schema, "type": typ}
	if len(refs) > 0 {
		body["references"] = refs
	}
	var kon ecoCompat
	status, raw := r.c.do("POST", r.path("/schemas/"+subject+"/compatibility"), body)
	if status != 200 || json.Unmarshal(raw, &kon) != nil {
		r.t.Fatalf("test of a schema on %s: %d %s", subject, status, raw)
	}
	reg := map[string]any{"schema": schema}
	if typ != "AVRO" {
		reg["schemaType"] = typ
	}
	if len(refs) > 0 {
		reg["references"] = refs
	}
	status, raw = ecoHTTP(r.t, "POST", ecoRegistry+"/compatibility/subjects/"+subject+"/versions/latest?verbose=true", ecoRegistryType, reg)
	var direct struct {
		Compatible bool     `json:"is_compatible"`
		Messages   []string `json:"messages"`
	}
	if status == 404 && ecoKarapace {
		// Karapace answers 404 (40402, "version -1 not found") on the last version of a subject that it does
		// not have, where Confluent says compatible: with nothing to be compared to, it is the same.
		return kon, ecoCompat{Compatible: true}
	}
	if status != 200 || json.Unmarshal(raw, &direct) != nil {
		r.t.Fatalf("the registry on the test of %s: %d %s", subject, status, raw)
	}
	return kon, ecoCompat{Compatible: direct.Compatible, Messages: direct.Messages}
}

func (r *ecoRun) versionsOf(subject string) []int {
	r.t.Helper()
	var v []int
	status, raw := ecoHTTP(r.t, "GET", ecoRegistry+"/subjects/"+subject+"/versions", "", nil)
	if status != 200 || json.Unmarshal(raw, &v) != nil {
		r.t.Fatalf("versions of %s: %d %s", subject, status, raw)
	}
	return v
}

// ownLevel gives the level set on a subject at the registry; empty when it follows the global one.
func (r *ecoRun) ownLevel(subject string) string {
	r.t.Helper()
	status, raw := ecoHTTP(r.t, "GET", ecoRegistry+"/config/"+subject, "", nil)
	if status == 404 {
		return ""
	}
	var out struct {
		Level string `json:"compatibilityLevel"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		r.t.Fatalf("level of %s: %d %s", subject, status, raw)
	}
	return out.Level
}

func (r *ecoRun) compatibility() {
	t := r.t
	t.Logf("--- criteria 3 and 4: the compatibility")
	before := map[string][]int{}
	for _, s := range []string{"eco-avro-value", "eco-proto-value", "eco-json-value"} {
		before[s] = r.versionsOf(s)
	}
	refs := []map[string]any{{"name": "eco-common.proto", "subject": "eco-common.proto", "version": 1}}

	kon, reg := r.testSchema("eco-avro-value", "AVRO", ecoAvroOk, nil)
	if !kon.Compatible || !reg.Compatible || len(kon.Messages) != 0 || kon.Level != "BACKWARD" {
		t.Errorf("a compatible Avro schema: Koncierge %+v, the registry %+v", kon, reg)
	}
	kon, reg = r.testSchema("eco-avro-value", "AVRO", ecoAvroNo, nil)
	if kon.Compatible || reg.Compatible || len(kon.Messages) == 0 || !reflect.DeepEqual(kon.Messages, reg.Messages) {
		t.Errorf("an incompatible Avro schema: Koncierge %+v, the registry %+v", kon, reg)
	}
	t.Logf("fact: an Avro schema with a field added without a default is refused by the registry at BACKWARD with: %q", kon.Messages)

	kon, reg = r.testSchema("eco-proto-value", "PROTOBUF", ecoPaymentOk, refs)
	if !kon.Compatible || !reg.Compatible {
		t.Errorf("a compatible Protobuf schema: Koncierge %+v, the registry %+v", kon, reg)
	}
	kon, reg = r.testSchema("eco-proto-value", "PROTOBUF", ecoPaymentNo, refs)
	if kon.Compatible || reg.Compatible || len(kon.Messages) == 0 || !reflect.DeepEqual(kon.Messages, reg.Messages) {
		t.Errorf("an incompatible Protobuf schema: Koncierge %+v, the registry %+v", kon, reg)
	}
	t.Logf("fact: a Protobuf field that changes type (string to int32), with its reference, is refused with: %q", kon.Messages)

	kon, reg = r.testSchema("eco-json-value", "JSON", ecoJSONNext, nil)
	if kon.Compatible != reg.Compatible || !reflect.DeepEqual(kon.Messages, reg.Messages) {
		t.Errorf("a JSON Schema with a property added: Koncierge %+v, the registry %+v", kon, reg)
	}
	t.Logf("fact: a JSON Schema with a property added is %s by the registry (%d reasons)", map[bool]string{true: "accepted", false: "refused"}[reg.Compatible], len(reg.Messages))

	// A subject the registry does not know: nothing to be compatible with.
	kon, _ = r.testSchema("eco-new-value", "AVRO", ecoAvroV1, nil)
	if !kon.Compatible || kon.Note != "new_subject" {
		t.Errorf("a new subject: %+v", kon)
	}
	// Nothing was registered by any of these tests.
	for s, v := range before {
		if now := r.versionsOf(s); !slices.Equal(now, v) {
			t.Errorf("%s had the versions %v, it has %v after the tests", s, v, now)
		}
	}
	if status, _ := ecoHTTP(t, "GET", ecoRegistry+"/subjects/eco-new-value/versions", "", nil); status != 404 {
		t.Errorf("a subject was made by a test of compatibility: %d", status)
	}
	t.Logf("fact: the tests of compatibility registered nothing (the versions of the subjects are the same, a new subject was not made)")

	// The level of a subject, changed by the action: the registry has it, and judges by it.
	incompatible := func(want bool, what string) {
		t.Helper()
		kon, reg := r.testSchema("eco-avro-value", "AVRO", ecoAvroNo, nil)
		if kon.Compatible != want || reg.Compatible != want {
			t.Errorf("%s: the schema with a field added without a default is compatible=%v for Koncierge, %v for the registry (wanted %v)", what, kon.Compatible, reg.Compatible, want)
		}
	}
	set := func(a action, wantOwn string) {
		t.Helper()
		p, _ := r.apply(a)
		if got := r.ownLevel("eco-avro-value"); got != wantOwn {
			t.Errorf("after %v the registry gives the level %q to eco-avro-value, wanted %q", a, got, wantOwn)
		}
		var subj struct {
			Level struct{ Subject, Effective string } `json:"level"`
		}
		r.getJSON(r.path("/schemas/eco-avro-value"), &subj)
		if subj.Level.Subject != wantOwn {
			t.Errorf("after %v Koncierge gives the level %q to eco-avro-value, wanted %q", a, subj.Level.Subject, wantOwn)
		}
		_ = p
	}
	set(action{"kind": "schema.compat", "subject": "eco-avro-value", "level": "NONE"}, "NONE")
	incompatible(true, "at the level NONE")
	set(action{"kind": "schema.compat", "subject": "eco-avro-value", "level": "FULL_TRANSITIVE"}, "FULL_TRANSITIVE")
	incompatible(false, "at the level FULL_TRANSITIVE")
	set(action{"kind": "schema.compat", "subject": "eco-avro-value", "reset": true}, "")
	incompatible(false, "after the level of the subject is removed")
	// The global level, then back.
	r.apply(action{"kind": "schema.compat", "level": "FORWARD"})
	status, raw := ecoHTTP(t, "GET", ecoRegistry+"/config", "", nil)
	if !strings.Contains(string(raw), `"FORWARD"`) {
		t.Errorf("the global level of the registry after the action: %d %s", status, raw)
	}
	var list struct {
		GlobalLevel string `json:"global_level"`
	}
	r.getJSON(r.path("/schemas?limit=1"), &list)
	if list.GlobalLevel != "FORWARD" {
		t.Errorf("Koncierge says the global level is %q after the action, wanted FORWARD", list.GlobalLevel)
	}
	r.apply(action{"kind": "schema.compat", "level": "BACKWARD"})
	t.Logf("fact: the levels of a subject (NONE, FULL_TRANSITIVE, removed) and the global level were changed by the action schema.compat and read back at the registry, which judged by them")

	// Without actions.enabled: refused, and the registry is not touched.
	for _, a := range []action{
		{"kind": "schema.compat", "subject": "eco-avro-value", "level": "NONE"},
		{"kind": "connector.pause", "connect": "eco", "connector": "eco-source"},
		{"kind": "topic.replay", "topic": "eco-avro", "target": "eco-avro"},
	} {
		if status, p := r.plan("eco-ro", a); status != 403 {
			t.Errorf("plan %v on a cluster that did not open actions: %d %+v", a["kind"], status, p)
		}
		if status, raw := r.c.do("POST", "/api/v1/clusters/eco-ro/actions/execute", a); status != 403 {
			t.Errorf("execute %v on a cluster that did not open actions: %d %s", a["kind"], status, raw)
		}
	}
	if got := r.ownLevel("eco-avro-value"); got != "" {
		t.Errorf("the registry has a level %q on eco-avro-value after refusals", got)
	}
}

// --- criteria 4 and 5: Kafka Connect ------------------------------------------------------

type ecoConnectorREST struct {
	Status struct {
		Connector struct {
			State string `json:"state"`
		} `json:"connector"`
		Tasks []struct {
			ID    int    `json:"id"`
			State string `json:"state"`
			Trace string `json:"trace"`
		} `json:"tasks"`
		Type string `json:"type"`
	} `json:"status"`
	Info struct {
		Config map[string]string `json:"config"`
		Type   string            `json:"type"`
	} `json:"info"`
}

// connectors reads the connectors from Connect itself.
func ecoConnectors(t *testing.T) map[string]ecoConnectorREST {
	t.Helper()
	status, raw := ecoHTTP(t, "GET", ecoConnect+"/connectors?expand=status&expand=info", "", nil)
	var out map[string]ecoConnectorREST
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("connectors of Connect: %d %s", status, raw)
	}
	return out
}

type ecoConnectorItem struct {
	Connect    string         `json:"connect"`
	Name       string         `json:"name"`
	Type       string         `json:"type"`
	Class      string         `json:"class"`
	State      string         `json:"state"`
	Health     string         `json:"health"`
	TaskStates map[string]int `json:"task_states"`
	Topics     []string       `json:"topics"`
	Group      string         `json:"group"`
}

func (r *ecoRun) connectList(query string) (items []ecoConnectorItem, counts map[string]int) {
	r.t.Helper()
	var out struct {
		Items  []ecoConnectorItem `json:"items"`
		Counts map[string]int     `json:"counts"`
	}
	r.getJSON(r.path("/connect"+query), &out)
	return out.Items, out.Counts
}

type ecoConnectorDetail struct {
	ecoConnectorItem
	Tasks []struct {
		ID    int    `json:"id"`
		State string `json:"state"`
		Trace string `json:"trace"`
	} `json:"tasks"`
	Config map[string]string `json:"config"`
}

func (r *ecoRun) connectDetail(name string) ecoConnectorDetail {
	r.t.Helper()
	var d ecoConnectorDetail
	r.getJSON(r.path("/connect/eco/"+name), &d)
	return d
}

func ecoSensitive(key string) bool {
	k := strings.ToLower(key)
	for _, w := range []string{"password", "secret", "token", "credential", "jaas"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// createConnector makes a connector through the REST API of Connect.
func (b *ecoBench) createConnector(name string, config map[string]string) {
	b.t.Helper()
	status, raw := ecoHTTP(b.t, "POST", ecoConnect+"/connectors", "application/json", map[string]any{"name": name, "config": config})
	if status != 201 {
		b.t.Fatalf("create connector %s: %d %s", name, status, raw)
	}
}

func ecoSourceConfig() map[string]string {
	return map[string]string{
		"connector.class": "org.apache.kafka.connect.file.FileStreamSourceConnector", "tasks.max": "1",
		"file": "/tmp/eco/source.txt", "topic": "eco-lines",
		"value.converter": "org.apache.kafka.connect.storage.StringConverter", "eco.source.password": ecoSecretSource,
	}
}

func ecoSinkConfig(file string) map[string]string {
	return map[string]string{
		"connector.class": "org.apache.kafka.connect.file.FileStreamSinkConnector", "tasks.max": "1",
		"topics": "eco-lines", "file": file,
		"value.converter": "org.apache.kafka.connect.storage.StringConverter", "eco.sink.token": ecoSecretSink,
	}
}

func (r *ecoRun) connectSeen() {
	t, b := r.t, r.b
	t.Logf("--- criterion 5: Kafka Connect, seen")
	// Koncierge has been running for a while with a Connect that has no connector.
	if items, _ := r.connectList(""); len(items) != 0 {
		t.Fatalf("connectors before any is made: %+v", items)
	}
	b.docker("", "exec", "connect-eco", "sh", "-c", `printf 'first line\nsecond line\n' > /tmp/eco/source.txt`)
	// A source whose file does not exist yet: it runs and produces nothing, so that the first reading
	// of Koncierge finds it with no topic.
	b.topic("eco-late-lines", 1)
	b.createConnector("eco-late-source", map[string]string{
		"connector.class": "org.apache.kafka.connect.file.FileStreamSourceConnector", "tasks.max": "1",
		"file": "/tmp/eco/late.txt", "topic": "eco-late-lines", "value.converter": "org.apache.kafka.connect.storage.StringConverter",
	})
	b.createConnector("eco-source", ecoSourceConfig())
	b.createConnector("eco-sink", ecoSinkConfig("/tmp/eco-sink/out.txt"))

	// What Connect says, Koncierge says: names, kinds, classes, states, tasks.
	waitFor(t, "Koncierge to list the three connectors running", 90*time.Second, func() bool {
		items, _ := r.connectList("")
		return len(items) == 3 && items[0].Health == "RUNNING" && items[1].Health == "RUNNING" && items[2].Health == "RUNNING"
	})
	items, counts := r.connectList("")
	rest := ecoConnectors(t)
	if len(rest) != len(items) {
		t.Errorf("Connect has %d connectors, Koncierge lists %d", len(rest), len(items))
	}
	for _, it := range items {
		want, ok := rest[it.Name]
		if !ok {
			t.Errorf("Koncierge lists %s, which Connect does not have", it.Name)
			continue
		}
		states := map[string]int{}
		for _, tk := range want.Status.Tasks {
			states[tk.State]++
		}
		if it.Type != want.Info.Type || it.Class != want.Info.Config["connector.class"] || it.State != want.Status.Connector.State || !reflect.DeepEqual(it.TaskStates, states) {
			t.Errorf("connector %s: Koncierge %+v, Connect %+v tasks %v", it.Name, it, want.Status.Connector, states)
		}
	}
	if counts["ALL"] != 3 || counts["RUNNING"] != 3 {
		t.Errorf("counts: %v", counts)
	}
	t.Logf("fact: %d connectors (two sources and a sink) listed with the type, class, state and task states that Connect %s gives", len(items), ecoConnectVersion(t))

	// The configuration: the same as Connect's but for the secrets, which are masked.
	for _, name := range []string{"eco-source", "eco-sink"} {
		d := r.connectDetail(name)
		want := rest[name].Info.Config
		for k, v := range want {
			switch {
			case ecoSensitive(k):
				if d.Config[k] == v || d.Config[k] == "" {
					t.Errorf("%s: the setting %s is %q in Koncierge, the secret is %q", name, k, d.Config[k], v)
				}
			case d.Config[k] != v:
				t.Errorf("%s: the setting %s is %q in Koncierge, %q at Connect", name, k, d.Config[k], v)
			}
		}
		if len(d.Config) != len(want) {
			t.Errorf("%s: %d settings, Connect has %d", name, len(d.Config), len(want))
		}
	}
	if status, raw := ecoHTTP(t, "GET", ecoConnect+"/connectors/eco-source/config", "", nil); status != 200 || !strings.Contains(string(raw), ecoSecretSource) {
		t.Errorf("Connect does not give the secret when asked (the search for it in Koncierge would prove nothing): %d", status)
	}
	t.Logf("fact: Connect gives the secrets of the settings in clear (%s=%s), Koncierge shows %q", "eco.source.password", "...", r.connectDetail("eco-source").Config["eco.source.password"])

	// A source that produced nothing when Koncierge read it first shows its topic once it has produced:
	// Connect lists the topics of a source only after its first record.
	if its, _ := r.connectList("?topic=eco-late-lines"); len(its) != 0 {
		t.Errorf("the source whose file does not exist has the topics %+v", its)
	}
	b.docker("", "exec", "connect-eco", "sh", "-c", `printf 'late line\n' > /tmp/eco/late.txt`)
	begin := time.Now()
	waitFor(t, "the topic of the late source", 90*time.Second, func() bool {
		its, _ := r.connectList("?topic=eco-late-lines")
		return len(its) == 1 && its[0].Name == "eco-late-source"
	})
	t.Logf("fact: a source that had produced nothing when Koncierge read it first shows its topic %v after its first record (Connect lists the topics of a source only once it has written)", time.Since(begin).Round(time.Second))

	// The topics of the other source, which has produced, and the group of the sink, which consumes them.
	begin = time.Now()
	waitFor(t, "the topic of the source", 150*time.Second, func() bool {
		its, _ := r.connectList("?topic=eco-lines")
		return len(its) == 2
	})
	t.Logf("fact: the source and the sink show their topic eco-lines %v after the last connector was made", time.Since(begin).Round(time.Second))
	waitFor(t, "the group of the sink", 90*time.Second, func() bool {
		its, _ := r.connectList("?state=RUNNING")
		for _, it := range its {
			if it.Name == "eco-sink" && it.Group == "connect-eco-sink" {
				return true
			}
		}
		return false
	})
	if status := r.c.get(r.path("/groups/connect-eco-sink"), nil); status != 200 {
		t.Errorf("the group connect-eco-sink: %d", status)
	}
	// The sink really writes: the lines of the source arrive in its file.
	waitFor(t, "the sink to write the lines", 60*time.Second, func() bool {
		out, err := exec.Command("docker", "exec", "connect-eco", "cat", "/tmp/eco-sink/out.txt").CombinedOutput()
		return err == nil && strings.Contains(string(out), "first line") && strings.Contains(string(out), "second line")
	})
	t.Logf("fact: the source reads /tmp/eco/source.txt, the sink writes it to /tmp/eco-sink/out.txt: the connectors really work")
}

// issue is what the problems of a cluster say of a connector.
type ecoIssue struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
	Detail   string `json:"detail"`
	Counts   struct {
		FailedTasks int `json:"failed_tasks"`
	} `json:"counts"`
}

func (r *ecoRun) issues() []ecoIssue {
	r.t.Helper()
	var out struct {
		Items []ecoIssue `json:"items"`
	}
	r.getJSON(r.path("/issues"), &out)
	return out.Items
}

func (r *ecoRun) issueOf(kind, subject string) *ecoIssue {
	for _, it := range r.issues() {
		if it.Kind == kind && it.Subject == subject {
			return &it
		}
	}
	return nil
}

type ecoEvent struct {
	Type     string          `json:"type"`
	Severity string          `json:"severity"`
	Subject  string          `json:"subject"`
	Details  json.RawMessage `json:"details"`
}

func (r *ecoRun) events(types string) []ecoEvent {
	r.t.Helper()
	var out struct {
		Items []ecoEvent `json:"items"`
	}
	r.getJSON(r.path("/events?limit=100&types="+types), &out)
	return out.Items
}

// restTaskState gives the state of a task at Connect.
func ecoTaskState(t *testing.T, connector string, task int) string {
	t.Helper()
	rest := ecoConnectors(t)
	for _, tk := range rest[connector].Status.Tasks {
		if tk.ID == task {
			return tk.State
		}
	}
	return ""
}

// connectFails breaks the sink for real and checks what Koncierge makes of it.
func (r *ecoRun) connectFails() {
	t := r.t
	t.Logf("--- criteria 4 and 5: Kafka Connect, a task that fails")
	// A real failure: the sink is pointed to a folder that does not exist, and its task fails to start.
	cfg := ecoConnectors(t)["eco-sink"].Info.Config
	cfg["file"] = "/tmp/eco-gone/out.txt"
	if status, raw := ecoHTTP(t, "PUT", ecoConnect+"/connectors/eco-sink/config", "application/json", cfg); status != 200 {
		t.Fatalf("point the sink to a missing folder: %d %s", status, raw)
	}
	waitFor(t, "the task of the sink to fail at Connect", 60*time.Second, func() bool { return ecoTaskState(t, "eco-sink", 0) == "FAILED" })
	t.Logf("fact: a FileStream sink pointed to a folder that does not exist has its task FAILED at the start, the connector itself staying %s", ecoConnectors(t)["eco-sink"].Status.Connector.State)

	// Koncierge sees it: the route of the connector reads Connect and brings the lists up to date.
	waitFor(t, "Koncierge to show the task failed", 60*time.Second, func() bool {
		d := r.connectDetail("eco-sink")
		return len(d.Tasks) == 1 && d.Tasks[0].State == "FAILED" && d.Health == "FAILED"
	})
	d := r.connectDetail("eco-sink")
	if !strings.Contains(d.Tasks[0].Trace, "eco-gone") {
		t.Errorf("the trace of the task does not say the cause: %.300s", d.Tasks[0].Trace)
	}
	if items, counts := r.connectList("?state=FAILED"); len(items) != 1 || items[0].Name != "eco-sink" || counts["FAILED"] != 1 {
		t.Errorf("the failed connectors: %+v %v", items, counts)
	}
	waitFor(t, "the problem connector_failed", 60*time.Second, func() bool { return r.issueOf("connector_failed", "eco/eco-sink") != nil })
	iss := r.issueOf("connector_failed", "eco/eco-sink")
	if iss.Severity != "warn" || iss.Counts.FailedTasks != 1 || !strings.Contains(iss.Detail, "eco-gone") {
		t.Errorf("the problem: %+v", iss)
	}
	t.Logf("fact: the problem connector_failed (%s) says: %.140s", iss.Severity, iss.Detail)
	waitFor(t, "the event connector.failed", 60*time.Second, func() bool { return len(r.events("connector.failed")) > 0 })
	if ev := r.events("connector.failed"); len(ev) != 1 || ev[0].Subject != "eco/eco-sink" || ev[0].Severity != "warn" {
		t.Errorf("the events: %+v", ev)
	}
}

// connectPauses pauses, resumes and restarts a healthy connector, read back at Connect.
func (r *ecoRun) connectPauses() {
	t := r.t
	t.Logf("--- criterion 5: Kafka Connect, pause, resume, restart")
	waitState := func(what, state string) {
		t.Helper()
		waitFor(t, what, 60*time.Second, func() bool {
			c := ecoConnectors(t)["eco-source"]
			return c.Status.Connector.State == state && len(c.Status.Tasks) == 1 && c.Status.Tasks[0].State == state
		})
	}
	status, p := r.plan("eco", action{"kind": "connector.pause", "connect": "eco", "connector": "eco-source"})
	if status != 200 || p.Kind != "connector.pause" || p.Destructive || len(p.Blockers) != 0 {
		t.Errorf("the plan of a pause: %d %+v", status, p)
	}
	r.apply(action{"kind": "connector.pause", "connect": "eco", "connector": "eco-source"})
	waitState("eco-source paused at Connect", "PAUSED")
	waitFor(t, "Koncierge to show eco-source paused", 60*time.Second, func() bool { return r.connectDetail("eco-source").Health == "PAUSED" })
	r.apply(action{"kind": "connector.resume", "connect": "eco", "connector": "eco-source"})
	waitState("eco-source running again at Connect", "RUNNING")
	r.apply(action{"kind": "connector.restart", "connect": "eco", "connector": "eco-source", "include_tasks": true})
	waitState("eco-source running after its restart", "RUNNING")
	waitFor(t, "Koncierge to show eco-source running", 60*time.Second, func() bool { return r.connectDetail("eco-source").Health == "RUNNING" })
	if s, plan := r.plan("eco", action{"kind": "connector.restart", "connect": "eco", "connector": "eco-source", "include_tasks": true, "only_failed": true}); s != 200 || !plan.blockedBy("nothing_failed") {
		t.Errorf("a restart of the failed tasks of a connector that has none: %d %+v", s, plan.Blockers)
	}
	t.Logf("fact: pause, resume and restart of the connector with its tasks were read back at Connect (PAUSED/PAUSED, then RUNNING/RUNNING)")
}

// connectHeals waits for the notification of the failure, mends the cause outside Koncierge,
// restarts the task by the action and checks that everything comes back.
func (r *ecoRun) connectHeals() {
	t, b := r.t, r.b
	t.Logf("--- criteria 4 and 5: Kafka Connect, the alert, the restart of a task")
	begin := time.Now()
	waitFor(t, "the webhook to receive the start of connector_failed", 150*time.Second, func() bool { return r.hooks.has("connector_failed", "start", "eco/eco-sink") })
	t.Logf("fact: the webhook received connector_failed for eco/eco-sink %v later (the alerts look at the problems every 30 s)", time.Since(begin).Round(time.Second))

	b.docker("", "exec", "connect-eco", "mkdir", "-p", "/tmp/eco-gone")
	r.apply(action{"kind": "task.restart", "connect": "eco", "connector": "eco-sink", "task": 0})
	waitFor(t, "the task of the sink running again at Connect", 60*time.Second, func() bool { return ecoTaskState(t, "eco-sink", 0) == "RUNNING" })
	// The sink had written the first two lines before it was broken: a line produced now is what it writes.
	b.docker("", "exec", "connect-eco", "sh", "-c", `printf 'third line\n' >> /tmp/eco/source.txt`)
	waitFor(t, "the sink to write the line produced after its restart", 60*time.Second, func() bool {
		out, err := exec.Command("docker", "exec", "connect-eco", "cat", "/tmp/eco-gone/out.txt").CombinedOutput()
		return err == nil && strings.Contains(string(out), "third line")
	})
	t.Logf("fact: a task restarted by Koncierge once its cause was mended runs again, and the sink writes the line produced after")
	waitFor(t, "the problem to be over", 60*time.Second, func() bool { return r.issueOf("connector_failed", "eco/eco-sink") == nil })
	waitFor(t, "the event connector.recovered", 60*time.Second, func() bool { return len(r.events("connector.recovered")) > 0 })
	if d := r.connectDetail("eco-sink"); d.Health != "RUNNING" {
		t.Errorf("the sink after its restart: %+v", d.ecoConnectorItem)
	}
}

// --- criterion 6: the replay -----------------------------------------------------------------

type ecoJob struct {
	ID             int64  `json:"id"`
	State          string `json:"state"`
	Reason         string `json:"reason"`
	Partitions     int    `json:"partitions"`
	PartitionsDone int    `json:"partitions_done"`
	Messages       int64  `json:"messages"`
	Bytes          int64  `json:"bytes"`
	DoneMessages   int64  `json:"done_messages"`
	DoneBytes      int64  `json:"done_bytes"`
}

func (r *ecoRun) job(id int64) ecoJob {
	r.t.Helper()
	var out struct {
		Job ecoJob `json:"job"`
	}
	r.getJSON(r.path(fmt.Sprintf("/replays/%d", id)), &out)
	return out.Job
}

// ecoReplayView is the part of the preview of a replay that the test reads.
type ecoReplayView struct {
	Keep       bool  `json:"keep_partitions"`
	Limit      int   `json:"limit"`
	Messages   int64 `json:"messages"`
	Bytes      int64 `json:"bytes"`
	Partitions []struct {
		Partition int32 `json:"partition"`
		From      int64 `json:"from"`
		Until     int64 `json:"until"`
		Messages  int64 `json:"messages"`
	} `json:"partitions"`
	Groups []string `json:"groups"`
}

// startReplay previews a replay and runs it with the name of the target typed again.
func (r *ecoRun) startReplay(a action) (int64, ecoReplayView) {
	r.t.Helper()
	p, raw := r.apply(a)
	var view ecoReplayView
	if err := json.Unmarshal(p.After, &view); err != nil {
		r.t.Fatalf("the preview of a replay: %v %s", err, p.After)
	}
	var res struct {
		Result struct {
			Replay int64 `json:"replay"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &res) != nil || res.Result.Replay == 0 {
		r.t.Fatalf("no replay in %s", raw)
	}
	return res.Result.Replay, view
}

// endOf waits for a replay to leave the running state and gives it.
func (r *ecoRun) endOf(id int64) ecoJob {
	r.t.Helper()
	var j ecoJob
	waitFor(r.t, fmt.Sprintf("the replay %d to end", id), 4*time.Minute, func() bool {
		j = r.job(id)
		return j.State != "running"
	})
	return j
}

func (r *ecoRun) waitTopics(names ...string) {
	r.t.Helper()
	for _, n := range names {
		waitFor(r.t, "Koncierge to know the topic "+n, 60*time.Second, func() bool { return r.c.get(r.path("/topics/"+n), nil) == 200 })
	}
}

// ecoOrigin is the header that a replay adds to each message.
type ecoOrigin struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
	Timestamp int64  `json:"timestamp"`
}

func ecoOriginOf(t *testing.T, rec *kgo.Record) ecoOrigin {
	t.Helper()
	for i := len(rec.Headers) - 1; i >= 0; i-- {
		if rec.Headers[i].Key == "koncierge-replay" {
			var o ecoOrigin
			if err := json.Unmarshal(rec.Headers[i].Value, &o); err != nil {
				t.Fatalf("the header of the replay: %v %s", err, rec.Headers[i].Value)
			}
			return o
		}
	}
	t.Fatalf("no header koncierge-replay on %s/%d@%d", rec.Topic, rec.Partition, rec.Offset)
	return ecoOrigin{}
}

func (r *ecoRun) replays() {
	t, b := r.t, r.b
	t.Logf("--- criterion 6: the replay")
	b.topic("eco-rp-src", 3)
	b.topic("eco-rp-dst", 3)
	b.topic("eco-rp-dst2", 2)
	b.topic("eco-rp-java", 2)
	b.fill("eco-rp-src", 3, 200, 0)
	r.waitTopics("eco-rp-src", "eco-rp-dst", "eco-rp-dst2")

	keep := func(rec *kgo.Record) bool { return bytes.Contains(rec.Value, []byte(`"kind":"keep"`)) }

	// --- the same number of partitions: each message lands on its partition, identical.
	id, view := r.startReplay(action{"kind": "topic.replay", "topic": "eco-rp-src", "target": "eco-rp-dst", "value": `"kind":"keep"`})
	if view.Messages != 300 || len(view.Partitions) != 3 || !view.Keep || view.Limit != 100000 || view.Bytes == 0 {
		t.Errorf("the preview: %+v", view)
	}
	job := r.endOf(id)
	if job.State != "done" || job.Messages != 300 || job.DoneMessages != 300 || job.PartitionsDone != 3 || job.DoneBytes != job.Bytes {
		t.Errorf("the replay: %+v", job)
	}
	var total int
	for p := range int32(3) {
		src, dst := b.fetch("eco-rp-src", p), b.fetch("eco-rp-dst", p)
		var want []*kgo.Record
		for _, rec := range src {
			if keep(rec) {
				want = append(want, rec)
			}
		}
		total += len(dst)
		ecoCompareReplay(t, "eco-rp-src", p, want, dst, true)
	}
	if total != 300 || b.total("eco-rp-src") != 600 {
		t.Errorf("%d messages in the target, %d in the source", total, b.total("eco-rp-src"))
	}
	t.Logf("fact: a replay of 300 filtered messages (of 600) arrived as 300 messages, key, value and both headers byte for byte, plus the header koncierge-replay with the topic, partition, offset and timestamp of the original, on the same partition, in the order of the source (read back by a client of its own)")

	// The same, read by the tool of Kafka: the keys, the values, the headers as it prints them.
	out := b.kafkaTool("", "kafka-console-consumer.sh", "--topic", "eco-rp-dst", "--partition", "1", "--offset", "earliest", "--max-messages", "100", "--timeout-ms", "30000",
		"--property", "print.offset=true", "--property", "print.headers=true", "--property", "print.key=true", "--property", "key.separator=|")
	var tooled int
	var wantOne []*kgo.Record
	for _, rec := range b.fetch("eco-rp-src", 1) {
		if keep(rec) {
			wantOne = append(wantOne, rec)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 4 || !strings.HasPrefix(f[0], "Offset:") {
			continue
		}
		if tooled >= len(wantOne) {
			t.Fatalf("the tool prints more than %d messages", len(wantOne))
		}
		src := wantOne[tooled]
		origin := fmt.Sprintf(`koncierge-replay:{"topic":"eco-rp-src","partition":1,"offset":%d,"timestamp":%d}`, src.Offset, src.Timestamp.UnixMilli())
		if f[0] != fmt.Sprintf("Offset:%d", tooled) || f[2] != string(src.Key) || f[3] != string(src.Value) || !strings.Contains(f[1], "trace:"+string(src.Headers[0].Value)) || !strings.HasSuffix(f[1], origin) {
			t.Fatalf("message %d for kafka-console-consumer.sh:\n  %s\nwas %s %s %s", tooled, line, src.Key, src.Value, origin)
		}
		tooled++
	}
	if tooled != 100 {
		t.Errorf("kafka-console-consumer.sh read %d messages of the partition 1, wanted 100:\n%.600s", tooled, out)
	}
	t.Logf("fact: kafka-console-consumer.sh prints the same 100 messages of the partition 1, with the header koncierge-replay as the last of its headers")

	// --- another number of partitions: the key decides, as the default partitioner of Java does.
	var lines []string
	for p := range 3 {
		for k := range 5 {
			lines = append(lines, fmt.Sprintf("k%d-%d|v", p, k))
		}
	}
	b.kafkaTool(strings.Join(lines, "\n")+"\n", "kafka-console-producer.sh", "--topic", "eco-rp-java", "--property", "parse.key=true", "--property", "key.separator=|")
	java := map[string]int32{}
	for q := range int32(2) {
		for _, rec := range b.fetch("eco-rp-java", q) {
			java[string(rec.Key)] = q
		}
	}
	if len(java) != 15 {
		t.Fatalf("the Java producer placed %d keys of 15", len(java))
	}
	id2, view2 := r.startReplay(action{"kind": "topic.replay", "topic": "eco-rp-src", "target": "eco-rp-dst2", "value": `"kind":"keep"`})
	if view2.Keep || view2.Messages != 300 {
		t.Errorf("the preview into another number of partitions: %+v", view2)
	}
	if j := r.endOf(id2); j.State != "done" || j.DoneMessages != 300 {
		t.Errorf("the replay into 2 partitions: %+v", j)
	}
	moved, last := 0, map[[2]int32]int64{}
	for q := range int32(2) {
		for _, rec := range b.fetch("eco-rp-dst2", q) {
			moved++
			if want := java[string(rec.Key)]; rec.Partition != q || want != q {
				t.Fatalf("the key %s is on the partition %d after the replay, the Java producer puts it on %d", rec.Key, q, want)
			}
			o := ecoOriginOf(t, rec)
			if prev, ok := last[[2]int32{o.Partition, q}]; ok && o.Offset <= prev {
				t.Fatalf("the messages of the partition %d of the source are out of order on the partition %d of the target: %d after %d", o.Partition, q, o.Offset, prev)
			}
			last[[2]int32{o.Partition, q}] = o.Offset
		}
	}
	if moved != 300 {
		t.Errorf("%d messages in eco-rp-dst2", moved)
	}
	t.Logf("fact: into a topic of 2 partitions the 15 keys land where the default partitioner of the Java producer puts them (kafka-console-producer.sh), and the messages of a partition of the source keep their order")

	// --- the ceiling: more than 100,000 messages is refused, nothing is written.
	b.topic("eco-rp-big", 3)
	b.topic("eco-rp-cap", 3)
	b.fill("eco-rp-big", 3, 33500, 0)
	r.waitTopics("eco-rp-big", "eco-rp-cap")
	begin := time.Now()
	status, plan := r.plan("eco", action{"kind": "topic.replay", "topic": "eco-rp-big", "target": "eco-rp-cap"})
	if status != 200 || !plan.blockedBy("replay_too_large") {
		t.Errorf("the plan of %d messages: %d %+v", b.total("eco-rp-big"), status, plan.Blockers)
	}
	t.Logf("fact: the preview of a replay of %d messages is refused (replay_too_large) after %v: it stops counting when the ceiling is passed", b.total("eco-rp-big"), time.Since(begin).Round(100*time.Millisecond))
	if status, raw := r.execute("eco", action{"kind": "topic.replay", "topic": "eco-rp-big", "target": "eco-rp-cap"}, plan); status < 400 {
		t.Errorf("the execution of a plan that is blocked: %d %s", status, raw)
	}
	if n := b.total("eco-rp-cap"); n != 0 {
		t.Errorf("the target holds %d messages after a refusal", n)
	}

	// --- the cancellation: the production stops.
	var cancelled bool
	for attempt := 1; attempt <= 4 && !cancelled; attempt++ {
		target := fmt.Sprintf("eco-rp-cancel-%d", attempt)
		b.topic(target, 3)
		r.waitTopics(target)
		id, view := r.startReplay(action{"kind": "topic.replay", "topic": "eco-rp-big", "target": target, "only": []int32{0, 1}})
		var j ecoJob
		waitFor(t, "the replay to acknowledge a first lot", 2*time.Minute, func() bool {
			j = r.job(id)
			return j.State != "running" || j.DoneMessages > 0
		})
		if j.State != "running" {
			t.Logf("fact: the replay %d of %d messages ended before it could be cancelled (attempt %d)", id, view.Messages, attempt)
			continue
		}
		if status, raw := r.c.do("POST", r.path(fmt.Sprintf("/replays/%d/cancel", id)), nil); status/100 != 2 {
			if j = r.job(id); j.State == "done" {
				continue
			}
			t.Fatalf("cancel: %d %s", status, raw)
		}
		j = r.endOf(id)
		if j.State == "done" {
			continue
		}
		cancelled = true
		first := b.total(target)
		time.Sleep(3 * time.Second)
		if again := b.total(target); again != first {
			t.Errorf("the target went from %d to %d messages after the cancellation", first, again)
		}
		if j.State != "cancelled" || first >= view.Messages || first < j.DoneMessages {
			t.Errorf("the cancelled replay: %+v, %d messages in the target of %d planned", j, first, view.Messages)
		}
		t.Logf("fact: a replay of %d messages cancelled after %d acknowledged: the target holds %d messages and no more 3 s later", view.Messages, j.DoneMessages, first)
	}
	if !cancelled {
		t.Errorf("no replay could be cancelled before it ended")
	}
}

// ecoCompareReplay requires that the messages of a partition of a target are the ones of the
// source that were kept, in their order, with the headers of the original and the header of the replay.
func ecoCompareReplay(t *testing.T, source string, partition int32, want, got []*kgo.Record, samePartition bool) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("partition %d: %d messages in the target, wanted %d", partition, len(got), len(want))
		return
	}
	for i, w := range want {
		g := got[i]
		if !bytes.Equal(g.Key, w.Key) || !bytes.Equal(g.Value, w.Value) {
			t.Fatalf("partition %d, message %d: %q %q, was %q %q", partition, i, g.Key, g.Value, w.Key, w.Value)
		}
		if len(g.Headers) != len(w.Headers)+1 {
			t.Fatalf("partition %d, message %d: %d headers, was %d", partition, i, len(g.Headers), len(w.Headers))
		}
		for j, h := range w.Headers {
			if g.Headers[j].Key != h.Key || !bytes.Equal(g.Headers[j].Value, h.Value) {
				t.Fatalf("partition %d, message %d, header %d: %q=%x, was %q=%x", partition, i, j, g.Headers[j].Key, g.Headers[j].Value, h.Key, h.Value)
			}
		}
		o := ecoOriginOf(t, g)
		if o != (ecoOrigin{Topic: source, Partition: w.Partition, Offset: w.Offset, Timestamp: w.Timestamp.UnixMilli()}) {
			t.Fatalf("partition %d, message %d: header of the replay %+v, the original is %s/%d@%d at %d", partition, i, o, source, w.Partition, w.Offset, w.Timestamp.UnixMilli())
		}
		if samePartition && g.Partition != w.Partition {
			t.Fatalf("message %d went from the partition %d to %d", i, w.Partition, g.Partition)
		}
		if g.Timestamp.Before(w.Timestamp) {
			t.Fatalf("partition %d, message %d: written at %v, before the original (%v)", partition, i, g.Timestamp, w.Timestamp)
		}
	}
}

// --- koncierge check, and the registry that stops -------------------------------------------------

func (r *ecoRun) checkAndRegistryDown() {
	t, b := r.t, r.b
	t.Logf("--- koncierge check, and a registry that stops")
	cfg := filepath.Join(t.TempDir(), "check.yaml")
	if err := os.WriteFile(cfg, []byte("clusters:\n"+ecoCluster("eco", "{enabled: false}")), 0o600); err != nil {
		t.Fatal(err)
	}
	var names []string
	_, rawNames := ecoHTTP(t, "GET", ecoRegistry+"/subjects", "", nil)
	json.Unmarshal(rawNames, &names)
	out, err := exec.Command(binary, "check", "-config", cfg).CombinedOutput()
	t.Logf("koncierge check:\n%s", out)
	registryLine := regexp.MustCompile(fmt.Sprintf(`(?m)^  ok +schema registry +version %s, %d subjects \(`, regexp.QuoteMeta(ecoRegistryVersion(t)), len(names)))
	if ecoKarapace { // no route that says the version (404 on /v1/metadata/version): the line has the subjects only
		registryLine = regexp.MustCompile(fmt.Sprintf(`(?m)^  ok +schema registry +%d subjects \(`, len(names)))
	}
	connectLine := regexp.MustCompile(fmt.Sprintf(`(?m)^  ok +connect eco +version %s, 3 connectors \(`, regexp.QuoteMeta(ecoConnectVersion(t))))
	if err != nil || !registryLine.Match(out) || !connectLine.Match(out) {
		t.Errorf("koncierge check does not say the registry and Connect answer (%v)", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "schema registry") || strings.Contains(line, "connect eco") {
			t.Logf("fact: koncierge check: %s", strings.TrimSpace(line))
		}
	}

	// The registry stops: a message whose schema was never read is shown in hexadecimal with the reason, nothing fails.
	b.docker("", "stop", ecoRegistryContainer)
	begin := time.Now()
	late := r.messages("eco-avro-late", 0, "")
	if len(late) != 2 || late[0].Value.Undecoded == "" || late[0].Value.Format != "binary" || late[0].Value.Text == "" {
		t.Errorf("the messages whose schema the registry cannot give: %+v", late)
	} else {
		t.Logf("fact: with the registry stopped, a message whose schema was never read is shown in hexadecimal after %v, with the reason %.200q", time.Since(begin).Round(100*time.Millisecond), late[0].Value.Undecoded)
	}
	// What was read before is still decoded: the schemas are immutable and kept.
	if again := r.messages("eco-avro", 0, ""); len(again) != 3 || again[0].Value.Schema == nil {
		t.Errorf("a message whose schema was read before the registry stopped: %+v", again)
	}
	status, raw := r.c.do("GET", r.path("/schemas?limit=5"), nil)
	t.Logf("fact: the list of the subjects with the registry stopped: HTTP %d %.120s", status, raw)
	out, err = exec.Command(binary, "check", "-config", cfg).CombinedOutput()
	t.Logf("koncierge check, the registry stopped:\n%s", out)
	if err == nil || !regexp.MustCompile(`(?m)^  failed +schema registry +Schema Registry: no address answers`).Match(out) || !connectLine.Match(out) {
		t.Errorf("koncierge check does not say that the registry does not answer, and Connect does (%v)", err)
	}
}

// --- the secrets, the audit, the notifications ----------------------------------------------------

func (r *ecoRun) noLeaks() {
	t := r.t
	t.Logf("--- criterion 5: no secret anywhere, the audit, the end of the alert")
	begin := time.Now()
	waitFor(t, "the webhook to receive the end of connector_failed", 150*time.Second, func() bool { return r.hooks.has("connector_failed", "end", "eco/eco-sink") })
	t.Logf("fact: the webhook received the end of connector_failed %v after the checks that followed the restart", time.Since(begin).Round(time.Second))

	var trail []struct {
		Action  string          `json:"action"`
		Target  string          `json:"target"`
		Details json.RawMessage `json:"details"`
	}
	r.getJSON("/api/v1/audit?cluster=eco&limit=500", &trail)
	seen := map[string]int{}
	for _, e := range trail {
		seen[e.Action]++
	}
	t.Logf("fact: the audit holds %d entries: %v", len(trail), seen)
	for action, n := range map[string]int{"action.schema.compat": 5, "action.connector.pause": 1, "action.connector.resume": 1, "action.connector.restart": 1, "action.task.restart": 1, "action.topic.replay": 3, "replay.done": 2, "replay.cancelled": 1} {
		if seen[action] < n {
			t.Errorf("the audit holds %d entries %s, wanted %d at least", seen[action], action, n)
		}
	}
	for _, path := range []string{r.path("/connect"), r.path("/connect/eco/eco-source"), r.path("/connect/eco/eco-sink"), r.path("/issues"), r.path("/events?limit=500"), "/api/v1/alerts"} {
		r.getJSON(path, nil)
	}

	secrets := []string{ecoSecretSource, ecoSecretSink}
	r.tap.mu.Lock()
	for _, resp := range r.tap.seen {
		for _, secret := range secrets {
			if bytes.Contains(resp.body, []byte(secret)) {
				t.Errorf("a secret of Connect is in the answer to %s %s", resp.method, resp.path)
			}
		}
	}
	t.Logf("fact: %d responses of the API read", len(r.tap.seen))
	r.tap.mu.Unlock()
	r.hooks.mu.Lock()
	for _, body := range r.hooks.body {
		for _, secret := range secrets {
			if bytes.Contains(body, []byte(secret)) {
				t.Errorf("a secret of Connect is in a notification: %.200s", body)
			}
		}
	}
	t.Logf("fact: %d notifications of the webhook read", len(r.hooks.body))
	r.hooks.mu.Unlock()

	// The files and the log, with Koncierge stopped.
	r.s.cmd.Process.Kill()
	r.s.cmd.Wait()
	hits, files, size := scanFor(r.s.dataDir, secrets)
	t.Logf("fact: %d files of the data directory read (%d bytes)", files, size)
	if files == 0 {
		t.Errorf("no file in the data directory %s", r.s.dataDir)
	}
	if len(hits) > 0 {
		t.Errorf("secrets of Connect in the files: %v", hits)
	}
	logged := r.s.log.String()
	for _, secret := range secrets {
		if strings.Contains(logged, secret) {
			t.Errorf("a secret of Connect is in the log of Koncierge")
		}
	}
	t.Logf("fact: %d bytes of log read", len(logged))
	// The search finds what is there.
	probe := t.TempDir()
	os.WriteFile(filepath.Join(probe, "x-wal"), []byte("..."+ecoSecretSink+"..."), 0o600)
	if hits, _, _ := scanFor(probe, secrets); len(hits) != 1 {
		t.Errorf("the search of the files does not find a secret that is there: %v", hits)
	}
}
