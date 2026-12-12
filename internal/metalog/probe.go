package metalog

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"
)

// Probed is what Probe found on the first controller that answered it.
type Probed struct {
	// Seed is the position, in the addresses given to the client, of the controller
	// that answered.
	Seed int
	// Version is the version of Kafka that franz-go guesses from the versions of
	// the requests the controller serves ("v4.4"), left empty when the guess is not
	// an exact one.
	Version string
	// FetchDenied and DescribeDenied: the controller refuses the Fetch, or the
	// DescribeQuorum, with CLUSTER_AUTHORIZATION_FAILED. Both false means the log
	// can be read.
	FetchDenied, DescribeDenied bool
}

// Probe tries what the reader does, once: ApiVersions, DescribeQuorum, then a Fetch
// at the high watermark that waits for nothing (so no record is taken). It tries
// the addresses of opts in turn, and answers for the first that serves the log:
// one that is mute, unreachable, not the leader or in error is passed over, and its
// error is returned if none serves it, except a failed authentication, which ends
// the tries (the account is the same for every address). Each request is given step. A refusal is
// not an error: it is told in the answer, for both requests, so that the right
// that is missing can be named.
func Probe(ctx context.Context, opts []kgo.Opt, step time.Duration) (Probed, error) {
	cl, err := kgo.NewClient(clientOpts(opts)...)
	if err != nil {
		return Probed{}, fmt.Errorf("controller client: %w", err)
	}
	defer cl.Close()
	var first error
	for i, b := range cl.SeedBrokers() {
		p, err := probeOne(ctx, b, step)
		if err == nil {
			p.Seed = i
			return p, nil
		}
		if first == nil {
			first = err
		}
		if ctx.Err() != nil || authFailure(err) {
			break // the same account is given to every address: they would refuse it all
		}
	}
	if first == nil {
		first = errors.New("controller client: no address")
	}
	return Probed{}, first
}

func probeOne(ctx context.Context, b *kgo.Broker, step time.Duration) (p Probed, err error) {
	rctx, cancel := context.WithTimeout(ctx, step)
	req := kmsg.NewPtrApiVersionsRequest()
	req.ClientSoftwareName, req.ClientSoftwareVersion = "koncierge", "unknown"
	resp, err := b.Request(rctx, req)
	cancel()
	if err != nil {
		return p, fmt.Errorf("api versions: %w", err)
	}
	av := resp.(*kmsg.ApiVersionsResponse)
	if e := kerr.ErrorForCode(av.ErrorCode); e != nil {
		return p, fmt.Errorf("api versions: %w", e)
	}
	p.Version = guessVersion(av)

	epoch, hw, err := describeQuorum(ctx, b, step)
	switch {
	case isDenied(err):
		p.DescribeDenied = true
		epoch, hw = 0, 0 // the log is asked at its start: only the answer of the authorizer matters
	case err != nil:
		return p, err
	case hw < 0:
		return p, errors.New("describe quorum: no high watermark yet")
	}
	leaderEpoch := epoch
	if p.DescribeDenied {
		leaderEpoch = -1
	}
	fr := fetchRequest(hw, leaderEpoch, epoch, 0, 1<<10)
	rctx, cancel = context.WithTimeout(ctx, step)
	defer cancel()
	fresp, err := b.Request(rctx, fr)
	if err != nil {
		return p, fmt.Errorf("fetch: %w", err)
	}
	f := fresp.(*kmsg.FetchResponse)
	if e := kerr.ErrorForCode(f.ErrorCode); e != nil {
		if errors.Is(e, kerr.ClusterAuthorizationFailed) {
			p.FetchDenied = true
			return p, nil
		}
		return p, fmt.Errorf("fetch: %w", e)
	}
	for _, t := range f.Topics {
		for _, pp := range t.Partitions {
			e := kerr.ErrorForCode(pp.ErrorCode)
			switch {
			case e == nil:
			case errors.Is(e, kerr.ClusterAuthorizationFailed):
				p.FetchDenied = true
			case !p.DescribeDenied:
				// at the high watermark of the leader the Fetch is answered; a follower
				// says so here, and the next address is tried
				return p, fmt.Errorf("fetch at offset %d: %w", hw, e)
			}
		}
	}
	return p, nil
}

func isDenied(err error) bool {
	return errors.Is(err, kerr.ClusterAuthorizationFailed)
}

var exactVersion = regexp.MustCompile(`^v\d+\.\d+$`)

// guessVersion is the version of Kafka that franz-go guesses from the ApiVersions of a
// controller, when it is an exact one: "at least", "between" and "unknown custom
// version" say that franz-go is not sure, and nothing is told then.
func guessVersion(r *kmsg.ApiVersionsResponse) string {
	if g := kversion.FromApiVersionsResponse(r).VersionGuess(); exactVersion.MatchString(g) {
		return g
	}
	return ""
}
