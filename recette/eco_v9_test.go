//go:build bench

package recette

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

// The trials of the v9 on the mini-bench of the ecosystem (banc-consoles/eco, plus
// compose-v9.yaml): a Schema Registry on https with a basic authentication, Kafka Connect with two
// workers, Protobuf messages whose index in their file is not 0, and the replay of a log whose last
// message is cancelled behind a transaction that is still open. The oracles are the ecosystem itself:
// the REST API of the registry and of each worker of Connect asked without Koncierge, the serializer
// of Confluent (Java) that writes the messages, and Kafka.

const (
	ecoRegistryTLS = "https://localhost:28584"
	ecoConnect2    = "http://127.0.0.1:28586"
	ecoComposeV9   = "../banc-consoles/eco/compose-v9.yaml"
)

// ecoV9Down removes what the trials start on top of the bench, and the bench with it.
func ecoV9Down(dir string) {
	cmd := exec.Command("docker", "compose", "-f", ecoCompose, "-f", ecoComposeV9, "down", "-v", "--remove-orphans")
	if dir == "" {
		dir = os.TempDir()
	}
	cmd.Env = append(os.Environ(), "KC_V9_DIR="+dir)
	cmd.Run()
}

// ecoFiles are the certificates, the file of users and the JAAS file that the secure registry reads.
type ecoFiles struct {
	dir      string
	password string // the password of the account of Koncierge at the registry, a value made for the run
	caPEM    []byte
}

// ecoV9Files makes them: a CA of the run, the certificate of the registry (localhost, 127.0.0.1 and
// its name in the network of the bench) in a PKCS12 keystore, a trust store for the Java tools, the
// account of Koncierge at the registry, and the password files that Koncierge reads.
func ecoV9Files(t *testing.T) *ecoFiles {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string, data []byte) {
		t.Helper()
		must(os.WriteFile(filepath.Join(dir, name), data, 0o644))
	}
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	caTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "koncierge-eco-ca"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	must(err)
	ca, err := x509.ParseCertificate(caDER)
	must(err)
	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	srvTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(48 * time.Hour),
		DNSNames: []string{"localhost", "registry-eco-tls"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTemplate, ca, &srvKey.PublicKey, caKey)
	must(err)
	srv, err := x509.ParseCertificate(srvDER)
	must(err)
	keystore, err := pkcs12.Modern.Encode(srvKey, srv, []*x509.Certificate{ca}, "changeit")
	must(err)
	truststore, err := pkcs12.Modern.EncodeTrustStore([]*x509.Certificate{ca}, "changeit")
	must(err)
	write("registry.p12", keystore)
	write("truststore.p12", truststore)
	caPEM := pemOf("CERTIFICATE", caDER)
	write("ca.pem", caPEM)

	raw := make([]byte, 9)
	rand.Read(raw)
	password := "kc-" + hex.EncodeToString(raw)
	write("jaas.conf", []byte("SchemaRegistry {\n  org.eclipse.jetty.jaas.spi.PropertyFileLoginModule required\n  file=\"/v9/passwd\"\n  debug=\"false\";\n};\n"))
	write("passwd", []byte("koncierge: "+password+",admin\n"))
	write("registry.pw", []byte(password))
	write("wrong.pw", []byte(password+"-not"))
	return &ecoFiles{dir: dir, password: password, caPEM: caPEM}
}

func pemOf(kind string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})
}

// get asks the secure registry as the test does without Koncierge: with the CA of the run and the
// account of Koncierge.
func (f *ecoFiles) get(t *testing.T, path string) (int, []byte) {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(f.caPEM)
	cl := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	req, err := http.NewRequest("GET", ecoRegistryTLS+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("koncierge", f.password)
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// ecoUpV9 starts the two services that the trials add, and removes them (with the bench) at the end.
func ecoUpV9(t *testing.T, f *ecoFiles) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			for _, c := range []string{"registry-eco-tls", "connect-eco-2"} {
				out, _ := exec.Command("docker", "logs", "--tail", "25", c).CombinedOutput()
				t.Logf("docker logs %s:\n%s", c, out)
			}
		}
		ecoV9Down(f.dir)
	})
	cmd := exec.Command("docker", "compose", "-f", ecoCompose, "-f", ecoComposeV9, "up", "-d", "--wait", "--pull", "never", "registry-tls", "connect-eco2")
	cmd.Env = append(os.Environ(), "KC_V9_DIR="+f.dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("up of the secure registry and of the second worker: %v\n%s", err, out)
	}
	// The second worker answers before it has joined: it is in when it lists the plugins and sees the group.
	waitFor(t, "the second worker to list the plugins", 90*time.Second, func() bool {
		status, raw := ecoHTTP(t, "GET", ecoConnect2+"/connector-plugins", "", nil)
		return status == 200 && strings.Contains(string(raw), "FileStreamSink")
	})
}

// TestEcosystemTrialsOfTheV9 plays the trials on a real bench: see the file's comment.
func TestEcosystemTrialsOfTheV9(t *testing.T) {
	ecoV9Down("")
	b := ecoUp(t)
	files := ecoV9Files(t)
	ecoUpV9(t, files)
	t.Logf("fact: image %s, Schema Registry %s, Connect %s", b.image, ecoRegistryVersion(t), ecoConnectVersion(t))

	for _, tp := range []string{"eco-tls-avro", "eco-proto-idx", "eco-proto-dyn", "eco2-lines"} {
		b.topic(tp, 1)
	}

	hooks := ecoWebhook(t)
	top := fmt.Sprintf("auth:\n  mode: none\nalerts:\n  min_duration: 1s\n  webhook: {url: %s}\n", hooks.srv.URL)
	clusters := ecoV9Clusters(files)
	s := start(t, top, clusters)
	c := s.client()
	c.http.Timeout = 2 * time.Minute
	tp := &tap{next: http.DefaultTransport}
	c.http.Transport = tp
	r := &ecoRun{t: t, b: b, s: s, c: c, tap: tp, hooks: hooks, image: b.image}
	for _, id := range []string{"eco", "eco-tls", "eco-badpw", "eco-noca"} {
		var sum summary
		waitFor(t, "the first reading of "+id, 90*time.Second, func() bool {
			return c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200 && sum.Counts.Topics >= 3
		})
	}

	r.registrySecure(files)
	r.protobufIndexes()
	r.connectTwoWorkers()
	r.replayBehindTheStableOffset()
	r.noPasswordAnywhere(files)
}

