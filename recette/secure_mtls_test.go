//go:build bench

package recette

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/security"
)

// C14.1 of the v15, on a real Kafka: principals that come from client certificates (mTLS, no
// SASL). The mini-bench has two TLS listeners that demand a certificate (bench/secure):
// MTLS, where the principal is the whole DN of the certificate, and MTLSRULE, where
// ssl.principal.mapping.rules reduce it to its CN. Koncierge signs in by its own certificate and
// is told its principal by the principal key of the cluster. What Koncierge says of the rights
// of appli-a and appli-b is compared with what Kafka does for clients that hold their
// certificates, and the protection that keeps Koncierge from removing its own rights is played
// with the key and without it.

const (
	mtlsBroker     = "localhost:29394"
	mtlsRuleBroker = "localhost:29395"
)

// mtlsSide is one listener of the bench and the names that Kafka gives the three certificates on it.
type mtlsSide struct {
	cluster string // id of the cluster of Koncierge that signs in to it, with its key
	addr    string
	kon     string // the principal of Koncierge
	a, b    string // those of appli-a and appli-b
}

var mtlsSides = []mtlsSide{
	{"mtls", mtlsBroker, "User:CN=koncierge,O=Banc,C=FR", "User:CN=appli-a,OU=Apps,O=Banc,C=FR", "User:CN=appli-b,OU=Apps+UID=42,O=Société Générale,C=FR"},
	{"mtlsrule", mtlsRuleBroker, "User:koncierge", "User:appli-a", "User:appli-b"},
}

