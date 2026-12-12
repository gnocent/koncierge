package clusters

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Found on a real Kafka: the preview of a replay read the source with an account that may not
// read it and answered "cluster unreachable" with the text of the broker. The cluster answers; the
// account lacks Read on the source, and the preview says so.
func TestAReplayPreviewSaysWhenTheSourceMayNotBeRead(t *testing.T) {
	allow := func(res kmsg.ACLResourceType, name string, op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: res, Name: name, Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: op, Allow: true}
	}
	const cluster, topic, group = kmsg.ACLResourceTypeCluster, kmsg.ACLResourceTypeTopic, kmsg.ACLResourceTypeGroup
	r, fc := secureRig(t, "app", kfake.User("SCRAM-SHA-256", "app", "app",
		allow(cluster, "kafka-cluster", kmsg.ACLOperationDescribe), allow(cluster, "kafka-cluster", kmsg.ACLOperationDescribeConfigs),
		allow(topic, "*", kmsg.ACLOperationDescribe), allow(topic, "*", kmsg.ACLOperationDescribeConfigs), allow(group, "*", kmsg.ACLOperationDescribe)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var recs []*kgo.Record
	for i := range 5 {
		recs = append(recs, &kgo.Record{Topic: "t", Partition: 0, Value: []byte{byte('a' + i)}})
	}
	if err := signIn(t, fc, "root", "root", "SCRAM-SHA-256").ProduceSync(ctx, recs...).FirstErr(); err != nil {
		t.Fatal(err)
	}
	r.run(2)

	status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actTopicReplay, Topic: "t", Target: "t"})
	if status != 502 || !strings.Contains(string(out), `"code":"kafka_denied"`) || !strings.Contains(string(out), "Read on the topic") || !strings.Contains(string(out), "TOPIC_AUTHORIZATION_FAILED") {
		t.Errorf("the preview of a replay of a topic that the account may not read: %d %s", status, out)
	}
}
