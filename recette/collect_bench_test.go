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
	"math"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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

// The bench of the collects (recette/pass-collect.sh): real brokers of Kafka, 3.9.2 or 4.4.0 (KC_KAFKA_IMAGE),
// one in KRaft combined mode (node 1: broker and controller) and one that is a broker only (node 2), each with
// two agents in its JVM (the jmx_exporter with the rules of Koncierge, Jolokia), and the node_exporter of the
// machine, twice (one per "host"). This file is the bench itself and the oracle: direct readings of the agents,
// kept every second, against which the figures of Koncierge are compared. collect_test.go plays the trials on it.
//
// The trials that come later (the reading of __consumer_offsets, the events of the controller) are methods of
// colRun, called from TestCollectOnARealKafka between its phases: they find the brokers, the traffic and the
// servers of Koncierge there.

const (
	colNetwork   = "kc-collect-net"
	colJmxJar    = "jmx_prometheus_javaagent-1.0.1.jar"
	colAgentUser = "koncierge-agent"
)

// colPorts are the ports of a node, all on 127.0.0.1: the client listener, the page of the jmx_exporter, Jolokia and
// the node_exporter of its host.
var colPorts = map[int]struct{ ext, jmx, jol, node int }{
	1: {29601, 29611, 29621, 29631},
	2: {29602, 29612, 29622, 29632},
}

func colName(id int) string     { return fmt.Sprintf("kc-collect-b%d", id) }
func colNodeName(id int) string { return fmt.Sprintf("kc-collect-node%d", id) }

type colBench struct {
	t       *testing.T
	image   string
	v39     bool // Kafka 3.9: one counter of idle time for every pool of the JVM
	agents  string
	jolokia string // the jar of Jolokia that goes with the version of Kafka
	conf    string // the rules of the jmx_exporter, the certificates
	data    map[int]string
	agentPW string // the password of the agents that are secured
	cl      *kgo.Client
	adm     *kadm.Client
	cancel  context.CancelFunc
}

func colAgentsDir(t *testing.T) string {
	t.Helper()
	for _, d := range []string{os.Getenv("KC_AGENTS_DIR"), "../bench/collect/agents"} {
		if d == "" {
			continue
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(abs, colJmxJar)); err == nil {
			return abs
		}
	}
	t.Fatalf("the jars of the agents are not here (bench/collect/agents, or KC_AGENTS_DIR): they are not in git")
	return ""
}

// colDown removes every container, volume and network of the bench.
func colDown() {
	for _, n := range []string{colName(1), colName(2), colNodeName(1), colNodeName(2)} {
		exec.Command("docker", "rm", "-fv", n).Run()
	}
	exec.Command("docker", "network", "rm", colNetwork).Run()
}

