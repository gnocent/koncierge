package kafkaclient

import (
	"context"
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/security"
)

func aclOn(name string) security.ACL {
	return security.ACL{ResourceType: "topic", Pattern: "literal", Name: name, Principal: "User:app", Host: "*", Operation: "read", Permission: "allow"}
}

func wantPartly(t *testing.T, what string, err error, done, total int) {
	t.Helper()
	var p *PartlyDone
	if !errors.As(err, &p) || p.Done != done || p.Total != total || !errors.Is(err, kerr.PolicyViolation) {
		t.Errorf("%s: %v", what, err)
	}
}

// A request that Kafka took for one entry and refused for another has done part of its work: *PartlyDone.
func TestDeleteRecordsTakenInPartIsPartlyDone(t *testing.T) {
	fc, cl := fake(t)
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.DeleteRecords}, Topic: "a", Partitions: []int32{1}, Err: kerr.PolicyViolation, Count: -1})
	starts, err := cl.DeleteRecords(context.Background(), "a", map[int32]int64{0: 0, 1: 0})
	wantPartly(t, "delete records", err, len(starts), 2)
	if len(starts) != 1 {
		t.Errorf("starts %v", starts)
	}
}

func TestCreateACLsTakenInPartIsPartlyDone(t *testing.T) {
	fc, cl := fake(t)
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.CreateACLs}, Resource: "bad", Err: kerr.PolicyViolation, Count: -1})
	wantPartly(t, "create ACLs", cl.CreateACLs(context.Background(), []security.ACL{aclOn("good"), aclOn("bad")}), 1, 2)
}

func TestDeleteACLsTakenInPartIsPartlyDone(t *testing.T) {
	fc, cl := fake(t)
	ctx := context.Background()
	if err := cl.CreateACLs(ctx, []security.ACL{aclOn("good")}); err != nil {
		t.Fatal(err)
	}
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.DeleteACLs}, Resource: "bad", Err: kerr.PolicyViolation, Count: -1})
	n, err := cl.DeleteACLs(ctx, []security.ACL{aclOn("good"), aclOn("bad")})
	wantPartly(t, "delete ACLs", err, 1, 2)
	if n != 1 {
		t.Errorf("%d deleted", n)
	}
}
