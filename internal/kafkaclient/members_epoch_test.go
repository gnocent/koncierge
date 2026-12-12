package kafkaclient

import (
	"context"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// ConsumerGroupDescribe says the epoch of a group of the consumer protocol (KIP-848) and its state
// (Assigning, Reconciling, Stable): the view keeps both, they are what says that the group is
// being rebalanced, without a request more.
func TestConsumerMembersKeepsTheEpochAndTheState(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.ConsumerGroupDescribe), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ConsumerGroupDescribeResponse)
		for _, name := range req.(*kmsg.ConsumerGroupDescribeRequest).Groups {
			g := kmsg.NewConsumerGroupDescribeResponseGroup()
			g.Group, g.AssignorName = name, "uniform"
			switch name {
			case "busy":
				g.State, g.Epoch, g.AssignmentEpoch = "Reconciling", 23, 21
			default:
				g.State, g.Epoch, g.AssignmentEpoch = "Stable", 4, 4
			}
			resp.Groups = append(resp.Groups, g)
		}
		return resp, nil, true
	})
	got, errs, err := cl.ConsumerMembers(context.Background(), []string{"busy", "calm"})
	if err != nil || len(errs) != 0 {
		t.Fatalf("err %v, refused %v", err, errs)
	}
	if v := got["busy"]; v.Epoch != 23 || v.State != "Reconciling" {
		t.Errorf("busy: epoch %d, state %q; want 23 and Reconciling", v.Epoch, v.State)
	}
	if v := got["calm"]; v.Epoch != 4 || v.State != "Stable" {
		t.Errorf("calm: epoch %d, state %q; want 4 and Stable", v.Epoch, v.State)
	}
}