// colUp starts the two brokers and the two node_exporters, and the traffic. The bench is removed at the end.
func colUp(t *testing.T) *colBench {
	t.Helper()
	colDown()
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	b := &colBench{t: t, image: image, v39: strings.Contains(image, ":3."), agents: colAgentsDir(t), data: map[int]string{}}
	b.jolokia = "jolokia-agent-2.6.3.jar"
	if b.v39 {
		b.jolokia = "jolokia-agent-1.7.2.jar"
	}
	for _, need := range []string{image, "prom/node-exporter:v1.8.2"} {
		if err := exec.Command("docker", "image", "inspect", need).Run(); err != nil {
			t.Fatalf("the image %s is not here, and images are never pulled", need)
		}
	}
	for _, jar := range []string{colJmxJar, b.jolokia} {
		if _, err := os.Stat(filepath.Join(b.agents, jar)); err != nil {
			t.Fatalf("the agent %s is not in %s", jar, b.agents)
		}
	}
	b.conf = t.TempDir()
	if err := os.Chmod(b.conf, 0o755); err != nil {
		t.Fatal(err)
	}
	rules, err := os.ReadFile("../bench/collect/jmx-exporter-kafka.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.conf, "rules.yml"), rules, 0o644); err != nil {
		t.Fatal(err)
	}
	for id := 1; id <= 2; id++ {
		dir, err := os.MkdirTemp("", fmt.Sprintf("kc-collect-data%d-", id))
		if err != nil {
			t.Fatal(err)
		}
		os.Chmod(dir, 0o777)
		b.data[id] = dir
	}
	t.Cleanup(func() {
		if b.cancel != nil {
			b.cancel()
		}
		if b.cl != nil {
			b.cl.Close()
		}
		if t.Failed() {
			for _, n := range []string{colName(1), colName(2)} {
				out, _ := exec.Command("docker", "logs", "--tail", "15", n).CombinedOutput()
				t.Logf("docker logs %s:\n%s", n, out)
			}
		}
		colDown()
		for _, dir := range b.data {
			// The broker writes as its own user: let the image of Alpine remove what it wrote.
			exec.Command("docker", "run", "--rm", "--pull=never", "-v", dir+":/d", "alpine:3.21", "sh", "-c", "rm -rf /d/* /d/.[!.]*").Run()
			os.RemoveAll(dir)
		}
	})
	if out, err := exec.Command("docker", "network", "create", colNetwork).CombinedOutput(); err != nil {
		t.Fatalf("network: %v\n%s", err, out)
	}
	for id := 1; id <= 2; id++ {
		if out, err := exec.Command("docker", "run", "-d", "--name", colNodeName(id), "--net=host", "--pid=host", "-v", "/:/host:ro", "prom/node-exporter:v1.8.2",
			"--path.rootfs=/host", fmt.Sprintf("--web.listen-address=127.0.0.1:%d", colPorts[id].node)).CombinedOutput(); err != nil {
			t.Fatalf("node_exporter %d: %v\n%s", id, err, out)
		}
	}
	b.startBroker(1, false)
	b.startBroker(2, false)

	cl, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext), fmt.Sprintf("localhost:%d", colPorts[2].ext)), kgo.ClientID("recette-collect"),
		kgo.RecordPartitioner(kgo.RoundRobinPartitioner()), kgo.DefaultProduceTopic("kc-load"), kgo.ProducerLinger(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	b.cl, b.adm = cl, kadm.NewClient(cl)
	seen, ready := "nothing yet", false
	t.Cleanup(func() {
		if t.Failed() && !ready {
			t.Logf("the last answer to the brokers metadata request: %s", seen)
			// A client that is new, and what the listener EXTERNAL says from inside the container of each node.
			if fresh, err := kgo.NewClient(kgo.SeedBrokers("localhost:29601", "localhost:29602")); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				m, err := kadm.NewClient(fresh).BrokerMetadata(ctx)
				cancel()
				fresh.Close()
				t.Logf("a new client sees %v (error %v)", m.Brokers.NodeIDs(), err)
			}
			for id := 1; id <= 2; id++ {
				out, _ := exec.Command("docker", "exec", "-e", "KAFKA_OPTS=", colName(id), "/opt/kafka/bin/kafka-broker-api-versions.sh", "--bootstrap-server", fmt.Sprintf("localhost:%d", colPorts[id].ext)).CombinedOutput()
				var ids []string
				for _, l := range strings.Split(string(out), "\n") {
					if strings.Contains(l, "(id:") {
						ids = append(ids, strings.TrimSpace(l))
					}
				}
				t.Logf("EXTERNAL as node %d sees it: %v", id, ids)
			}
			// What the brokers say of each other, asked inside the network of the bench, without the agents in the JVM of the tool.
			for _, n := range []string{colName(1), colName(2)} {
				out, _ := exec.Command("docker", "exec", "-e", "KAFKA_OPTS=", n, "/opt/kafka/bin/kafka-broker-api-versions.sh", "--bootstrap-server", n+":9092").CombinedOutput()
				var ids []string
				for _, l := range strings.Split(string(out), "\n") {
					if strings.Contains(l, "(id:") {
						ids = append(ids, strings.TrimSpace(l))
					}
				}
				t.Logf("brokers as %s sees them: %v", n, ids)
			}
			for _, a := range []string{"127.0.0.1:29601", "localhost:29601", "[::1]:29601", "127.0.0.1:29602"} {
				conn, err := net.DialTimeout("tcp", a, 2*time.Second)
				if err == nil {
					conn.Close()
				}
				t.Logf("dial %s: %v", a, err)
			}
		}
	})
	// A client made before the brokers were there goes on saying that there is one (its answer to a request for the brokers
	// alone is not refreshed, found by this bench): the wait is made with clients that are new.
	waitFor(t, "the two brokers to join", 180*time.Second, func() bool {
		return b.brokersSeen() == 2
	})
	{
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		m1, err1 := b.adm.BrokerMetadata(ctx)
		m2, err2 := b.adm.Metadata(ctx)
		cancel()
		ready = true
		seen = fmt.Sprintf("BrokerMetadata %d brokers (%v), Metadata %d brokers (%v)", len(m1.Brokers), err1, len(m2.Brokers), err2)
		t.Logf("fact: the client of the bench, made before the brokers were there, answers %s", seen)
	}
	waitFor(t, "the pages of the four agents", 60*time.Second, func() bool {
		for id := 1; id <= 2; id++ {
			p := colPorts[id]
			for _, u := range []string{fmt.Sprintf("http://127.0.0.1:%d/metrics", p.jmx), fmt.Sprintf("http://127.0.0.1:%d/jolokia/version", p.jol), fmt.Sprintf("http://127.0.0.1:%d/metrics", p.node)} {
				resp, err := http.Get(u)
				if err != nil {
					return false
				}
				resp.Body.Close()
				if resp.StatusCode != 200 {
					return false
				}
			}
		}
		return true
	})
	res, err := b.adm.CreateTopic(context.Background(), 3, 2, nil, "kc-load")
	if err == nil {
		err = res.Err
	}
	if err != nil {
		t.Fatalf("create the topic: %v", err)
	}
	return b
}

