package clusters

import (
	"fmt"
	"math"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// stairsPart is a partition written at 1,000 messages an hour whose start climbs by 8,000 every 8 hours, the last rise 7 h 50
// ago, and whose group stopped 7,000 messages after the start. burst is the rate of the last half hour, messages an hour.
func stairsPart(burst int64) *retentionPartition {
	p := &retentionPartition{Topic: "t", Partition: 0, Start: make([]int64, retentionBins), End: make([]int64, retentionBins), Commit: make([]int64, retentionBins)}
	last := retentionBins - 1 - 94 // the step of the last rise, 7 h 50 before the last step
	end := int64(100_000)
	for i := range p.Start {
		p.Start[i] = 8000 * int64(3+floorDiv(i-last, 96)) // 24,000 from the last rise, 16,000 before, 8,000 before that
		rate := int64(1000)
		if burst > 0 && i >= retentionBins-6 {
			rate = burst
		}
		end += rate * retentionStep / 3600
		p.End[i] = end
		p.Commit[i] = 24_000 + 7000
	}
	return p
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func TestTheStairsOfTheStartCountWhatIsOwedAndWaitForTheNextRise(t *testing.T) {
	basis := &retentionBasis{retention: 24 * 3600 * 1000, limitBytes: 1 << 30}
	calm := stairsPart(0)
	analyzeRetention(calm, 0, false, basis)
	in := func(p *retentionPartition) float64 { return float64(p.Eta/1000-int64(retentionSpan)) / 60 } // minutes after the last step
	if calm.NoProjection != "" || calm.Zone != "danger" || math.Abs(in(calm)-10) > 3 {
		t.Fatalf("calm: zone %q eta in %.1f min, no_projection %q", calm.Zone, in(calm), calm.NoProjection)
	}
	burst := stairsPart(5000)
	analyzeRetention(burst, 0, false, basis)
	if burst.Eta == 0 || burst.Eta >= calm.Eta || in(burst) < 4 {
		t.Errorf("a burst brings the deadline nearer: %.1f min against %.1f", in(burst), in(calm))
	}
	if !calm.bySize {
		t.Error("no size read: the limit counts as reached")
	}
	if sum := summarizeRetention([]retentionPartition{*calm}); sum.NextBySize == nil || !sum.NextBySize.BySize {
		t.Errorf("the deadline is by size: %+v", sum)
	}
}

// Under its limit a topic is purged by its age alone: no deadline by size, the method is the age; above it, by size.
func TestUnderItsLimitATopicIsProjectedOnItsAge(t *testing.T) {
	date := collector.Bracket{Since: 3_600_000, Until: 3_600_000}
	for name, size := range map[string]int64{"under": 1 << 20, "over": 2 << 30} {
		p := stairsPart(0)
		basis := &retentionBasis{retention: 24 * 3600 * 1000, limitBytes: 1 << 30, dates: map[int32]collector.Bracket{0: date},
			sizes: map[source.PartitionRef]int64{{Topic: "t", Partition: 0}: size}}
		analyzeRetention(p, 0, false, basis)
		sum := summarizeRetention([]retentionPartition{*p})
		switch name {
		case "under":
			if p.Method != methodAge || p.bySize || sum.NextBySize != nil {
				t.Errorf("under: method %q by size %v next by size %+v", p.Method, p.bySize, sum.NextBySize)
			}
		case "over":
			if p.Method != methodSteps || !p.bySize || sum.NextBySize == nil {
				t.Errorf("over: method %q by size %v next by size %+v", p.Method, p.bySize, sum.NextBySize)
			}
		}
	}
}

// A pair of known age keeps the deadline by size only; one of unknown age the nearest. The delay falls with the view.
func TestTheTimeLeftFallsWithTheViewAndAKnownAgeKeepsTheSizeOnly(t *testing.T) {
	by := &diag.Deadline{Topic: "t", At: 5_000_000, BySize: true}
	d := &retentionOutlookData{at: 1000, topics: map[string]topicOutlook{"t": {next: &diag.Deadline{Topic: "t", At: 4_000_000}, nextSize: by}}}
	known := diag.GroupLag{Topic: "t", Behind: &diag.Behind{}}
	markProjection(&known, d, 1_500_000)
	if known.Next != by || known.NextFrom != 1_500_000 {
		t.Errorf("known age: %+v", known)
	}
	unknown := diag.GroupLag{Topic: "t"}
	markProjection(&unknown, d, 1_800_000)
	if unknown.Next.At != 4_000_000 || unknown.NextFrom != 1_800_000 {
		t.Errorf("unknown age: %+v", unknown)
	}
}

// A page calculates five groups at most, a group that the purge does not reach comes last.
func TestAPageCalculatesFiveGroupsAndTheUnreachedComeLast(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	lags := []diag.GroupLag{sizeLag("rg", 1, 30)}
	for i := range 11 {
		name := fmt.Sprintf("extra-%02d", i)
		if err := r.sim.CreateGroup(sim.GroupSpec{Name: name, Topics: []string{"rt"}, Behaviour: sim.Stopped, Lag: 20}); err != nil {
			t.Fatal(err)
		}
		lags = append(lags, sizeLag(name, 1000+int64(i), 0))
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	r.c.projectRetentionOf(r.ctx, &view{Live: true, At: to * 1000, Topology: r.c.coll.Latest().Topology}, lags, func(*diag.GroupLag) bool { return true })
	r.c.retention.mu.Lock()
	n := len(r.c.retention.by)
	r.c.retention.mu.Unlock()
	if n != retentionOnPage {
		t.Errorf("%d groups calculated by a page, want %d", n, retentionOnPage)
	}
	// Past the bound of 50: a group that reads as fast as it is written (room +Inf), however behind, is not read.
	r2, to2 := retRig(t, 1, false)
	r2.seedRetention("rt", "rg", 0, to2-24*3600, to2, retDanger)
	all := []diag.GroupLag{sizeLag("rg", 1, 30), sizeLag("inf", 1_000_000, math.Inf(1))}
	if err := r2.sim.CreateGroup(sim.GroupSpec{Name: "inf", Topics: []string{"rt"}, Behaviour: sim.Stopped, Lag: 20}); err != nil {
		t.Fatal(err)
	}
	for i := range retentionProjected + 3 {
		name := fmt.Sprintf("extra-%03d", i)
		if err := r2.sim.CreateGroup(sim.GroupSpec{Name: name, Topics: []string{"rt"}, Behaviour: sim.Stopped, Lag: 20}); err != nil {
			t.Fatal(err)
		}
		all = append(all, sizeLag(name, 1000+int64(i), 0))
	}
	r2.c.coll.CollectTopology(r2.ctx)
	r2.c.coll.CollectOffsets(r2.ctx)
	r2.project(to2, all)
	r2.c.retention.mu.Lock()
	_, inf := r2.c.retention.by["inf"]
	r2.c.retention.mu.Unlock()
	if inf {
		t.Error("a group the purge does not reach is calculated before the unknown ones")
	}
}
