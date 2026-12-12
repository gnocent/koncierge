//go:build bench

package recette

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
)

// Criteria 3 to 7 and 10 of the v7 on a real Kafka: the mini-bench with SASL
// (PLAIN and SCRAM-SHA-512), TLS and ACLs, where Koncierge signs in as kc, a
// SCRAM account that is no super user. The image is KC_KAFKA_IMAGE
// (recette/pass-security.sh plays 3.9.2 and 4.4.0). The oracles are Kafka
// itself: clients of the principals (do they produce, read, describe?) and the
// tools of the container (kafka-acls.sh, kafka-configs.sh, kafka-topics.sh,
// kafka-get-offsets.sh). The facts that the run finds out are logged as
// "fact: ..." lines.

const (
	secureBroker = "localhost:29393"
	secureCAFile = "../banc-consoles/secure/certs/ca.pem"
)

// secureBench is the mini-bench and a client of its super user.
type secureBench struct {
	t     *testing.T
	ca    string // absolute path of the CA of the bench
	tls   *tls.Config
	admin *kgo.Client // PLAIN admin, a super user; writes to a partition it names
	adm   *kadm.Client
}

// secureUp starts the mini-bench (a bench left by an earlier run is removed
// first: it would keep its ACLs) and removes it at the end of the test.
func secureUp(t *testing.T) *secureBench {
	t.Helper()
	down := func() {
		exec.Command("docker", "compose", "-f", "../banc-consoles/secure/compose.yaml", "down", "-v").Run()
	}
	down()
	t.Cleanup(down)
	if out, err := exec.Command("bash", "../banc-consoles/secure/up.sh").CombinedOutput(); err != nil {
		t.Fatalf("up: %v\n%s", err, out)
	}
	ca, err := filepath.Abs(secureCAFile)
	if err != nil {
		t.Fatal(err)
	}
	pem, err := os.ReadFile(ca)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	b := &secureBench{t: t, ca: ca, tls: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	b.admin = b.client(plain.Auth{User: "admin", Pass: "admin-banc"}.AsMechanism(), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	b.adm = kadm.NewClient(b.admin)
	return b
}

// client signs in to the bench as a principal.
func (b *secureBench) client(mech sasl.Mechanism, opts ...kgo.Opt) *kgo.Client {
	b.t.Helper()
	cl, err := kgo.NewClient(append([]kgo.Opt{kgo.SeedBrokers(secureBroker), kgo.DialTLSConfig(b.tls), kgo.SASL(mech), kgo.ClientID("recette-security"), kgo.DisableIdempotentWrite()}, opts...)...)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(cl.Close)
	return cl
}

func (b *secureBench) scram(user, password string, opts ...kgo.Opt) *kgo.Client {
	return b.client(scram.Auth{User: user, Pass: password}.AsSha512Mechanism(), opts...)
}

// signsIn says whether the broker takes the account of a SCRAM credential.
func (b *secureBench) signsIn(user, password string) bool {
	cl, err := kgo.NewClient(kgo.SeedBrokers(secureBroker), kgo.DialTLSConfig(b.tls), kgo.SASL(scram.Auth{User: user, Pass: password}.AsSha512Mechanism()), kgo.ClientID("recette-signin"))
	if err != nil {
		b.t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return cl.Ping(ctx) == nil
}

// tool runs a Kafka tool of the container through the plaintext listener, as
// the super user ANONYMOUS.
func (b *secureBench) tool(name string, args ...string) string {
	b.t.Helper()
	return secureTool(b.t, name, args...)
}

// topic creates a topic through the super user.
func (b *secureBench) topic(name string, partitions int32, config map[string]string) {
	b.t.Helper()
	cfg := map[string]*string{}
	for k, v := range config {
		cfg[k] = &v
	}
	r, err := b.adm.CreateTopic(context.Background(), partitions, 1, cfg, name)
	if err == nil {
		err = r.Err
	}
	if err != nil {
		b.t.Fatalf("create topic %s: %v", name, err)
	}
}

// produce writes records through the super user: values to a partition.
func (b *secureBench) produce(topic string, partition int32, n int, stamp func(i int) time.Time) {
	b.t.Helper()
	recs := make([]*kgo.Record, n)
	for i := range recs {
		recs[i] = &kgo.Record{Topic: topic, Partition: partition, Key: []byte("k" + strconv.Itoa(i)), Value: []byte(fmt.Sprintf("%s-%d-%d", topic, partition, i))}
		if stamp != nil {
			recs[i].Timestamp = stamp(i)
		}
	}
	if err := b.admin.ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
		b.t.Fatalf("produce on %s/%d: %v", topic, partition, err)
	}
}

// scramAccount makes an account of the cluster, through the super user.
func (b *secureBench) scramAccount(user, password string) {
	b.t.Helper()
	r, err := b.adm.AlterUserSCRAMs(context.Background(), nil, []kadm.UpsertSCRAM{{User: user, Mechanism: kadm.ScramSha512, Iterations: 4096, Password: password}})
	if err == nil {
		err = r.Error()
	}
	if err != nil {
		b.t.Fatalf("scram account %s: %v", user, err)
	}
}

// aclSpec is an ACL as Kafka's own enums say it.
type aclSpec struct {
	principal string
	typ       kmsg.ACLResourceType
	pattern   kmsg.ACLResourcePatternType
	name      string
	op        kmsg.ACLOperation
	perm      kmsg.ACLPermissionType
	host      string // empty: every host (*)
}

const (
	lit  = kmsg.ACLResourcePatternTypeLiteral
	pfx  = kmsg.ACLResourcePatternTypePrefixed
	yes  = kmsg.ACLPermissionTypeAllow
	no   = kmsg.ACLPermissionTypeDeny
	tpc  = kmsg.ACLResourceTypeTopic
	grp  = kmsg.ACLResourceTypeGroup
	clus = kmsg.ACLResourceTypeCluster
)

// acls builds the specs of one principal on one resource, one per operation.
func acls(perm kmsg.ACLPermissionType, principal string, typ kmsg.ACLResourceType, pattern kmsg.ACLResourcePatternType, name string, ops ...kmsg.ACLOperation) []aclSpec {
	var out []aclSpec
	for _, op := range ops {
		out = append(out, aclSpec{principal: principal, typ: typ, pattern: pattern, name: name, op: op, perm: perm})
	}
	return out
}

// fromHost puts the specs on one host only.
func fromHost(host string, specs []aclSpec) []aclSpec {
	for i := range specs {
		specs[i].host = host
	}
	return specs
}

func (b *secureBench) addACLs(specs ...aclSpec) {
	b.t.Helper()
	req := kmsg.NewPtrCreateACLsRequest()
	for _, s := range specs {
		c := kmsg.NewCreateACLsRequestCreation()
		c.ResourceType, c.ResourceName, c.ResourcePatternType = s.typ, s.name, s.pattern
		c.Principal, c.Host, c.Operation, c.PermissionType = s.principal, cmp.Or(s.host, "*"), s.op, s.perm
		req.Creations = append(req.Creations, c)
	}
	resp, err := req.RequestWith(context.Background(), b.admin)
	if err != nil {
		b.t.Fatal(err)
	}
	for i, r := range resp.Results {
		if e := kerr.ErrorForCode(r.ErrorCode); e != nil {
			b.t.Fatalf("create ACL %+v: %v", specs[i], e)
		}
	}
}

// removeACLsOf removes every ACL of a principal.
func (b *secureBench) removeACLsOf(principal string) {
	b.t.Helper()
	req := kmsg.NewPtrDeleteACLsRequest()
	f := kmsg.NewDeleteACLsRequestFilter()
	f.ResourceType, f.ResourcePatternType, f.Operation, f.PermissionType = kmsg.ACLResourceTypeAny, kmsg.ACLResourcePatternTypeAny, kmsg.ACLOperationAny, kmsg.ACLPermissionTypeAny
	f.Principal = &principal
	req.Filters = append(req.Filters, f)
	if _, err := req.RequestWith(context.Background(), b.admin); err != nil {
		b.t.Fatal(err)
	}
}

// --- what Kafka does -------------------------------------------------------------------

const (
	allowed = "allow"
	denied  = "deny"
)

// verdictOf turns what a request came to into allow or deny; any other
// failure is told as it is.
func verdictOf(err error) string {
	switch {
	case err == nil:
		return allowed
	case errors.Is(err, kerr.TopicAuthorizationFailed):
		return denied
	}
	return "error: " + err.Error()
}

// kafkaDoes asks Kafka: does this principal do this operation on this topic?
func (b *secureBench) kafkaDoes(cl *kgo.Client, user, password, topic, op string) string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch op {
	case "Write":
		return verdictOf(cl.ProduceSync(ctx, &kgo.Record{Topic: topic, Value: []byte("probe")}).FirstErr())
	case "Describe":
		req := kmsg.NewPtrMetadataRequest()
		rt := kmsg.NewMetadataRequestTopic()
		rt.Topic = &topic
		req.Topics = append(req.Topics, rt)
		resp, err := req.RequestWith(ctx, cl)
		if err != nil {
			return "error: " + err.Error()
		}
		return verdictOf(kerr.ErrorForCode(resp.Topics[0].ErrorCode))
	case "DescribeConfigs":
		req := kmsg.NewPtrDescribeConfigsRequest()
		rr := kmsg.NewDescribeConfigsRequestResource()
		rr.ResourceType, rr.ResourceName = kmsg.ConfigResourceTypeTopic, topic
		req.Resources = append(req.Resources, rr)
		resp, err := req.RequestWith(ctx, cl)
		if err != nil {
			return "error: " + err.Error()
		}
		return verdictOf(kerr.ErrorForCode(resp.Resources[0].ErrorCode))
	case "Read":
		reader := b.scram(user, password, kgo.ConsumeTopics(topic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.FetchMaxWait(time.Second))
		defer reader.Close()
		for ctx.Err() == nil {
			fetches := reader.PollFetches(ctx)
			if fetches.NumRecords() > 0 {
				return allowed
			}
			for _, fe := range fetches.Errors() {
				if errors.Is(fe.Err, kerr.TopicAuthorizationFailed) {
					return denied
				}
			}
		}
		return "error: neither a record nor a refusal in 20 s"
	}
	b.t.Fatalf("operation %s is not asked of Kafka", op)
	return ""
}

// --- Koncierge, over its API ------------------------------------------------------------

// tap keeps every response of the API: the password of an account must be in
// none of them but the one that gives it.
type tap struct {
	next http.RoundTripper
	mu   sync.Mutex
	seen []tapped
}

type tapped struct {
	method, path string
	status       int
	body         []byte
}

func (p *tap) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := p.next.RoundTrip(r)
	if err != nil {
		return resp, err
	}
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(b))
	p.mu.Lock()
	p.seen = append(p.seen, tapped{r.Method, r.URL.RequestURI(), resp.StatusCode, b})
	p.mu.Unlock()
	return resp, nil
}

