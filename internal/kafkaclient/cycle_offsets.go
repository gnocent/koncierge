package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The reads of a cycle that go to the broker that holds the answer (the leader
// of a partition, the coordinator of a group), so that a broker that has gone
// silent in one step is left out of the next ones (see Cycle).

// retryWait is the pause before the one new try that a step makes after a
// retriable error: the first backoff of franz-go (250 ms, which it jitters by
// 20 %).
const retryWait = 250 * time.Millisecond

// pause waits retryWait and says whether it did: false when ctx ended first.
func pause(ctx context.Context) bool {
	t := time.NewTimer(retryWait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// retriableLeader says whether a partition answer is one that franz-go asks again
// in the same request (listOffsetsSharder.onResp): the broker is no longer the
// leader, or does not know the partition yet. Its other retries (leader epochs)
// need a CurrentLeaderEpoch, which these requests do not send.
func retriableLeader(err error) bool {
	return errors.Is(err, kerr.NotLeaderForPartition) || errors.Is(err, kerr.UnknownTopicOrPartition)
}

// retriableCoordinator says whether a group answer is one that franz-go asks
// again in the same request (offsetFetchSharder.onResp, through
// maybeDeleteStaleCoordinator): the coordinator has moved or is not ready.
func retriableCoordinator(err error) bool {
	return errors.Is(err, kerr.NotCoordinator) || errors.Is(err, kerr.CoordinatorNotAvailable) || errors.Is(err, kerr.CoordinatorLoadInProgress)
}

// leadersRound is what one pass of offsetsAtLeaders found. later holds the
// partitions that answered with a retriable error and the errors they gave,
// when the pass was allowed to leave them for another one.
type leadersRound struct {
	partial       []error
	later         map[string]map[int32]bool
	laterErrs     []error
	asked, failed int
	denied        []deniedPart // partitions refused with TOPIC_AUTHORIZATION_FAILED
}

type deniedPart struct {
	topic     string
	partition int32
}

// offsetsAtLeaders lists the offsets of the given topics (all of them when none
// is given) at a timestamp (-1 the end, -2 the start), as kadm does, but with
// one ListOffsets per leader and without the partitions that a silent broker
// leads. The leaders are those of a metadata read now: franz-go knows the
// partitions of the topics it consumes or produces, not those of an admin client.
// As franz-go does in its own route, a partition that answers that its broker is
// not the leader, or that it does not know it, is asked once more after a short
// pause: a new metadata read, then the leaders of those partitions alone (still
// without the silent ones).
func (c *Client) offsetsAtLeaders(ctx context.Context, topics []string, timestamp int64) (Offsets, []error, error) {
	out := make(Offsets)
	r, err := c.leadersRound(ctx, topics, nil, timestamp, 0, out, nil, true)
	if err != nil {
		return nil, nil, err
	}
	if r.asked > 0 && r.failed == r.asked {
		return nil, nil, errors.Join(r.partial...)
	}
	partial := r.partial
	if len(r.later) > 0 {
		if pause(ctx) {
			if again, err := c.leadersRound(ctx, slices.Sorted(maps.Keys(r.later)), r.later, timestamp, 0, out, nil, false); err == nil {
				return out, append(partial, again.partial...), nil
			}
		}
		partial = append(partial, r.laterErrs...) // no second try: what the first said
	}
	return out, partial, nil
}

// leadersRound reads the leaders of the topics, only the partitions of only when
// it is not nil, and asks each live leader for its offsets, which it writes in
// out. With retry, the partitions in a retriable error are noted in later and
// not in partial. isolation is the isolation level of the requests: 0 reads the high watermark, 1 (read_committed)
// the last stable offset. keep, when it is not nil, also gets the timestamp of each answer (the largest
// one for timestamp -3).
func (c *Client) leadersRound(ctx context.Context, topics []string, only map[string]map[int32]bool, timestamp int64, isolation int8, out Offsets, keep func(topic string, partition int32, offset, stamp int64), retry bool) (leadersRound, error) {
	r := leadersRound{later: map[string]map[int32]bool{}}
	mreq := kmsg.NewPtrMetadataRequest()
	for _, name := range topics {
		t := kmsg.NewMetadataRequestTopic()
		t.Topic = kmsg.StringPtr(name)
		mreq.Topics = append(mreq.Topics, t)
	}
	kresp, err := c.ask(ctx, mreq, true)
	if err != nil {
		return r, err
	}
	byLeader := map[int32][]kmsg.ListOffsetsRequestTopic{}
	for _, t := range kresp.(*kmsg.MetadataResponse).Topics {
		if t.Topic == nil {
			continue
		}
		if err := kerr.ErrorForCode(t.ErrorCode); err != nil {
			// A topic gone or refused has no offsets, as with kadm. A topic the account may not describe is refused here, in
			// the metadata, with no partition: the broker never gets a ListOffsets for it. The partitions asked are the ones refused.
			if errors.Is(err, kerr.TopicAuthorizationFailed) {
				for _, p := range slices.Sorted(maps.Keys(only[*t.Topic])) {
					r.denied = append(r.denied, deniedPart{*t.Topic, p})
				}
			}
			continue
		}
		perLeader := map[int32]*kmsg.ListOffsetsRequestTopic{}
		for _, p := range t.Partitions {
			if only != nil && !only[*t.Topic][p.Partition] {
				continue
			}
			if p.Leader < 0 {
				r.partial = append(r.partial, fmt.Errorf("%s/%d: %w", *t.Topic, p.Partition, kerr.LeaderNotAvailable))
				continue
			}
			rt := perLeader[p.Leader]
			if rt == nil {
				n := kmsg.NewListOffsetsRequestTopic()
				n.Topic = *t.Topic
				rt = &n
				perLeader[p.Leader] = rt
			}
			rp := kmsg.NewListOffsetsRequestTopicPartition()
			rp.Partition = p.Partition
			rp.Timestamp = timestamp
			rt.Partitions = append(rt.Partitions, rp)
		}
		for leader, rt := range perLeader {
			byLeader[leader] = append(byLeader[leader], *rt)
		}
	}
	var live, aside []int32
	s := muteOf(ctx)
	for _, id := range slices.Sorted(maps.Keys(byLeader)) {
		if s.muted(id) {
			aside = append(aside, id)
		} else {
			live = append(live, id)
		}
	}
	shards := c.atBrokers(ctx, live, func(id int32) kmsg.Request {
		req := kmsg.NewPtrListOffsetsRequest()
		req.IsolationLevel = isolation
		req.Topics = byLeader[id]
		return req
	})
	r.partial = append(r.partial, asideErrs(aside)...)
	r.asked = len(shards)
	for _, sh := range shards {
		if sh.Err != nil {
			r.failed++
			r.partial = append(r.partial, fmt.Errorf("broker %d: %w", sh.Meta.NodeID, sh.Err))
			continue
		}
		resp, ok := sh.Resp.(*kmsg.ListOffsetsResponse)
		if !ok {
			continue
		}
		for _, t := range resp.Topics {
			for _, p := range t.Partitions {
				err := kerr.ErrorForCode(p.ErrorCode)
				switch {
				case err == nil:
					out.set(t.Topic, p.Partition, p.Offset)
					if keep != nil {
						keep(t.Topic, p.Partition, p.Offset, p.Timestamp)
					}
				case retry && retriableLeader(err):
					if r.later[t.Topic] == nil {
						r.later[t.Topic] = map[int32]bool{}
					}
					r.later[t.Topic][p.Partition] = true
					r.laterErrs = append(r.laterErrs, fmt.Errorf("%s/%d: %w", t.Topic, p.Partition, err))
				default:
					if errors.Is(err, kerr.TopicAuthorizationFailed) { // a right withdrawn between the metadata and this request
						r.denied = append(r.denied, deniedPart{t.Topic, p.Partition})
					}
					r.partial = append(r.partial, fmt.Errorf("%s/%d: %w", t.Topic, p.Partition, err))
				}
			}
		}
	}
	return r, nil
}

// StableOffsetsOf gives the last stable offset (the end that a consumer in read_committed reaches, before the first
// transaction still open) of the partitions named, in one pass: one ListOffsets per leader, the partitions of a silent
// leader of the cycle left out (see Cycle), none asked a second time. The partitions that did not answer are absent.
func (c *Client) StableOffsetsOf(ctx context.Context, parts map[string][]int32) (Offsets, []error, error) {
	if muteOf(ctx) == nil {
		ctx = Cycle(ctx) // the pass is one of a cycle: outside one it is a cycle of its own
	}
	topics := slices.Sorted(maps.Keys(parts))
	only := make(map[string]map[int32]bool, len(parts))
	for topic, ps := range parts {
		only[topic] = map[int32]bool{}
		for _, p := range ps {
			only[topic][p] = true
		}
	}
	out := make(Offsets)
	r, err := c.leadersRound(ctx, topics, only, -1, 1, out, nil, false)
	if err != nil {
		return nil, nil, err
	}
	if r.asked > 0 && r.failed == r.asked {
		return nil, nil, errors.Join(r.partial...)
	}
	return out, r.partial, nil
}

// offsetFetchAtCoordinators sends an OffsetFetch for the groups to the broker
// that coordinates each, which it asks of a live broker one after the other:
// the search of franz-go goes to any broker, the silent one included. The groups
// of a silent coordinator are left out, and said in groupErrs like those that
// have no coordinator. A group whose coordinator is not available, is loading or
// has moved, in the search or in the answer, is looked for again once after a
// short pause, as franz-go does in its own route. ok is false when the cluster
// does not answer a search for several groups at once (before Kafka 3.0): the
// caller then goes the way it goes outside a cycle.
func (c *Client) offsetFetchAtCoordinators(ctx context.Context, groups []string, groupErrs map[string]error) (shards []kgo.ResponseShard, ok bool, err error) {
	retry := map[string]error{}
	shards, ok, err = c.fetchRound(ctx, groups, groupErrs, retry)
	if err != nil || !ok || len(retry) == 0 {
		return shards, ok, err
	}
	if pause(ctx) {
		again, ok, err := c.fetchRound(ctx, slices.Sorted(maps.Keys(retry)), groupErrs, nil)
		if err == nil && ok {
			return append(shards, again...), true, nil
		}
	}
	for g, e := range retry {
		groupErrs[g] = e // no second try: what the first said
	}
	return shards, true, nil
}

// fetchRound looks for the coordinators of the groups and asks them. With a
// retry map, the groups in a retriable coordinator error are put in it (with the
// error) and left out of the shards and of groupErrs.
func (c *Client) fetchRound(ctx context.Context, groups []string, groupErrs map[string]error, retry map[string]error) (shards []kgo.ResponseShard, ok bool, err error) {
	freq := kmsg.NewPtrFindCoordinatorRequest()
	freq.CoordinatorType = 0 // group
	freq.CoordinatorKeys = groups
	kresp, err := c.ask(ctx, freq, true)
	if err != nil {
		return nil, false, err
	}
	found := kresp.(*kmsg.FindCoordinatorResponse).Coordinators
	if len(found) == 0 {
		return nil, false, nil
	}
	s := muteOf(ctx)
	byCoordinator := map[int32][]string{}
	seen := make(map[string]bool, len(found))
	for _, co := range found {
		seen[co.Key] = true
		switch ce := kerr.ErrorForCode(co.ErrorCode); {
		case ce != nil && retry != nil && retriableCoordinator(ce):
			retry[co.Key] = ce
		case ce != nil:
			groupErrs[co.Key] = ce
		case s.muted(co.NodeID):
			groupErrs[co.Key] = fmt.Errorf("broker %d: %w", co.NodeID, ErrAside)
		default:
			byCoordinator[co.NodeID] = append(byCoordinator[co.NodeID], co.Key)
		}
	}
	for _, g := range groups {
		if !seen[g] {
			groupErrs[g] = errors.New("no coordinator found")
		}
	}
	shards = c.atBrokers(ctx, slices.Sorted(maps.Keys(byCoordinator)), func(id int32) kmsg.Request {
		req := kmsg.NewPtrOffsetFetchRequest()
		for _, g := range byCoordinator[id] {
			rg := kmsg.NewOffsetFetchRequestGroup()
			rg.Group = g
			req.Groups = append(req.Groups, rg)
		}
		return req
	})
	if retry != nil {
		kept := shards[:0]
		for _, sh := range shards {
			if resp, isResp := sh.Resp.(*kmsg.OffsetFetchResponse); isResp && sh.Err == nil && len(resp.Groups) > 0 {
				left := resp.Groups[:0]
				for _, g := range resp.Groups {
					if ge := kerr.ErrorForCode(g.ErrorCode); retriableCoordinator(ge) {
						retry[g.Group] = ge
					} else {
						left = append(left, g)
					}
				}
				if len(left) == 0 {
					continue // all its groups are to be asked again
				}
				resp.Groups = left
			}
			kept = append(kept, sh)
		}
		shards = kept
	}
	c.nameTopics(ctx, shards)
	return shards, true, nil
}

// nameTopics gives back their names to the topics of OffsetFetch answers. From
// v10, which Kafka 4 answers, the topics come by ID alone, and franz-go names them
// in the answers it shards itself, not in those of a raw request. A topic that
// cannot be named is in error, which Commits leaves out.
func (c *Client) nameTopics(ctx context.Context, shards []kgo.ResponseShard) {
	var want []kmsg.MetadataRequestTopic
	seen := map[[16]byte]bool{}
	each := func(fn func(t *kmsg.OffsetFetchResponseGroupTopic)) {
		for _, sh := range shards {
			if resp, ok := sh.Resp.(*kmsg.OffsetFetchResponse); ok && sh.Err == nil {
				for i := range resp.Groups {
					for j := range resp.Groups[i].Topics {
						fn(&resp.Groups[i].Topics[j])
					}
				}
			}
		}
	}
	each(func(t *kmsg.OffsetFetchResponseGroupTopic) {
		if t.Topic == "" && t.TopicID != [16]byte{} && !seen[t.TopicID] {
			seen[t.TopicID] = true
			mt := kmsg.NewMetadataRequestTopic()
			mt.TopicID = t.TopicID
			want = append(want, mt)
		}
	})
	if len(want) == 0 {
		return
	}
	req := kmsg.NewPtrMetadataRequest()
	req.Topics = want
	names := map[[16]byte]string{}
	if kresp, err := c.ask(ctx, req, true); err == nil {
		for _, t := range kresp.(*kmsg.MetadataResponse).Topics {
			if t.Topic != nil && kerr.ErrorForCode(t.ErrorCode) == nil {
				names[t.TopicID] = *t.Topic
			}
		}
	}
	each(func(t *kmsg.OffsetFetchResponseGroupTopic) {
		if t.Topic != "" || t.TopicID == [16]byte{} {
			return
		}
		if t.Topic = names[t.TopicID]; t.Topic == "" {
			for i := range t.Partitions {
				if t.Partitions[i].ErrorCode == 0 {
					t.Partitions[i].ErrorCode = kerr.UnknownTopicID.Code
				}
			}
		}
	})
}

// Newest is the largest timestamp of a partition and the position of its message: ListOffsets at -3
// (KIP-734). At is -1, as is Offset, for a partition without message. Neither a message nor a batch header
// leaves the broker.
//
// Denied is a partition that the broker answered with TOPIC_AUTHORIZATION_FAILED (29): At and Offset are then -1,
// and the answer says nothing of the cause. Any other failure leaves the partition absent.
type Newest struct {
	At, Offset int64
	Denied     bool
}

// newestVersionsFor is how long an answer of ApiVersions that all the brokers know ListOffsets v7 is kept.
const newestVersionsFor = time.Hour

// ErrNewestUnsupported says that a broker does not know ListOffsets v7, the first to answer -3.
var ErrNewestUnsupported = errors.New("the broker does not answer ListOffsets at the largest timestamp (version 7, Kafka 3.0)")

// NewestOf gives the largest timestamp of the partitions named, in one pass: one ListOffsets per leader, the
// partitions of a silent leader of the cycle left out (see Cycle), none asked a second time. The partitions that
// did not answer are absent. A cluster with a broker below ListOffsets v7 is not asked (ErrNewestUnsupported).
func (c *Client) NewestOf(ctx context.Context, parts map[string][]int32) (map[string]map[int32]Newest, []error, error) {
	// The versions are asked once an hour, not at each slice: only an answer that all the brokers know ListOffsets v7 is kept,
	// so that a broker too old is asked again at the next slice (the cluster may have been upgraded since).
	if now := time.Now().UnixNano(); now-c.newestOK.Load() > int64(newestVersionsFor) || c.newestOK.Load() == 0 {
		versions, err := c.adm.ApiVersions(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, v := range versions {
			if v.Err != nil {
				continue
			}
			for _, k := range v.Raw().ApiKeys {
				if k.ApiKey == int16(kmsg.ListOffsets) && k.MaxVersion < 7 {
					c.newestOK.Store(0)
					return nil, nil, ErrNewestUnsupported
				}
			}
		}
		c.newestOK.Store(now)
	}
	if muteOf(ctx) == nil {
		ctx = Cycle(ctx)
	}
	topics := slices.Sorted(maps.Keys(parts))
	only := make(map[string]map[int32]bool, len(parts))
	for topic, ps := range parts {
		only[topic] = map[int32]bool{}
		for _, p := range ps {
			only[topic][p] = true
		}
	}
	got := make(map[string]map[int32]Newest)
	keep := func(topic string, partition int32, offset, stamp int64) {
		if got[topic] == nil {
			got[topic] = map[int32]Newest{}
		}
		got[topic][partition] = Newest{At: stamp, Offset: offset}
	}
	denied := func(topic string, partition int32) {
		if got[topic] == nil {
			got[topic] = map[int32]Newest{}
		}
		got[topic][partition] = Newest{At: -1, Offset: -1, Denied: true}
	}
	r, err := c.leadersRound(ctx, topics, only, -3, 0, make(Offsets), keep, false)
	if err != nil {
		return nil, nil, err
	}
	if r.asked > 0 && r.failed == r.asked {
		return nil, nil, errors.Join(r.partial...)
	}
	for _, d := range r.denied {
		denied(d.topic, d.partition)
	}
	return got, r.partial, nil
}