// ecoV9Clusters is the YAML of the clusters of the trials: the bench with its plain registry and its two
// workers (the one that stops first in the list, to see Koncierge go on to the other), and the same Kafka with
// the secure registry as it should be reached, with a wrong password, and with no CA.
func ecoV9Clusters(f *ecoFiles) string {
	common := fmt.Sprintf("    bootstrap: [%s]\n    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}\n", ecoBroker)
	dir := filepath.ToSlash(f.dir)
	return fmt.Sprintf(`  - id: eco
    name: eco
%s    schema_registry: {urls: ["%s"]}
    connect:
      - {name: eco, urls: ["%s", "%s"]}
    actions: {enabled: true}
  - id: eco-tls
    name: eco-tls
%s    schema_registry:
      urls: ["%s"]
      username: koncierge
      password_file: %s/registry.pw
      tls: {ca_file: %s/ca.pem}
  - id: eco-badpw
    name: eco-badpw
%s    schema_registry:
      urls: ["%s"]
      username: koncierge
      password_file: %s/wrong.pw
      tls: {ca_file: %s/ca.pem}
  - id: eco-noca
    name: eco-noca
%s    schema_registry:
      urls: ["%s"]
      username: koncierge
      password_file: %s/registry.pw
`, common, ecoRegistry, ecoConnect2, ecoConnect,
		common, ecoRegistryTLS, dir, dir,
		common, ecoRegistryTLS, dir, dir,
		common, ecoRegistryTLS, dir)
}

func (r *ecoRun) cpath(cluster, rest string) string { return "/api/v1/clusters/" + cluster + rest }

// --- 1. the registry on https with a basic authentication ----------------------------------------

// secureProduce writes Avro messages with the producer of the registry's own tools, in the container of the
// secure registry: it trusts the CA of the run and sends the account of Koncierge.
func (b *ecoBench) secureProduce(f *ecoFiles, topic string, props map[string]string, lines ...string) {
	b.t.Helper()
	trust := "-Djavax.net.ssl.trustStore=/v9/truststore.p12 -Djavax.net.ssl.trustStoreType=PKCS12 -Djavax.net.ssl.trustStorePassword=changeit"
	args := []string{"exec", "-i", "-e", "KAFKA_HEAP_OPTS=-Xmx256m", "-e", "SCHEMA_REGISTRY_OPTS=" + trust, "registry-eco-tls", "kafka-avro-console-producer",
		"--bootstrap-server", "kafka-eco:9092", "--topic", topic,
		"--property", "schema.registry.url=https://localhost:8081",
		"--property", "basic.auth.credentials.source=USER_INFO", "--property", "basic.auth.user.info=koncierge:" + f.password}
	for k, v := range props {
		args = append(args, "--property", k+"="+v)
	}
	b.docker(strings.Join(lines, "\n")+"\n", args...)
}

