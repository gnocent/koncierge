package kafkaclient

import (
	"context"
	"regexp"
	"strings"

	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"
)

// The origins of a Release.
const (
	// ReleaseFeatures: the upper bound of the metadata.version that the broker supports (what ApiVersions says of the
	// feature): the version the broker's software was built for.
	ReleaseFeatures = "features"
	// ReleaseAPIVersions: the guess of kversion on the ranges of the requests the broker supports, when the answer has no
	// feature (before 3.3) or a level that is not named here.
	ReleaseAPIVersions = "api_versions"
)

// Release is the version of the software of one broker, as far as ApiVersions tells it: the line ("3.9", "4.0"), never the
// patch, which only an agent gives. A broker that did not answer has Err and nothing else.
type Release struct {
	Broker          int32
	Line            string // "3.9", "" when the answer does not say
	MetadataVersion string // the name of the upper bound of metadata.version ("3.9-IV0"), "" when it has none
	Source          string // ReleaseFeatures or ReleaseAPIVersions, "" when Line is empty
	Err             error  // the broker did not answer, or refused
}

// Releases asks each of the brokers, all at once and within one step, for its ApiVersions and reads its release from the
// answer. A broker that says nothing has its own Err and does not hold the others back; the result is in the order of ids.
func (c *Client) Releases(ctx context.Context, ids []int32) []Release {
	shards := c.atBrokers(ctx, ids, func(int32) kmsg.Request {
		req := kmsg.NewPtrApiVersionsRequest()
		req.ClientSoftwareName, req.ClientSoftwareVersion = "koncierge", "unknown"
		return req
	})
	out := make([]Release, len(shards))
	for i, s := range shards {
		out[i] = Release{Broker: ids[i], Err: s.Err}
		if s.Err != nil {
			continue
		}
		r, err := releaseOf(ids[i], s.Resp.(*kmsg.ApiVersionsResponse))
		if err != nil {
			r = Release{Broker: ids[i], Err: err}
		}
		out[i] = r
	}
	return out
}

var guessLine = regexp.MustCompile(`^v?(\d+\.\d+)$`)

// releaseOf reads the release of an ApiVersions answer: the upper bound of the metadata.version that it supports; else the
// guess on the requests, kept only when it is one line.
func releaseOf(id int32, av *kmsg.ApiVersionsResponse) (Release, error) {
	if _, err := featuresOf(av); err != nil {
		return Release{}, err
	}
	r := Release{Broker: id}
	for _, f := range av.SupportedFeatures {
		if f.Name == MetadataVersionFeature {
			r.MetadataVersion = metadataVersionName(f.MaxVersion)
		}
	}
	if line, _, ok := strings.Cut(r.MetadataVersion, "-"); ok {
		r.Line, r.Source = line, ReleaseFeatures
		return r, nil
	}
	r.MetadataVersion = ""
	if m := guessLine.FindStringSubmatch(kversion.FromApiVersionsResponse(av).VersionGuess()); m != nil {
		r.Line, r.Source = m[1], ReleaseAPIVersions
	}
	return r, nil
}
