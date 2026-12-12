//go:build bench

package recette

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// C2b of the v21: two clients of one principal that the broker sees from two real addresses, the host
// (the gateway of Docker) and a client launched in the container of the broker (docker exec, the tools of
// Kafka with the SASL account of the principal; the broker announces localhost:29393 and listens on it
// in the container). What each gets, on topics whose ACLs are limited to one of the two addresses, is
// compared with what Koncierge shows from each address.

// realTopics are the topics of C2b, with the ACLs of u-real: the allowance of the host only, a denial of the
// container only on top of an allowance to everyone, and a denial of the host only likewise.
var realTopics = []string{"c2b-host-only", "c2b-deny-cont", "c2b-deny-host"}

const realUser = "u-real"

// containerExec runs a tool of the container, as a client of the account, through the SASL_SSL listener
// that the broker announces. The output is whatever the tool says (stdout and stderr).
func (b *secureBench) containerExec(user, stdin, tool string, args ...string) (string, error) {
	cfg := fmt.Sprintf("security.protocol=SASL_SSL\nsasl.mechanism=SCRAM-SHA-512\nsasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required username=\"%s\" password=\"pw-%s\";\nssl.truststore.type=PEM\nssl.truststore.location=/secrets/ca.pem\n", user, user)
	w := exec.Command("docker", "exec", "-i", "kafka-secure", "sh", "-c", "cat > /tmp/"+user+".properties")
	w.Stdin = strings.NewReader(cfg)
	if out, err := w.CombinedOutput(); err != nil {
		b.t.Fatalf("config of %s in the container: %v\n%s", user, err, out)
	}
	cmd := exec.Command("docker", append([]string{"exec", "-i", "-e", "JMX_PORT=", "-e", "KAFKA_JMX_PORT=", "kafka-secure", "/opt/kafka/bin/" + tool, "--bootstrap-server", "localhost:29393"}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// containerDoes asks Kafka from the container: does this principal do this operation on this topic?
func (b *secureBench) containerDoes(user, topic, op string) string {
	b.t.Helper()
	props := "/tmp/" + user + ".properties"
	var out string
	var err error
	switch op {
	case "Describe":
		// The end offsets take Describe on the topic alone (kafka-topics --describe also reads its configurations).
		out, err = b.containerExec(user, "", "kafka-get-offsets.sh", "--command-config", props, "--topic", topic)
		if err == nil && strings.Contains(out, topic+":0:") {
			return allowed
		}
	case "Read":
		out, err = b.containerExec(user, "", "kafka-console-consumer.sh", "--consumer.config", props, "--topic", topic, "--group", "c2b-grp",
			"--from-beginning", "--max-messages", "1", "--timeout-ms", "30000")
		if err == nil && strings.Contains(out, "Processed a total of 1 messages") {
			return allowed
		}
	case "Write":
		out, err = b.containerExec(user, "probe\n", "kafka-console-producer.sh", "--producer.config", props, "--topic", topic, "--producer-property", "enable.idempotence=false")
		if err == nil && !strings.Contains(strings.ToLower(out), "error") && !strings.Contains(out, "uthoriz") {
			return allowed
		}
	default:
		b.t.Fatalf("operation %s is not asked from the container", op)
	}
	// A topic that the account may not describe is not in the metadata it gets: the tool may say it does not exist.
	if strings.Contains(out, "uthoriz") || (op == "Describe" && (strings.Contains(out, "does not exist") || strings.Contains(out, "Could not match any topic-partitions"))) {
		return denied
	}
	tail := strings.TrimSpace(out)
	if len(tail) > 300 {
		tail = tail[len(tail)-300:]
	}
	return "error: " + tail
}

// containerAddress finds the address at which the broker sees the client of the container, by trying: an ACL
// that allows Describe from the candidate only is the one that lets it in.
func (b *secureBench) containerAddress(me string) string {
	b.t.Helper()
	out, _ := exec.Command("docker", "inspect", "kafka-secure", "--format", "{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}").Output()
	candidates := append([]string{"127.0.0.1", "0:0:0:0:0:0:0:1"}, strings.Fields(string(out))...)
	b.scramAccount("u-me", "pw-u-me")
	last := ""
	for _, c := range candidates {
		b.addACLs(fromHost(c, acls(yes, "User:u-me", tpc, lit, "elsewhere", kmsg.ACLOperationDescribe))...)
		got := ""
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && got != allowed; {
			got = b.containerDoes("u-me", "elsewhere", "Describe")
		}
		b.removeACLsOf("User:u-me")
		last = got
		if got == allowed {
			if c == me {
				b.t.Fatalf("the container is seen at %s, the address of the host: the two clients cannot be told apart", c)
			}
			b.t.Logf("fact: the brokers see the client of the container at %s (candidates %v), the one of the host at %s", c, candidates, me)
			return c
		}
	}
	b.t.Fatalf("no address among %v lets the client of the container in; the last answer: %s", candidates, last)
	return ""
}

// containerBench makes the account, the topics and the ACLs of C2b, before Koncierge reads the ACLs.
func (b *secureBench) containerBench(me, cont string) {
	b.t.Helper()
	b.scramAccount(realUser, "pw-"+realUser)
	for _, name := range realTopics {
		b.topic(name, 1, nil)
		b.produce(name, 0, 1, nil)
	}
	const rd, wr = kmsg.ACLOperationRead, kmsg.ACLOperationWrite
	b.addACLs(slices.Concat(
		acls(yes, "User:"+realUser, grp, lit, "c2b-grp", rd),
		fromHost(me, acls(yes, "User:"+realUser, tpc, lit, "c2b-host-only", rd, wr)),
		acls(yes, "User:"+realUser, tpc, lit, "c2b-deny-cont", rd, wr),
		fromHost(cont, acls(no, "User:"+realUser, tpc, lit, "c2b-deny-cont", rd, wr)),
		acls(yes, "User:"+realUser, tpc, lit, "c2b-deny-host", rd, wr),
		fromHost(me, acls(no, "User:"+realUser, tpc, lit, "c2b-deny-host", rd, wr)),
	)...)
}

// criterionContainer compares, for each topic and operation, what the client of the host and the client of
// the container really get with what Koncierge shows from each address, by resource and by principal.
func (r *secureRun) criterionContainer(rb *resBench) {
	t, b := r.t, r.b
	t.Logf("--- C2b: two real source addresses (%s, the host; %s, the container)", rb.me, rb.cont)
	hostClient := b.scram(realUser, "pw-"+realUser)
	byPrincipal := r.accessOfPrincipal("User:" + realUser)
	if byPrincipal.State != "ok" || byPrincipal.Principal == nil {
		t.Fatalf("access of %s: %+v", realUser, byPrincipal)
	}
	differ := 0
	for _, topic := range realTopics {
		var byRes accessAnswer
		r.getJSON(r.path("secure", "/security/access?resource=topic:"+topic), &byRes)
		if byRes.State != "ok" || byRes.Resource == nil {
			t.Fatalf("access of topic:%s: %+v", topic, byRes)
		}
		for _, op := range []string{"Describe", "Read", "Write"} {
			got := map[string]string{
				rb.me:   b.kafkaDoes(hostClient, realUser, "pw-"+realUser, topic, op),
				rb.cont: b.containerDoes(realUser, topic, op),
			}
			if got[rb.me] != got[rb.cont] {
				differ++
			}
			for _, addr := range []string{rb.me, rb.cont} {
				res := resourceVerdictAt(byRes, "User:"+realUser, op, addr)
				pri := principalVerdictAt(byPrincipal, "topic", topic, op, addr)
				if got[addr] != res || got[addr] != pri {
					t.Errorf("User:%s %s on topic:%s from %s: Kafka %s, Koncierge by resource %s, by principal %s", realUser, op, topic, addr, got[addr], res, pri)
				}
			}
			t.Logf("fact: C2b: %s on %s: host (%s) %s, container (%s) %s", op, topic, rb.me, got[rb.me], rb.cont, got[rb.cont])
		}
	}
	if differ < 4 {
		t.Errorf("the two addresses differ on %d operations only of 9: the proof is weak", differ)
	}
}
