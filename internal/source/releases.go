package source

import (
	"context"

	"koncierge/internal/kafkaclient"
)

// Release is the version of the software of one broker, as ApiVersions tells it (see kafkaclient.Release).
type Release = kafkaclient.Release

// ReleaseReader is implemented by a source that reads the release of its brokers: one request to each, none holding the
// others back. A source that cannot (the files of a recording) does not implement it, and the versions stay unknown.
type ReleaseReader interface {
	Releases(ctx context.Context, brokers []int32) []Release
}

// ReleasesOf is the ReleaseReader of a source that reads releases.
func ReleasesOf(src any) (ReleaseReader, bool) {
	r, ok := src.(ReleaseReader)
	return r, ok
}

// Releases reads the release of each of the brokers, in the order given; a broker that does not answer has its own error.
func (k *Kafka) Releases(ctx context.Context, brokers []int32) []Release {
	return k.cl.Releases(ctx, brokers)
}