func (r *ecoRun) registrySecure(f *ecoFiles) {
	t, b := r.t, r.b
	t.Logf("--- 1. the Schema Registry on https with a basic authentication")

	// The registry really is secure: no credential, no entry; a plain connection, no answer.
	if status, _ := ecoHTTP2(t, ecoRegistryTLS+"/subjects", f.caPEM, "", ""); status != 401 {
		t.Fatalf("the secure registry answers %d to a request without credentials (the trial would prove nothing)", status)
	}
	if status, _ := ecoHTTP2(t, ecoRegistryTLS+"/subjects", f.caPEM, "koncierge", f.password+"-not"); status != 401 {
		t.Fatalf("the secure registry answers %d to a wrong password", status)
	}
	t.Logf("fact: the secure registry (https, basic authentication by the file of users of Jetty) answers 401 without credentials and with a wrong password")

	b.secureProduce(f, "eco-tls-avro", map[string]string{"value.schema": ecoAvroV1, "key.schema": `{"type":"string"}`, "parse.key": "true", "key.separator": "|"},
		`"alice"|{"id":"S-1","customer":"alice","amount":12.5,"note":{"string":"vip"}}`,
		`"bob"|{"id":"S-2","customer":"bob","amount":3.0,"note":null}`,
		`"carol"|{"id":"S-3","customer":"carol","amount":8.25,"note":null}`)

	// The subjects, as the registry gives them (asked without Koncierge, with the CA and the account).
	status, rawNames := f.get(t, "/subjects")
	var names []string
	if status != 200 || json.Unmarshal(rawNames, &names) != nil || len(names) == 0 {
		t.Fatalf("subjects of the secure registry: %d %s", status, rawNames)
	}
	slices.Sort(names)
	var list struct {
		Total int `json:"total"`
		Items []struct {
			Subject string `json:"subject"`
			Version int    `json:"version"`
			ID      int    `json:"id"`
			Type    string `json:"type"`
		} `json:"items"`
	}
	// The list comes from the last probe of the registry (every minute, sooner when _schemas receives a record):
	// wait for it to hold all the subjects.
	var listed []string
	waitFor(t, "Koncierge to list the subjects of the secure registry", 90*time.Second, func() bool {
		list.Items, list.Total, listed = nil, 0, nil
		if status := r.c.get(r.cpath("eco-tls", "/schemas?limit=500"), &list); status != 200 {
			return false
		}
		for _, it := range list.Items {
			listed = append(listed, it.Subject)
		}
		return slices.Equal(listed, names) && list.Total == len(names)
	})
	if !slices.Equal(listed, names) || list.Total != len(names) {
		t.Errorf("subjects: Koncierge lists %v, the registry %v", listed, names)
	}
	for _, it := range list.Items {
		_, raw := f.get(t, "/subjects/"+it.Subject+"/versions/latest")
		var reg struct {
			Version int `json:"version"`
			ID      int `json:"id"`
		}
		json.Unmarshal(raw, &reg)
		if reg.Version != it.Version || reg.ID != it.ID {
			t.Errorf("subject %s: Koncierge says version %d id %d, the registry %d %d", it.Subject, it.Version, it.ID, reg.Version, reg.ID)
		}
	}
	t.Logf("fact: the cluster eco-tls lists %v, the same subjects with the same versions and identifiers as the secure registry itself", listed)

	// The messages, decoded through the secure registry.
	msgs := r.messagesOf("eco-tls", "eco-tls-avro", 0, "")
	want := []struct{ key, value string }{
		{`"alice"`, `{"id":"S-1","customer":"alice","amount":12.5,"note":"vip"}`},
		{`"bob"`, `{"id":"S-2","customer":"bob","amount":3,"note":null}`},
		{`"carol"`, `{"id":"S-3","customer":"carol","amount":8.25,"note":null}`},
	}
	if len(msgs) != len(want) {
		t.Fatalf("eco-tls-avro: %d messages, wanted %d", len(msgs), len(want))
	}
	for i, w := range want {
		ecoSameJSON(t, fmt.Sprintf("Avro value at offset %d through the secure registry", i), msgs[i].Value.Text, w.value)
		ecoSameJSON(t, fmt.Sprintf("Avro key at offset %d through the secure registry", i), msgs[i].Key.Text, w.key)
		if msgs[i].Value.Schema == nil || msgs[i].Value.Schema.Subject != "eco-tls-avro-value" || msgs[i].Value.Format != "json" {
			t.Errorf("message %d: schema %+v format %s", i, msgs[i].Value.Schema, msgs[i].Value.Format)
		}
	}
	t.Logf("fact: three Avro messages (key and value) written through the secure registry by kafka-avro-console-producer are read decoded, equal to what was produced, by Koncierge over https with the account and the CA")

	// A wrong password: what Koncierge says.
	status, raw := r.c.do("GET", r.cpath("eco-badpw", "/schemas?limit=5"), nil)
	t.Logf("fact: wrong password, the list of the subjects: HTTP %d %.200s", status, raw)
	if status < 400 || !regexp.MustCompile(`(?i)(401|unauthori[sz]ed|credential|password|authenticat|denied)`).Match(raw) || bytes.Contains(raw, []byte(f.password)) {
		t.Errorf("a wrong password is not told clearly: %d %s", status, raw)
	}
	bad := r.messagesOf("eco-badpw", "eco-tls-avro", 0, "")
	if len(bad) != 3 || bad[0].Value.Undecoded == "" || bad[0].Value.Format != "binary" {
		t.Errorf("the messages with a wrong password: %+v", bad)
	} else {
		t.Logf("fact: wrong password, a message is shown in hexadecimal with the reason %.200q", bad[0].Value.Undecoded)
	}
	// No CA: the certificate is not trusted.
	status, raw = r.c.do("GET", r.cpath("eco-noca", "/schemas?limit=5"), nil)
	t.Logf("fact: no CA given, the list of the subjects: HTTP %d %.240s", status, raw)
	if status < 400 || !regexp.MustCompile(`(?i)(certificate|x509|tls|unknown authority)`).Match(raw) {
		t.Errorf("a certificate that is not trusted is not told clearly: %d %s", status, raw)
	}

	// koncierge check, for each.
	checks := map[string]*regexp.Regexp{
		"eco-tls":   regexp.MustCompile(`(?m)^  ok +schema registry +version \S+, \d+ subjects \(`),
		"eco-badpw": regexp.MustCompile(`(?m)^  failed +schema registry +.*(?i:401|unauthori|credential|password|authenticat)`),
		"eco-noca":  regexp.MustCompile(`(?m)^  failed +schema registry +.*(?i:certificate|x509|tls)`),
	}
	for _, id := range []string{"eco-tls", "eco-badpw", "eco-noca"} {
		out, err := exec.Command(binary, "check", "-config", r.s.path, "-cluster", id).CombinedOutput()
		line := ""
		for _, l := range strings.Split(string(out), "\n") {
			if strings.Contains(l, "schema registry") {
				line = strings.TrimSpace(l)
			}
		}
		t.Logf("fact: koncierge check -cluster %s: %s", id, line)
		if !checks[id].Match(out) {
			t.Errorf("koncierge check -cluster %s (%v):\n%s", id, err, out)
		}
		if id == "eco-tls" && err != nil {
			t.Errorf("koncierge check -cluster eco-tls fails: %v\n%s", err, out)
		}
		if id != "eco-tls" && err == nil {
			t.Errorf("koncierge check -cluster %s succeeds", id)
		}
		if bytes.Contains(out, []byte(f.password)) {
			t.Errorf("the password is in the output of koncierge check -cluster %s", id)
		}
	}
}

