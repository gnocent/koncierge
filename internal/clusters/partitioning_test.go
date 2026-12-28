package clusters

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

const mib = 1 << 20

// partTopic builds a topic of n partitions of three replicas on 12 brokers, and the loads of its partitions.
func partTopic(name string, n int, bytesIn func(i int) float64, size int64) (*source.Topic, []diag.PartitionLoad) {
	tp := &source.Topic{Name: name}
	var loads []diag.PartitionLoad
	for i := 0; i < n; i++ {
		reps := []int32{int32(i%12) + 1, int32((i+4)%12) + 1, int32((i+8)%12) + 1}
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(i), Leader: reps[0], Replicas: reps})
		b := bytesIn(i)
		loads = append(loads, diag.PartitionLoad{Topic: name, Partition: int32(i), Leader: reps[0], Replicas: reps, Size: size, MsgIn: b / 100, BytesIn: b, MsgOut: -1, Lag: -1})
	}
	return tp, loads
}

func partDisks() map[int32]int64 {
	d := map[int32]int64{}
	for i := int32(1); i <= 12; i++ {
		d[i] = 4 << 40
	}
	return d
}

func partBase(tp *source.Topic, loads []diag.PartitionLoad) partInput {
	return partInput{Topic: tp, Nature: NatureUser, Brokers: 12, DiskOf: partDisks(), Loads: loads, ProducedRecent: 100, ClusterReplicas: 41280, ClusterWrites: 5000, MaxPartitions: 1000}
}

func termOf(p *partProposal, kind string) int {
	for _, t := range p.Terms {
		if t.Kind == kind {
			return t.Value
		}
	}
	return -1
}

// clics.web: 6 partitions, one at 8 MiB/s over 40 MiB/s in all, a group with 6 members whose lag grows: under
// partitioned, and the proposal takes the highest of three terms, 16, 3 and 15, up to 24 (a multiple of 12 brokers).
func TestPartitioningUnderTakesTheHighestOfThreeTerms(t *testing.T) {
	tp, loads := partTopic("clics.web", 6, func(i int) float64 {
		if i == 0 {
			return 8 * mib
		}
		return 6.4 * mib
	}, 100*gib)
	in := partBase(tp, loads)
	in.Readers = []partReader{{Name: "web-agg", Type: "classic", Members: 6, Growing: true, Read: 50}}
	got := partitioningOf(in)
	if got.Verdict != "under" || len(got.Reasons) < 2 {
		t.Fatalf("verdict: %+v", got)
	}
	if got.Reasons[0].Kind != "rate" || got.Reasons[0].Threshold != 5*mib {
		t.Errorf("the reason cites the threshold in force: %+v", got.Reasons[0])
	}
	p := got.Proposal
	if p == nil || p.Kind != "add" || p.Partitions != 24 || termOf(p, "rate") != 16 || termOf(p, "size") != 3 || termOf(p, "group") != 15 {
		t.Errorf("proposal: %+v", p)
	}
}

// audit.connexions: 240 partitions for 12 brokers, the busiest at a few bytes a second: over partitioned, and the proposal
// is a copy at 12; the shares say what it weighs.
func TestPartitioningOverProposesACopyAndNamesTheShares(t *testing.T) {
	tp, loads := partTopic("audit.connexions", 240, func(int) float64 { return 20 }, 5<<20)
	in := partBase(tp, loads)
	in.Readers = []partReader{{Name: "audit", Type: "consumer", Members: 4, Read: 10}}
	got := partitioningOf(in)
	if got.Verdict != "over" || got.Shares == nil || got.Shares.Replicas <= got.Shares.Writes {
		t.Fatalf("verdict: %+v", got)
	}
	if got.Proposal == nil || got.Proposal.Kind != "copy" || got.Proposal.Partitions != 12 {
		t.Errorf("proposal: %+v", got.Proposal)
	}
}

