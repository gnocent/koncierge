package kafkaclient

import (
	"context"
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// A cluster that refuses DescribeQuorum for the right Describe on the cluster knows the request, so it is KRaft: the
// refusal is told apart (ErrQuorumDenied) from a cluster that does not know the request (ZooKeeper), and both still say
// that there is no quorum to read (ErrNoQuorum).
func TestARefusedQuorumIsToldApartFromAnUnknownRequest(t *testing.T) {
	fc, cl := fake(t)
	quorumKnown(fc)
	fc.ControlKey(int16(kmsg.DescribeQuorum), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeQuorumResponse)
		resp.ErrorCode = kerr.ClusterAuthorizationFailed.Code
		return resp, nil, true
	})
	_, err := cl.Quorum(context.Background())
	if !errors.Is(err, ErrNoQuorum) || !errors.Is(err, ErrQuorumDenied) {
		t.Errorf("a refusal: %v, want ErrNoQuorum and ErrQuorumDenied", err)
	}

	// The brokers do not list DescribeQuorum: ZooKeeper, or a platform without KRaft.
	_, cl = fake(t)
	_, err = cl.Quorum(context.Background())
	if !errors.Is(err, ErrNoQuorum) || errors.Is(err, ErrQuorumDenied) {
		t.Errorf("an unknown request: %v, want ErrNoQuorum without ErrQuorumDenied", err)
	}
}

// The level of metadata.version that says a cluster is 4.0 or later is the one that the table names 4.0-IV0.
func TestTheMetadataVersionOf40IsTheOneNamed40(t *testing.T) {
	if got := metadataVersionName(MetadataVersion40); got != "4.0-IV0" {
		t.Errorf("level %d is %q, want 4.0-IV0", MetadataVersion40, got)
	}
}