func (p *tap) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.seen)
}

// secureRun is one run of the test: Koncierge, signed in to the bench as kc.
type secureRun struct {
	t     *testing.T
	b     *secureBench
	s     *server
	c     *client
	tap   *tap
	image string
	// passwords are the secrets of the run, which no file and no answer of the
	// API may hold, and revealed the responses (by their rank among those the
	// tap kept) that give a generated one.
	passwords []string
	revealed  []int
}

func (r *secureRun) path(cluster, rest string) string {
	return "/api/v1/clusters/" + cluster + rest
}

// plan previews an action and decodes the plan.
func (r *secureRun) plan(cluster string, a action) actionPlan {
	r.t.Helper()
	status, b := r.c.do("POST", r.path(cluster, "/actions/plan"), a)
	if status != 200 {
		r.t.Fatalf("plan %v on %s: %d %s", a["kind"], cluster, status, b)
	}
	var p actionPlan
	if err := json.Unmarshal(b, &p); err != nil {
		r.t.Fatal(err)
	}
	return p
}

// execute runs what a plan showed, with its fingerprint and the confirmation
// that it asks, like the interface does.
func (r *secureRun) execute(cluster string, a action, p actionPlan) (int, []byte) {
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
	return r.c.do("POST", r.path(cluster, "/actions/execute"), body)
}

// apply previews an action on the cluster secure, requires that nothing blocks
// it, runs it and gives the plan and the answer of the execution.
func (r *secureRun) apply(a action) (actionPlan, []byte) {
	r.t.Helper()
	p := r.plan("secure", a)
	if len(p.Blockers) != 0 {
		r.t.Fatalf("%v is blocked: %+v", a["kind"], p.Blockers)
	}
	status, b := r.execute("secure", a, p)
	if status != 200 {
		r.t.Fatalf("execute %v: %d %s", a["kind"], status, b)
	}
	return p, b
}

// note says whether a plan carries a note (a blocker or a warning) of that code.
func hasNote(notes []actionNote, code string) bool {
	return slices.ContainsFunc(notes, func(n actionNote) bool { return n.Code == code })
}

// getJSON reads a route of the API and requires a 200.
func (r *secureRun) getJSON(path string, v any) {
	r.t.Helper()
	if status := r.c.get(path, v); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
}

type accessRight struct {
	Operation string `json:"operation"`
	Effect    string `json:"effect"`
	Hosts     []struct {
		Host   string `json:"host"`
		Effect string `json:"effect"`
	} `json:"hosts"`
}

type accessAnswer struct {
	State    string `json:"state"`
	Settings struct {
		SuperUsersKnown bool     `json:"super_users_known"`
		SuperUsers      []string `json:"super_users"`
	} `json:"settings"`
	Resource *struct {
		ACLs       int  `json:"acls"`
		NoACL      bool `json:"no_acl"`
		Principals []struct {
			Principal string        `json:"principal"`
			Rights    []accessRight `json:"rights"`
		} `json:"principals"`
	} `json:"resource"`
	Principal *struct {
		Principal string `json:"principal"`
		SuperUser *bool  `json:"super_user"`
		Patterns  []struct {
			ResourceType string        `json:"resource_type"`
			Pattern      string        `json:"pattern"`
			Name         string        `json:"name"`
			Rights       []accessRight `json:"rights"`
			Covers       *struct {
				Count  int      `json:"count"`
				Sample []string `json:"sample"`
			} `json:"covers"`
		} `json:"patterns"`
	} `json:"principal"`
}

func effectOf(rights []accessRight, op string) string {
	for _, r := range rights {
		if r.Operation == op {
			return r.Effect
		}
	}
	return "none"
}

// accessOfTopic is the answer "who may do what on this topic".
func (r *secureRun) accessOfTopic(topic string) accessAnswer {
	r.t.Helper()
	var a accessAnswer
	r.getJSON(r.path("secure", "/security/access?resource="+url.QueryEscape("topic:"+topic)), &a)
	return a
}

// accessOfPrincipal is the answer "what may this principal do".
func (r *secureRun) accessOfPrincipal(principal string) accessAnswer {
	r.t.Helper()
	var a accessAnswer
	r.getJSON(r.path("secure", "/security/access?principal="+url.QueryEscape(principal)), &a)
	return a
}

// verdictByResource reads one verdict from the answer about a topic: the rights
// of the principal, else those of everyone (User:*).
func verdictByResource(a accessAnswer, principal, op string) string {
	if a.Resource == nil {
		return "no resource in the answer"
	}
	for _, name := range []string{principal, "User:*"} {
		for _, p := range a.Resource.Principals {
			if p.Principal == name {
				if effectOf(p.Rights, op) == "allow" {
					return allowed
				}
				return denied
			}
		}
	}
	return denied
}

