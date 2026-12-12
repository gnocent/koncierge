package source

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/security"
)

// The brokers (seen on Kafka 3.9.2 and 4.4.0) say nothing to a listing of the
// SCRAM accounts that comes from an account which may not describe the cluster:
// the request is not sent, and the account is told what it lacks. Allowed to
// describe, it goes out once.
func TestSCRAMUsersAreNotAskedWithoutDescribe(t *testing.T) {
	fc, _, root := secureFake(t, kfake.SeedTopics(1, "orders"), kfake.User("SCRAM-SHA-256", "watch", "pw"))
	var sent atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeUserSCRAMCredentials), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		sent.Add(1)
		return nil, nil, false
	})
	k := kafkaAs(t, fc, "watch", "pw")
	ctx := context.Background()

	_, err := k.SCRAMUsers(ctx)
	if !errors.Is(err, security.ErrDenied) || security.StateOf(err) != security.StateDenied {
		t.Errorf("without Describe on the cluster: %v", err)
	}
	if n := sent.Load(); n != 0 {
		t.Errorf("the request went out %d times without the right", n)
	}

	createACLs(t, root, []security.ACL{aclOf(security.Cluster, security.Literal, security.ClusterName, "User:watch", security.Describe, security.Allow)})
	if _, err := k.SCRAMUsers(ctx); err != nil {
		t.Errorf("with Describe on the cluster: %v", err)
	}
	if n := sent.Load(); n != 1 {
		t.Errorf("the request went out %d times with the right", n)
	}
}
