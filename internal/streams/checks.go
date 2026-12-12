package streams

import (
	"slices"
	"strings"
)

// The checks of the internal topics of an application that is certain.
const (
	CheckOneCopy      = "one_copy"      // a changelog with a single replica
	CheckNotCompacted = "not_compacted" // a changelog whose cleanup.policy has no compact
	CheckRepartStuck  = "repart_stuck"  // a repartition whose start is still for 24 h while its end moves by more than 1 GiB
)

const (
	// StuckAfterMs is how long the start of a repartition must stand still.
	StuckAfterMs = 24 * hourMs
	// StuckGrowth is how much its end must have moved, in bytes of the topic.
	StuckGrowth = int64(1) << 30
)

// TopicFacts is what is known of an internal topic for the checks.
type TopicFacts struct {
	Topic       string
	Repartition bool
	// Replicas is the replication factor (the smallest over the partitions), 0 when not known.
	Replicas int
	// Brokers are the brokers that hold the replicas of its partitions, sorted, once, set when the factor is 1 (who holds the only copy).
	Brokers []int32
	// CleanupPolicy is the topic's cleanup.policy, "" when it is not known: then nothing is said.
	CleanupPolicy string
	// StartStillMs is how long the start of every partition has not moved (0: not known); GrowthBytes how much the
	// topic grew over the same period.
	StartStillMs int64
	GrowthBytes  int64
}

// Finding is one thing the checks say of a topic.
type Finding struct {
	Check string
	Topic string
	// Gesture is true only for a replication factor (the geste "3 copies"); a policy is a link to the topic.
	Gesture bool
}

// ChecksOf runs the three checks on the topics of a certain application; an uncertain one is not checked.
// Abandoned topics are not given by the caller. Unknown facts keep silent.
func ChecksOf(certain bool, topics []TopicFacts) []Finding {
	if !certain {
		return nil
	}
	var out []Finding
	for _, t := range topics {
		if t.Repartition {
			if t.StartStillMs >= StuckAfterMs && t.GrowthBytes > StuckGrowth {
				out = append(out, Finding{Check: CheckRepartStuck, Topic: t.Topic})
			}
			continue
		}
		if t.Replicas == 1 {
			out = append(out, Finding{Check: CheckOneCopy, Topic: t.Topic, Gesture: true})
		}
		if t.CleanupPolicy != "" && !slices.Contains(strings.Split(strings.ReplaceAll(t.CleanupPolicy, " ", ""), ","), "compact") {
			out = append(out, Finding{Check: CheckNotCompacted, Topic: t.Topic})
		}
	}
	return out
}