// verdictByPrincipal reads one verdict from the answer about a principal: the
// patterns that reach the topic, a denial winning over an allowance.
func verdictByPrincipal(a accessAnswer, topic, op string) string {
	if a.Principal == nil {
		return "no principal in the answer"
	}
	allow, deny := false, false
	for _, p := range a.Principal.Patterns {
		if p.ResourceType != "topic" {
			continue
		}
		reaches := (p.Pattern == "literal" && (p.Name == "*" || p.Name == topic)) || (p.Pattern == "prefixed" && strings.HasPrefix(topic, p.Name))
		if !reaches {
			continue
		}
		switch effectOf(p.Rights, op) {
		case "allow":
			allow = true
		case "deny":
			deny = true
		}
	}
	if allow && !deny {
		return allowed
	}
	return denied
}

// startOffsets gives the first offset of each partition of a topic, by the tool
// of Kafka.
func (b *secureBench) startOffsets(topic string) map[int32]int64 {
	b.t.Helper()
	out := b.tool("kafka-get-offsets.sh", "--topic", topic, "--time", "-2")
	got := map[int32]int64{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) != 3 || f[0] != topic {
			continue
		}
		p, err1 := strconv.Atoi(f[1])
		o, err2 := strconv.ParseInt(f[2], 10, 64)
		if err1 != nil || err2 != nil {
			b.t.Fatalf("kafka-get-offsets: %q", line)
		}
		got[int32(p)] = o
	}
	return got
}

// topicConfigs gives the configurations that a topic has of its own, by the
// tool of Kafka, and its number of partitions.
func (b *secureBench) topicConfigs(topic string) (map[string]string, int) {
	b.t.Helper()
	out := b.tool("kafka-topics.sh", "--describe", "--topic", topic)
	var partitions int
	cfg := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if m := regexp.MustCompile(`PartitionCount:\s*(\d+)`).FindStringSubmatch(line); m != nil {
			partitions, _ = strconv.Atoi(m[1])
		}
		if _, list, ok := strings.Cut(line, "Configs:"); ok {
			for _, kv := range strings.Split(strings.TrimSpace(list), ",") {
				if k, v, ok := strings.Cut(strings.TrimSpace(kv), "="); ok {
					cfg[k] = v
				}
			}
			break
		}
	}
	return cfg, partitions
}