// brokersSeen counts the brokers that a client that is new is told of.
func (b *colBench) brokersSeen() int {
	fresh, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext), fmt.Sprintf("localhost:%d", colPorts[2].ext)))
	if err != nil {
		return -1
	}
	defer fresh.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := kadm.NewClient(fresh).BrokerMetadata(ctx)
	if err != nil {
		return -1
	}
	return len(m.Brokers)
}

// startBroker (re)starts a node. A secure node has its two agents on https with a basic authentication.
func (b *colBench) startBroker(id int, secure bool) {
	t := b.t
	t.Helper()
	p, name := colPorts[id], colName(id)
	exec.Command("docker", "rm", "-fv", name).Run()
	jolOpts := fmt.Sprintf("host=0.0.0.0,port=%d", p.jol)
	jmxConf := "/opt/conf/rules.yml"
	if secure {
		jolOpts += fmt.Sprintf(",protocol=https,keystore=/opt/conf/agent.p12,keystorePassword=changeit,keyStoreType=PKCS12,authMode=basic,user=%s,password=%s", colAgentUser, b.agentPW)
		jmxConf = "/opt/conf/rules-secure.yml"
	}
	opts := fmt.Sprintf("-javaagent:/opt/agents/%s=%s -javaagent:/opt/agents/%s=0.0.0.0:%d:%s", b.jolokia, jolOpts, colJmxJar, p.jmx, jmxConf)
	roles, listeners, voters := "broker", fmt.Sprintf("EXTERNAL://:%d,INTERNAL://:9092", p.ext), colName(1)+":9093"
	if id == 1 {
		roles, listeners = "broker,controller", fmt.Sprintf("EXTERNAL://:%d,INTERNAL://:9092,CONTROLLER://:9093", p.ext)
	}
	pub := func(port int) string { return fmt.Sprintf("127.0.0.1:%d:%d", port, port) }
	args := []string{"run", "-d", "--name", name, "--network", colNetwork, "-p", pub(p.ext), "-p", pub(p.jmx), "-p", pub(p.jol),
		"-v", b.agents + ":/opt/agents:ro", "-v", b.conf + ":/opt/conf:ro", "-v", b.data[id] + ":/data",
		"-e", fmt.Sprintf("KAFKA_NODE_ID=%d", id), "-e", "CLUSTER_ID=koncierge-collect-001", "-e", "KAFKA_PROCESS_ROLES=" + roles,
		"-e", "KAFKA_CONTROLLER_QUORUM_VOTERS=1@" + voters, "-e", "KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER",
		"-e", "KAFKA_LISTENERS=" + listeners,
		"-e", fmt.Sprintf("KAFKA_ADVERTISED_LISTENERS=EXTERNAL://localhost:%d,INTERNAL://%s:9092", p.ext, name),
		"-e", "KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=EXTERNAL:PLAINTEXT,INTERNAL:PLAINTEXT,CONTROLLER:PLAINTEXT",
		"-e", "KAFKA_INTER_BROKER_LISTENER_NAME=INTERNAL", "-e", "KAFKA_LOG_DIRS=/data",
		"-e", "KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=2", "-e", "KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1", "-e", "KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1",
		"-e", "KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0", "-e", "KAFKA_AUTO_CREATE_TOPICS_ENABLE=false", "-e", "KAFKA_MIN_INSYNC_REPLICAS=1",
		"-e", "KAFKA_REPLICA_LAG_TIME_MAX_MS=10000", "-e", "KAFKA_HEAP_OPTS=-Xms384m -Xmx384m", "-e", "KAFKA_OPTS=" + opts, b.image}
	if id == 1 {
		// The controller fences a broker that has sent no heartbeat for broker.session.timeout.ms (9 s by default). At 60 s, a broker that
		// is paused (docker pause) stays registered, and mute, for as long as the trial of collect_mute_test.go watches it, and is fenced
		// after: the two cases are told apart by the clock, not by luck. A clean stop (phase 2) leaves the registration at once.
		args = slices.Insert(args, len(args)-1, "-e", "KAFKA_BROKER_SESSION_TIMEOUT_MS=60000")
	}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		t.Fatalf("start the node %d: %v\n%s", id, err, out)
	}
}

