package kafkaclient

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
)

// Found on a real Kafka: an account that may not write is refused by the broker with
// CLUSTER_AUTHORIZATION_FAILED (the identifier of the idempotent producer) where it has no Write
// anywhere, and with TOPIC_AUTHORIZATION_FAILED elsewhere; the error says which right is missing.
func TestAProducerThatMayNotWriteSaysWhichRightIsMissing(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"), kfake.EnableSASL(), kfake.EnableACLs(),
		kfake.Superuser("SCRAM-SHA-256", "root", "root"), kfake.User("SCRAM-SHA-256", "app", "pw"))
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
	err = cl.ProduceBatch(context.Background(), []*kgo.Record{{Topic: "t", Partition: 0, Value: []byte("v")}}, true)
	if err == nil || !strings.Contains(err.Error(), "0 of 1 records acknowledged") || !strings.Contains(err.Error(), "needs Write on the topic") ||
		!(errors.Is(err, kerr.TopicAuthorizationFailed) || errors.Is(err, kerr.ClusterAuthorizationFailed)) {
		t.Errorf("the refusal: %v", err)
	}
}