// ecoHTTP2 asks an https address with the CA of the run and an account (none when the user is empty).
func ecoHTTP2(t *testing.T, url string, caPEM []byte, user, password string) (int, []byte) {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	cl := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if user != "" {
		req.SetBasicAuth(user, password)
	}
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// messagesOf reads a page of a partition of a cluster through Koncierge.
func (r *ecoRun) messagesOf(cluster, topic string, partition int32, query string) []ecoMessage {
	r.t.Helper()
	var out struct {
		Items []ecoMessage `json:"items"`
	}
	r.getJSON(r.cpath(cluster, fmt.Sprintf("/topics/%s/messages?partition=%d&limit=200&%s", topic, partition, query)), &out)
	return out.Items
}

// --- 3. Protobuf: the index of the message in its file is not 0 -------------------------------------

// ecoProtoProducer is the program that writes the messages: the serializer of Confluent itself
// (KafkaProtobufSerializer) in the container of the registry, which computes the path of each message in its file.
// The file is built as protoc builds it (a FileDescriptorProto, the entry of a map named TagsEntry), which is what
// the classes generated for an application give the serializer; the mode "text" builds a descriptor from the text of
// a schema instead, as a program that has no generated classes does.
const ecoProtoProducer = `import com.google.protobuf.*;
import com.google.protobuf.DescriptorProtos.*;
import com.google.protobuf.DescriptorProtos.FieldDescriptorProto.Label;
import com.google.protobuf.DescriptorProtos.FieldDescriptorProto.Type;
import com.google.protobuf.util.JsonFormat;
import io.confluent.kafka.schemaregistry.protobuf.ProtobufSchema;
import io.confluent.kafka.serializers.protobuf.KafkaProtobufSerializer;
import org.apache.kafka.clients.producer.*;
import org.apache.kafka.common.serialization.StringSerializer;
import java.util.*;

public class P {
  static FieldDescriptorProto.Builder f(String name, int n, Type t, Label l, String typeName) {
    FieldDescriptorProto.Builder b = FieldDescriptorProto.newBuilder().setName(name).setNumber(n).setType(t).setLabel(l).setJsonName(name);
    if (typeName != null) b.setTypeName(typeName);
    return b;
  }
  static FieldDescriptorProto.Builder f(String name, int n, Type t) { return f(name, n, t, Label.LABEL_OPTIONAL, null); }

  static Descriptors.FileDescriptor generated() throws Exception {
    DescriptorProto geo = DescriptorProto.newBuilder().setName("Geo").addField(f("lat", 1, Type.TYPE_DOUBLE)).addField(f("lon", 2, Type.TYPE_DOUBLE)).build();
    DescriptorProto address = DescriptorProto.newBuilder().setName("Address").addField(f("city", 1, Type.TYPE_STRING)).addField(f("zip", 2, Type.TYPE_INT32))
      .addField(f("geo", 3, Type.TYPE_MESSAGE, Label.LABEL_OPTIONAL, ".eco.Shipment.Address.Geo")).addNestedType(geo).build();
    DescriptorProto shipment = DescriptorProto.newBuilder().setName("Shipment").addField(f("id", 1, Type.TYPE_STRING))
      .addField(f("to", 2, Type.TYPE_MESSAGE, Label.LABEL_OPTIONAL, ".eco.Shipment.Address")).addNestedType(address).build();
    DescriptorProto ping = DescriptorProto.newBuilder().setName("Ping").addField(f("id", 1, Type.TYPE_STRING)).build();
    DescriptorProto tags = DescriptorProto.newBuilder().setName("TagsEntry").addField(f("key", 1, Type.TYPE_STRING)).addField(f("value", 2, Type.TYPE_INT32))
      .setOptions(MessageOptions.newBuilder().setMapEntry(true)).build();
    DescriptorProto invoice = DescriptorProto.newBuilder().setName("Invoice").addField(f("number", 1, Type.TYPE_INT64))
      .addField(f("lines", 2, Type.TYPE_STRING, Label.LABEL_REPEATED, null))
      .addField(f("tags", 3, Type.TYPE_MESSAGE, Label.LABEL_REPEATED, ".eco.Invoice.TagsEntry")).addNestedType(tags).build();
    FileDescriptorProto file = FileDescriptorProto.newBuilder().setName("eco.proto").setPackage("eco").setSyntax("proto3")
      .addMessageType(ping).addMessageType(shipment).addMessageType(invoice).build();
    return Descriptors.FileDescriptor.buildFrom(file, new Descriptors.FileDescriptor[0]);
  }

  static Descriptors.Descriptor find(Descriptors.FileDescriptor file, String path) {
    String[] parts = path.split("[.]");
    Descriptors.Descriptor d = file.findMessageTypeByName(parts[0]);
    for (int i = 1; i < parts.length; i++) d = d.findNestedTypeByName(parts[i]);
    return d;
  }

  public static void main(String[] a) throws Exception {
    Properties p = new Properties();
    p.put("bootstrap.servers", a[0]);
    p.put("schema.registry.url", a[1]);
    p.put("key.serializer", StringSerializer.class.getName());
    p.put("value.serializer", KafkaProtobufSerializer.class.getName());
    String[][] messages;
    java.util.function.Function<String, Descriptors.Descriptor> descriptor;
    if (a[3].equals("text")) {
      ProtobufSchema schema = new ProtobufSchema("syntax = \"proto3\";\npackage eco;\nmessage Dyn { string id = 1; map<string, int32> tags = 2; }\n");
      messages = new String[][] {{"Dyn", "{\"id\":\"d-1\",\"tags\":{\"x\":1}}"}};
      descriptor = schema::toDescriptor;
    } else {
      Descriptors.FileDescriptor file = generated();
      messages = new String[][] {
        {"Ping", "{\"id\":\"p-1\"}"},
        {"Shipment", "{\"id\":\"s-1\",\"to\":{\"city\":\"Lyon\",\"zip\":69001,\"geo\":{\"lat\":45.75,\"lon\":4.85}}}"},
        {"Shipment.Address", "{\"city\":\"Paris\",\"zip\":75001,\"geo\":{\"lat\":48.85,\"lon\":2.35}}"},
        {"Shipment.Address.Geo", "{\"lat\":43.3,\"lon\":5.4}"},
        {"Invoice", "{\"number\":\"4200000000001\",\"lines\":[\"a\",\"b\"],\"tags\":{\"x\":1,\"y\":2}}"},
      };
      descriptor = path -> find(file, path);
    }
    try (KafkaProducer<String, Message> producer = new KafkaProducer<>(p)) {
      for (String[] m : messages) {
        DynamicMessage.Builder b = DynamicMessage.newBuilder(descriptor.apply(m[0]));
        JsonFormat.parser().merge(m[1], b);
        producer.send(new ProducerRecord<>(a[2], m[0], b.build())).get();
      }
    }
  }
}
`

func (r *ecoRun) protobufIndexes() {
	t, b := r.t, r.b
	t.Logf("--- 3. Protobuf: the messages whose index in their file is not 0")
	src := filepath.Join(t.TempDir(), "P.java")
	if err := os.WriteFile(src, []byte(ecoProtoProducer), 0o644); err != nil {
		t.Fatal(err)
	}
	b.docker("", "cp", src, "registry-eco:/tmp/P.java")
	// The image has a compiler (javac) but its java is a runtime without one: compile, then run.
	const libs = "/usr/share/java/kafka-serde-tools/*:/usr/share/java/kafka/*:/usr/share/java/schema-registry/*:/usr/share/java/confluent-common/*"
	b.docker("", "exec", "registry-eco", "javac", "-cp", libs, "-d", "/tmp/pc", "/tmp/P.java")
	out := b.docker("", "exec", "registry-eco", "java", "-Xmx256m", "-cp", "/tmp/pc:"+libs, "P",
		"kafka-eco:9092", "http://localhost:8081", "eco-proto-idx", "generated")
	_ = out
	r.waitTopics("eco-proto-idx")
	_, rawSchema := ecoHTTP(t, "GET", ecoRegistry+"/subjects/eco-proto-idx-value/versions/latest", "", nil)
	var registered struct {
		Schema string `json:"schema"`
	}
	json.Unmarshal(rawSchema, &registered)
	t.Logf("fact: the schema that the serializer registered (one file, three messages, one nested twice, a map): %s", strings.Join(strings.Fields(registered.Schema), " "))
	// The defect that this trial found (the step 8 of the v9): the serializer writes the map of a Java class as its entry
	// message (option map_entry = true), which protoc refuses; Koncierge folds it into map<K, V> before it compiles.
	if !strings.Contains(registered.Schema, "option map_entry = true;") {
		t.Errorf("the serializer registered the map in another form than the entry message: the trial no longer shows the case of the defect: %s", registered.Schema)
	}

	// What the serializer wrote: the path of each message in its file, after the magic byte and the identifier.
	raws := b.fetch("eco-proto-idx", 0)
	if len(raws) != 5 {
		t.Fatalf("eco-proto-idx holds %d messages, wanted 5", len(raws))
	}
	wantPath := map[string]string{"Ping": "00", "Shipment": "0202", "Shipment.Address": "040200", "Shipment.Address.Geo": "06020000", "Invoice": "0204"}
	paths := map[string]string{}
	for _, rec := range raws {
		name := string(rec.Key)
		if rec.Value[0] != 0 {
			t.Fatalf("%s: the first byte is %d", name, rec.Value[0])
		}
		// The path is a few bytes after the identifier: up to the first byte of the payload, which the test cannot
		// tell without parsing, so the expected path is checked as a prefix.
		paths[name] = hex.EncodeToString(rec.Value[5:min(len(rec.Value), 9)])
		if !strings.HasPrefix(paths[name], wantPath[name]) {
			t.Errorf("%s: the serializer wrote the path %s..., the test expected %s", name, paths[name], wantPath[name])
		}
	}
	t.Logf("fact: the serializer of Confluent wrote the path of the message in its file after the identifier: Ping %s (first of the file: a single 0), Shipment %s ([1]), Shipment.Address %s ([1,0]), Shipment.Address.Geo %s ([1,0,0]), Invoice %s ([2])",
		wantPath["Ping"], wantPath["Shipment"], wantPath["Shipment.Address"], wantPath["Shipment.Address.Geo"], wantPath["Invoice"])

	msgs := r.messages("eco-proto-idx", 0, "")
	want := map[string]string{
		"Ping":                 `{"id":"p-1"}`,
		"Shipment":             `{"id":"s-1","to":{"city":"Lyon","zip":69001,"geo":{"lat":45.75,"lon":4.85}}}`,
		"Shipment.Address":     `{"city":"Paris","zip":75001,"geo":{"lat":48.85,"lon":2.35}}`,
		"Shipment.Address.Geo": `{"lat":43.3,"lon":5.4}`,
		"Invoice":              `{"number":"4200000000001","lines":["a","b"],"tags":{"x":1,"y":2}}`,
	}
	if len(msgs) != 5 {
		t.Fatalf("Koncierge reads %d messages of eco-proto-idx, wanted 5", len(msgs))
	}
	for _, m := range msgs {
		name := m.Key.Text
		w, ok := want[name]
		if !ok {
			t.Errorf("a message with the key %q", name)
			continue
		}
		ecoSameJSON(t, "Protobuf message "+name, m.Value.Text, w)
		if m.Value.Schema == nil || m.Value.Schema.Type != "PROTOBUF" || m.Value.Schema.Subject != "eco-proto-idx-value" || m.Value.Format != "json" {
			t.Errorf("%s: schema %+v format %s undecoded %q", name, m.Value.Schema, m.Value.Format, m.Value.Undecoded)
		}
	}
	t.Logf("fact: the five messages (the first, the second, a nested message and the one nested in it, the third with a map and a repeated field) are decoded by Koncierge to the JSON that was given to the serializer")
	// A search on the decoded text of the second.
	if found := r.messages("eco-proto-idx", 0, "value=Lyon"); len(found) != 1 || found[0].Key.Text != "Shipment" {
		t.Errorf("search for Lyon: %+v", found)
	}

	// The same serializer given a descriptor built from the text of a schema (a program with no generated classes):
	// the entry message of the map is named in lower case there.
	b.docker("", "exec", "registry-eco", "java", "-Xmx256m", "-cp", "/tmp/pc:"+libs, "P", "kafka-eco:9092", "http://localhost:8081", "eco-proto-dyn", "text")
	r.waitTopics("eco-proto-dyn")
	_, rawSchema = ecoHTTP(t, "GET", ecoRegistry+"/subjects/eco-proto-dyn-value/versions/latest", "", nil)
	json.Unmarshal(rawSchema, &registered)
	dyn := r.messages("eco-proto-dyn", 0, "")
	if len(dyn) != 1 {
		t.Fatalf("eco-proto-dyn: %d messages", len(dyn))
	}
	ecoSameJSON(t, "Protobuf message Dyn (a map, from a descriptor built from text)", dyn[0].Value.Text, `{"id":"d-1","tags":{"x":1}}`)
	t.Logf("fact: a map field of a descriptor built from text is registered by the serializer as %q, and decoded by Koncierge to the JSON that was given to the serializer",
		strings.Join(strings.Fields(registered.Schema), " "))
}

// --- 2. Kafka Connect with two workers ---------------------------------------------------------

// ecoRestCluster reads the connectors from one worker, with the worker of each connector and of each task.
type ecoRestStatus struct {
	Status struct {
		Connector struct {
			State  string `json:"state"`
			Worker string `json:"worker_id"`
		} `json:"connector"`
		Tasks []struct {
			ID     int    `json:"id"`
			State  string `json:"state"`
			Worker string `json:"worker_id"`
		} `json:"tasks"`
	} `json:"status"`
}

func ecoConnectorsOf(t *testing.T, base string) map[string]ecoRestStatus {
	t.Helper()
	status, raw := ecoHTTP(t, "GET", base+"/connectors?expand=status", "", nil)
	var out map[string]ecoRestStatus
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("connectors of %s: %d %s", base, status, raw)
	}
	return out
}

