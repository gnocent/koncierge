package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// CreateTopic creates a topic; Kafka places its replicas.
func (c *Client) CreateTopic(ctx context.Context, name string, partitions int32, replication int16, config map[string]*string) error {
	r, err := c.adm.CreateTopic(ctx, partitions, replication, config, name)
	if err != nil {
		return err
	}
	return r.Err
}

// AlterTopicConfig sets and removes keys of a topic, leaving the others.
func (c *Client) AlterTopicConfig(ctx context.Context, name string, config map[string]*string) error {
	alter := make([]kadm.AlterConfig, 0, len(config))
	for key, v := range config {
		op := kadm.SetConfig
		if v == nil {
			op = kadm.DeleteConfig
		}
		alter = append(alter, kadm.AlterConfig{Op: op, Name: key, Value: v})
	}
	rs, err := c.adm.AlterTopicConfigs(ctx, alter, name)
	if err != nil {
		return err
	}
	for _, r := range rs {
		if r.Err != nil {
			return r.Err
		}
	}
	return nil
}

// AddPartitions brings a topic to total partitions.
func (c *Client) AddPartitions(ctx context.Context, name string, total int) error {
	rs, err := c.adm.UpdatePartitions(ctx, total, name)
	if err != nil {
		return err
	}
	return rs.Error()
}

// DeleteTopic deletes a topic and its data.
func (c *Client) DeleteTopic(ctx context.Context, name string) error {
	rs, err := c.adm.DeleteTopics(ctx, name)
	if err != nil {
		return err
	}
	return rs.Error()
}

// DeleteRecords moves the start of the partitions of a topic up to the offsets
// given, which deletes the messages before them (DeleteRecords). It gives the
// start each partition reports. The partitions that Kafka refuses come back
// in the error, one line each, with what the refusal means when it is the
// policy of the topic: the messages of a topic kept by compaction only are not
// deleted that way.
func (c *Client) DeleteRecords(ctx context.Context, topic string, before map[int32]int64) (map[int32]int64, error) {
	o := kadm.Offsets{}
	for p, v := range before {
		o.AddOffset(topic, p, v, -1)
	}
	rs, err := c.adm.DeleteRecords(ctx, o)
	starts := make(map[int32]int64, len(before))
	var errs []error
	if err != nil {
		errs = append(errs, err)
	}
	for _, r := range rs.Sorted() {
		switch {
		case errors.Is(r.Err, kerr.PolicyViolation):
			errs = append(errs, fmt.Errorf("%s/%d: %w: Kafka does not delete the messages of a topic whose cleanup.policy has no \"delete\"", r.Topic, r.Partition, r.Err))
		case r.Err != nil:
			errs = append(errs, fmt.Errorf("%s/%d: %w", r.Topic, r.Partition, r.Err))
		default:
			starts[r.Partition] = r.LowWatermark
		}
	}
	return starts, partlyDone(len(starts), len(before), errors.Join(errs...))
}

// PartlyDone is the error of a request that did some of its work and was refused for the rest: it is not a refusal,
// since something was written.
type PartlyDone struct {
	Done, Total int
	Err         error
}

func (e *PartlyDone) Error() string { return fmt.Sprintf("%d of %d done: %s", e.Done, e.Total, e.Err) }
func (e *PartlyDone) Unwrap() error { return e.Err }

// partlyDone is err as it is when nothing was done, a *PartlyDone when something was.
func partlyDone(done, total int, err error) error {
	if err == nil || done == 0 {
		return err
	}
	return &PartlyDone{Done: done, Total: total, Err: err}
}

// CommitOffsets writes offsets of a group.
func (c *Client) CommitOffsets(ctx context.Context, group string, offsets map[string]map[int32]int64) error {
	o := kadm.Offsets{}
	for topic, parts := range offsets {
		for p, v := range parts {
			o.AddOffset(topic, p, v, -1)
		}
	}
	r, err := c.adm.CommitOffsets(ctx, group, o)
	if err == nil {
		if err = r.Error(); err != nil {
			var written, total int
			r.Each(func(o kadm.OffsetResponse) {
				total++
				if o.Err == nil {
					written++
				}
			})
			err = partialOffsets(written, total, err)
		}
	}
	if err != nil {
		return fmt.Errorf("commit offsets of group %s: %w", group, err)
	}
	return nil
}

