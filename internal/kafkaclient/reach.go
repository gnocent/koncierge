package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// apiFetch is the key of the request that fetches records.
const apiFetch int16 = 1

// reach watches the connections of a client that a read opens for itself. franz-go tries again
// by itself when a connection is refused, in the dial or in its handshake, and never says so to a
// poll: the poll is silent, and a silence is also what a partition up to date gives. What the hooks
// see is what tells them apart, broker by broker: a broker that failed stays failed until a fetch
// it answers (or, for a seed, a request that it answers).
//
// A read is cut off only when the brokers it needs cannot be reached (see failure): one broker
// down among several that serve is no reason to stop a tail or a scan.
type reach struct {
	mu    sync.Mutex
	seeds int                 // the number of seed addresses of the client
	nodes map[int32]*nodeLink // by node id; the seeds have a negative one
}

// nodeLink is what the hooks last saw of the connection to a broker.
type nodeLink struct {
	err  error // the last failure, until the broker answers
	good bool  // a fetch was answered and nothing failed since
	up   bool  // a connection was made (the dial ended well)
}

var (
	_ kgo.HookBrokerConnect = (*reach)(nil)
	_ kgo.HookBrokerWrite   = (*reach)(nil)
	_ kgo.HookBrokerRead    = (*reach)(nil)
)

func (r *reach) link(id int32) *nodeLink {
	if r.nodes == nil {
		r.nodes = map[int32]*nodeLink{}
	}
	l := r.nodes[id]
	if l == nil {
		l = &nodeLink{}
		r.nodes[id] = l
	}
	return l
}

func (r *reach) fail(id int32, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	r.mu.Lock()
	l := r.link(id)
	l.err, l.good = err, false
	r.mu.Unlock()
}

// OnBrokerConnect implements kgo.HookBrokerConnect: the dial, with the TLS handshake of the dialer.
func (r *reach) OnBrokerConnect(b kgo.BrokerMetadata, _ time.Duration, _ net.Conn, err error) {
	if err == nil {
		r.mu.Lock()
		r.link(b.NodeID).up = true
		r.mu.Unlock()
		return
	}
	r.fail(b.NodeID, err)
}

// OnBrokerWrite implements kgo.HookBrokerWrite.
func (r *reach) OnBrokerWrite(b kgo.BrokerMetadata, _ int16, _ int, _, _ time.Duration, err error) {
	r.fail(b.NodeID, err)
}

// OnBrokerRead implements kgo.HookBrokerRead: a read that fails is what a TLS 1.3 server that
// refuses the certificate of the client says after the handshake, or a broker that closes on a
// SASL that fails. Only a fetch that is answered says that the way to the records is open; a seed
// that answers a request of its own (the metadata) is open too.
func (r *reach) OnBrokerRead(b kgo.BrokerMetadata, key int16, _ int, _, _ time.Duration, err error) {
	if err != nil {
		r.fail(b.NodeID, err)
		return
	}
	switch {
	case key == apiFetch:
		r.mu.Lock()
		l := r.link(b.NodeID)
		l.err, l.good = nil, true
		r.mu.Unlock()
	case b.NodeID < 0 && key != apiVersions && key != apiSaslHandshake && key != apiSaslAuthenticate:
		r.mu.Lock()
		if l := r.nodes[b.NodeID]; l != nil {
			l.err = nil
		}
		r.mu.Unlock()
	}
}

// failure is ErrUnreachable with its cause when the read cannot reach the brokers it needs, nil
// otherwise. needed lists the leaders of the partitions that the read takes records from (nil when
// they cannot be listed); it is called only when a connection failed. The read is cut when
//   - none of the brokers it needs answers a fetch, and every one of them failed; or
//   - no broker answers a fetch, and every seed failed (the leaders are not even known).
//
// A broker that failed while another one that the read needs serves, or a seed that failed while
// the others work, is no reason.
func (r *reach) failure(needed func() []int32) error {
	r.mu.Lock()
	failed := false
	for _, l := range r.nodes {
		failed = failed || l.err != nil
	}
	if !failed {
		r.mu.Unlock()
		return nil
	}
	snap := make(map[int32]nodeLink, len(r.nodes))
	for id, l := range r.nodes {
		snap[id] = *l
	}
	seeds := r.seeds
	r.mu.Unlock()

	var ids []int32
	if needed != nil {
		ids = needed()
	}
	if len(ids) > 0 {
		var first error
		down := true
		for _, id := range ids {
			l := snap[id]
			if l.good {
				return nil
			}
			if l.err == nil {
				down = false
			} else if first == nil {
				first = l.err
			}
		}
		if down {
			return fmt.Errorf("%w: %w", ErrUnreachable, first)
		}
	}
	// No leader known, or none contacted yet: the cluster is out of reach when every seed failed.
	bad, n := 0, 0
	var first error
	for id, l := range snap {
		if l.good {
			return nil
		}
		if id < 0 {
			n++
			if l.err != nil {
				bad++
				first = l.err
			}
		}
	}
	if seeds > 0 && bad >= seeds && n == bad {
		return fmt.Errorf("%w: %w", ErrUnreachable, first)
	}
	return nil
}

// connecting is ErrConnecting for the first broker that the read needs and that has no connection
// yet, when none of them answered a fetch: the hooks tell of a dial only when it ends, so a dial
// that goes on (a firewall that drops the packets) leaves a needed broker with no link at all, or
// with none that is up. A refusal is no case of it (that is failure); nil when the brokers needed
// cannot be listed, since no broker could then be named.
func (r *reach) connecting(needed func() []int32) error {
	var ids []int32
	if needed != nil {
		ids = needed()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	first := int32(-1)
	for _, id := range ids {
		l := r.nodes[id]
		if l != nil && l.good {
			return nil
		}
		if first < 0 && (l == nil || (!l.up && l.err == nil)) {
			first = id
		}
	}
	if first < 0 {
		return nil
	}
	return NotConnected(first)
}

// leadersOf lists the leaders of one partition of a topic, or of all its partitions when partition
// is negative, for reach.failure. A listing that fails gives nil: the failure is then judged on the
// seeds alone.
func (c *Client) leadersOf(ctx context.Context, topic string, partition int32) func() []int32 {
	return func() []int32 {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		meta, err := c.adm.Metadata(ctx, topic)
		if err != nil {
			return nil
		}
		var out []int32
		for p, d := range meta.Topics[topic].Partitions {
			if (partition < 0 || p == partition) && d.Err == nil && d.Leader >= 0 {
				out = append(out, d.Leader)
			}
		}
		return out
	}
}