// startTraffic writes 2,000 messages of 200 bytes a second to kc-load and reads them with a group, until the end of the test.
func (b *colBench) startTraffic() {
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		value := bytes.Repeat([]byte("x"), 200)
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				for range 200 {
					b.cl.Produce(ctx, &kgo.Record{Value: value}, nil)
				}
			}
		}
	}()
	go func() {
		cl, err := kgo.NewClient(kgo.SeedBrokers(fmt.Sprintf("localhost:%d", colPorts[1].ext), fmt.Sprintf("localhost:%d", colPorts[2].ext)), kgo.ClientID("recette-collect-read"),
			kgo.ConsumerGroup("kc-collect-g"), kgo.ConsumeTopics("kc-load"))
		if err != nil {
			return
		}
		defer cl.Close()
		for ctx.Err() == nil {
			cl.PollFetches(ctx)
		}
	}()
}

// colLoad puts a steady load on the machine, that the node_exporters can measure: two busy loops, a write to the disk,
// a few datagrams to the gateway (the only traffic that leaves by the network card, the brokers talk over the bridge).
func (b *colBench) startLoad(ctx context.Context) {
	for range 2 {
		go func() {
			x := 1.0
			for ctx.Err() == nil {
				for range 1_000_000 {
					x = x*1.0000001 + 0.5
				}
			}
			_ = x
		}()
	}
	go func() {
		f, err := os.CreateTemp("", "kc-collect-load-")
		if err != nil {
			return
		}
		defer os.Remove(f.Name())
		defer f.Close()
		block := bytes.Repeat([]byte("d"), 512<<10)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for n := 0; ctx.Err() == nil; n++ {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			f.WriteAt(block, int64(n%40)*int64(len(block)))
			f.Sync()
		}
	}()
	if gw := colGateway(); gw != "" {
		go func() {
			conn, err := net.Dial("udp", gw+":9")
			if err != nil {
				return
			}
			defer conn.Close()
			dgram := bytes.Repeat([]byte("n"), 1200)
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			for ctx.Err() == nil {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					conn.Write(dgram)
				}
			}
		}()
	}
}

// colGateway is the default gateway of the machine, from /proc/net/route.
func colGateway() string {
	raw, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n")[1:] {
		f := strings.Fields(line)
		if len(f) > 3 && f[1] == "00000000" {
			v, err := strconv.ParseUint(f[2], 16, 32)
			if err != nil {
				return ""
			}
			return fmt.Sprintf("%d.%d.%d.%d", v&0xff, v>>8&0xff, v>>16&0xff, v>>24&0xff)
		}
	}
	return ""
}

// --- the certificates of the secure agents ------------------------------------------------------------

type colCerts struct {
	caPEM  []byte
	caFile string
}

