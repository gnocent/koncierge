package kafkaclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// probeTimeout is the delay that a broker is given to answer a probe, connection and
// handshake included: a broker that is running answers in milliseconds, and one that is not
// behind a proxy that takes the connection must not hold a cycle.
const probeTimeout = 3 * time.Second

// Reach joins the one broker that listens at addr ("host:port") and asks it ApiVersions. It
// says whether the broker answered. Only an answer proves that it is running: a connection that
// a proxy or a balancer accepts for a broker that does not listen proves nothing.
//
// The connection is a client of its own, opened with the options of the cluster (TLS and SASL
// included) and closed on return: the broker is no longer in the metadata, the connections of
// the main client do not lead to it. Nothing is written on the cluster.
//
// When ctx carries an identity (WithIdentity) the broker must also be the one that is looked for: its
// Metadata names the cluster the broker was part of and lists the broker itself (an isolated broker answers
// a stale view in which it still stands). Another cluster at that address, or another broker (an address
// taken again after a removal), is not reached.
func (c *Client) Reach(ctx context.Context, addr string) bool {
	return c.ReachCause(ctx, addr) == nil
}

// Kinds of the failure of a probe.
const (
	ReachTimeout     = "timeout"     // nothing answered in time
	ReachRefused     = "refused"     // the connection was refused
	ReachUnreachable = "unreachable" // the name is unknown, or no route leads to the machine
	ReachTLS         = "tls"         // the handshake or the certificate
	ReachSASL        = "sasl"        // the authentication
	ReachOther       = "other"       // anything else, another cluster or broker included
)

// ReachFailure says why a broker was not reached: Kind is one of the Reach constants, Detail the raw cause.
type ReachFailure struct {
	Kind   string
	Detail string
}

func (f *ReachFailure) Error() string { return f.Kind + ": " + f.Detail }

// ReachCause is Reach with the cause: nil when the broker answered (and is the one looked for).
func (c *Client) ReachCause(ctx context.Context, addr string) *ReachFailure {
	opts, err := options(c.cfg, heardTimeout)
	if err != nil {
		return reachFailure(err)
	}
	cl, err := kgo.NewClient(append(opts, kgo.SeedBrokers(addr))...)
	if err != nil {
		return reachFailure(err)
	}
	defer cl.Close()
	seeds := cl.SeedBrokers()
	if len(seeds) != 1 {
		return &ReachFailure{ReachOther, "the address does not name one broker"}
	}
	rctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req := kmsg.NewPtrApiVersionsRequest()
	req.ClientSoftwareName, req.ClientSoftwareVersion = "koncierge", "unknown"
	if _, err = seeds[0].Request(rctx, req); err != nil {
		return reachFailure(err)
	}
	want, ok := identityOf(ctx)
	if !ok {
		return nil
	}
	if !answersAs(rctx, seeds[0], addr, want) {
		return &ReachFailure{ReachOther, "the broker is not the one looked for"}
	}
	return nil
}

// reachFailure sorts an error of the connection: the handshake first (a plain server answered a TLS
// client, a certificate that is not trusted), then the authentication, the refusal, the delay.
func reachFailure(err error) *ReachFailure {
	var rec tls.RecordHeaderError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verify *tls.CertificateVerificationError
	low := strings.ToLower(err.Error())
	kind := ReachOther
	switch {
	case errors.As(err, &rec) || errors.As(err, &unknown) || errors.As(err, &host) || errors.As(err, &invalid) || errors.As(err, &verify) ||
		strings.Contains(low, "tls:") || strings.Contains(low, "x509:"):
		kind = ReachTLS
	case errors.Is(err, kerr.SaslAuthenticationFailed) || errors.Is(err, kerr.UnsupportedSaslMechanism) || strings.Contains(low, "sasl"):
		kind = ReachSASL
	case errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(low, "connection refused"):
		kind = ReachRefused
	case isUnreachable(err, low):
		kind = ReachUnreachable
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) || isTimeout(err):
		kind = ReachTimeout
	}
	return &ReachFailure{kind, err.Error()}
}

// isUnreachable tells a name that no server knows, or a route that does not exist, from a port that refuses.
func isUnreachable(err error, low string) bool {
	var dns *net.DNSError
	if errors.As(err, &dns) && !dns.IsTimeout {
		return true
	}
	return errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH) ||
		strings.Contains(low, "no such host") || strings.Contains(low, "no route to host") || strings.Contains(low, "network is unreachable")
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// Identity is who a probe expects to find at an address.
type Identity struct {
	// ClusterID is the cluster of the broker; empty when it is not known (the cluster is then not checked).
	ClusterID string
	// BrokerID is the broker.
	BrokerID int32
}