// TestSecurityOnARealKafka plays the criteria of the security on a real broker.
func TestSecurityOnARealKafka(t *testing.T) {
	b := secureUp(t)
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	t.Logf("fact: image %s", image)

	// --- the bench: accounts, topics, ACLs, set by the super user before Koncierge
	// reads anything (it keeps what it reads of the ACLs for 30 s) ---
	for _, u := range []string{"u-lit", "u-pfx", "u-wild", "u-all", "u-none", "probe"} {
		b.scramAccount(u, "pw-"+u)
	}
	topics3 := []string{"acl-lit", "acl-pfx-a", "acl-pfx-b", "acl-secret", "elsewhere"}
	for _, name := range topics3 {
		b.topic(name, 1, nil)
		b.produce(name, 0, 1, nil)
	}
	kc := slices.Concat(
		acls(yes, "User:kc", clus, lit, "kafka-cluster", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationAlter, kmsg.ACLOperationAlterConfigs),
		acls(yes, "User:kc", tpc, lit, "*", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationCreate, kmsg.ACLOperationDelete, kmsg.ACLOperationAlter, kmsg.ACLOperationAlterConfigs),
		acls(yes, "User:kc", grp, lit, "*", kmsg.ACLOperationDescribe),
	)
	b.addACLs(kc...)
	b.addACLs(slices.Concat(
		acls(yes, "User:u-lit", tpc, lit, "acl-lit", kmsg.ACLOperationWrite),
		acls(yes, "User:u-pfx", tpc, pfx, "acl-pfx-", kmsg.ACLOperationRead, kmsg.ACLOperationDescribeConfigs),
		acls(yes, "User:u-wild", tpc, lit, "*", kmsg.ACLOperationRead, kmsg.ACLOperationWrite),
		acls(no, "User:u-wild", tpc, lit, "acl-secret", kmsg.ACLOperationWrite),
		acls(yes, "User:u-all", tpc, pfx, "acl-", kmsg.ACLOperationAll),
		acls(no, "User:u-all", tpc, lit, "acl-pfx-b", kmsg.ACLOperationRead),
		acls(yes, "User:*", tpc, lit, "acl-lit", kmsg.ACLOperationDescribe),
	)...)
	res := b.resourcesBench()

	// --- Koncierge, as kc, with the security open on the cluster secure and
	// closed on a second cluster of the same broker ---
	cluster := func(id string, actions string) string {
		return fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    sasl: {mechanism: SCRAM-SHA-512, username: kc, password: kc-banc}
    tls: {enabled: true, ca_file: %s}
    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    messages: {enabled: false}
    actions: %s
`, id, id, secureBroker, b.ca, actions)
	}
	clusters := cluster("secure", "{enabled: true, security: true}") + cluster("readonly", "{enabled: true}")
	cfg := filepath.Join(t.TempDir(), "check.yaml")

	// koncierge check: the line of the ACLs, for an account that may read them
	// (kc) and for one that may not (watch, which has no right).
	if err := os.WriteFile(cfg, []byte("clusters:\n"+cluster("secure", "{enabled: true}")), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command(binary, "check", "-config", cfg).CombinedOutput()
	t.Logf("koncierge check as kc:\n%s", out)
	if !regexp.MustCompile(`ok +ACLs +\d+ ACLs readable`).Match(out) {
		t.Errorf("check as kc: no line that says the ACLs are readable")
	}
	watch := fmt.Sprintf(`  - id: watch
    bootstrap: [%s]
    sasl: {mechanism: PLAIN, username: watch, password: watch-banc}
    tls: {enabled: true, ca_file: %s}
    messages: {enabled: false}
`, secureBroker, b.ca)
	if err := os.WriteFile(cfg, []byte("clusters:\n"+watch), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ = exec.Command(binary, "check", "-config", cfg).CombinedOutput()
	t.Logf("koncierge check as watch:\n%s", out)
	if !regexp.MustCompile(`denied +ACLs `).Match(out) || !strings.Contains(string(out), "    Describe on the cluster") {
		t.Errorf("check as watch: no line that says the ACLs are denied, with the right Describe on the cluster")
	}

	s := start(t, "auth:\n  mode: none\n", clusters)
	c := s.client()
	tp := &tap{next: http.DefaultTransport}
	c.http.Transport = tp
	r := &secureRun{t: t, b: b, s: s, c: c, tap: tp, image: image}
	var sum summary
	waitFor(t, "the first reading", 60*time.Second, func() bool {
		return c.get("/api/v1/clusters/secure/summary", &sum) == 200 && sum.Counts.Topics >= len(topics3)
	})

	r.criterion3(topics3)
	r.criterion3b(res)
	r.rightsNeeded()
	r.superUsers()
	password := r.criterion5Create()
	r.criterion4()
	r.criterion6()
	r.criterion7()
	r.criterion5Delete(password)
	r.noSecretLeaks()
}

// criterion3: the rights that Koncierge computes from the ACLs are what Kafka
// does, for literal, prefixed, wildcard and denying ACLs, and for ACLs of
// everyone, on the resource and on the principal.
func (r *secureRun) criterion3(topics []string) {
	t, b := r.t, r.b
	t.Logf("--- criterion 3: the rights of the ACLs, against what Kafka does")
	principals := []string{"u-lit", "u-pfx", "u-wild", "u-all", "u-none"}
	ops := []string{"Write", "Read", "Describe", "DescribeConfigs"}
	byResource := map[string]accessAnswer{}
	for _, topic := range topics {
		byResource[topic] = r.accessOfTopic(topic)
		if a := byResource[topic]; a.State != "ok" || a.Resource == nil || a.Resource.NoACL {
			t.Fatalf("access of %s: %+v", topic, a)
		}
	}
	byPrincipal := map[string]accessAnswer{}
	for _, p := range principals {
		byPrincipal[p] = r.accessOfPrincipal("User:" + p)
		if a := byPrincipal[p]; a.State != "ok" || a.Principal == nil {
			t.Fatalf("access of %s: %+v", p, a)
		}
	}
	counts := map[string]int{}
	for _, p := range principals {
		cl := b.scram(p, "pw-"+p)
		for _, topic := range topics {
			for _, op := range ops {
				kafka := b.kafkaDoes(cl, p, "pw-"+p, topic, op)
				res := verdictByResource(byResource[topic], "User:"+p, op)
				pri := verdictByPrincipal(byPrincipal[p], topic, op)
				counts[kafka]++
				if kafka != res || kafka != pri {
					t.Errorf("User:%s %s on %s: Kafka %s, Koncierge by resource %s, by principal %s", p, op, topic, kafka, res, pri)
				}
			}
		}
	}
	t.Logf("fact: %d cases of principal, topic and operation, Kafka says %v", len(principals)*len(topics)*len(ops), counts)
	if counts[allowed] < 10 || counts[denied] < 10 {
		t.Errorf("the table is degenerate: %v", counts)
	}
	// What a prefix reaches is counted among the topics that exist, less those
	// where a deny of another pattern cancels everything it allows: acl-pfx-b is
	// denied Read to u-all, who has All on acl-, so Write and the rest remain and
	// the prefix still covers the four topics.
	for _, want := range []struct {
		principal, pattern, name string
		count                    int
	}{{"u-pfx", "prefixed", "acl-pfx-", 2}, {"u-all", "prefixed", "acl-", 4}, {"u-wild", "literal", "acl-secret", 1}} {
		found := false
		for _, p := range byPrincipal[want.principal].Principal.Patterns {
			if p.Pattern == want.pattern && p.Name == want.name {
				found = true
				if p.Covers == nil || p.Covers.Count != want.count {
					t.Errorf("User:%s %s %s covers %+v, want %d topics", want.principal, want.pattern, want.name, p.Covers, want.count)
				}
			}
		}
		if !found {
			t.Errorf("User:%s: no pattern %s %s in the answer", want.principal, want.pattern, want.name)
		}
	}
}

// rightsNeeded: the right that each request of the security takes, found by
// trying. An account that holds nothing is refused; one that holds the right
// that the README names is not; one that holds another operation is refused.
func (r *secureRun) rightsNeeded() {
	t, b := r.t, r.b
	t.Logf("--- the rights that the requests take")
	b.topic("probe-t", 1, nil)
	b.produce("probe-t", 0, 10, nil)
	cl, err := kafkaclient.New(config.Cluster{ID: "probe", ClientID: "koncierge-probe", Bootstrap: []string{secureBroker},
		SASL: config.SASL{Mechanism: "SCRAM-SHA-512", Username: "probe", Password: "pw-probe"},
		TLS:  config.TLS{Enabled: true, CAFile: b.ca}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	ctx := context.Background()
	target := security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: "probe-t", Principal: "User:probe-target", Host: "*", Operation: security.Read, Permission: security.Allow}
	entity := []security.QuotaEntity{{Type: security.QuotaUser, Name: "probe-quota"}}
	steps := []struct {
		request string
		typ     kmsg.ACLResourceType
		name    string
		right   kmsg.ACLOperation
		other   kmsg.ACLOperation // one that does not do
		call    func() error
	}{
		{"DescribeAcls", clus, "kafka-cluster", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, func() error { _, err := cl.ACLs(ctx); return err }},
		{"CreateAcls", clus, "kafka-cluster", kmsg.ACLOperationAlter, kmsg.ACLOperationDescribe, func() error { return cl.CreateACLs(ctx, []security.ACL{target}) }},
		{"DeleteAcls", clus, "kafka-cluster", kmsg.ACLOperationAlter, kmsg.ACLOperationDescribe, func() error { _, err := cl.DeleteACLs(ctx, []security.ACL{target}); return err }},
		{"DescribeUserScramCredentials", clus, "kafka-cluster", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, func() error { _, err := cl.SCRAMUsers(ctx); return err }},
		{"AlterUserScramCredentials", clus, "kafka-cluster", kmsg.ACLOperationAlter, kmsg.ACLOperationDescribe, func() error {
			if err := cl.UpsertSCRAM(ctx, "probe-new", "SCRAM-SHA-512", 4096, "pw-new"); err != nil {
				return err
			}
			return cl.DeleteSCRAM(ctx, "probe-new", "SCRAM-SHA-512")
		}},
		{"DescribeClientQuotas", clus, "kafka-cluster", kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationDescribe, func() error { _, err := cl.Quotas(ctx); return err }},
		{"AlterClientQuotas", clus, "kafka-cluster", kmsg.ACLOperationAlterConfigs, kmsg.ACLOperationAlter, func() error {
			if err := cl.SetQuota(ctx, entity, map[string]float64{"producer_byte_rate": 1000}); err != nil {
				return err
			}
			return cl.RemoveQuota(ctx, entity, []string{"producer_byte_rate"})
		}},
		{"DeleteRecords", tpc, "probe-t", kmsg.ACLOperationDelete, kmsg.ACLOperationWrite, func() error {
			_, err := cl.DeleteRecords(ctx, "probe-t", map[int32]int64{0: 1})
			return err
		}},
		{"CreateTopics (the copy of a topic, with its settings)", tpc, "probe-new-t", kmsg.ACLOperationCreate, kmsg.ACLOperationDescribe, func() error {
			retention := "1000000"
			err := cl.CreateTopic(ctx, "probe-new-t", 1, 1, map[string]*string{"retention.ms": &retention})
			if err == nil {
				b.adm.DeleteTopics(ctx, "probe-new-t")
			}
			return err
		}},
	}
	// until polls a call until it comes to what is wanted: the broker applies a
	// new ACL a moment after it answers.
	until := func(step string, call func() error, wantDenied bool) {
		t.Helper()
		var err error
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
			err = call()
			gotDenied := err != nil && (errors.Is(err, security.ErrDenied) || strings.Contains(err.Error(), "AUTHORIZATION_FAILED"))
			if gotDenied == wantDenied && (wantDenied || err == nil) {
				return
			}
		}
		t.Errorf("%s: wanted denied=%v, last answer %v", step, wantDenied, err)
	}
	for _, s := range steps {
		b.removeACLsOf("User:probe")
		until(s.request+" with no ACL", s.call, true)
		b.addACLs(acls(yes, "User:probe", s.typ, lit, s.name, s.other)...)
		until(s.request+" with "+s.other.String()+" on the "+strings.ToLower(s.typ.String()), s.call, true)
		b.removeACLsOf("User:probe")
		b.addACLs(acls(yes, "User:probe", s.typ, lit, s.name, s.right)...)
		until(s.request+" with "+s.right.String()+" on the "+strings.ToLower(s.typ.String()), s.call, false)
		t.Logf("fact: %s takes %s on the %s (refused without it, and with %s)", s.request, s.right, strings.ToLower(s.typ.String()), s.other)
	}
	b.removeACLsOf("User:probe")
	b.removeACLsOf("User:probe-target")

	// Alter on the cluster allows Describe on it: the listing of the ACLs goes through.
	b.addACLs(acls(yes, "User:probe", clus, lit, "kafka-cluster", kmsg.ACLOperationAlter)...)
	until("DescribeAcls with ALTER on the cluster", steps[0].call, false)
	b.removeACLsOf("User:probe")
	t.Logf("fact: ALTER on the cluster allows DescribeAcls: it implies DESCRIBE on the cluster")

	// The listing of the SCRAM accounts, asked straight to the broker by an
	// account that may not describe the cluster: it is refused by none of the
	// brokers seen, it is not answered (hence the rights that Koncierge asks
	// first, and the denial it gives itself).
	time.Sleep(time.Second)
	raw := b.scram("probe", "pw-probe")
	wait, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	rawResp, rawErr := kmsg.NewPtrDescribeUserSCRAMCredentialsRequest().RequestWith(wait, raw)
	switch {
	case rawErr == nil:
		t.Logf("fact: DescribeUserScramCredentials is answered to an account that may not describe the cluster: %v (%s)", kerr.ErrorForCode(rawResp.ErrorCode), r.image)
	case errors.Is(rawErr, context.DeadlineExceeded):
		t.Logf("fact: DescribeUserScramCredentials is not answered at all (4 s) to an account that may not describe the cluster: no refusal, the connection waits (%s)", r.image)
	default:
		t.Logf("fact: DescribeUserScramCredentials is refused to an account that may not describe the cluster: %v (%s)", rawErr, r.image)
	}
}

// superUsers: does Kafka render super.users, and what Koncierge makes of it.
func (r *secureRun) superUsers() {
	t, b := r.t, r.b
	t.Logf("--- super.users")
	out := b.tool("kafka-configs.sh", "--describe", "--entity-type", "brokers", "--entity-name", "1", "--all")
	line := ""
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "super.users=") {
			line = strings.TrimSpace(l)
		}
	}
	if line == "" {
		t.Errorf("DescribeConfigs of the broker does not list super.users at all:\n%s", out)
	}
	t.Logf("fact: DescribeConfigs of broker 1 renders super.users as: %s", line)
	everyone := "not listed"
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "allow.everyone.if.no.acl.found=") {
			everyone = strings.TrimSpace(l)
		}
	}
	t.Logf("fact: DescribeConfigs of broker 1 renders allow.everyone.if.no.acl.found as: %s", everyone)

	var sec struct {
		Settings struct {
			SuperUsersKnown bool     `json:"super_users_known"`
			SuperUsers      []string `json:"super_users"`
			AllowEveryone   *bool    `json:"allow_everyone_if_no_acl"`
		} `json:"settings"`
	}
	r.getJSON(r.path("secure", "/security"), &sec)
	if everyone == "not listed" && sec.Settings.AllowEveryone != nil {
		t.Errorf("allow.everyone.if.no.acl.found is not given by the brokers, and Koncierge claims to know it: %v", *sec.Settings.AllowEveryone)
	}
	kon, admin := r.accessOfPrincipal("User:kc"), r.accessOfPrincipal("User:admin")
	if sec.Settings.SuperUsersKnown {
		t.Logf("fact: Koncierge reads super.users: %v", sec.Settings.SuperUsers)
		if kon.Principal.SuperUser == nil || *kon.Principal.SuperUser || admin.Principal.SuperUser == nil || !*admin.Principal.SuperUser {
			t.Errorf("super.users is visible, and Koncierge says kc is a super user (%v) or admin is not (%v)", kon.Principal.SuperUser, admin.Principal.SuperUser)
		}
		return
	}
	t.Logf("fact: Koncierge does not read super.users; it says so (super_user is null for kc and admin)")
	if !strings.Contains(line, "sensitive=true") {
		t.Errorf("super.users is hidden from Koncierge though Kafka does not call it sensitive: %s", line)
	}
	if kon.Principal.SuperUser != nil || admin.Principal.SuperUser != nil {
		t.Errorf("super.users is hidden, and Koncierge claims to know: kc %v, admin %v", kon.Principal.SuperUser, admin.Principal.SuperUser)
	}
	// The preview reminds it, on any change of ACLs.
	p := r.plan("secure", action{"kind": "acl.create", "recipe": action{"kind": "producer", "principal": "User:reminder", "topic": "acl-lit"}})
	if !hasNote(p.Warnings, "super_users_unknown") {
		t.Errorf("the preview of an ACL does not remind that super.users is hidden: %+v", p.Warnings)
	}
}

// accountResult is the answer of the execution of scram.upsert.
type accountResult struct {
	Result struct {
		User       string `json:"user"`
		Mechanism  string `json:"mechanism"`
		Iterations int32  `json:"iterations"`
		Password   string `json:"password"`
	} `json:"result"`
}

// criterion5Create: an account made by Koncierge, with a generated password
// given once, signs in to the broker; so does one with a typed password, and a
// changed password replaces the old one.
func (r *secureRun) criterion5Create() (generated string) {
	t, b := r.t, r.b
	t.Logf("--- criterion 5: SCRAM accounts made by Koncierge")
	a := action{"kind": "scram.upsert", "user": "app-p"}
	p := r.plan("secure", a)
	if len(p.Blockers) != 0 || p.Destructive {
		t.Fatalf("the plan of a new account: %+v", p)
	}
	revealedAt := r.tap.count() // the answer of the execution is the one response that gives the password
	status, body := r.execute("secure", a, p)
	if status != 200 {
		t.Fatalf("scram.upsert: %d %s", status, body)
	}
	var res accountResult
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	generated = res.Result.Password
	if len(generated) < 20 || res.Result.Mechanism != "SCRAM-SHA-512" || res.Result.Iterations != 8192 {
		t.Fatalf("the answer of the execution: %s", body)
	}
	r.revealed = append(r.revealed, revealedAt)
	r.passwords = append(r.passwords, generated)
	waitFor(t, "the generated password to sign in", 30*time.Second, func() bool { return b.signsIn("app-p", generated) })
	if b.signsIn("app-p", generated+"x") {
		t.Errorf("the broker takes a password that is not the one")
	}
	out := b.tool("kafka-configs.sh", "--describe", "--entity-type", "users", "--entity-name", "app-p")
	t.Logf("fact: Kafka lists the credential of app-p as: %s", strings.TrimSpace(out))
	if !strings.Contains(out, "SCRAM-SHA-512=iterations=8192") {
		t.Errorf("the credential on the broker: %s", out)
	}
	var users struct {
		Items []struct {
			Name       string `json:"name"`
			Mechanisms []struct {
				Mechanism  string `json:"mechanism"`
				Iterations int32  `json:"iterations"`
			} `json:"mechanisms"`
		} `json:"items"`
	}
	r.getJSON(r.path("secure", "/security/users?q=app-p"), &users)
	if len(users.Items) != 1 || users.Items[0].Name != "app-p" || len(users.Items[0].Mechanisms) != 1 || users.Items[0].Mechanisms[0].Iterations != 8192 {
		t.Errorf("the accounts: %+v", users)
	}

	// A typed password, then another: the second replaces the first.
	typed := action{"kind": "scram.upsert", "user": "app-typed", "password": "Typed-Secret-One-4711"}
	_, body = r.apply(typed)
	if strings.TrimSpace(string(body)) != "{}" {
		t.Errorf("the answer to a typed password gives something back: %s", body)
	}
	r.passwords = append(r.passwords, "Typed-Secret-One-4711")
	waitFor(t, "the typed password to sign in", 30*time.Second, func() bool { return b.signsIn("app-typed", "Typed-Secret-One-4711") })
	typed["password"] = "Typed-Secret-Two-0815"
	p = r.plan("secure", typed)
	if !hasNote(p.Warnings, "scram_replaces") {
		t.Errorf("no warning that a password is replaced: %+v", p.Warnings)
	}
	if status, body := r.execute("secure", typed, p); status != 200 {
		t.Fatalf("change of password: %d %s", status, body)
	}
	r.passwords = append(r.passwords, "Typed-Secret-Two-0815")
	waitFor(t, "the new password to sign in", 30*time.Second, func() bool { return b.signsIn("app-typed", "Typed-Secret-Two-0815") })
	waitFor(t, "the old password to stop", 30*time.Second, func() bool { return !b.signsIn("app-typed", "Typed-Secret-One-4711") })
	return generated
}

// binding is an ACL as the preview words it.
type binding struct {
	ResourceType string `json:"resource_type"`
	Pattern      string `json:"pattern"`
	Name         string `json:"name"`
	Principal    string `json:"principal"`
	Host         string `json:"host"`
	Operation    string `json:"operation"`
	Permission   string `json:"permission"`
}

type aclPreview struct {
	Bindings []binding `json:"bindings"`
	Rights   struct {
		Rows []struct {
			Principal    string `json:"principal"`
			ResourceType string `json:"resource_type"`
			Name         string `json:"name"`
			Gains        []struct {
				Operation string `json:"operation"`
			} `json:"gains"`
			Losses []struct {
				Operation string `json:"operation"`
			} `json:"losses"`
		} `json:"rows"`
	} `json:"rights"`
}

// opsOf lists, sorted, the operations of a preview row of one principal on a topic.
func (v aclPreview) opsOf(principal, topic string, gains bool) []string {
	var ops []string
	for _, row := range v.Rights.Rows {
		if row.Principal != principal || row.ResourceType != "topic" || row.Name != topic {
			continue
		}
		list := row.Losses
		if gains {
			list = row.Gains
		}
		for _, g := range list {
			ops = append(ops, g.Operation)
		}
	}
	slices.Sort(ops)
	return ops
}

// criterion4: the recipe of a producer, its preview, its effect on a real
// producer, its removal, the protection of Koncierge, and the door of the
// cluster that did not open the security.
func (r *secureRun) criterion4() {
	t, b := r.t, r.b
	t.Logf("--- criterion 4: ACLs written by Koncierge")
	b.topic("ap-orders", 1, nil)
	b.produce("ap-orders", 0, 1, nil)
	passwordP := r.passwords[0]
	producer := b.scram("app-p", passwordP)
	produce := func() string { return b.kafkaDoes(producer, "app-p", passwordP, "ap-orders", "Write") }
	until := func(what, want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
			if got = produce(); got == want {
				return
			}
		}
		t.Errorf("%s: the producer is %q, wanted %q", what, got, want)
	}
	until("before the ACLs", denied)

	recipe := action{"kind": "acl.create", "recipe": action{"kind": "producer", "principal": "User:app-p", "topic": "ap-orders"}}
	plan := r.plan("secure", recipe)
	if len(plan.Blockers) != 0 {
		t.Fatalf("the recipe is blocked: %+v", plan.Blockers)
	}
	var view aclPreview
	if err := json.Unmarshal(plan.After, &view); err != nil {
		t.Fatal(err)
	}
	var ops []string
	for _, bd := range view.Bindings {
		ops = append(ops, bd.Operation)
		bd.Operation = ""
		if want := (binding{ResourceType: "topic", Pattern: "literal", Name: "ap-orders", Principal: "User:app-p", Host: "*", Permission: "allow"}); bd != want {
			t.Errorf("a binding of the recipe: %+v", bd)
		}
	}
	slices.Sort(ops)
	if !slices.Equal(ops, []string{"Create", "Describe", "Write"}) {
		t.Errorf("the bindings of the recipe: %v", ops)
	}
	if gains := view.opsOf("User:app-p", "ap-orders", true); !slices.Equal(gains, []string{"Create", "Describe", "Write"}) {
		t.Errorf("the rights gained in the preview: %v (%s)", gains, plan.After)
	}
	if view.opsOf("User:app-p", "ap-orders", false) != nil {
		t.Errorf("the preview of a creation loses rights: %s", plan.After)
	}
	status, body := r.execute("secure", recipe, plan)
	if status != 200 {
		t.Fatalf("acl.create: %d %s", status, body)
	}
	if !strings.Contains(string(body), `"created":3`) {
		t.Errorf("the answer: %s", body)
	}
	list := b.tool("kafka-acls.sh", "--list", "--topic", "ap-orders")
	for _, op := range []string{"WRITE", "DESCRIBE", "CREATE"} {
		if !strings.Contains(list, "principal=User:app-p, host=*, operation="+op+", permissionType=ALLOW") {
			t.Errorf("Kafka does not list %s for app-p:\n%s", op, list)
		}
	}
	until("after the ACLs", allowed)
	// A producer of today is idempotent: the entries of the recipe are enough for it,
	// without IdempotentWrite on the cluster.
	idem, err := kgo.NewClient(kgo.SeedBrokers(secureBroker), kgo.DialTLSConfig(b.tls), kgo.SASL(scram.Auth{User: "app-p", Pass: passwordP}.AsSha512Mechanism()), kgo.ClientID("recette-idempotent"))
	if err != nil {
		t.Fatal(err)
	}
	defer idem.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := idem.ProduceSync(ctx, &kgo.Record{Topic: "ap-orders", Value: []byte("idempotent")}).FirstErr(); err != nil {
		t.Errorf("an idempotent producer with the entries of the recipe: %v", err)
	} else {
		t.Logf("fact: an idempotent producer writes with the entries of the recipe alone (Write, Describe, Create on the topic; no IdempotentWrite on the cluster)")
	}
	access := r.accessOfTopic("ap-orders")
	if verdictByResource(access, "User:app-p", "Write") != allowed {
		t.Errorf("Koncierge does not show the new right: %+v", access.Resource)
	}

	// The removal of the same entries, previewed as a loss.
	del := action{"kind": "acl.delete", "acls": view.Bindings}
	plan = r.plan("secure", del)
	if len(plan.Blockers) != 0 {
		t.Fatalf("the removal is blocked: %+v", plan.Blockers)
	}
	var delView aclPreview
	if err := json.Unmarshal(plan.After, &delView); err != nil {
		t.Fatal(err)
	}
	if lost := delView.opsOf("User:app-p", "ap-orders", false); !slices.Equal(lost, []string{"Create", "Describe", "Write"}) {
		t.Errorf("the rights lost in the preview: %v (%s)", lost, plan.After)
	}
	status, body = r.execute("secure", del, plan)
	if status != 200 || !strings.Contains(string(body), `"deleted":3`) {
		t.Fatalf("acl.delete: %d %s", status, body)
	}
	until("after the removal", denied)
	if list := b.tool("kafka-acls.sh", "--list", "--topic", "ap-orders"); strings.Contains(list, "User:app-p") {
		t.Errorf("Kafka still lists ACLs of app-p:\n%s", list)
	}

	// Koncierge does not take its own rights away.
	own := security.ACL{ResourceType: security.Cluster, Pattern: security.Literal, Name: "kafka-cluster", Principal: "User:kc", Host: "*", Operation: security.Alter, Permission: security.Allow}
	plan = r.plan("secure", action{"kind": "acl.delete", "acls": []security.ACL{own}})
	if !hasNote(plan.Blockers, "koncierge_loses_right") {
		t.Errorf("the removal of the right Alter of kc is not blocked: %+v", plan)
	}
	status, body = r.execute("secure", action{"kind": "acl.delete", "acls": []security.ACL{own}}, plan)
	if status != 409 || !strings.Contains(string(body), "plan_blocked") {
		t.Errorf("the execution of a blocked removal: %d %s", status, body)
	}
	if list := b.tool("kafka-acls.sh", "--list", "--cluster"); !strings.Contains(list, "principal=User:kc, host=*, operation=ALTER, permissionType=ALLOW") {
		t.Errorf("the right of kc was removed:\n%s", list)
	}
	// A denial warns.
	plan = r.plan("secure", action{"kind": "acl.create", "acls": []security.ACL{{ResourceType: security.Topic, Pattern: security.Prefixed, Name: "acl-", Principal: "User:app-p", Host: "*", Operation: security.Write, Permission: security.Deny}}})
	if !hasNote(plan.Warnings, "acl_deny") {
		t.Errorf("no warning on an ACL of denial: %+v", plan.Warnings)
	}

	// The cluster that did not open the security answers 403, to the plan and to the execution.
	for _, step := range []string{"plan", "execute"} {
		status, body := r.c.do("POST", r.path("readonly", "/actions/"+step), recipe)
		if status != 403 || !strings.Contains(string(body), "security_actions_disabled") {
			t.Errorf("%s on a cluster without actions.security: %d %s", step, status, body)
		}
	}
}

// criterion6: a quota set is read back as it was, by Koncierge and by Kafka, and
// gone once removed.
func (r *secureRun) criterion6() {
	t, b := r.t, r.b
	t.Logf("--- criterion 6: quotas")
	type quotas struct {
		Items []struct {
			Entity []security.QuotaEntity `json:"entity"`
			Values map[string]float64     `json:"values"`
		} `json:"items"`
	}
	read := func(q string) quotas {
		var got quotas
		r.getJSON(r.path("secure", "/security/quotas?q="+url.QueryEscape(q)), &got)
		return got
	}
	for _, c := range []struct {
		name, kind, tool string
		limits           map[string]float64
		toolWants        []string
	}{
		{"qa-user", "user", "users", map[string]float64{"producer_byte_rate": 1048576, "consumer_byte_rate": 2097152}, []string{"producer_byte_rate=1048576.0", "consumer_byte_rate=2097152.0"}},
		{"10.20.30.40", "ip", "ips", map[string]float64{"connection_creation_rate": 25}, []string{"connection_creation_rate=25.0"}},
	} {
		entity := []security.QuotaEntity{{Type: c.kind, Name: c.name}}
		r.apply(action{"kind": "quota.set", "entity": entity, "limits": c.limits})
		// The brokers apply a quota a moment after they answer.
		var got quotas
		begin := time.Now()
		waitFor(t, "the quota of "+c.name+" to be read back", 45*time.Second, func() bool {
			got = read(c.name)
			return len(got.Items) > 0
		})
		t.Logf("fact: the %s quota of %s is read back %v after it is set", c.kind, c.name, time.Since(begin).Round(100*time.Millisecond))
		if len(got.Items) != 1 || !slices.Equal(got.Items[0].Entity, entity) || len(got.Items[0].Values) != len(c.limits) {
			t.Errorf("Koncierge reads back %s: %+v", c.name, got)
		} else {
			for k, v := range c.limits {
				if got.Items[0].Values[k] != v {
					t.Errorf("%s %s: Koncierge reads %v, set %v", c.name, k, got.Items[0].Values[k], v)
				}
			}
		}
		out := b.tool("kafka-configs.sh", "--describe", "--entity-type", c.tool, "--entity-name", c.name)
		for _, want := range c.toolWants {
			if !strings.Contains(out, want) {
				t.Errorf("Kafka does not say %s for %s:\n%s", want, c.name, out)
			}
		}
		r.apply(action{"kind": "quota.delete", "entity": entity})
		// The brokers apply a removal, as they do a quota, a moment after they answer.
		got = read(c.name)
		for begin := time.Now(); len(got.Items) != 0 && time.Since(begin) < 45*time.Second; got = read(c.name) {
			time.Sleep(500 * time.Millisecond)
		}
		if len(got.Items) != 0 {
			t.Errorf("Koncierge still reads %s after the removal: %+v", c.name, got)
		}
		out = b.tool("kafka-configs.sh", "--describe", "--entity-type", c.tool, "--entity-name", c.name)
		for k := range c.limits {
			if strings.Contains(out, k) {
				t.Errorf("Kafka still has %s for %s:\n%s", k, c.name, out)
			}
		}
	}
}

// purgeAnswer is the part of a purge plan that the test reads.
type purgeAnswer struct {
	Partitions []struct {
		Partition int32  `json:"partition"`
		Start     int64  `json:"start"`
		To        int64  `json:"to"`
		End       int64  `json:"end"`
		Removed   int64  `json:"removed"`
		Clamped   string `json:"clamped"`
	} `json:"partitions"`
	Removed int64 `json:"removed"`
}

// criterion7: after a purge, each partition starts where the preview said, as
// Kafka reports it; a compacted topic is refused, with Kafka's own reason; a
// copy has the configuration and the partitions of its source.
func (r *secureRun) criterion7() {
	t, b := r.t, r.b
	t.Logf("--- criterion 7: purge and copy")

	// By the last messages kept, then by an offset on the partitions chosen.
	b.topic("purge-me", 3, nil)
	ends := []int64{60, 90, 120}
	for p, n := range ends {
		b.produce("purge-me", int32(p), int(n), nil)
	}
	purge := func(topic string, a action) purgeAnswer {
		t.Helper()
		a["kind"], a["topic"] = "topic.purge", topic
		plan, _ := r.apply(a)
		if !plan.Destructive || plan.Confirm != topic {
			t.Errorf("a purge is destructive and asks for the name of the topic: %+v", plan)
		}
		var view purgeAnswer
		if err := json.Unmarshal(plan.After, &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	checkStarts := func(topic string, view purgeAnswer, want map[int32]int64) {
		t.Helper()
		got := b.startOffsets(topic)
		for _, row := range view.Partitions {
			if got[row.Partition] != row.To {
				t.Errorf("%s/%d starts at %d on Kafka, the preview said %d", topic, row.Partition, got[row.Partition], row.To)
			}
			if w, ok := want[row.Partition]; ok && row.To != w {
				t.Errorf("%s/%d: the preview says %d, expected %d", topic, row.Partition, row.To, w)
			}
		}
	}
	view := purge("purge-me", action{"to": "keep:25"})
	checkStarts("purge-me", view, map[int32]int64{0: 35, 1: 65, 2: 95})
	removed := int64(0)
	for _, c := range []struct {
		part int32
		to   int64
	}{{0, 40}, {1, 70}, {2, 100}} {
		view = purge("purge-me", action{"to": strconv.FormatInt(c.to, 10), "only": []int32{c.part}})
		checkStarts("purge-me", view, map[int32]int64{c.part: c.to})
		removed += view.Removed
	}
	if removed != 5+5+5 {
		t.Errorf("the previews count %d messages removed, wanted 15", removed)
	}
	view = purge("purge-me", action{"to": "105", "only": []int32{2}})
	if len(view.Partitions) != 1 {
		t.Errorf("a purge of one partition: %+v", view)
	}
	if got := b.startOffsets("purge-me"); got[0] != 40 || got[1] != 70 || got[2] != 105 {
		t.Errorf("after a purge of partition 2 alone: %v", got)
	}

	// By a date: the records carry the stamps that were given.
	b.topic("purge-date", 2, nil)
	origin := time.Now().Add(-3 * time.Hour).Truncate(time.Minute)
	for p := range 2 {
		b.produce("purge-date", int32(p), 30, func(i int) time.Time { return origin.Add(time.Duration(i) * time.Minute) })
	}
	view = purge("purge-date", action{"to": fmt.Sprintf("date:%d", origin.Add(10*time.Minute).UnixMilli())})
	checkStarts("purge-date", view, map[int32]int64{0: 10, 1: 10})

	// A topic kept by compaction only: the plan refuses; a topic that deletes as well is purged.
	b.topic("purge-cd", 1, map[string]string{"cleanup.policy": "compact,delete"})
	b.produce("purge-cd", 0, 10, nil)
	view = purge("purge-cd", action{"to": "keep:3"})
	checkStarts("purge-cd", view, map[int32]int64{0: 7})
	b.topic("purge-compact", 1, map[string]string{"cleanup.policy": "compact"})
	b.produce("purge-compact", 0, 20, nil)
	a := action{"kind": "topic.purge", "topic": "purge-compact", "to": "10"}
	plan := r.plan("secure", a)
	if !hasNote(plan.Blockers, "purge_compacted") {
		t.Errorf("the purge of a compacted topic is not blocked: %+v", plan)
	}
	if status, body := r.execute("secure", a, plan); status != 409 || !strings.Contains(string(body), "plan_blocked") {
		t.Errorf("the execution of a blocked purge: %d %s", status, body)
	}
	if got := b.startOffsets("purge-compact"); got[0] != 0 {
		t.Errorf("a compacted topic that was refused starts at %d", got[0])
	}
	// What Kafka itself says when it is asked anyway, through the client of Koncierge.
	cl, err := kafkaclient.New(config.Cluster{ID: "direct", ClientID: "koncierge-direct", Bootstrap: []string{secureBroker},
		SASL: config.SASL{Mechanism: "SCRAM-SHA-512", Username: "kc", Password: "kc-banc"},
		TLS:  config.TLS{Enabled: true, CAFile: b.ca}})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	_, derr := cl.DeleteRecords(context.Background(), "purge-compact", map[int32]int64{0: 10})
	t.Logf("fact: DeleteRecords on a topic with cleanup.policy=compact answers: %v", derr)
	switch {
	case derr == nil:
		t.Errorf("Kafka accepted DeleteRecords on a topic that is only compacted: the refusal of the plan is Koncierge's own")
	case !strings.Contains(derr.Error(), "POLICY_VIOLATION") || !strings.Contains(derr.Error(), "purge-compact/0") || !strings.Contains(derr.Error(), "cleanup.policy"):
		t.Errorf("the error of a refused DeleteRecords does not say what and why: %v", derr)
	}

	// A copy: the same configuration of its own, the same partitions.
	over := map[string]string{"retention.ms": "86400000", "max.message.bytes": "2097152", "segment.bytes": "2097152", "min.insync.replicas": "1", "cleanup.policy": "delete"}
	b.topic("copy-src", 5, over)
	srcCfg, srcParts := b.topicConfigs("copy-src")
	if srcParts != 5 {
		t.Fatalf("the source as Kafka lists it: %d partitions, %v", srcParts, srcCfg)
	}
	for k, v := range over {
		if srcCfg[k] != v {
			t.Fatalf("the source as Kafka lists it: %v, no %s=%s", srcCfg, k, v)
		}
	}
	plan, _ = r.apply(action{"kind": "topic.copy", "source": "copy-src", "topic": "copy-dst"})
	dstCfg, dstParts := b.topicConfigs("copy-dst")
	t.Logf("fact: the copy has %d partitions and the configuration %v", dstParts, dstCfg)
	if dstParts != srcParts || !mapsEqual(srcCfg, dstCfg) {
		t.Errorf("the copy: %d partitions %v, the source %d partitions %v", dstParts, dstCfg, srcParts, srcCfg)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// criterion5Delete: once the accounts are removed, the broker no longer takes
// them.
func (r *secureRun) criterion5Delete(generated string) {
	t, b := r.t, r.b
	t.Logf("--- criterion 5: removal of the accounts")
	if !b.signsIn("app-p", generated) {
		t.Errorf("the account does not sign in before its removal")
	}
	a := action{"kind": "scram.delete", "user": "app-p", "mechanism": "SCRAM-SHA-512"}
	p := r.plan("secure", a)
	if !p.Destructive || p.Confirm != "app-p" {
		t.Errorf("the removal of an account asks for its name: %+v", p)
	}
	// The wrong name is refused.
	if status, body := r.c.do("POST", r.path("secure", "/actions/execute"), action{"kind": "scram.delete", "user": "app-p", "mechanism": "SCRAM-SHA-512", "fingerprint": p.Fingerprint, "confirm": "someone-else"}); status != 400 {
		t.Errorf("the removal with the wrong name: %d %s", status, body)
	}
	if status, body := r.execute("secure", a, p); status != 200 {
		t.Fatalf("scram.delete: %d %s", status, body)
	}
	waitFor(t, "the removed account to be refused", 30*time.Second, func() bool { return !b.signsIn("app-p", generated) })
	out := b.tool("kafka-configs.sh", "--describe", "--entity-type", "users", "--entity-name", "app-p")
	if strings.Contains(out, "SCRAM-SHA-512") {
		t.Errorf("Kafka still has the credential:\n%s", out)
	}
	r.apply(action{"kind": "scram.delete", "user": "app-typed", "mechanism": "SCRAM-SHA-512"})
}

// scanFor searches the files under dir for any of the secrets and tells where
// it found one; it counts what it read.
func scanFor(dir string, secrets []string) (hits []string, files int, size int64) {
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		files++
		size += int64(len(data))
		for _, s := range secrets {
			if bytes.Contains(data, []byte(s)) {
				hits = append(hits, filepath.Base(path))
			}
		}
		return nil
	})
	return hits, files, size
}

// noSecretLeaks: the passwords of the accounts (made by Koncierge, and typed),
// like the password that Koncierge signs in with, are in no file of its data
// directory (the SQLite database and its journal included), in none of its
// logs, in no entry of the audit, and in no answer of the API but the one that
// gives a generated password once.
func (r *secureRun) noSecretLeaks() {
	t := r.t
	t.Logf("--- criterion 5: the passwords are nowhere")
	secrets := append(slices.Clone(r.passwords), "kc-banc")

	// What the API says of it all, once the accounts are made and removed.
	var trail []struct {
		Action  string          `json:"action"`
		Target  string          `json:"target"`
		Details json.RawMessage `json:"details"`
	}
	r.getJSON("/api/v1/audit?limit=500", &trail)
	seen := map[string]int{}
	for _, e := range trail {
		seen[e.Action]++
	}
	t.Logf("fact: the audit holds %d entries: %v", len(trail), seen)
	for action, n := range map[string]int{"action.scram.upsert": 3, "action.scram.delete": 2, "action.acl.create": 1, "action.acl.delete": 1, "action.quota.set": 2, "action.quota.delete": 2, "action.topic.purge": 7, "action.topic.copy": 1} {
		if seen[action] != n {
			t.Errorf("the audit holds %d entries %s, wanted %d", seen[action], action, n)
		}
	}
	for _, path := range []string{"/api/v1/clusters", r.path("secure", "/summary"), r.path("secure", "/security"), r.path("secure", "/security/users"), r.path("secure", "/security/acls"), r.path("secure", "/security/quotas")} {
		r.getJSON(path, nil)
	}

	// The responses: the one that gives a generated password has it exactly once.
	r.tap.mu.Lock()
	for i, resp := range r.tap.seen {
		given := slices.Contains(r.revealed, i)
		for _, secret := range secrets {
			n := bytes.Count(resp.body, []byte(secret))
			switch {
			case given && secret == r.passwords[0]:
				if n != 1 {
					t.Errorf("the answer that gives the password holds it %d times (%s %s)", n, resp.method, resp.path)
				}
			case n > 0:
				t.Errorf("a secret is in the answer to %s %s (%d)", resp.method, resp.path, resp.status)
			}
		}
	}
	t.Logf("fact: %d responses of the API read, one of them gives a password", len(r.tap.seen))
	r.tap.mu.Unlock()

	// The files and the logs, with Koncierge stopped.
	r.s.cmd.Process.Kill()
	r.s.cmd.Wait()
	hits, files, size := scanFor(r.s.dataDir, secrets)
	t.Logf("fact: %d files of the data directory read (%d bytes)", files, size)
	if files == 0 {
		t.Errorf("no file in the data directory %s", r.s.dataDir)
	}
	if len(hits) > 0 {
		t.Errorf("secrets in the files: %v", hits)
	}
	logged := r.s.log.String()
	for _, secret := range secrets {
		if strings.Contains(logged, secret) {
			t.Errorf("a secret is in the log of Koncierge")
		}
	}
	t.Logf("fact: %d bytes of log read", len(logged))

	// The search finds what is there.
	probe := t.TempDir()
	os.WriteFile(filepath.Join(probe, "x-wal"), []byte("..."+r.passwords[0]+"..."), 0o600)
	if hits, _, _ := scanFor(probe, secrets); len(hits) != 1 {
		t.Errorf("the search of the files does not find a password that is there: %v", hits)
	}
}