// colSecure makes the CA, the certificate of the agents and their PKCS12 keystore (openssl, which gives the entry the alias
// the jmx_exporter asks for), the rules file of the jmx_exporter with its httpServer section, and the password file of Koncierge.
func (b *colBench) colSecure() *colCerts {
	t := b.t
	t.Helper()
	raw := make([]byte, 9)
	rand.Read(raw)
	b.agentPW = "kc-" + hex.EncodeToString(raw)
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caT := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "koncierge-collect-ca"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, caT, caT, &caKey.PublicKey, caKey)
	ca, _ := x509.ParseCertificate(caDER)
	srvKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	srvT := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(48 * time.Hour),
		DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	srvDER, _ := x509.CreateCertificate(rand.Reader, srvT, ca, &srvKey.PublicKey, caKey)
	keyDER, _ := x509.MarshalPKCS8PrivateKey(srvKey)
	write := func(name string, data []byte) string {
		p := filepath.Join(b.conf, name)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caFile := write("ca.pem", caPEM)
	crt := write("agent.crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}))
	key := write("agent.key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	if out, err := exec.Command("openssl", "pkcs12", "-export", "-in", crt, "-inkey", key, "-certfile", caFile, "-name", "localhost",
		"-out", filepath.Join(b.conf, "agent.p12"), "-passout", "pass:changeit").CombinedOutput(); err != nil {
		t.Fatalf("openssl pkcs12: %v\n%s", err, out)
	}
	os.Chmod(filepath.Join(b.conf, "agent.p12"), 0o644)
	rules, _ := os.ReadFile(filepath.Join(b.conf, "rules.yml"))
	secure := string(rules) + fmt.Sprintf("httpServer:\n  authentication:\n    basic:\n      username: %s\n      password: %s\n  ssl:\n    keyStore:\n      filename: /opt/conf/agent.p12\n      password: changeit\n    certificate:\n      alias: localhost\n", colAgentUser, b.agentPW)
	write("rules-secure.yml", []byte(secure))
	write("agent.pw", []byte(b.agentPW))
	write("wrong.pw", []byte(b.agentPW+"-not"))
	return &colCerts{caPEM: caPEM, caFile: caFile}
}

// --- the direct readings of the agents ------------------------------------------------------------------

var (
	colLabelRE  = regexp.MustCompile(`([a-zA-Z_][a-zA-Z0-9_]*)="((?:[^"\\]|\\.)*)"`)
	colSeriesRE = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{.*\})? +(\S+)(?: +\S+)?$`)
)

// colCanon writes a series as name{k="v",...}, the labels sorted.
func colCanon(name, labels string) string {
	ms := colLabelRE.FindAllStringSubmatch(labels, -1)
	if len(ms) == 0 {
		return name
	}
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = m[1] + `="` + m[2] + `"`
	}
	sort.Strings(parts)
	return name + "{" + strings.Join(parts, ",") + "}"
}

// colHTTP is a client for the agents: the CA of the run when there is one.
func colHTTP(caPEM []byte) *http.Client {
	tr := &http.Transport{}
	if caPEM != nil {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(caPEM)
		tr.TLSClientConfig = &tls.Config{RootCAs: pool}
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: tr}
}

// colPromRead reads a Prometheus page into its series.
func colPromRead(cl *http.Client, url, user, pw string) (map[string]float64, error) {
	req, _ := http.NewRequest("GET", url, nil)
	if user != "" {
		req.SetBasicAuth(user, pw)
	}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return colParseProm(raw), nil
}

// colParseProm reads the text of a Prometheus page into its series.
func colParseProm(raw []byte) map[string]float64 {
	out := map[string]float64{}
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		m := colSeriesRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		v, err := strconv.ParseFloat(m[3], 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		out[colCanon(m[1], m[2])] = v
	}
	return out
}

// colJ is an attribute of an MBean.
type colJ struct{ mbean, attr, path string }

func (j colJ) key() string { return j.mbean + "|" + j.attr + "|" + j.path }

// colJolRead asks Jolokia for the attributes in one bulk request, and keys the answers by mbean|attribute|path.
func colJolRead(cl *http.Client, url, user, pw string, wants []colJ) (map[string]float64, error) {
	reqs := make([]map[string]any, len(wants))
	for i, w := range wants {
		reqs[i] = map[string]any{"type": "read", "mbean": w.mbean, "attribute": w.attr}
		if w.path != "" {
			reqs[i]["path"] = w.path
		}
	}
	body, _ := json.Marshal(reqs)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.SetBasicAuth(user, pw)
	}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var answers []struct {
		Status int `json:"status"`
		Value  any `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answers); err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for i, a := range answers {
		if i >= len(wants) {
			break
		}
		if v, ok := a.Value.(float64); ok && a.Status == 200 {
			out[wants[i].key()] = v
		}
	}
	return out, nil
}

