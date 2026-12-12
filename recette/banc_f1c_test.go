//go:build bench

package recette

import (
	"context"
	"crypto/rand"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// The v32, lot F1c, step 0: the facts of Kafka that the plan of the lot leans on, played on the bench of the offsets in 3.9.2
// and in 4.4.0 (KC_KAFKA_IMAGE; recette/pass-f1c.sh plays both). The facts are logged as "fact:" lines.
//
//	A. cancelling a reassignment started by kafka-reassign-partitions.sh: the answer, the order of the replicas afterwards, and
//	   the answer when nothing moves;
//	B. IncrementalAlterConfigs in ValidateOnly: nothing is written, with and without the right AlterConfigs;
//	C. the value "*" of the throttled replicas;
//	D. AllowReplicationFactorChange=false with a different size;
//	E. the default of the cluster (--entity-default) in the synonyms of a broker, before and after its own key is removed.
func TestF1cFactsOfTheEnd(t *testing.T) {
	b := offsUp(t)
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Minute)
	defer cancel()
	t.Logf("fact: image %s", b.image)

	slow := func(topic string, assignment string) {
		b.tool("kafka-topics.sh", "--create", "--topic", topic, "--replica-assignment", assignment, "--config", "min.insync.replicas=1")
		buf := make([]byte, 64<<10)
		for i := range 384 { // 24 MiB
			if _, err := rand.Read(buf); err != nil {
				t.Fatal(err)
			}
			b.prod.Produce(ctx, &kgo.Record{Topic: topic, Partition: 0, Value: slices.Clone(buf)}, nil)
			_ = i
		}
		if err := b.prod.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	replicasOf := func(topic string) (replicas, adding, removing []int32) {
		r, err := b.adm.ListPartitionReassignments(ctx, kadm.TopicsSet{topic: {0: {}}})
		if err == nil {
			r.Each(func(x kadm.ListPartitionReassignmentsResponse) {
				adding, removing = x.AddingReplicas, x.RemovingReplicas
			})
		}
		tds, err := b.adm.ListTopics(ctx, topic)
		if err == nil {
			replicas = tds[topic].Partitions[0].Replicas
		}
		return
	}
	raw := func(req kmsg.Request) kmsg.Response {
		resp, err := b.prod.Request(ctx, req)
		if err != nil {
			t.Fatalf("raw request %T: %v", req, err)
		}
		return resp
	}
	alterAssign := func(topic string, to []int32, allowRF bool) string {
		req := kmsg.NewPtrAlterPartitionAssignmentsRequest()
		req.AllowReplicationFactorChange = allowRF
		rt := kmsg.NewAlterPartitionAssignmentsRequestTopic()
		rt.Topic = topic
		rp := kmsg.NewAlterPartitionAssignmentsRequestTopicPartition()
		rp.Partition = 0
		rp.Replicas = to
		rt.Partitions = append(rt.Partitions, rp)
		req.Topics = append(req.Topics, rt)
		res := raw(req).(*kmsg.AlterPartitionAssignmentsResponse)
		out := fmt.Sprintf("global=%d msg=%q", res.ErrorCode, str(res.ErrorMessage))
		for _, tp := range res.Topics {
			for _, p := range tp.Partitions {
				out += fmt.Sprintf(" | %s-%d code=%d msg=%q", tp.Topic, p.Partition, p.ErrorCode, str(p.ErrorMessage))
			}
		}
		return out
	}
	cancelAssign := func(topic string) string {
		req := kmsg.NewPtrAlterPartitionAssignmentsRequest()
		rt := kmsg.NewAlterPartitionAssignmentsRequestTopic()
		rt.Topic = topic
		rp := kmsg.NewAlterPartitionAssignmentsRequestTopicPartition()
		rp.Partition = 0
		rt.Partitions = append(rt.Partitions, rp) // nil replicas: a cancellation
		req.Topics = append(req.Topics, rt)
		res := raw(req).(*kmsg.AlterPartitionAssignmentsResponse)
		out := fmt.Sprintf("global=%d msg=%q", res.ErrorCode, str(res.ErrorMessage))
		for _, tp := range res.Topics {
			for _, p := range tp.Partitions {
				out += fmt.Sprintf(" | code=%d msg=%q", p.ErrorCode, str(p.ErrorMessage))
			}
		}
		return out
	}
	throttle := func(rate string) {
		b.tool("kafka-configs.sh", "--alter", "--entity-type", "brokers", "--entity-default", "--add-config",
			"leader.replication.throttled.rate="+rate+",follower.replication.throttled.rate="+rate)
	}

	// A. Cancel.
	throttle("1048576")
	slow("f1c-a", "1:2:3")
	b.tool("kafka-configs.sh", "--alter", "--entity-type", "topics", "--entity-name", "f1c-a", "--add-config",
		"leader.replication.throttled.replicas=*,follower.replication.throttled.replicas=*")
	rep, add, rem := replicasOf("f1c-a")
	t.Logf("fact: A before: replicas=%v adding=%v removing=%v", rep, add, rem)
	// The tool of Kafka, as another outsider would start it.
	jsonLine := `{"version":1,"partitions":[{"topic":"f1c-a","partition":0,"replicas":[4,2,3]}]}`
	b.shell("echo '" + jsonLine + "' > /tmp/r.json && /opt/kafka/bin/kafka-reassign-partitions.sh --bootstrap-server kc-offsets-n1:9092 --reassignment-json-file /tmp/r.json --execute")
	time.Sleep(3 * time.Second)
	rep, add, rem = replicasOf("f1c-a")
	t.Logf("fact: A moving: replicas=%v adding=%v removing=%v", rep, add, rem)
	t.Logf("fact: A cancel: %s", cancelAssign("f1c-a"))
	for range 8 {
		time.Sleep(2 * time.Second)
		rep, add, rem = replicasOf("f1c-a")
		if len(add) == 0 && len(rem) == 0 {
			break
		}
	}
	t.Logf("fact: A after cancel (original was [1 2 3], target [4 2 3]): replicas=%v adding=%v removing=%v", rep, add, rem)
	time.Sleep(6 * time.Second)
	rep, add, rem = replicasOf("f1c-a")
	t.Logf("fact: A 6 s later: replicas=%v adding=%v removing=%v; kafka-topics says: %s", rep, add, rem,
		strings.Join(strings.Fields(b.tool("kafka-topics.sh", "--describe", "--topic", "f1c-a")), " "))
	t.Logf("fact: A cancel again (nothing moves): %s", cancelAssign("f1c-a"))
	t.Logf("fact: A cancel of a topic that does not exist: %s", cancelAssign("f1c-nope"))
	t.Logf("fact: A unclean case: not provoked (needs an ISR made only of arriving replicas)")

	// D. Replication factor, on the same topic (no reassignment now): [1 2 3] -> [1 2].
	t.Logf("fact: D RF 3->2, allow=false: %s", alterAssign("f1c-a", []int32{1, 2}, false))
	rep, add, rem = replicasOf("f1c-a")
	t.Logf("fact: D after: replicas=%v adding=%v removing=%v", rep, add, rem)
	t.Logf("fact: D same size, allow=false: %s", alterAssign("f1c-a", []int32{2, 3, 1}, false))
	for range 8 {
		time.Sleep(2 * time.Second)
		rep, add, rem = replicasOf("f1c-a")
		if len(add) == 0 && len(rem) == 0 {
			break
		}
	}
	// During a reassignment: start 1:2:3 -> 4:2:3, then ask for a size equal to the target and to the current one.
	t.Logf("fact: D start a move %s", alterAssign("f1c-a", []int32{4, 2, 3}, false))
	time.Sleep(2 * time.Second)
	t.Logf("fact: D during, size of the target (3), allow=false: %s", alterAssign("f1c-a", []int32{4, 3, 1}, false))
	t.Logf("fact: D during, size 2, allow=false: %s", alterAssign("f1c-a", []int32{4, 3}, false))
	t.Logf("fact: D during, size 4, allow=true: %s", alterAssign("f1c-a", []int32{4, 3, 1, 2}, true))
	cancelAssign("f1c-a")
	time.Sleep(4 * time.Second)

	// C. The value "*".
	cfg, err := b.adm.DescribeTopicConfigs(ctx, "f1c-a")
	if err != nil {
		t.Fatal(err)
	}
	for _, rc := range cfg {
		for _, c := range rc.Configs {
			if strings.HasSuffix(c.Key, "throttled.replicas") {
				t.Logf("fact: C %s = %q (source %v)", c.Key, str(c.Value), c.Source)
			}
		}
	}

	// B. ValidateOnly.
	valid := func(cl *kgo.Client, set bool, topic string, broker string) string {
		req := kmsg.NewPtrIncrementalAlterConfigsRequest()
		req.ValidateOnly = true
		op := int8(1) // delete
		if set {
			op = 0
		}
		mk := func(rtype int8, name string, keys ...string) {
			rr := kmsg.NewIncrementalAlterConfigsRequestResource()
			rr.ResourceType = kmsg.ConfigResourceType(rtype)
			rr.ResourceName = name
			for _, k := range keys {
				rc := kmsg.NewIncrementalAlterConfigsRequestResourceConfig()
				rc.Name = k
				rc.Op = kmsg.IncrementalAlterConfigOp(op)
				if set {
					v := "5000"
					if strings.HasSuffix(k, "replicas") {
						v = "*"
					}
					rc.Value = &v
				}
				rr.Configs = append(rr.Configs, rc)
			}
			req.Resources = append(req.Resources, rr)
		}
		mk(2, topic, "leader.replication.throttled.replicas", "follower.replication.throttled.replicas")
		mk(4, broker, "leader.replication.throttled.rate", "follower.replication.throttled.rate")
		resp, err := cl.Request(ctx, req)
		if err != nil {
			return "request fails: " + err.Error()
		}
		var out []string
		for _, r := range resp.(*kmsg.IncrementalAlterConfigsResponse).Resources {
			out = append(out, fmt.Sprintf("%s %s code=%d msg=%q", r.ResourceName, kmsg.ConfigResourceType(r.ResourceType), r.ErrorCode, str(r.ErrorMessage)))
		}
		return strings.Join(out, " ; ")
	}
	brokerKeys := func(id string) string {
		bc, err := b.adm.DescribeBrokerConfigs(ctx, 3)
		if err != nil {
			return "error " + err.Error()
		}
		var out []string
		for _, rc := range bc {
			for _, c := range rc.Configs {
				if strings.HasSuffix(c.Key, "replication.throttled.rate") {
					syn := ""
					for _, s := range c.Synonyms {
						syn += fmt.Sprintf("[%s=%s %v]", s.Key, str(s.Value), s.Source)
					}
					out = append(out, fmt.Sprintf("%s=%q source=%v synonyms=%s", c.Key, str(c.Value), c.Source, syn))
				}
			}
		}
		return strings.Join(out, " ; ")
	}
	// the topic holds "*" now only if it was set before: set it again, then validate the removal.
	topicKeys := func() string {
		cfg, _ := b.adm.DescribeTopicConfigs(ctx, "f1c-a")
		var out []string
		for _, rc := range cfg {
			for _, c := range rc.Configs {
				if strings.HasSuffix(c.Key, "throttled.replicas") {
					out = append(out, c.Key+"="+str(c.Value))
				}
			}
		}
		return strings.Join(out, ",")
	}
	t.Logf("fact: B super user, ValidateOnly delete: %s", valid(b.prod, false, "f1c-a", "3"))
	t.Logf("fact: B topic after: %s | broker 3: %s", topicKeys(), brokerKeys("3"))
	t.Logf("fact: B super user, ValidateOnly set on a topic with no key: %s", valid(b.prod, true, "f1c-a", "3"))
	t.Logf("fact: B topic after: %s | broker 3: %s", topicKeys(), brokerKeys("3"))

	lim, err := kgo.NewClient(kgo.SeedBrokers(offsSASL...), kgo.ClientID("recette-f1c"), kgo.SASL(plain.Auth{User: "limited", Pass: "limited-banc"}.AsMechanism()))
	if err != nil {
		t.Fatal(err)
	}
	defer lim.Close()
	b.limitedACLs()
	time.Sleep(3 * time.Second)
	t.Logf("fact: B limited without AlterConfigs, ValidateOnly delete: %s", valid(lim, false, "f1c-a", "3"))
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "AlterConfigs", "--topic", "f1c-a")
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "AlterConfigs", "--cluster")
	time.Sleep(3 * time.Second)
	t.Logf("fact: B limited with AlterConfigs, ValidateOnly delete: %s", valid(lim, false, "f1c-a", "3"))
	t.Logf("fact: B topic after: %s | broker 3: %s", topicKeys(), brokerKeys("3"))

	// E. Default of the cluster in the synonyms.
	t.Logf("fact: E broker 3, only the default of the cluster (1 MiB/s) is set: %s", brokerKeys("3"))
	b.tool("kafka-configs.sh", "--alter", "--entity-type", "brokers", "--entity-name", "3", "--add-config",
		"leader.replication.throttled.rate=7777,follower.replication.throttled.rate=7777")
	time.Sleep(2 * time.Second)
	t.Logf("fact: E broker 3 with its own key: %s", brokerKeys("3"))
	b.tool("kafka-configs.sh", "--alter", "--entity-type", "brokers", "--entity-name", "3", "--delete-config",
		"leader.replication.throttled.rate,follower.replication.throttled.rate")
	time.Sleep(2 * time.Second)
	t.Logf("fact: E broker 3 after its own key is removed: %s", brokerKeys("3"))
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// shell runs a command line in the first container.
func (b *offsBench) shell(line string) {
	b.t.Helper()
	if out, err := exec.Command("docker", "exec", "kc-offsets-n1", "sh", "-c", line).CombinedOutput(); err != nil {
		b.t.Fatalf("sh %q: %v\n%s", line, err, out)
	}
}
