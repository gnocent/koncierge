package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The lag of a share group (KIP-932) is not end - committed: a share group has no committed
// offset, the broker keeps for each partition the start of the share (the share-partition start
// offset, which falls behind what was acknowledged) and the messages not yet acknowledged,
// counted by the broker. DescribeShareGroupOffsets v1 gives both. Asked with no topics it gives
// every topic the group has a state for, with members or without, which is the only place where
// the topics of a group without member can be read. A topic named without partitions, or a
// partition that does not exist, makes the broker answer an error or nothing at all: this
// request never names a topic.

var (
	// ErrShareUnsupported is the cause of a lag that cannot be read for want of the request: the
	// broker does not have it (Kafka before 4.0 ; 4.0 and 4.1 have share groups in early access).
	ErrShareUnsupported = errors.New("DescribeShareGroupOffsets is not supported by the broker")
	// ErrShareLagNotRead is the cause of a partition whose lag the broker did not say (-1: a
	// broker that knows the request only in v0, or a partition with no share state yet).
	ErrShareLagNotRead = errors.New("the broker gives no lag for the partition (-1)")
	// errShareNoAnswer: the answer of the coordinator leaves the group out.
	errShareNoAnswer = errors.New("the answer does not tell this group")
)

// SharePartition is where a share group stands on a partition.
type SharePartition struct {
	// Start is the start of the share: approximate, it falls behind what was acknowledged. -1
	// when the broker has none. Never a base for a lag.
	Start int64
	// Lag is the number of messages not acknowledged, as the broker counts them. It means nothing
	// when Err is set (it is then -1): an unreadable lag is not 0.
	Lag int64
	// Err is why the partition cannot be read, nil when it can.
	Err error
}

// ShareGroup is the reading of a share group.
type ShareGroup struct {
	// Err is why the group cannot be read at all (request not supported, no right on the group,
	// coordinator out of reach), nil when its answer was read; Topics is then empty. A group
	// that does not exist has no error and no topic.
	Err error
	// Topics: topic -> partition -> position, every topic the group has a state for.
	Topics map[string]map[int32]SharePartition
}

// ShareLags reads the lag of share groups: one request with no topics to the coordinator of each
// group (franz-go finds them), several groups to one coordinator in one request. Every group
// asked is in the answer, readable or with its cause. Without a group no request is sent. In a
// cycle, the coordinators are asked of a live broker like those of Commits: one that said nothing in
// an earlier step of the cycle is left out (it would cost the delay of a step each cycle), and its
// groups are said unreadable with that cause.
func (c *Client) ShareLags(ctx context.Context, groups []string) map[string]ShareGroup {
	out := make(map[string]ShareGroup, len(groups))
	if len(groups) == 0 {
		return out
	}
	done := false
	if muteOf(ctx) != nil {
		var shards []kgo.ResponseShard
		if shards, done = c.shareAtCoordinators(ctx, groups, out); done {
			readShareShards(shards, out)
		}
	}
	if !done {
		req := kmsg.NewPtrDescribeShareGroupOffsetsRequest()
		for _, g := range slices.Sorted(slices.Values(groups)) {
			req.Groups = append(req.Groups, shareRequestGroup(g))
		}
		sctx, cancel := withStep(ctx)
		defer cancel()
		readShareShards(c.cl.RequestSharded(sctx, req), out)
	}
	for _, g := range groups {
		if _, ok := out[g]; !ok {
			out[g] = ShareGroup{Err: errShareNoAnswer}
		}
	}
	return out
}

// shareRequestGroup is a group of the request: no Topics (nil), every topic of the group.
func shareRequestGroup(g string) kmsg.DescribeShareGroupOffsetsRequestGroup {
	rg := kmsg.NewDescribeShareGroupOffsetsRequestGroup()
	rg.GroupID = g
	return rg
}

// readShareShards reads the answers of the coordinators into out.
func readShareShards(shards []kgo.ResponseShard, out map[string]ShareGroup) {
	for _, sh := range shards {
		if sh.Err != nil {
			cause := sh.Err
			if tooOld(sh.Err) || errors.Is(sh.Err, kerr.UnsupportedVersion) {
				cause = ErrShareUnsupported
			}
			if sent, ok := sh.Req.(*kmsg.DescribeShareGroupOffsetsRequest); ok {
				for _, g := range sent.Groups {
					out[g.GroupID] = ShareGroup{Err: cause}
				}
			}
			continue
		}
		resp, ok := sh.Resp.(*kmsg.DescribeShareGroupOffsetsResponse)
		if !ok {
			continue
		}
		for _, g := range resp.Groups {
			out[g.GroupID] = shareGroupOf(g)
		}
	}
}