type identityKey struct{}

// WithIdentity says what Reach must find at the address it joins.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

func identityOf(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// answersAs asks the broker b, which listens at addr, its metadata, without a topic, and says whether it is of
// the cluster and of the broker that want names. It is not when its cluster is another, or when it lists, at addr,
// a broker other than the one looked for (an address taken again by another broker). A broker that lists itself
// is the one; one that lists no broker at addr and not the one looked for is taken for it, as a broker that
// comes back says nothing of itself until the controller has unfenced it: the cluster is what proves it then.
func answersAs(ctx context.Context, b *kgo.Broker, addr string, want Identity) bool {
	req := kmsg.NewPtrMetadataRequest()
	req.Topics = []kmsg.MetadataRequestTopic{} // none: not null, which asks for all of them
	resp, err := b.Request(ctx, req)
	if err != nil {
		return false
	}
	md := resp.(*kmsg.MetadataResponse)
	if want.ClusterID != "" && (md.ClusterID == nil || *md.ClusterID != want.ClusterID) {
		return false
	}
	other := false
	for _, nb := range md.Brokers {
		if nb.NodeID == want.BrokerID {
			return true
		}
		if net.JoinHostPort(nb.Host, strconv.Itoa(int(nb.Port))) == addr {
			other = true
		}
	}
	return !other
}

// Registry is the brokers that a broker of the cluster lists in DescribeCluster.
type Registry struct {
	// Listed is the brokers of the answer. In version 2 (Kafka 4.x, with the fenced brokers asked) they are the
	// brokers that are registered, the fenced ones included; in version 1 only those that are in the metadata:
	// a broker out of the list is then no proof of anything.
	Listed []int32
	// Fenced is the brokers of the answer that it marks fenced (version 2 only).
	Fenced []int32
	// Known says that the answer is in version 2 or later: it lists the registered brokers, fenced or not,
	// so that a broker that it does not list is not registered.
	Known bool
}

// Alive says whether the answer counts broker id as registered and not fenced.
func (r Registry) Alive(id int32) bool {
	return slices.Contains(r.Listed, id) && !slices.Contains(r.Fenced, id)
}

// Registry asks DescribeCluster with the fenced brokers (KIP-1073) to a broker of the cluster. It is asked of a
// broker of the cluster, not of the one in doubt: a fenced broker, asked itself, answers from a view that is
// no longer fresh and says it is not (MetadataChecked asks it of a broker other than the one that served the
// metadata).
//
// A broker older than 4.0 answers in version 1, without the field (franz-go lowers the version of the
// request without a word): Known is false, and the brokers are those of the metadata. A broker that is
// marked fenced is not proved isolated by it: a broker that was stopped is marked the same.
func (c *Client) Registry(ctx context.Context) (Registry, error) { return c.registry(ctx, noBroker) }

// registry is Registry asked of a broker other than except.
func (c *Client) registry(ctx context.Context, except int32) (Registry, error) {
	req := kmsg.NewPtrDescribeClusterRequest()
	req.IncludeFencedBrokers = true
	resp, _, err := c.askFrom(ctx, req, true, except)
	if err != nil {
		return Registry{}, fmt.Errorf("describe cluster: %w", err)
	}
	dc := resp.(*kmsg.DescribeClusterResponse)
	if err := kerr.ErrorForCode(dc.ErrorCode); err != nil {
		return Registry{}, fmt.Errorf("describe cluster: %w", err)
	}
	r := Registry{Known: dc.Version >= 2}
	for _, b := range dc.Brokers {
		r.Listed = append(r.Listed, b.NodeID)
		if r.Known && b.IsFenced {
			r.Fenced = append(r.Fenced, b.NodeID)
		}
	}
	return r, nil
}

// FencedBrokers gives the ids that DescribeCluster marks fenced (see Registry); known is false when the
// answer cannot say (version 1).
func (c *Client) FencedBrokers(ctx context.Context) (ids []int32, known bool, err error) {
	r, err := c.Registry(ctx)
	if err != nil || !r.Known {
		return nil, false, err
	}
	return r.Fenced, true, nil
}
