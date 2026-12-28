package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// MetadataVersionFeature is the feature that holds the version of the metadata of a KRaft
// cluster; the others are the finalized features of Kafka 4.x (eligible.leader.replicas.version,
// group.version, share.version, streams.version, transaction.version, kraft.version).
const MetadataVersionFeature = "metadata.version"

// MetadataVersion37 is the level of metadata.version of 3.7-IV0 (metadataVersions): a cluster that has it runs Kafka 3.7 or
// later, whose brokers bound the minimum in sync replicas of a partition to its copies.
const MetadataVersion37 int16 = 15

// MetadataVersion40 is the level of metadata.version of 4.0-IV0 (metadataVersions): a cluster that has it runs Kafka 4.0
// or later, which has no ZooKeeper mode, so it is KRaft.
const MetadataVersion40 int16 = 22

// Features are the finalized features of a cluster, as a broker lists them in ApiVersions
// (KIP-584). A feature that the list does not hold is at level 0: a broker leaves out the
// ones that are not finalized, and 3.9 lists metadata.version alone.
type Features struct {
	// At is when they were read (ms).
	At int64 `json:"at"`
	// Levels are the finalized levels by feature name; never nil once read.
	Levels map[string]int16 `json:"levels"`
	// MetadataVersion names the level of metadata.version ("4.4-IV2") when it is known,
	// "" for a level that the table does not hold: the level alone is then shown.
	MetadataVersion string `json:"metadata_version,omitempty"`
}

// Level gives the finalized level of a feature, 0 when it is not finalized or when the
// features were not read (nil).
func (f *Features) Level(name string) int16 {
	if f == nil {
		return 0
	}
	return f.Levels[name]
}

// AtLeast says whether a feature is finalized at a level of at least n. It is false when
// the features were not read (nil): what a feature brings is never assumed.
func (f *Features) AtLeast(name string, n int16) bool {
	return f != nil && f.Level(name) >= n
}

// Summary words the finalized features on one line, metadata.version first with the name of its
// level when it is known, then the others by name: "metadata.version 33 (4.4-IV2), share.version 2".
// A feature at level 0 is not finalized and is not listed.
func (f *Features) Summary() string {
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(f.Levels)) {
		if name == MetadataVersionFeature {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %d", name, f.Levels[name]))
	}
	if lvl := f.Levels[MetadataVersionFeature]; lvl > 0 {
		head := fmt.Sprintf("%s %d", MetadataVersionFeature, lvl)
		if f.MetadataVersion != "" {
			head += " (" + f.MetadataVersion + ")"
		}
		parts = slices.Insert(parts, 0, head)
	}
	return strings.Join(parts, ", ")
}

// Features reads the finalized features of the cluster with one ApiVersions request to
// one broker, within the delay of a step. The request is explicit and asks for version 4 or
// more: franz-go keeps nothing of the features of the ApiVersions it sends itself. A
// broker that does not answer or refuses is an error, and the caller keeps what it knew.
func (c *Client) Features(ctx context.Context) (*Features, error) {
	req := kmsg.NewPtrApiVersionsRequest()
	req.ClientSoftwareName, req.ClientSoftwareVersion = "koncierge", "unknown"
	resp, err := c.ask(ctx, req, true)
	if err != nil {
		return nil, fmt.Errorf("api versions: %w", err)
	}
	return featuresOf(resp.(*kmsg.ApiVersionsResponse))
}

// featuresOf reads the finalized features of an ApiVersions answer.
func featuresOf(av *kmsg.ApiVersionsResponse) (*Features, error) {
	if e := kerr.ErrorForCode(av.ErrorCode); e != nil {
		return nil, fmt.Errorf("api versions: %w", e)
	}
	if av.Version < 3 {
		// Older than 2.7: the answer cannot hold features, and the request asked for 4.
		return nil, errors.New("api versions: the broker answered in a version without features")
	}
	f := &Features{Levels: map[string]int16{}}
	for _, ff := range av.FinalizedFeatures {
		if ff.MaxVersionLevel > 0 {
			f.Levels[ff.Name] = ff.MaxVersionLevel
		}
	}
	if lvl := f.Levels[MetadataVersionFeature]; lvl > 0 {
		f.MetadataVersion = metadataVersionName(lvl)
	}
	return f, nil
}

// metadataVersions names the levels of metadata.version that Kafka gives to its
// releases, read from kafka-features version-mapping of Kafka 4.4.0 (3.7-IV0 to 4.4-IV2). A
// level that is not here has no name: it is shown by its number.
var metadataVersions = map[int16]string{
	15: "3.7-IV0", 16: "3.7-IV1", 17: "3.7-IV2", 18: "3.7-IV3", 19: "3.7-IV4",
	20: "3.8-IV0",
	21: "3.9-IV0",
	22: "4.0-IV0", 23: "4.0-IV1", 24: "4.0-IV2", 25: "4.0-IV3",
	26: "4.1-IV0", 27: "4.1-IV1",
	28: "4.2-IV0", 29: "4.2-IV1",
	30: "4.3-IV0",
	31: "4.4-IV0", 32: "4.4-IV1", 33: "4.4-IV2",
}

// metadataVersionName gives the name of a level of metadata.version, "" when it is not known.
func metadataVersionName(level int16) string { return metadataVersions[level] }