// ecoSettled says that every connector and task of the map is in the state, on a worker.
func ecoSettled(m map[string]ecoRestStatus, state string, wantTasks map[string]int) bool {
	if len(m) != len(wantTasks) {
		return false
	}
	for name, c := range m {
		if c.Status.Connector.State != state || len(c.Status.Tasks) != wantTasks[name] {
			return false
		}
		for _, tk := range c.Status.Tasks {
			if tk.State != state {
				return false
			}
		}
	}
	return true
}

func (r *ecoRun) connectTwoWorkers() {
	t, b := r.t, r.b
	t.Logf("--- 2. Kafka Connect with two workers")
	const w1, w2 = ecoConnect, ecoConnect2

	// Four sources (one task each) and two sinks of two tasks: the six connectors and eight tasks that the two workers share.
	wantTasks := map[string]int{}
	for i := 1; i <= 4; i++ {
		name := fmt.Sprintf("eco2-src-%d", i)
		b.createConnector(name, map[string]string{
			"connector.class": "org.apache.kafka.connect.file.FileStreamSourceConnector", "tasks.max": "1",
			"file": fmt.Sprintf("/tmp/eco/src-%d.txt", i), "topic": "eco2-lines", "value.converter": "org.apache.kafka.connect.storage.StringConverter",
		})
		wantTasks[name] = 1
	}
	for i := 1; i <= 2; i++ {
		name := fmt.Sprintf("eco2-sink-%d", i)
		b.createConnector(name, map[string]string{
			"connector.class": "org.apache.kafka.connect.file.FileStreamSinkConnector", "tasks.max": "2",
			"topics": "eco2-lines", "file": fmt.Sprintf("/tmp/eco-sink/out-%d.txt", i), "value.converter": "org.apache.kafka.connect.storage.StringConverter",
		})
		wantTasks[name] = 2
	}
	waitFor(t, "the six connectors running at the first worker", 120*time.Second, func() bool {
		return ecoSettled(ecoConnectorsOf(t, w1), "RUNNING", wantTasks)
	})
	// The two workers say the same: the connectors are of the Connect cluster, not of the worker asked.
	one, two := ecoConnectorsOf(t, w1), ecoConnectorsOf(t, w2)
	for name, c := range one {
		d := two[name]
		if d.Status.Connector.Worker != c.Status.Connector.Worker || len(d.Status.Tasks) != len(c.Status.Tasks) {
			t.Errorf("%s: the first worker says %+v, the second %+v", name, c.Status, d.Status)
		}
	}
	perWorker := map[string][2]int{}
	for _, c := range one {
		w := perWorker[c.Status.Connector.Worker]
		perWorker[c.Status.Connector.Worker] = [2]int{w[0] + 1, w[1]}
		for _, tk := range c.Status.Tasks {
			w := perWorker[tk.Worker]
			perWorker[tk.Worker] = [2]int{w[0], w[1] + 1}
		}
	}
	t.Logf("fact: Connect shares the six connectors and eight tasks between the two workers: %v (worker -> [connectors, tasks])", perWorker)
	if len(perWorker) != 2 {
		t.Fatalf("the work is not shared (%v): the trial would prove nothing", perWorker)
	}

	// Koncierge, which reads through the second worker first, says what Connect says.
	waitFor(t, "Koncierge to list the six connectors running", 90*time.Second, func() bool {
		items, _ := r.connectList("")
		return len(items) == 6 && items[0].Health == "RUNNING" && items[5].Health == "RUNNING"
	})
	r.sameAsConnect("with the two workers up", one)

	// The actions go through whichever worker Koncierge reaches: pause, resume and restart of a connector held by each worker, read back at both workers.
	byWorker := map[string]string{}
	for name, c := range one {
		if _, ok := byWorker[c.Status.Connector.Worker]; !ok && strings.HasPrefix(name, "eco2-src-") {
			byWorker[c.Status.Connector.Worker] = name
		}
	}
	for worker, name := range byWorker {
		r.apply(action{"kind": "connector.pause", "connect": "eco", "connector": name})
		for _, base := range []string{w1, w2} {
			waitFor(t, name+" paused at "+base, 60*time.Second, func() bool {
				c := ecoConnectorsOf(t, base)[name]
				return c.Status.Connector.State == "PAUSED" && len(c.Status.Tasks) == 1 && c.Status.Tasks[0].State == "PAUSED"
			})
		}
		waitFor(t, "Koncierge to show "+name+" paused", 60*time.Second, func() bool { return r.connectDetail(name).Health == "PAUSED" })
		r.apply(action{"kind": "connector.resume", "connect": "eco", "connector": name})
		r.apply(action{"kind": "connector.restart", "connect": "eco", "connector": name, "include_tasks": true})
		for _, base := range []string{w1, w2} {
			waitFor(t, name+" running at "+base, 60*time.Second, func() bool {
				c := ecoConnectorsOf(t, base)[name]
				return c.Status.Connector.State == "RUNNING" && len(c.Status.Tasks) == 1 && c.Status.Tasks[0].State == "RUNNING"
			})
		}
		waitFor(t, "Koncierge to show "+name+" running", 60*time.Second, func() bool { return r.connectDetail(name).Health == "RUNNING" })
		t.Logf("fact: %s (held by the worker %s): pause, resume and restart by Koncierge, read back at both workers", name, worker)
	}
	// A task of a sink, restarted.
	sink := one["eco2-sink-1"]
	r.apply(action{"kind": "task.restart", "connect": "eco", "connector": "eco2-sink-1", "task": sink.Status.Tasks[1].ID})
	waitFor(t, "the tasks of eco2-sink-1 running", 60*time.Second, func() bool {
		c := ecoConnectorsOf(t, w1)["eco2-sink-1"]
		return len(c.Status.Tasks) == 2 && c.Status.Tasks[0].State == "RUNNING" && c.Status.Tasks[1].State == "RUNNING"
	})
	t.Logf("fact: task.restart of the task %d of eco2-sink-1 (held by %s) accepted by Connect through Koncierge", sink.Status.Tasks[1].ID, sink.Status.Tasks[1].Worker)

	// The second worker, the first of Koncierge's addresses, stops (gracefully: its statuses go to UNASSIGNED at once).
	held := map[string]bool{}
	for name, c := range ecoConnectorsOf(t, w1) {
		if c.Status.Connector.Worker == "connect-eco-2:8083" {
			held[name] = true
		}
		for _, tk := range c.Status.Tasks {
			if tk.Worker == "connect-eco-2:8083" {
				held[name] = true
			}
		}
	}
	if len(held) == 0 {
		t.Fatalf("the second worker holds nothing")
	}
	b.docker("", "stop", "-t", "30", "connect-eco-2")
	begin := time.Now()
	var window []string
	healthSeen := map[string]bool{}
	issuesSeen := map[string]bool{}
	seenUnassigned, taskUnassignedOnARunningConnector := false, false
	// running says that a connector and all its tasks are RUNNING at Connect.
	running := func(c ecoRestStatus) bool {
		ok := c.Status.Connector.State == "RUNNING"
		for _, tk := range c.Status.Tasks {
			ok = ok && tk.State == "RUNNING"
		}
		return ok
	}
	lagSince := map[string]time.Time{} // since when Koncierge says RUNNING of a connector that does not run at Connect
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		rest := ecoConnectorsOf(t, w1)
		// The detail of a connector comes from the last reading of Connect by Koncierge (every 30 s): it may lag
		// behind Connect, but not for good. Asked while two readings of Connect agree that something does not run,
		// it must not keep saying RUNNING longer than a reading period and a margin.
		details := map[string]ecoDetailW{}
		for name := range held {
			details[name] = r.detailW(name)
		}
		after := ecoConnectorsOf(t, w1)
		for name := range held {
			d, was, now := details[name], rest[name], after[name]
			healthSeen[d.Health] = true
			for _, tk := range was.Status.Tasks {
				if tk.State == "UNASSIGNED" {
					seenUnassigned = true
				}
			}
			if running(was) || running(now) {
				delete(lagSince, name)
			}
			if !running(was) && !running(now) {
				if d.Health == "RUNNING" {
					if _, ok := lagSince[name]; !ok {
						lagSince[name] = time.Now()
					}
					if time.Since(lagSince[name]) > 50*time.Second {
						t.Errorf("+%ds: %s does not run at Connect (%+v), and Koncierge still says %s after %ds", int(time.Since(begin).Seconds()), name, now.Status, d.Health, int(time.Since(lagSince[name]).Seconds()))
					}
				} else {
					delete(lagSince, name)
				}
				if was.Status.Connector.State == "RUNNING" && d.Health == "OTHER" {
					taskUnassignedOnARunningConnector = true
				}
			}
		}
		for _, iss := range r.issues() {
			issuesSeen[iss.Kind+" "+iss.Severity] = true
		}
		line := ""
		for _, name := range slices.Sorted(mapKeys(held)) {
			c := rest[name]
			ts := []string{}
			for _, tk := range c.Status.Tasks {
				ts = append(ts, tk.State+"@"+strings.TrimPrefix(tk.Worker, "connect-"))
			}
			line += fmt.Sprintf(" %s=%s@%s%v/%s", strings.TrimPrefix(name, "eco2-"), c.Status.Connector.State, strings.TrimPrefix(c.Status.Connector.Worker, "connect-"), ts, details[name].Health)
		}
		if len(window) == 0 || window[len(window)-1] != line {
			window = append(window, line)
		}
		if ecoSettled(rest, "RUNNING", wantTasks) && !workerMentioned(rest, "connect-eco-2:8083") && time.Since(begin) > 3*time.Second {
			break
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("fact: the second worker stopped: its work went through the states (the health that the detail of Koncierge gives after the slash) %s; the problems met meanwhile: %v; the healths seen %v",
		strings.Join(window[:min(len(window), 6)], " =>"), slices.Sorted(mapKeys(issuesSeen)), slices.Sorted(mapKeys(healthSeen)))
	if !seenUnassigned {
		t.Errorf("the wait of the rebalancing was not seen: no task UNASSIGNED at Connect")
	}
	// Whether a task is left under a connector that runs (the connector and its task on two workers) depends on how Connect shared
	// the work this time: told when it happened, and what Koncierge said of it (never RUNNING, which the loop above requires).
	t.Logf("fact: a task UNASSIGNED under a connector that runs (the one defect found by this trial) was met and told OTHER by Koncierge: %v", taskUnassignedOnARunningConnector)
	rest := ecoConnectorsOf(t, w1)
	if !ecoSettled(rest, "RUNNING", wantTasks) || workerMentioned(rest, "connect-eco-2:8083") {
		t.Errorf("after %v the connectors are not all running on the first worker: %+v", time.Since(begin).Round(time.Second), rest)
	}
	t.Logf("fact: %v after the stop, the %d connectors it held run on the first worker (scheduled.rebalance.max.delay.ms is 20 s), UNASSIGNED seen at Connect: %v", time.Since(begin).Round(time.Second), len(held), seenUnassigned)
	waitFor(t, "Koncierge to list the six connectors running", 60*time.Second, func() bool {
		items, _ := r.connectList("")
		return len(items) == 6 && items[0].Health == "RUNNING" && items[5].Health == "RUNNING"
	})
	r.sameAsConnect("with the second worker stopped (it was the first address)", rest)
	if status := r.c.get(r.path("/summary"), nil); status != 200 {
		t.Errorf("the summary with the second worker stopped: %d", status)
	}

	// The worker comes back: Connect shares the work again, Koncierge goes on to say what Connect says.
	b.docker("", "start", "connect-eco-2")
	waitFor(t, "the second worker to hold work again", 150*time.Second, func() bool {
		return workerMentioned(ecoConnectorsOf(t, w1), "connect-eco-2:8083") && ecoSettled(ecoConnectorsOf(t, w1), "RUNNING", wantTasks)
	})
	t.Logf("fact: the second worker, started again, holds work again (Connect balances on its own)")
	waitFor(t, "Koncierge to list the six connectors running", 60*time.Second, func() bool {
		items, _ := r.connectList("")
		return len(items) == 6 && items[0].Health == "RUNNING" && items[5].Health == "RUNNING"
	})
	r.sameAsConnect("with the second worker back", ecoConnectorsOf(t, w1))
}

// ecoDetailW is a connector in its detail, with the worker of the connector and of each task.
type ecoDetailW struct {
	ecoConnectorItem
	Worker string `json:"worker"`
	Tasks  []struct {
		ID     int    `json:"id"`
		State  string `json:"state"`
		Worker string `json:"worker"`
	} `json:"tasks"`
}

func (r *ecoRun) detailW(name string) ecoDetailW {
	r.t.Helper()
	var d ecoDetailW
	r.getJSON(r.path("/connect/eco/"+name), &d)
	return d
}

func workerMentioned(m map[string]ecoRestStatus, worker string) bool {
	for _, c := range m {
		if c.Status.Connector.Worker == worker {
			return true
		}
		for _, tk := range c.Status.Tasks {
			if tk.Worker == worker {
				return true
			}
		}
	}
	return false
}

func mapKeys[K comparable, V any](m map[K]V) func(func(K) bool) {
	return func(yield func(K) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// sameAsConnect compares what Koncierge says of each connector (states, tasks, the worker of the connector
// and of each task) to what a worker of Connect says.
func (r *ecoRun) sameAsConnect(when string, rest map[string]ecoRestStatus) {
	t := r.t
	t.Helper()
	// Koncierge serves its last reading of Connect (every 30 s): it must reach the state of Connect, not match it at once.
	var diffs []string
	var n int
	check := func() bool {
		diffs = nil
		items, _ := r.connectList("")
		n = len(items)
		if len(items) != len(rest) {
			diffs = append(diffs, fmt.Sprintf("%s: Connect has %d connectors, Koncierge lists %d", when, len(rest), len(items)))
		}
		for _, it := range items {
			want := rest[it.Name]
			d := r.detailW(it.Name)
			if d.Worker != want.Status.Connector.Worker || d.State != want.Status.Connector.State || len(d.Tasks) != len(want.Status.Tasks) {
				diffs = append(diffs, fmt.Sprintf("%s: %s: Koncierge says %s on %q with %d tasks, Connect %s on %q with %d", when, it.Name, d.State, d.Worker, len(d.Tasks), want.Status.Connector.State, want.Status.Connector.Worker, len(want.Status.Tasks)))
				continue
			}
			for i, tk := range d.Tasks {
				if tk.State != want.Status.Tasks[i].State || tk.Worker != want.Status.Tasks[i].Worker || tk.ID != want.Status.Tasks[i].ID {
					diffs = append(diffs, fmt.Sprintf("%s: %s task %d: Koncierge says %s on %q, Connect %s on %q", when, it.Name, tk.ID, tk.State, tk.Worker, want.Status.Tasks[i].State, want.Status.Tasks[i].Worker))
				}
			}
		}
		return len(diffs) == 0
	}
	deadline := time.Now().Add(60 * time.Second)
	for !check() && time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
	}
	for _, d := range diffs {
		t.Error(d)
	}
	if len(diffs) == 0 {
		t.Logf("fact: %s, Koncierge says for each of the %d connectors the same state, the same worker, and for each task the same state and worker as Connect", when, n)
	}
}

// --- 5. The replay of a log whose last message is cancelled behind a transaction still open ----------

func (r *ecoRun) replayBehindTheStableOffset() {
	t, b := r.t, r.b
	t.Logf("--- 5. the replay of a log that ends on a cancelled message, behind a transaction still open")
	commit, abort := kgo.TryCommit, kgo.TryAbort
	b.topic("eco-lso", 1)
	b.topic("eco-lso-dst", 1)
	b.topic("eco-lso-dst2", 1)
	r.waitTopics("eco-lso", "eco-lso-dst", "eco-lso-dst2")

	// 0 and 1: plain; 2: the message of the transaction A; 3: the first of the transaction B, which stays open;
	// 4: the marker of the abort of A. The last stable offset is 3, the end offset is 5, and the last message
	// before the stable offset is cancelled.
	b.writePlain("eco-lso", 0, "plain", 2)
	a, bb := b.txClient("eco-lso-a"), b.txClient("eco-lso-b")
	b.writeIn(a, "eco-lso", 0, "aborted", 1, nil)
	b.writeIn(bb, "eco-lso", 0, "pending", 2, nil)
	if err := a.EndTransaction(context.Background(), abort); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end offset of the log", 30*time.Second, func() bool { return b.total("eco-lso") == 6 })
	want := b.javaCommitted("eco-lso", 0)
	t.Logf("fact: the log has 6 offsets (plain 0-1, a message aborted at 2, two of an open transaction at 3-4, the marker of the abort at 5); the consumer of Java in read_committed reads %v", want)
	if len(want) != 2 || kindCount(want, "plain") != 2 {
		t.Fatalf("the consumer of Java in read_committed reads %v, wanted the two plain messages", want)
	}

	begin := time.Now()
	id, view := r.startReplay(action{"kind": "topic.replay", "topic": "eco-lso", "target": "eco-lso-dst"})
	if view.Messages != 2 || len(view.Partitions) != 1 || view.Partitions[0].Until != 2 && view.Partitions[0].Until != 3 {
		t.Errorf("the preview counts %+v", view)
	}
	var job ecoJob
	waitFor(t, "the replay behind the stable offset to end", 90*time.Second, func() bool {
		job = r.job(id)
		return job.State != "running"
	})
	took := time.Since(begin).Round(100 * time.Millisecond)
	if job.State != "done" || job.DoneMessages != 2 || job.PartitionsDone != 1 {
		t.Errorf("the replay: %+v", job)
	}
	got := valuesOf(b.fetch("eco-lso-dst", 0))
	if len(got) != 2 || kindCount(got, "plain") != 2 {
		t.Errorf("the target holds %v", got)
	}
	t.Logf("fact: the replay of that log (stable offset %d, end %d) ends %s in %v, the two plain messages in the target, equal to what read_committed gives; the end of the scan behind the cancelled message is proved by the raw fetches of the step 1 (the poll alone is silent there, and a silence is never an end)", view.Partitions[0].Until, b.total("eco-lso"), job.State, took)

	// The open transaction ends: the next replay has the whole log, its own messages included.
	if err := bb.EndTransaction(context.Background(), commit); err != nil {
		t.Fatal(err)
	}
	_, view = r.startReplay(action{"kind": "topic.replay", "topic": "eco-lso", "target": "eco-lso-dst2"})
	if view.Messages != 4 {
		t.Errorf("the preview once the transaction has committed counts %d messages, wanted 4", view.Messages)
	}
	waitFor(t, "the second replay to end", 90*time.Second, func() bool {
		return len(b.fetch("eco-lso-dst2", 0)) == 4
	})
	t.Logf("fact: once the open transaction has committed, a replay of the same log has the 4 messages (2 plain, 2 committed), the cancelled one left out")
}

// --- the password is nowhere ----------------------------------------------------------------------

func (r *ecoRun) noPasswordAnywhere(f *ecoFiles) {
	t := r.t
	t.Logf("--- the password of the registry is nowhere")
	secrets := []string{f.password}
	r.tap.mu.Lock()
	for _, resp := range r.tap.seen {
		if bytes.Contains(resp.body, []byte(f.password)) {
			t.Errorf("the password of the registry is in the answer to %s %s", resp.method, resp.path)
		}
	}
	t.Logf("fact: %d responses of the API read", len(r.tap.seen))
	r.tap.mu.Unlock()
	r.s.cmd.Process.Kill()
	r.s.cmd.Wait()
	hits, files, size := scanFor(r.s.dataDir, secrets)
	t.Logf("fact: %d files of the data directory read (%d bytes)", files, size)
	if len(hits) > 0 {
		t.Errorf("the password of the registry is in the files: %v", hits)
	}
	if strings.Contains(r.s.log.String(), f.password) {
		t.Errorf("the password of the registry is in the log of Koncierge")
	}
	t.Logf("fact: %d bytes of log read", r.s.log.Len())
}