func TestPartitioningCompactedAndCopartitionedAreSaid(t *testing.T) {
	tp, loads := partTopic("t", 6, func(int) float64 { return 9 * mib }, gib)
	in := partBase(tp, loads)
	in.Compacted = true
	if p := partitioningOf(in).Proposal; p == nil || p.Kind != "new_topic" || len(p.Warnings) == 0 || p.Warnings[0] != "compacted" {
		t.Errorf("compacted: %+v", p)
	}
	in.Compacted = false
	in.Copartitioned = []string{"u", "v"}
	if p := partitioningOf(in).Proposal; p == nil || p.Kind != "add" || p.Warnings[0] != "copartitioned" || len(p.Copartitioned) != 2 {
		t.Errorf("copartitioned: %+v", p)
	}
}

// A group at the ceiling that no longer reads: no proposal, and the division is not made.
func TestPartitioningWithAGroupThatReadsNothingMakesNoProposal(t *testing.T) {
	tp, loads := partTopic("t", 6, func(int) float64 { return 9 * mib }, gib)
	in := partBase(tp, loads)
	in.Readers = []partReader{{Name: "g", Type: "classic", Members: 6, Growing: true, Read: 0}}
	got := partitioningOf(in)
	if got.Verdict != "under" || got.Proposal != nil || got.NoProposal != "group_not_reading" {
		t.Errorf("%+v", got)
	}
}

// Under partitioned for its rate, but the number that it needs does not exceed the number it has: no proposal.
func TestPartitioningNoProposalWhenTheNumberIsNotAbove(t *testing.T) {
	tp, loads := partTopic("t", 24, func(i int) float64 {
		if i == 0 {
			return 6 * mib
		}
		return 0.5 * mib
	}, gib)
	got := partitioningOf(partBase(tp, loads))
	if got.Verdict != "under" || got.Proposal != nil || got.NoProposal != "enough" {
		t.Errorf("%+v", got)
	}
}

func TestPartitioningNotJudgedAndUnknown(t *testing.T) {
	tp, loads := partTopic("t", 6, func(int) float64 { return mib }, gib)
	in := partBase(tp, loads)
	in.Nature = NatureStreams
	if got := partitioningOf(in); got.Verdict != "unknown" || got.Reason != "not_user" {
		t.Errorf("streams: %+v", got)
	}
	in = partBase(tp, loads)
	for i := range in.Loads {
		in.Loads[i].BytesIn, in.Loads[i].MsgIn = -1, -1
	}
	if got := partitioningOf(in); got.Verdict != "unknown" || got.Reason != "no_rate" {
		t.Errorf("no rate: %+v", got)
	}
	tp, loads = partTopic("t", 6, func(int) float64 { return mib }, -1)
	if got := partitioningOf(partBase(tp, loads)); got.Verdict != "unknown" || got.Reason != "no_size" {
		t.Errorf("no size: %+v", got)
	}
	tp, loads = partTopic("t", 6, func(int) float64 { return mib }, gib)
	if got := partitioningOf(partBase(tp, loads)); got.Verdict != "fine" {
		t.Errorf("fine: %+v", got)
	}
}

// A threshold changed in the settings changes the verdict, the reason citing the new one.
func TestPartitioningFollowsTheThresholdsInForce(t *testing.T) {
	tp, loads := partTopic("t", 6, func(int) float64 { return 2 * mib }, gib)
	in := partBase(tp, loads)
	if got := partitioningOf(in); got.Verdict != "fine" {
		t.Fatalf("before: %+v", got)
	}
	low := float64(mib)
	in.Cfg = config.Partitioning{UnderRate: &low}
	got := partitioningOf(in)
	if got.Verdict != "under" || got.Reasons[0].Threshold != low || got.Thresholds.UnderRate != low {
		t.Errorf("after: %+v", got)
	}
}

func partConfig(underRate float64) config.Partitioning {
	return config.Partitioning{UnderRate: &underRate}
}

// The share of a disk of the heaviest partition is said even under the threshold, and left out when no disk is known.
func TestPartitioningSaysTheShareOfADisk(t *testing.T) {
	tp, loads := partTopic("a.b", 4, func(int) float64 { return 100 }, 5<<20)
	in := partBase(tp, loads)
	if got := partitioningOf(in); got.LargestDiskShare == nil || *got.LargestDiskShare <= 0 {
		t.Errorf("share: %+v", got.LargestDiskShare)
	}
	in.DiskOf = nil
	if got := partitioningOf(in); got.LargestDiskShare != nil {
		t.Errorf("no disk known: %v", *got.LargestDiskShare)
	}
}