// shareAtCoordinators asks the coordinator of each group in a cycle, as offsetFetchAtCoordinators
// does: the search goes to a live broker, a coordinator that is set aside is not asked and its groups
// say so in out, one that says nothing is set aside for the steps that follow. A group whose
// coordinator is not available, is loading or has moved is searched once more after a short pause.
// ok is false when the cluster does not answer a search for several groups at once (before Kafka
// 3.0): the caller then goes the way it goes outside a cycle.
func (c *Client) shareAtCoordinators(ctx context.Context, groups []string, out map[string]ShareGroup) (shards []kgo.ResponseShard, ok bool) {
	retry := map[string]error{}
	shards, ok = c.shareRound(ctx, groups, out, retry)
	if !ok || len(retry) == 0 {
		return shards, ok
	}
	if pause(ctx) {
		again := map[string]error{}
		if more, ok := c.shareRound(ctx, slices.Sorted(maps.Keys(retry)), out, again); ok {
			shards = append(shards, more...)
			retry = again
		}
	}
	for g, e := range retry {
		out[g] = ShareGroup{Err: e} // no other try: what the last one said
	}
	return shards, true
}

// shareRound looks for the coordinators of the groups and asks them. The groups in a retriable
// coordinator error are put in retry, with the error, and left out of the shards and of out.
func (c *Client) shareRound(ctx context.Context, groups []string, out map[string]ShareGroup, retry map[string]error) (shards []kgo.ResponseShard, ok bool) {
	freq := kmsg.NewPtrFindCoordinatorRequest()
	freq.CoordinatorType = 0 // group
	freq.CoordinatorKeys = groups
	kresp, err := c.ask(ctx, freq, true)
	if err != nil {
		for _, g := range groups {
			out[g] = ShareGroup{Err: fmt.Errorf("coordinators: %w", err)}
		}
		return nil, true
	}
	found := kresp.(*kmsg.FindCoordinatorResponse).Coordinators
	if len(found) == 0 {
		return nil, false
	}
	s := muteOf(ctx)
	byCoordinator := map[int32][]string{}
	seen := make(map[string]bool, len(found))
	for _, co := range found {
		seen[co.Key] = true
		switch ce := kerr.ErrorForCode(co.ErrorCode); {
		case ce != nil && retriableCoordinator(ce):
			retry[co.Key] = ce
		case ce != nil:
			out[co.Key] = ShareGroup{Err: ce}
		case s.muted(co.NodeID):
			out[co.Key] = ShareGroup{Err: fmt.Errorf("broker %d: %w", co.NodeID, ErrAside)}
		default:
			byCoordinator[co.NodeID] = append(byCoordinator[co.NodeID], co.Key)
		}
	}
	for _, g := range groups {
		if !seen[g] {
			out[g] = ShareGroup{Err: errors.New("no coordinator found")}
		}
	}
	shards = c.atBrokers(ctx, slices.Sorted(maps.Keys(byCoordinator)), func(id int32) kmsg.Request {
		req := kmsg.NewPtrDescribeShareGroupOffsetsRequest()
		for _, g := range slices.Sorted(slices.Values(byCoordinator[id])) {
			req.Groups = append(req.Groups, shareRequestGroup(g))
		}
		return req
	})
	kept := shards[:0]
	for _, sh := range shards {
		if resp, isResp := sh.Resp.(*kmsg.DescribeShareGroupOffsetsResponse); isResp && sh.Err == nil {
			left := resp.Groups[:0]
			for _, g := range resp.Groups {
				if retriableCoordinator(kerr.ErrorForCode(g.ErrorCode)) {
					retry[g.GroupID] = kerr.ErrorForCode(g.ErrorCode)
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
	return kept, true
}

func shareGroupOf(g kmsg.DescribeShareGroupOffsetsResponseGroup) ShareGroup {
	if err := kerr.ErrorForCode(g.ErrorCode); err != nil {
		switch {
		case errors.Is(err, kerr.GroupIDNotFound):
			return ShareGroup{} // no group, no topic: nothing is wrong
		case errors.Is(err, kerr.UnsupportedVersion):
			return ShareGroup{Err: ErrShareUnsupported}
		}
		return ShareGroup{Err: withMessage(err, g.ErrorMessage)}
	}
	out := ShareGroup{Topics: make(map[string]map[int32]SharePartition, len(g.Topics))}
	for _, t := range g.Topics {
		parts := make(map[int32]SharePartition, len(t.Partitions))
		for _, p := range t.Partitions {
			sp := SharePartition{Start: p.StartOffset, Lag: p.Lag}
			switch err := kerr.ErrorForCode(p.ErrorCode); {
			case err != nil:
				sp.Err = withMessage(err, p.ErrorMessage)
			case p.Lag < 0:
				sp.Err = ErrShareLagNotRead
			}
			if sp.Err != nil {
				sp.Lag = -1
			}
			parts[p.Partition] = sp
		}
		out.Topics[t.Topic] = parts
	}
	return out
}

// withMessage adds the text of the broker to an error, that errors.Is still finds.
func withMessage(err error, msg *string) error {
	if msg == nil || *msg == "" {
		return err
	}
	return fmt.Errorf("%w: %s", err, *msg)
}
