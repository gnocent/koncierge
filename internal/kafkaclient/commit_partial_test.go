package kafkaclient

import (
	"context"
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// A commit that Kafka accepts for the partitions of one topic and refuses for those of another has
// changed the group: the error says so (*PartialOffsets), and one refused everywhere does not.
func TestACommitRefusedForSomePartitionsOnlyIsPartial(t *testing.T) {
	allow := func(res kmsg.ACLResourceType, name string, op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: res, Name: name, Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: op, Allow: true}
	}
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t", "u"), kfake.EnableSASL(), kfake.EnableACLs(),
		kfake.Superuser("SCRAM-SHA-256", "root", "root"),
		kfake.User("SCRAM-SHA-256", "app", "pw",
			allow(kmsg.ACLResourceTypeGroup, "g", kmsg.ACLOperationRead), allow(kmsg.ACLResourceTypeTopic, "t", kmsg.ACLOperationRead), allow(kmsg.ACLResourceTypeTopic, "*", kmsg.ACLOperationDescribe)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs(),
		SASL: config.SASL{Mechanism: "SCRAM-SHA-256", Username: "app", Password: "pw"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	ctx := context.Background()

	err = cl.CommitOffsets(ctx, "g", map[string]map[int32]int64{"t": {0: 0}, "u": {0: 0}})
	var part *PartialOffsets
	if !errors.As(err, &part) || part.Written != 1 || part.Total != 2 || !errors.Is(err, kerr.TopicAuthorizationFailed) {
		t.Errorf("a commit refused for one topic of two: %v", err)
	}
	err = cl.CommitOffsets(ctx, "g", map[string]map[int32]int64{"u": {0: 0}})
	if err == nil || errors.As(err, &part) || !errors.Is(err, kerr.TopicAuthorizationFailed) {
		t.Errorf("a commit refused everywhere: %v", err)
	}
}
