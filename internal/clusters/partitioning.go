package clusters

import (
	"math"
	"slices"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// partThresholds are the thresholds in force, cited by every verdict.
type partThresholds struct {
	UnderRate      float64 `json:"under_rate"`       // bytes/s of one partition
	UnderDiskShare float64 `json:"under_disk_share"` // percent of the disk of a broker
	OverRate       float64 `json:"over_rate"`        // bytes/s of the busiest partition
	OverFactor     float64 `json:"over_factor"`
	TargetRate     float64 `json:"target_rate"` // bytes/s that a proposal aims at for a partition
}

func thresholdsOf(c config.Partitioning) partThresholds {
	return partThresholds{UnderRate: c.Under(), UnderDiskShare: c.DiskShare(), OverRate: c.Over(), OverFactor: c.Factor(), TargetRate: c.Target()}
}

// partReason is one reason of a verdict, with the figure and the threshold it stands on.
type partReason struct {
	// Kind is "rate" (a partition at or over under_rate), "size" (a partition at or over the share of a disk),
	// "consumers" (a group with as many members as partitions and a lag that grows), "over" (many partitions, almost nothing in the busiest).
	Kind      string  `json:"kind"`
	Partition *int32  `json:"partition,omitempty"`
	Group     string  `json:"group,omitempty"`
	Value     float64 `json:"value"`
	Threshold float64 `json:"threshold"`
}

// partShares says what an over partitioned topic weighs on the brokers: its part of the replicas of the cluster against
// its part of the writes. Koncierge does not measure the cost of a replica, and says so.
type partShares struct {
	Replicas float64 `json:"replicas"`
	Writes   float64 `json:"writes"`
}

// partTerm is one of the figures a proposal takes the highest of.
type partTerm struct {
	Kind  string `json:"kind"` // "rate", "size", "group", "members"
	Value int    `json:"value"`
}

// partProposal is what Koncierge prepares: Kind is "add" (partitions added to the topic), "new_topic" or "copy" (a copy at
// Partitions partitions, then the switch over).
type partProposal struct {
	Kind          string     `json:"kind"`
	Partitions    int        `json:"partitions"`
	Terms         []partTerm `json:"terms"`
	Warnings      []string   `json:"warnings,omitempty"`
	Copartitioned []string   `json:"copartitioned,omitempty"`
}

// partitioning is the verdict on the number of partitions of a topic.
type partitioning struct {
	// Verdict is "under", "over", "fine" or "unknown"; Reason then says why: "not_user", "no_rate", "no_mean_size", "no_size".
	Verdict    string         `json:"verdict"`
	Reason     string         `json:"reason,omitempty"`
	Reasons    []partReason   `json:"reasons,omitempty"`
	Thresholds partThresholds `json:"thresholds"`
	Shares     *partShares    `json:"shares,omitempty"`
	Proposal   *partProposal  `json:"proposal,omitempty"`
	// NoProposal says why none is made: "group_not_reading", "enough" (the number needed does not exceed the current
	// one), "not_fewer" (an over partitioned topic would not get fewer).
	NoProposal string `json:"no_proposal,omitempty"`
	// LargestDiskShare is the percent of a disk that the heaviest partition takes; absent when no size or no disk is known.
	LargestDiskShare *float64 `json:"largest_disk_share,omitempty"`
	// Partitions and Brokers are the figures the proposal stands on.
	Partitions int `json:"partitions"`
	Brokers    int `json:"brokers"`
}

// partReader is a group that reads the topic.
type partReader struct {
	Name     string
	Type     string // "classic", "consumer"; a share group never gets here
	Protocol string
	Members  int     // members that have a partition of the topic
	Growing  bool    // its lag on the topic grows
	Read     float64 // messages read per second over the last two readings, all partitions
}

// partInput is what the calculation takes of a topic.
type partInput struct {
	Topic   *source.Topic
	Nature  string
	Brokers int
	// DiskOf is the total of the fullest directory of each broker; absent or <= 0 when unknown.
	DiskOf         map[int32]int64
	Loads          []diag.PartitionLoad
	Compacted      bool
	Readers        []partReader
	ProducedRecent float64 // messages written per second over the last two readings, all partitions; -1 unknown
	Copartitioned  []string
	// ClusterReplicas and ClusterWrites (messages/s) are the denominators of the shares of an over partitioned topic.
	ClusterReplicas int
	ClusterWrites   float64
	MaxPartitions   int
	Cfg             config.Partitioning
}

// roundUpTo gives the smallest multiple of unit that is at least n, at least unit.
func roundUpTo(n, unit int) int {
	if unit < 1 {
		unit = 1
	}
	return max((n+unit-1)/unit, 1) * unit
}

// partitioningOf is the pure calculation of the verdict of a topic.
func partitioningOf(in partInput) *partitioning {
	th := thresholdsOf(in.Cfg)
	out := &partitioning{Verdict: "fine", Thresholds: th, Partitions: len(in.Topic.Partitions), Brokers: in.Brokers}
	if in.Nature != NatureUser {
		out.Verdict, out.Reason = "unknown", "not_user"
		return out
	}

	var topicBytes, topicSize, writes float64
	// rated: a rate of messages is known; weighed: it is also in bytes (the mean size of a message is known, which a
	// compacted topic never has: its offsets count messages that compaction removed).
	rated, weighed, sized := false, false, false
	maxRate, maxPart := 0.0, int32(-1)
	for _, l := range in.Loads {
		if l.MsgIn >= 0 {
			rated = true
		}
		if l.BytesIn >= 0 {
			weighed = true
			topicBytes += l.BytesIn
			if l.BytesIn >= maxRate {
				maxRate, maxPart = l.BytesIn, l.Partition
			}
		}
		if l.MsgIn >= 0 {
			writes += l.MsgIn
		}
		if l.Size >= 0 {
			sized = true
			topicSize += float64(l.Size)
		}
	}

	// Under partitioned: one reason is enough.
	if weighed && maxRate >= th.UnderRate {
		p := maxPart
		out.Reasons = append(out.Reasons, partReason{Kind: "rate", Partition: &p, Value: maxRate, Threshold: th.UnderRate})
	}
	sizeSaid := false
	for _, l := range in.Loads {
		if l.Size < 0 {
			continue
		}
		share := 0.0
		for _, id := range l.Replicas {
			if d := in.DiskOf[id]; d > 0 {
				share = max(share, float64(l.Size)/float64(d)*100)
			}
		}
		onDisk := slices.ContainsFunc(l.Replicas, func(id int32) bool { return in.DiskOf[id] > 0 })
		if onDisk && (out.LargestDiskShare == nil || share > *out.LargestDiskShare) {
			v := share
			out.LargestDiskShare = &v
		}
		if share >= th.UnderDiskShare && !sizeSaid {
			sizeSaid = true
			p := l.Partition
			out.Reasons = append(out.Reasons, partReason{Kind: "size", Partition: &p, Value: share, Threshold: th.UnderDiskShare})
		}
	}
	var ceiling []partReader
	for _, g := range in.Readers {
		if g.Members >= len(in.Topic.Partitions) && g.Growing {
			ceiling = append(ceiling, g)
			out.Reasons = append(out.Reasons, partReason{Kind: "consumers", Group: g.Name, Value: float64(g.Members), Threshold: float64(len(in.Topic.Partitions))})
		}
	}
	biggest := 0
	for _, g := range in.Readers {
		biggest = max(biggest, g.Members)
	}
	if len(out.Reasons) > 0 {
		out.Verdict = "under"
	}

	// Over partitioned: both conditions.
	if out.Verdict == "fine" && weighed {
		wide := float64(len(in.Topic.Partitions)) >= th.OverFactor*float64(max(in.Brokers, biggest))
		if wide && maxRate < th.OverRate {
			out.Verdict = "over"
			out.Reasons = append(out.Reasons, partReason{Kind: "over", Value: float64(len(in.Topic.Partitions)), Threshold: th.OverFactor * float64(max(in.Brokers, biggest))})
			var replicas int
			for _, p := range in.Topic.Partitions {
				replicas += len(p.Replicas)
			}
			if in.ClusterReplicas > 0 && in.ClusterWrites > 0 {
				out.Shares = &partShares{Replicas: float64(replicas) / float64(in.ClusterReplicas), Writes: writes / in.ClusterWrites}
			}
		}
	}
	if out.Verdict == "fine" {
		switch {
		case !rated:
			out.Verdict, out.Reason = "unknown", "no_rate"
		case !weighed:
			out.Verdict, out.Reason = "unknown", "no_mean_size"
		case !sized:
			out.Verdict, out.Reason = "unknown", "no_size"
		}
	}
	if out.Verdict != "under" && out.Verdict != "over" {
		return out
	}

	// The proposal: the smallest multiple of the number of brokers that holds the highest of the terms.
	current := len(in.Topic.Partitions)
	var terms []partTerm
	if weighed && topicBytes > 0 {
		terms = append(terms, partTerm{"rate", int(math.Ceil(topicBytes / th.TargetRate))})
	}
	smallest := int64(0)
	for _, d := range in.DiskOf {
		if d > 0 && (smallest == 0 || d < smallest) {
			smallest = d
		}
	}
	if sized && smallest > 0 {
		terms = append(terms, partTerm{"size", int(math.Ceil(topicSize / (0.5 * th.UnderDiskShare / 100 * float64(smallest))))})
	}
	for _, g := range ceiling {
		if g.Read <= 0 || in.ProducedRecent < 0 {
			out.NoProposal = "group_not_reading"
			return out
		}
		terms = append(terms, partTerm{"group", int(math.Ceil(float64(current) * in.ProducedRecent / g.Read * 1.25))})
	}
	if biggest > 0 {
		terms = append(terms, partTerm{"members", biggest})
	}
	need := 0
	for _, t := range terms {
		need = max(need, t.Value)
	}
	n := roundUpTo(need, in.Brokers)
	if out.Verdict == "under" && n <= current {
		out.NoProposal = "enough"
		return out
	}
	if out.Verdict == "over" && n >= current {
		out.NoProposal = "not_fewer"
		return out
	}
	pr := &partProposal{Kind: "add", Partitions: n, Terms: terms}
	switch {
	case out.Verdict == "over":
		pr.Kind = "copy"
	default:
		if in.Compacted {
			pr.Kind, pr.Warnings = "new_topic", append(pr.Warnings, "compacted")
		}
		if len(in.Copartitioned) > 0 {
			pr.Warnings = append(pr.Warnings, "copartitioned")
			pr.Copartitioned = slices.Clone(in.Copartitioned)
		}
	}
	if in.MaxPartitions > 0 && n > in.MaxPartitions {
		pr.Warnings = append(pr.Warnings, "max_partitions")
	}
	out.Proposal = pr
	return out
}