// PartialOffsets is the error of a commit or a deletion of offsets that went through for some
// partitions of the group and was refused for others: the group has changed.
type PartialOffsets struct {
	Written, Total int
	Err            error
}

func (e *PartialOffsets) Error() string {
	return fmt.Sprintf("%d of %d partitions written: %s", e.Written, e.Total, e.Err)
}
func (e *PartialOffsets) Unwrap() error { return e.Err }

// partialOffsets is err as it is when no partition went through, a *PartialOffsets when some did.
func partialOffsets(written, total int, err error) error {
	if written == 0 {
		return err
	}
	return &PartialOffsets{Written: written, Total: total, Err: err}
}

// DeleteOffsets removes offsets of a group.
func (c *Client) DeleteOffsets(ctx context.Context, group string, partitions map[string][]int32) error {
	set := kadm.TopicsSet{}
	for topic, parts := range partitions {
		set.Add(topic, parts...)
	}
	r, err := c.adm.DeleteOffsets(ctx, group, set)
	if err == nil {
		if err = r.Error(); err != nil {
			var written, total int
			for _, parts := range r {
				for _, e := range parts {
					total++
					if e == nil {
						written++
					}
				}
			}
			err = partialOffsets(written, total, err)
		}
	}
	if err != nil {
		return fmt.Errorf("delete offsets of group %s: %w", group, err)
	}
	return nil
}

// DeleteGroup deletes a group that has no member, with its positions (DeleteGroups). Kafka refuses a group that has members
// (NON_EMPTY_GROUP) and one that does not exist (GROUP_ID_NOT_FOUND); the error wraps the code.
func (c *Client) DeleteGroup(ctx context.Context, group string) error {
	rs, err := c.adm.DeleteGroups(ctx, group)
	if err == nil {
		r, ok := rs[group]
		switch {
		case !ok:
			err = errors.New("no answer for the group")
		default:
			err = r.Err
		}
	}
	if err != nil {
		return fmt.Errorf("delete group %s: %w", group, err)
	}
	return nil
}

// RemoveMember makes a static member leave its group: LeaveGroup with its member id and its instance (kadm.LeaveGroup removes
// by instance alone, which would remove the member that came back under another id). Kafka answers member by member:
// FENCED_INSTANCE_ID when the member id is no longer the one of the instance, UNKNOWN_MEMBER_ID for an unknown member.
func (c *Client) RemoveMember(ctx context.Context, group, member, instance string) error {
	req := kmsg.NewPtrLeaveGroupRequest()
	req.Group = group
	m := kmsg.NewLeaveGroupRequestMember()
	m.MemberID, m.InstanceID = member, &instance
	reason := "removed by an operator from Koncierge"
	m.Reason = &reason
	req.Members = append(req.Members, m)
	resp, err := req.RequestWith(ctx, c.cl)
	if err == nil {
		err = kerr.ErrorForCode(resp.ErrorCode)
		for _, rm := range resp.Members {
			if err == nil {
				err = kerr.ErrorForCode(rm.ErrorCode)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("remove member %s of group %s: %w", instance, group, err)
	}
	return nil
}

// ErrNotSent is what the error of a Produce wraps when it failed before anything was sent (no client could be made): the
// record is not written.
var ErrNotSent = errors.New("nothing was sent")

// Produce writes one record and waits for the acknowledgment of the ISR. A
// negative partition lets the key decide, as a producer would. When its context ends before
// the answer, the record may be written all the same, and the error says so.
func (c *Client) Produce(ctx context.Context, rec *kgo.Record, manual bool) (int32, int64, error) {
	opts, err := Options(c.cfg)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrNotSent, err)
	}
	// Without this option an idempotent producer keeps a request it has sent, even when the context
	// ends, and the call never comes back if the broker dies meanwhile.
	opts = append(opts, kgo.AllowIdempotentProduceCancellation())
	if manual {
		opts = append(opts, kgo.RecordPartitioner(kgo.ManualPartitioner()))
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %w", ErrNotSent, err)
	}
	defer cl.Close()
	r, err := cl.ProduceSync(ctx, rec).First()
	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("no answer from the broker in time, the record may be written all the same: %w", err)
		}
		return 0, 0, err
	}
	return r.Partition, r.Offset, nil
}

