package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// A record that failed is "refused" only for the codes whose meaning is that Kafka appended nothing; every other
// error, the unknown ones and the ones that are not Kafka's included, may have been applied.
func TestUnsureIsTheDefaultAndRefusalTheException(t *testing.T) {
	refused := []*kerr.Error{
		kerr.MessageTooLarge, kerr.RecordListTooLarge, kerr.InvalidRecord, kerr.TopicAuthorizationFailed, kerr.ClusterAuthorizationFailed,
		kerr.InvalidTopicException, kerr.InvalidRequiredAcks, kerr.UnsupportedForMessageFormat, kerr.InvalidTimestamp,
	}
	for _, e := range refused {
		if Unsure(e) || Unsure(fmt.Errorf("record 3: %w", e)) {
			t.Errorf("%s is a refusal: nothing was appended", e.Message)
		}
	}
	unsure := []error{
		kerr.UnknownServerError, // the broker does not say whether it appended
		kerr.RequestTimedOut, kerr.NotEnoughReplicasAfterAppend,
		kerr.NotLeaderForPartition, kerr.UnknownTopicOrPartition, kerr.LeaderNotAvailable, kerr.NetworkException, kerr.KafkaStorageError, // retried: an earlier attempt may have been applied
		kerr.CorruptMessage, kerr.PolicyViolation, kerr.OutOfOrderSequenceNumber, kerr.InvalidProducerEpoch, kerr.UnknownProducerID, kerr.InvalidRecordState,
		kerr.ThrottlingQuotaExceeded, kerr.NotEnoughReplicas, kerr.UnsupportedVersion,
		kgo.ErrRecordTimeout, kgo.ErrRecordRetries, kgo.ErrClientClosed, context.DeadlineExceeded, context.Canceled,
		errors.New("read tcp: connection reset by peer"), errors.New("something nobody foresaw"),
	}
	for _, err := range unsure {
		if !Unsure(err) || !Unsure(fmt.Errorf("record 3: %w", err)) {
			t.Errorf("%v is not a refusal: Kafka may have applied the record", err)
		}
	}
}

// The scenario: the broker answers UNKNOWN_SERVER_ERROR for a record. Nothing says that it did not append it, so it is not
// "refused", which the screen shows as not written.
func TestProduceRecordsDoesNotSayRefusedWhenTheBrokerAnswersUnknownServerError(t *testing.T) {
	cl, fc := fakeClient(t, 2)
	fc.Fault(kfake.Fault{Keys: []kmsg.Key{kmsg.Produce}, Topic: "t", Partitions: []int32{1}, Err: kerr.UnknownServerError, Count: -1})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	got, err := cl.ProduceRecords(ctx, []*kgo.Record{{Topic: "t", Partition: 0, Value: []byte("a")}, {Topic: "t", Partition: 1, Value: []byte("b")}}, true)
	if err != nil || len(got) != 2 {
		t.Fatalf("produce: %v %v", got, err)
	}
	if got[0].Err != nil || got[1].Err == nil || !got[1].Unsure {
		t.Errorf("the record that got UNKNOWN_SERVER_ERROR: %+v", got[1])
	}
}