// certClient signs in to a listener of the bench with the certificate of a client
// (certs/<name>.crt and .key): there is no SASL, Kafka takes the principal from the certificate.
func (b *secureBench) certClient(addr, name string, opts ...kgo.Opt) *kgo.Client {
	b.t.Helper()
	dir := filepath.Dir(b.ca)
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key"))
	if err != nil {
		b.t.Fatal(err)
	}
	pem, err := os.ReadFile(b.ca)
	if err != nil {
		b.t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	cfg := &tls.Config{RootCAs: pool, Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	cl, err := kgo.NewClient(append([]kgo.Opt{kgo.SeedBrokers(addr), kgo.DialTLSConfig(cfg), kgo.ClientID("recette-mtls-" + name), kgo.DisableIdempotentWrite()}, opts...)...)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(cl.Close)
	return cl
}

// kafkaDoesAs asks Kafka: does the holder of this certificate do this operation on this topic?
func (b *secureBench) kafkaDoesAs(addr, cert, topic, op string) string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch op {
	case "Write":
		cl := b.certClient(addr, cert)
		defer cl.Close()
		return verdictOf(cl.ProduceSync(ctx, &kgo.Record{Topic: topic, Value: []byte("probe")}).FirstErr())
	case "Describe":
		cl := b.certClient(addr, cert)
		defer cl.Close()
		req := kmsg.NewPtrMetadataRequest()
		rt := kmsg.NewMetadataRequestTopic()
		rt.Topic = &topic
		req.Topics = append(req.Topics, rt)
		resp, err := req.RequestWith(ctx, cl)
		if err != nil {
			return "error: " + err.Error()
		}
		return verdictOf(kerr.ErrorForCode(resp.Topics[0].ErrorCode))
	case "Read":
		cl := b.certClient(addr, cert, kgo.ConsumeTopics(topic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.FetchMaxWait(time.Second))
		defer cl.Close()
		for ctx.Err() == nil {
			fetches := cl.PollFetches(ctx)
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

// accessTo reads the answer "who may do what" of a cluster of Koncierge, about a topic or a principal.
func (r *secureRun) accessTo(cluster, query string) accessAnswer {
	r.t.Helper()
	var a accessAnswer
	r.getJSON(r.path(cluster, "/security/access?"+query), &a)
	return a
}

// aclOn is an ACL entry as the API takes it, from any host.
func aclOn(typ security.ResourceType, pattern security.Pattern, name, principal string, op security.Operation) security.ACL {
	return security.ACL{ResourceType: typ, Pattern: pattern, Name: name, Principal: principal, Host: "*", Operation: op, Permission: security.Allow}
}

// certificateTried pastes the certificate of a client in "Try a certificate" (0.63): the name that each listener gives it is the one
// whose ACLs Kafka applies to its holder, and the topics counted are those that Kafka lets that holder read and write. The accounts
// by certificate say the same of its line, and accuse no name: the listener of PLAIN of the bench may give any.
func (r *secureRun) certificateTried(who string, topics []string) {
	r.t.Helper()
	text, err := os.ReadFile(filepath.Join(filepath.Dir(r.b.ca), who+".crt"))
	if err != nil {
		r.t.Fatal(err)
	}
	status, body := r.c.do("POST", r.path("mtls", "/security/certificate"), map[string]string{"certificate": string(text)})
	var tried struct {
		ListenersRead bool `json:"listeners_read"`
		Topics        int  `json:"topics"`
		Listeners     []struct {
			Name, State, Principal string
			Access                 *struct {
				Computed      bool
				Reads, Writes int
			}
		}
	}
	if err := json.Unmarshal(body, &tried); status != 200 || err != nil {
		r.t.Fatalf("%s tried: %d %v %s", who, status, err, body)
	}
	if !tried.ListenersRead || tried.Topics != len(topics) || len(tried.Listeners) != len(mtlsSides) {
		r.t.Fatalf("%s tried: %s", who, body)
	}
	names := map[string]string{"MTLS": mtlsSides[0].a, "MTLSRULE": mtlsSides[1].a}
	if who == "appli-b" {
		names = map[string]string{"MTLS": mtlsSides[0].b, "MTLSRULE": mtlsSides[1].b}
	}
	addr := map[string]string{"MTLS": mtlsSides[0].addr, "MTLSRULE": mtlsSides[1].addr}
	for _, l := range tried.Listeners {
		if l.State != "named" || "User:"+l.Principal != names[l.Name] || l.Access == nil || !l.Access.Computed {
			r.t.Errorf("%s on %s: %+v; Kafka names it %s", who, l.Name, l, names[l.Name])
			continue
		}
		reads, writes := 0, 0
		for _, topic := range topics {
			if r.b.kafkaDoesAs(addr[l.Name], who, topic, "Read") == allowed {
				reads++
			}
			if r.b.kafkaDoesAs(addr[l.Name], who, topic, "Write") == allowed {
				writes++
			}
		}
		if l.Access.Reads != reads || l.Access.Writes != writes {
			r.t.Errorf("%s on %s: Koncierge says %d topics read and %d written, Kafka does %d and %d", who, l.Name, l.Access.Reads, l.Access.Writes, reads, writes)
		}
		r.t.Logf("fact: %s tried on %s is %s, which reads %d topics and writes %d, as Kafka does", who, l.Name, l.Principal, reads, writes)
	}

	var page struct {
		Items []struct {
			Name  string
			Never bool
			Names []struct{ Listener, Gives, Name string }
		}
	}
	r.getJSON(r.path("mtls", "/security/users?origin=certificate&limit=200"), &page)
	whole, short := strings.TrimPrefix(names["MTLS"], "User:"), strings.TrimPrefix(names["MTLSRULE"], "User:")
	found := false
	for _, u := range page.Items {
		if u.Never {
			r.t.Errorf("%s is said never given, and a listener of PLAIN may give any name", u.Name)
		}
		if u.Name != whole {
			continue
		}
		found = true
		for _, n := range u.Names {
			if n.Listener == "MTLS" && n.Gives != "yes" || n.Listener == "MTLSRULE" && (n.Gives != "no" || n.Name != short) {
				r.t.Errorf("%s among the accounts: %+v", whole, u.Names)
			}
		}
		if len(u.Names) != len(mtlsSides) {
			r.t.Errorf("%s among the accounts: %+v", whole, u.Names)
		}
	}
	if !found {
		r.t.Errorf("%s is not among the accounts by certificate: %+v", whole, page.Items)
	}
}

func TestMTLSOnARealKafka(t *testing.T) {
	b := secureUp(t)
	image := env("KC_KAFKA_IMAGE", "apache/kafka:4.4.0")
	t.Logf("fact: image %s", image)

	topics := []string{"mt-orders", "mt-billing", "mt-secret"}
	for _, name := range topics {
		b.topic(name, 1, nil)
		b.produce(name, 0, 2, nil)
	}
	// The ACLs are set before Koncierge reads any (it keeps what it reads for 30 s), for the
	// principals of both listeners: they do not meet, a certificate has one name on each.
	for _, s := range mtlsSides {
		b.addACLs(slices.Concat(
			acls(yes, s.kon, clus, lit, "kafka-cluster", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationAlter, kmsg.ACLOperationAlterConfigs),
			acls(yes, s.kon, tpc, lit, "*", kmsg.ACLOperationDescribe, kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationCreate, kmsg.ACLOperationDelete, kmsg.ACLOperationAlter, kmsg.ACLOperationAlterConfigs),
			acls(yes, s.kon, grp, lit, "*", kmsg.ACLOperationDescribe),
			// appli-a: reads orders, writes the topics that begin with mt-b, may do all on mt-s* but read mt-secret.
			acls(yes, s.a, tpc, lit, "mt-orders", kmsg.ACLOperationRead),
			acls(yes, s.a, tpc, pfx, "mt-b", kmsg.ACLOperationWrite),
			acls(yes, s.a, tpc, pfx, "mt-s", kmsg.ACLOperationAll),
			acls(no, s.a, tpc, lit, "mt-secret", kmsg.ACLOperationRead),
			// appli-b: reads orders, and nothing else.
			acls(yes, s.b, tpc, lit, "mt-orders", kmsg.ACLOperationRead),
		)...)
	}

	clusterWith := func(id, addr, principal, actions string) string {
		key := ""
		if principal != "" {
			key = fmt.Sprintf("    principal: %q\n", principal)
		}
		return fmt.Sprintf(`  - id: %s
    name: %s
    bootstrap: [%s]
    tls: {enabled: true, ca_file: %s, cert_file: %s, key_file: %s}
%s    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}
    messages: {enabled: false}
    actions: %s
`, id, id, addr, b.ca, filepath.Join(filepath.Dir(b.ca), "koncierge.crt"), filepath.Join(filepath.Dir(b.ca), "koncierge.key"), key, actions)
	}
	cluster := func(id, addr, principal string) string {
		return clusterWith(id, addr, principal, "{enabled: true, security: true}")
	}
	// "mtls" and "mtlsrule" are told their principal; a cluster with the security actions open and
	// no principal is refused (below), so none runs without the key.
	clusters := cluster("mtls", mtlsBroker, mtlsSides[0].kon) + cluster("mtlsrule", mtlsRuleBroker, mtlsSides[1].kon)

	// --- koncierge check: the key beside the subject of the certificate, or the warning.
	run := func(verb, yaml string) (string, error) {
		cfg := filepath.Join(t.TempDir(), verb+".yaml")
		if err := os.WriteFile(cfg, []byte("server:\n  data_dir: "+filepath.ToSlash(t.TempDir())+"\nclusters:\n"+yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, binary, verb, "-config", cfg).CombinedOutput()
		return string(out), err
	}
	check := func(id, addr, principal string) string {
		out, _ := run("check", cluster(id, addr, principal))
		return out
	}
	for _, s := range mtlsSides {
		out := check(s.cluster, s.addr, s.kon)
		t.Logf("koncierge check on %s:\n%s", s.cluster, out)
		subject := "CN=koncierge,O=Banc,C=FR"
		if !strings.Contains(out, "ok      principal") || !strings.Contains(out, "principal "+s.kon+";") || !strings.Contains(out, subject) {
			t.Errorf("check on %s: no line that shows the key beside the subject %s", s.cluster, subject)
		}
		if !strings.Contains(out, "ok      ACLs") {
			t.Errorf("check on %s: the ACLs are not said readable", s.cluster)
		}
	}
	// Without the key and without the security actions, the cluster is allowed and check warns; with
	// them open, the configuration is refused, by check and by serve: the key is required.
	nokey := clusterWith("nokey", mtlsBroker, "", "{enabled: true}")
	if out, _ := run("check", nokey); !strings.Contains(out, "warn    principal") || !strings.Contains(out, "no principal key") {
		t.Errorf("check without the key, security actions closed: no warning:\n%s", out)
	}
	refused := clusterWith("nokey", mtlsBroker, "", "{enabled: true, security: true}")
	for _, verb := range []string{"check", "serve"} {
		out, err := run(verb, refused)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() == 0 || !strings.Contains(out, "actions.security needs principal") {
			t.Errorf("%s without the key, security actions open: err %v, output:\n%s", verb, err, out)
		}
	}
	t.Logf("fact: nokey, a certificate with actions.security and no principal is refused by check and by serve")

	s := start(t, "auth:\n  mode: none\n", clusters)
	c := s.client()
	r := &secureRun{t: t, b: b, s: s, c: c}
	for _, id := range []string{"mtls", "mtlsrule"} {
		var sum summary
		waitFor(t, "the first reading of "+id, 60*time.Second, func() bool {
			return c.get("/api/v1/clusters/"+id+"/summary", &sum) == 200 && sum.Counts.Topics >= len(topics)
		})
	}

	// --- the rights that Koncierge computes are those that Kafka applies, for the whole DN and
	// for the reduced form, asked of clients that hold the certificates of appli-a and appli-b.
	for _, side := range mtlsSides {
		for _, who := range []struct{ cert, principal string }{{"appli-a", side.a}, {"appli-b", side.b}} {
			byPrincipal := r.accessTo(side.cluster, "principal="+url.QueryEscape(who.principal))
			if byPrincipal.Principal == nil {
				t.Fatalf("%s, access of %s: %+v", side.cluster, who.principal, byPrincipal)
			}
			for _, topic := range topics {
				byResource := r.accessTo(side.cluster, "resource="+url.QueryEscape("topic:"+topic))
				if topic == "mt-orders" && byResource.Resource != nil {
					found := false
					for _, p := range byResource.Resource.Principals {
						found = found || p.Principal == who.principal
					}
					if !found {
						t.Errorf("%s: who may reach %s does not name %s: %+v", side.cluster, topic, who.principal, byResource.Resource.Principals)
					}
				}
				for _, op := range []string{"Describe", "Read", "Write"} {
					want := b.kafkaDoesAs(side.addr, who.cert, topic, op)
					gotP, gotR := verdictByPrincipal(byPrincipal, topic, op), verdictByResource(byResource, who.principal, op)
					if want != gotP || want != gotR {
						t.Errorf("%s, %s %s on %s: Kafka %s, Koncierge by principal %s, by resource %s", side.cluster, who.cert, op, topic, want, gotP, gotR)
					}
				}
			}
			t.Logf("fact: %s, the rights of %s match Kafka's on %d topics", side.cluster, who.principal, len(topics))
		}
	}

	for _, who := range []string{"appli-a", "appli-b"} {
		r.certificateTried(who, topics)
	}

	// --- an ACL written by Koncierge on the whole DN, or on the reduced form, is what Kafka applies:
	// appli-b may write to mt-orders, then may not again.
	for _, side := range mtlsSides {
		grant := action{"kind": "acl.create", "acls": []security.ACL{aclOn(security.Topic, security.Literal, "mt-orders", side.b, security.Write)}}
		plan := r.plan(side.cluster, grant)
		if len(plan.Blockers) != 0 || plan.blockedBy("koncierge_principal_missing") {
			t.Fatalf("%s: the grant is blocked: %+v", side.cluster, plan.Blockers)
		}
		if got := b.kafkaDoesAs(side.addr, "appli-b", "mt-orders", "Write"); got != denied {
			t.Fatalf("%s: before the grant, Kafka says %s", side.cluster, got)
		}
		if status, body := r.execute(side.cluster, grant, plan); status != 200 {
			t.Fatalf("%s: acl.create: %d %s", side.cluster, status, body)
		}
		until := func(what, want string) {
			waitFor(t, what, 30*time.Second, func() bool { return b.kafkaDoesAs(side.addr, "appli-b", "mt-orders", "Write") == want })
		}
		until(side.cluster+": the write of appli-b after the grant", allowed)
		after := r.accessTo(side.cluster, "principal="+url.QueryEscape(side.b))
		if verdictByPrincipal(after, "mt-orders", "Write") != allowed {
			t.Errorf("%s: Koncierge does not show the new right of %s", side.cluster, side.b)
		}
		revoke := action{"kind": "acl.delete", "acls": []security.ACL{aclOn(security.Topic, security.Literal, "mt-orders", side.b, security.Write)}}
		plan = r.plan(side.cluster, revoke)
		if len(plan.Blockers) != 0 {
			t.Fatalf("%s: the removal is blocked: %+v", side.cluster, plan.Blockers)
		}
		if status, body := r.execute(side.cluster, revoke, plan); status != 200 {
			t.Fatalf("%s: acl.delete: %d %s", side.cluster, status, body)
		}
		until(side.cluster+": the write of appli-b after the removal", denied)
		t.Logf("fact: %s, an ACL written and removed on %s is what Kafka applies", side.cluster, side.b)
	}

	// --- with the key, Koncierge does not remove its own rights, by the whole DN or by the reduced form.
	own := func(side mtlsSide) action {
		return action{"kind": "acl.delete", "acls": []security.ACL{aclOn(security.Cluster, security.Literal, "kafka-cluster", side.kon, security.Alter)}}
	}
	listed := func(principal string) bool {
		return strings.Contains(b.tool("kafka-acls.sh", "--list", "--cluster"), "principal="+principal+", host=*, operation=ALTER, permissionType=ALLOW")
	}
	for _, side := range mtlsSides {
		plan := r.plan(side.cluster, own(side))
		if !hasNote(plan.Blockers, "koncierge_loses_right") || hasNote(plan.Blockers, "koncierge_principal_missing") {
			t.Errorf("%s: the removal of its own right is not blocked as it is: %+v", side.cluster, plan.Blockers)
		}
		if status, body := r.execute(side.cluster, own(side), plan); status != 409 || !strings.Contains(string(body), "plan_blocked") {
			t.Errorf("%s: the execution of a blocked removal: %d %s", side.cluster, status, body)
		}
		if !listed(side.kon) {
			t.Errorf("%s: the right of %s was removed", side.cluster, side.kon)
		}
		t.Logf("fact: %s, the removal of the right Alter of %s is blocked (koncierge_loses_right)", side.cluster, side.kon)
	}
}