// PartialWrite is the error of a ProduceBatch that wrote some of its records: the
// first Acked of them, in the order they were given, are all acknowledged; of the
// others nothing is known, any of them may be written. A caller that tries again
// can start after the ones acknowledged.
type PartialWrite struct {
	Acked int
	Err   error
}

func (e *PartialWrite) Error() string { return e.Err.Error() }
func (e *PartialWrite) Unwrap() error { return e.Err }

// ackedPrefix counts the records, from the first, that are all acknowledged. The results
// of a produce come in the order of the answers, not of the records.
func ackedPrefix(recs []*kgo.Record, rs kgo.ProduceResults) int {
	acked := make(map[*kgo.Record]bool, len(rs))
	for _, r := range rs {
		if r.Err == nil {
			acked[r.Record] = true
		}
	}
	n := 0
	for n < len(recs) && acked[recs[n]] {
		n++
	}
	return n
}

// ProduceBatch writes records and waits for the acknowledgment of every one.
// The client is idempotent, franz-go's default: the records are acknowledged by
// all the in-sync replicas, at most five requests are in flight to a broker,
// which the idempotence of Kafka allows, and a retry neither duplicates nor
// reorders the records of a partition within the call. A record with a
// partition goes there when manual is set; otherwise the key decides, as in the
// Java producer. A failed call may have written some of the records: its error is a
// *PartialWrite, which says how many are acknowledged from the first, and the text
// of the error how many were acknowledged. A call that its context ends while a request is in
// flight comes back with the error of the context; the records of that request may or may
// not be written.
func (c *Client) ProduceBatch(ctx context.Context, recs []*kgo.Record, manual bool) error {
	if len(recs) == 0 {
		return nil
	}
	opts, err := Options(c.cfg)
	if err != nil {
		return err
	}
	opts = append(opts, kgo.RequiredAcks(kgo.AllISRAcks()), kgo.AllowIdempotentProduceCancellation())
	if manual {
		opts = append(opts, kgo.RecordPartitioner(kgo.ManualPartitioner()))
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return err
	}
	defer cl.Close()
	rs := cl.ProduceSync(ctx, recs...)
	if err := rs.FirstErr(); err != nil {
		written := 0
		for _, r := range rs {
			if r.Err == nil {
				written++
			}
		}
		what := fmt.Sprintf("%d of %d records acknowledged", written, len(recs))
		if ctx.Err() != nil {
			what += ", the others may be written or not"
		}
		err = fmt.Errorf("%s: %w", what, err)
		// The idempotent producer asks for its identifier before it writes: an account that may
		// write nowhere is told CLUSTER_AUTHORIZATION_FAILED (found on a real Kafka, 3.9 and 4.4),
		// as is one that may write elsewhere TOPIC_AUTHORIZATION_FAILED; both lack the same right.
		if errors.Is(err, kerr.ClusterAuthorizationFailed) || errors.Is(err, kerr.TopicAuthorizationFailed) {
			err = fmt.Errorf("%w (the account of Koncierge needs Write on the topic)", err)
		}
		return &PartialWrite{Acked: ackedPrefix(recs, rs), Err: err}
	}
	return nil
}

// Written is what became of one record of a ProduceRecords: where it went when it was acknowledged,
// else why it was not.
type Written struct {
	Partition int32
	Offset    int64
	// Err is why the record was not acknowledged; nil when it was.
	Err error
	// Unsure, with Err, says that Kafka may have applied the record all the same. Everything is unsure but
	// the few answers whose meaning is that nothing was appended (a record too large, a right missing:
	// see refusals): the call ended before an answer, a timeout, an error that Kafka does not explain
	// (UNKNOWN_SERVER_ERROR), a code that is retried, an error that is not Kafka's.
	Unsure bool
}

