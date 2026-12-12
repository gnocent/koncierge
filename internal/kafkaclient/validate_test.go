package kafkaclient

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// A ValidateOnly says what Kafka refuses for good, with the text of the broker, by topic and
// by broker; a retriable error is no refusal but a thing it could not judge; a topic gone is
// nothing.
func TestValidateThrottlesRefusalsAndFailures(t *testing.T) {
	fc, cl := fake(t)
	var validated bool
	fc.ControlKey(int16(kmsg.IncrementalAlterConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.IncrementalAlterConfigsRequest)
		validated = r.ValidateOnly
		resp := req.ResponseKind().(*kmsg.IncrementalAlterConfigsResponse)
		for _, res := range r.Resources {
			out := kmsg.NewIncrementalAlterConfigsResponseResource()
			out.ResourceType, out.ResourceName = res.ResourceType, res.ResourceName
			switch res.ResourceName {
			case "a":
				out.ErrorCode = kerr.PolicyViolation.Code
				text := "the policy says no"
				out.ErrorMessage = &text
			case "b":
				out.ErrorCode = kerr.UnknownTopicOrPartition.Code
			case "1":
				out.ErrorCode = kerr.ClusterAuthorizationFailed.Code
			case "2":
				out.ErrorCode = kerr.RequestTimedOut.Code
			}
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	v, err := cl.ValidateThrottles(context.Background(), map[string]ThrottledReplicas{"a": {Leader: "*"}, "b": {}}, []int32{0, 1, 2}, 1<<20)
	if !validated {
		t.Error("the request must be ValidateOnly")
	}
	if !errors.Is(err, kerr.RequestTimedOut) {
		t.Errorf("a retriable error is a failure to judge: %v", err)
	}
	var r *Refusal
	if !errors.As(v.Topics["a"], &r) || r.Code != "POLICY_VIOLATION" || r.Text != "the policy says no" {
		t.Errorf("topic a: %#v", v.Topics["a"])
	}
	if _, ok := v.Topics["b"]; ok {
		t.Error("a topic gone is no refusal")
	}
	if !errors.Is(v.Brokers[1], kerr.ClusterAuthorizationFailed) || len(v.Brokers) != 1 || !v.Refused() {
		t.Errorf("brokers: %v", v.Brokers)
	}
}

func TestAlterAllowedReadsTheRightOfTheCluster(t *testing.T) {
	_, cl := fake(t)
	if _, err := cl.AlterAllowed(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A cluster which leaves the field at its default has not been asked or does not judge:
// an error (not validated), never "refused".
func TestAlterAllowedIsNotARefusalWhenTheRightsAreNotGiven(t *testing.T) {
	c, cl := fake(t)
	given := int32(math.MinInt32)
	c.ControlKey(int16(kmsg.DescribeCluster), func(req kmsg.Request) (kmsg.Response, error, bool) {
		c.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeClusterResponse)
		resp.ClusterAuthorizedOperations = given
		return resp, nil, true
	})
	if ok, err := cl.AlterAllowed(context.Background()); err == nil || ok {
		t.Fatalf("rights not given: %v, %v, want an error", ok, err)
	}
	given = 0 // asked and nothing allowed: a refusal
	if ok, err := cl.AlterAllowed(context.Background()); err != nil || ok {
		t.Fatalf("no right: %v, %v, want false", ok, err)
	}
}
