package clusters

import (
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// T8.17: an account of Koncierge without DescribeConfigs on the topics cannot plan a purge, a copy or a
// change of configuration; the preview says which right is missing instead of a 502 "cluster unreachable".
func TestAPreviewSaysWhenTheConfigurationOfATopicMayNotBeRead(t *testing.T) {
	allow := func(res kmsg.ACLResourceType, name string, op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: res, Name: name, Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: op, Allow: true}
	}
	const cluster, topic, group = kmsg.ACLResourceTypeCluster, kmsg.ACLResourceTypeTopic, kmsg.ACLResourceTypeGroup
	r, _ := secureRig(t, "app", kfake.User("SCRAM-SHA-256", "app", "app",
		allow(cluster, "kafka-cluster", kmsg.ACLOperationDescribe), allow(cluster, "kafka-cluster", kmsg.ACLOperationDescribeConfigs),
		allow(topic, "*", kmsg.ACLOperationDescribe), allow(topic, "*", kmsg.ACLOperationRead), allow(group, "*", kmsg.ACLOperationDescribe)))
	r.run(2)
	for _, body := range []actionBody{
		{Kind: actTopicPurge, Topic: "t", To: "keep:0"},
		{Kind: actTopicCopy, Source: "t", Topic: "t2"},
		{Kind: actTopicConfig, Topic: "t", Config: map[string]*string{"retention.ms": new("1000")}},
	} {
		status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
		s := string(out)
		if status != 502 || !strings.Contains(s, `"code":"kafka_denied"`) || !strings.Contains(s, "DescribeConfigs on the topic t") || !strings.Contains(s, "TOPIC_AUTHORIZATION_FAILED") {
			t.Errorf("%s: the preview for an account that may not read the configuration: %d %s", body.Kind, status, s)
		}
	}
}
