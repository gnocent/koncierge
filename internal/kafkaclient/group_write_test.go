package kafkaclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
)

// The two writes on a group (v30, lot B2b): DeleteGroup deletes an empty group and its positions, and Kafka refuses a group that has
// members and one that does not exist; RemoveMember removes a static member by its member id and its instance, and Kafka refuses
// an id that is no longer the one of the instance.
func TestDeleteGroupAndRemoveMember(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	ctx := context.Background()

	// An empty group that has positions: deleted, the positions with it.
	if err := cl.CommitOffsets(ctx, "empty", map[string]map[int32]int64{"t": {0: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := cl.DeleteGroup(ctx, "empty"); err != nil {
		t.Errorf("an empty group: %v", err)
	}
	if err := cl.DeleteGroup(ctx, "empty"); !errors.Is(err, kerr.GroupIDNotFound) {
		t.Errorf("a group that does not exist: %v", err)
	}

	// A static member.
	member, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.ConsumerGroup("busy"), kgo.ConsumeTopics("t"), kgo.InstanceID("pod-1"), kgo.SessionTimeout(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	pollCtx, stop := context.WithCancel(ctx)
	t.Cleanup(func() { stop(); member.Close() })
	go func() {
		for pollCtx.Err() == nil {
			member.PollFetches(pollCtx)
		}
	}()
	var id string
	deadline := time.Now().Add(20 * time.Second)
	for id == "" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		id, _ = member.GroupMetadata()
	}
	if id == "" {
		t.Fatal("the member did not join")
	}
	if err := cl.DeleteGroup(ctx, "busy"); !errors.Is(err, kerr.NonEmptyGroup) {
		t.Errorf("a group that has a member: %v", err)
	}
	// An instance that is not the member's: the error of Kafka comes up, and the member stays. (An id that is not the one of
	// the instance, FENCED_INSTANCE_ID on a real Kafka, is played on the bench: kfake removes by instance and does not check it.)
	if err := cl.RemoveMember(ctx, "busy", id, "pod-9"); err == nil {
		t.Error("an instance that is not the member's was removed")
	}
	// The pair as it was read.
	if err := cl.RemoveMember(ctx, "busy", id, "pod-1"); err != nil {
		t.Errorf("the member as read: %v", err)
	}
}