// colTapEvery is the pace of the direct readings. Koncierge's windows last a minute and a gauge can dip for a few seconds after
// a collection of the garbage or rise with the activity of the machine: readings 5 s apart left holes in what Koncierge's values
// are compared to (T16.74).
const colTapEvery = time.Second

// colAfterWait is how long a comparison waits for a direct reading later than the date it compares (T16.77).
const colAfterWait = 15 * time.Second

// colTap keeps what an agent says every colTapEvery.
type colTap struct {
	name  string
	read  func() (map[string]float64, error)
	mu    sync.Mutex
	snaps []colSnap
	// stalled is the last reading at which a wait for a later one ran out: while the tap gives no new reading, the next waits
	// do not start again (a stopped broker would make every metric wait for the full time).
	stalled time.Time
}

type colSnap struct {
	at   time.Time
	vals map[string]float64
}

func (c *colTap) run(ctx context.Context) {
	tick := time.NewTicker(colTapEvery)
	defer tick.Stop()
	for {
		if vals, err := c.read(); err == nil {
			c.mu.Lock()
			c.snaps = append(c.snaps, colSnap{time.Now(), vals})
			c.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// after waits, for at most max, until the tap holds a reading later than a date, and gives the date of the last reading. A date
// that Koncierge gives can be a few seconds younger than the last reading of the test, which then brackets nothing. ok is false
// when no later reading came, or when the tap has said nothing for longer than the wait before the date (it is not read any more:
// waiting would tell nothing).
func (c *colTap) after(at time.Time, max time.Duration) (last time.Time, ok bool) {
	deadline := time.Now().Add(max)
	for {
		c.mu.Lock()
		if n := len(c.snaps); n > 0 {
			last = c.snaps[n-1].at
		}
		stalled := last.Equal(c.stalled)
		c.mu.Unlock()
		if last.After(at) {
			return last, true
		}
		if last.IsZero() || stalled || at.Sub(last) > max {
			return last, false
		}
		if !time.Now().Before(deadline) {
			c.mu.Lock()
			c.stalled = last
			c.mu.Unlock()
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// value gives a counter at a date, by interpolation between the two readings that surround it.
func (c *colTap) value(key string, at time.Time) (float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := 1; i < len(c.snaps); i++ {
		a, b := c.snaps[i-1], c.snaps[i]
		if at.Before(a.at) || at.After(b.at) {
			continue
		}
		va, ok1 := a.vals[key]
		vb, ok2 := b.vals[key]
		if !ok1 || !ok2 {
			return 0, false
		}
		f := float64(at.Sub(a.at)) / float64(b.at.Sub(a.at))
		return va + (vb-va)*f, true
	}
	return 0, false
}

// ratioSpan gives the lowest and the highest ratio of two counters over the minutes that end in a window (the busy part of the
// processor time): the reading that made a value fell somewhere in it.
func (c *colTap) ratioSpan(part, whole func(colSnap) float64, from, to time.Time) (lo, hi float64, ok bool) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for end := from; !end.After(to); end = end.Add(time.Second) {
		s1, s0 := c.near(end), c.near(end.Add(-time.Minute))
		if dt := whole(s1) - whole(s0); dt > 0 && s1.at.After(s0.at) {
			v := (part(s1) - part(s0)) / dt
			lo, hi = math.Min(lo, v), math.Max(hi, v)
		}
	}
	return lo, hi, !math.IsInf(lo, 1)
}

// span gives the lowest and the highest value of a series read in a window, and how many readings that is.
func (c *colTap) span(key string, from, to time.Time) (lo, hi float64, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, s := range c.snaps {
		if s.at.Before(from) || s.at.After(to) {
			continue
		}
		if v, ok := s.vals[key]; ok {
			lo, hi = math.Min(lo, v), math.Max(hi, v)
			n++
		}
	}
	return
}

// has says whether any reading holds the series.
func (c *colTap) has(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.snaps {
		if _, ok := s.vals[key]; ok {
			return true
		}
	}
	return false
}
