package kafkaclient

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kmsg"
)

func bits(ops ...kadm.ACLOperation) int32 {
	var b int32
	for _, op := range ops {
		b |= 1 << int32(op)
	}
	return b
}

// The brokers say what the account may do on the cluster, on the topics and on the groups it is asked about: that is read, never tried.
func TestAuthorizedOperationsAreReadFromTheBrokers(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.DescribeCluster), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeClusterResponse)
		resp.ClusterAuthorizedOperations = bits(kadm.OpDescribe, kadm.OpDescribeConfigs)
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.MetadataRequest)
		if !r.IncludeTopicAuthorizedOperations {
			return nil, nil, false
		}
		resp := req.ResponseKind().(*kmsg.MetadataResponse)
		for _, name := range []string{"a", "b"} {
			tp := kmsg.NewMetadataResponseTopic()
			n := name
			tp.Topic = &n
			tp.AuthorizedOperations = bits(kadm.OpRead, kadm.OpDescribe)
			if name == "b" {
				tp.AuthorizedOperations = math.MinInt32 // not reported
			}
			resp.Topics = append(resp.Topics, tp)
		}
		return resp, nil, true
	})
	got, err := cl.AuthorizedOperations(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !got.ClusterKnown || !slices.Equal(got.Cluster, []string{"Describe", "DescribeConfigs"}) {
		t.Errorf("cluster: %+v", got)
	}
	// A topic that the brokers do not report is not "may do nothing": it is not in the answer.
	if !got.TopicsKnown || !slices.Equal(got.Topics["a"], []string{"Describe", "Read"}) {
		t.Errorf("topics: %+v", got.Topics)
	}
	if _, ok := got.Topics["b"]; ok {
		t.Errorf("a topic whose operations are not reported is listed: %+v", got.Topics)
	}
	if got.GroupsKnown || got.GroupsAsked != 0 {
		t.Errorf("no group asked: %+v", got)
	}
}

// A cluster that says nothing of the operations (ZooKeeper-era brokers, or an authorizer that leaves them out) leaves every part unknown.
func TestAuthorizedOperationsUnknownWhenNotReported(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.DescribeCluster), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeClusterResponse)
		resp.ClusterAuthorizedOperations = math.MinInt32
		return resp, nil, true
	})
	got, err := cl.AuthorizedOperations(context.Background(), []string{"g1", "g2"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ClusterKnown || got.Cluster != nil {
		t.Errorf("cluster is not known: %+v", got)
	}
	if got.GroupsAsked != 2 || got.GroupsTotal != 2 {
		t.Errorf("sample: %+v", got)
	}
}

func TestAuthorizedOperationsSampleOf200Groups(t *testing.T) {
	_, cl := fake(t)
	var groups []string
	for i := 0; i < 450; i++ {
		groups = append(groups, "g"+string(rune('a'+i%26))+string(rune('a'+(i/26)%26))+string(rune('a'+i/676)))
	}
	got, err := cl.AuthorizedOperations(context.Background(), groups)
	if err != nil {
		t.Fatal(err)
	}
	if got.GroupsAsked != RightsSampleGroups || got.GroupsTotal != 450 {
		t.Errorf("sample: asked %d of %d", got.GroupsAsked, got.GroupsTotal)
	}
}

func TestOpNamesSpellAsTheACLsDo(t *testing.T) {
	got := opNames(bits(kadm.OpDescribeConfigs, kadm.OpClusterAction, kadm.OpIdempotentWrite, kadm.OpRead))
	want := []string{"ClusterAction", "DescribeConfigs", "IdempotentWrite", "Read"}
	if !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// A broker answers an empty list of the operations on the cluster to an account that may not Describe it: the list is read as it is (Describe
// is not in it), and the health of Koncierge, which judges, takes what is absent from it as unknown, not missing.
func TestAnEmptyListOfClusterOperationsIsReadAsIs(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.DescribeCluster), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeClusterResponse)
		resp.ClusterAuthorizedOperations = 0
		return resp, nil, true
	})
	got, err := cl.AuthorizedOperations(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !got.ClusterKnown || len(got.Cluster) != 0 || got.Err != "" {
		t.Errorf("%+v", got)
	}
}

// A part that fails for a reason that is not a refusal (here the Metadata of the topics, which the broker does not answer) is said: the reading
// is partial, which the health of Koncierge reads as "tried again soon", not as an answer that holds for an hour.
func TestAPartThatFailsMakesTheReadingPartial(t *testing.T) {
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.DescribeCluster), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeClusterResponse)
		resp.ClusterAuthorizedOperations = bits(kadm.OpDescribe)
		return resp, nil, true
	})
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if r := req.(*kmsg.MetadataRequest); !r.IncludeTopicAuthorizedOperations {
			return nil, nil, false
		}
		return nil, errors.New("the broker did not answer"), true
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got, err := cl.AuthorizedOperations(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !got.ClusterKnown || got.TopicsKnown || !strings.Contains(got.Err, "Metadata") {
		t.Errorf("%+v", got)
	}
}