// refusals are the answers of Kafka whose meaning is that it appended nothing, so that a record that failed with one of them is
// not written. The list is the exception: every other error, a code of Kafka that is not here, an unknown one or one that
// is not Kafka's at all (the connection cut, the delay ended), leaves it unknown whether the record was appended. A code is here
// only when it is not retriable (the client does not send the record again after it, so that no earlier attempt, whose answer
// was lost, may have been applied) and when the broker decides it before it appends.
var refusals = []*kerr.Error{
	kerr.MessageTooLarge,             // the batch is over max.message.bytes: rejected in the validation of the batch, before the append
	kerr.RecordListTooLarge,          // the batch is over segment.bytes: the same validation, before the append
	kerr.InvalidRecord,               // the validation of the records of the batch rejects the whole batch before the append
	kerr.TopicAuthorizationFailed,    // the right Write on the topic is checked when the request enters, before the append
	kerr.ClusterAuthorizationFailed,  // the right of the idempotent producer is checked at the first request (InitProducerId), before any append
	kerr.InvalidTopicException,       // an invalid name is refused with the checks of the request
	kerr.InvalidRequiredAcks,         // the acks are checked with the request, before the append
	kerr.UnsupportedForMessageFormat, // the format of the log cannot take the batch: refused by the validation, before the append
	kerr.InvalidTimestamp,            // the timestamp stamped by the client is out of the range that the topic takes: the validation, before the append
}

// Unsure says that a record that failed with err may be written: any error but the answers of Kafka that say it appended nothing.
func Unsure(err error) bool {
	for _, k := range refusals {
		if errors.Is(err, k) {
			return false
		}
	}
	return true
}

// maxMessageBytes is the limit of a batch that the topic enforces (its max.message.bytes, with the default of the broker when the topic
// sets none), 0 when it cannot be read or is out of what the client takes: nothing is promised then, the client keeps its own limit.
func (c *Client) maxMessageBytes(ctx context.Context, topic string) int32 {
	cfgs, errs, err := c.TopicConfigs(ctx, []string{topic})
	if err != nil || errs[topic] != nil {
		return 0
	}
	n, err := strconv.ParseInt(cfgs[topic]["max.message.bytes"].Value, 10, 32)
	if err != nil || n < 512 || n > 1<<30 {
		return 0
	}
	return int32(n)
}

// ProduceRecords writes records as ProduceBatch does (idempotent, acknowledged by all the in-sync
// replicas, a record with a partition goes there when manual is set, else the key decides as in the
// Java producer) and says for each one, in the order they were given, its partition and offset or why
// it was not acknowledged. The error is for a call that sent nothing (no client could be made).
func (c *Client) ProduceRecords(ctx context.Context, recs []*kgo.Record, manual bool) ([]Written, error) {
	if len(recs) == 0 {
		return nil, nil
	}
	opts, err := Options(c.cfg)
	if err != nil {
		return nil, err
	}
	opts = append(opts, kgo.RequiredAcks(kgo.AllISRAcks()), kgo.AllowIdempotentProduceCancellation())
	if manual {
		opts = append(opts, kgo.RecordPartitioner(kgo.ManualPartitioner()))
	}
	// The client groups the records of one partition in one batch, up to 1,000,012 bytes, and Kafka compares the batch (not each
	// record) with max.message.bytes of the topic: records that each fit could be refused whole. The client is told the limit of the
	// topic, so that it cuts its batches under it (it counts a batch 4 bytes above what the broker does: never under).
	if len(recs) > 1 {
		if limit := c.maxMessageBytes(ctx, recs[0].Topic); limit > 0 {
			opts = append(opts, kgo.ProducerBatchMaxBytes(limit))
		}
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, err
	}
	defer cl.Close()
	rs := cl.ProduceSync(ctx, recs...)
	// The results come in the order of the answers: each is the record it carries.
	byRecord := make(map[*kgo.Record]kgo.ProduceResult, len(rs))
	for _, r := range rs {
		byRecord[r.Record] = r
	}
	out := make([]Written, len(recs))
	for i, rec := range recs {
		r, ok := byRecord[rec]
		switch {
		case !ok:
			out[i] = Written{Err: errors.New("no answer for the record"), Unsure: true}
		case r.Err != nil:
			err := r.Err
			if ctx.Err() != nil {
				err = fmt.Errorf("no answer from the broker in time, the record may be written all the same: %w", err)
			}
			if errors.Is(err, kerr.ClusterAuthorizationFailed) || errors.Is(err, kerr.TopicAuthorizationFailed) {
				err = fmt.Errorf("%w (the account of Koncierge needs Write on the topic)", err)
			}
			out[i] = Written{Err: err, Unsure: Unsure(r.Err)}
		default:
			out[i] = Written{Partition: r.Record.Partition, Offset: r.Record.Offset}
		}
	}
	return out, nil
}
