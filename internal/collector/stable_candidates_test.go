package collector

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// wideSource adds to proofSource a group "wide" that holds many partitions of a topic and reads none of them, and tells
// the last stable offset of the partitions of clickstream as the test sets it, noting every partition it was asked.
type wideSource struct {
	*proofSource
	parts  int32
	stable map[int32]int64 // of clickstream
	asked  map[string]map[int32]bool
}

func (s *wideSource) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.proofSource.Topology(ctx)
	if err != nil {
		return nil, err
	}
	assigned := make([]int32, s.parts)
	for p := range assigned {
		assigned[p] = int32(p)
	}
	topo.Groups = append(topo.Groups, source.Group{Name: "wide", State: "Stable", Type: "classic", ProtocolType: "consumer", Protocol: "range",
		Members: []source.Member{{ID: "w1", ClientID: "wide-1", ClientHost: "10.0.0.2", Assigned: map[string][]int32{"wide": assigned}}}})
	slices.SortFunc(topo.Groups, func(a, b source.Group) int { return strings.Compare(a.Name, b.Name) })
	return topo, nil
}

// Offsets: every partition of "wide" has 100 messages that nobody reads.
func (s *wideSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.proofSource.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	ends, commits := map[int32]int64{}, map[int32]int64{}
	for p := range s.parts {
		ends[p], commits[p] = 1100, 1000
	}
	o.End["wide"] = ends
	o.Commits["wide"] = map[string]map[int32]int64{"wide": commits}
	return o, nil
}

func (s *wideSource) StableOffsetsOf(_ context.Context, parts map[string][]int32) (map[string]map[int32]int64, error) {
	out := map[string]map[int32]int64{}
	for topic, ps := range parts {
		out[topic] = map[int32]int64{}
		if s.asked[topic] == nil {
			s.asked[topic] = map[int32]bool{}
		}
		for _, p := range ps {
			s.asked[topic][p] = true
			if v, ok := s.stable[p]; ok && topic == "clickstream" {
				out[topic][p] = v
			}
		}
	}
	return out, nil
}

// tell publishes to the stream the group "wide", which advances from time to time on none of its partitions known.
func (p *proofRig) tellWide(parts int32) {
	p.fs.mu.Lock()
	defer p.fs.mu.Unlock()
	p.fs.groups["wide"] = offsetstream.GroupInfo{Name: "wide", Partitions: int(parts), CommitsTotal: 100,
		LastAdvance: p.began.Add(15 * time.Second), PrevAdvance: p.began}
	p.fs.advances["wide"] = nil
}

// stuckAtTheStableOffset plays the five minutes and more of a group that stands at the last stable offset of its
// partition 0 (five messages wait behind a transaction left open) while the partitions 1 and 2 are read, and nothing
// is read of the many partitions of a second group; it returns the source, whose answers the test sets.
func stuckAtTheStableOffset(t *testing.T, parts int32, minutes int) (*proofRig, *wideSource) {
	t.Helper()
	p := newProofRig(t)
	src := &wideSource{proofSource: p.src, parts: parts, stable: map[int32]int64{0: 1495}, asked: map[string]map[int32]bool{}}
	p.coll.SetSource(src)
	p.coll.CollectTopology(p.ctx)
	p.src.ends[0], p.src.commits[0] = 1500, 1495
	p.advanced(0)
	for range 4 * minutes {
		for _, part := range []int32{1, 2} {
			p.src.ends[part] += 10
			p.src.commits[part] = p.src.ends[part]
			p.advanced(part)
		}
		p.coll.CollectOffsets(p.ctx)
		p.publish()
		p.tellWide(parts)
		p.coll.Live() // as the page does
		p.clk.Advance(15 * time.Second)
	}
	return p, src
}

// More than stableMax partitions wait: the one that stands at the last stable offset has a small lag, and is read all the
// same. The candidates are the partitions that the verdict "blocked" would keep, one each, and past the bound the
// smallest lags come first.
func TestThePartitionAtTheLastStableOffsetIsReadAmongMoreCandidatesThanTheBound(t *testing.T) {
	p, src := stuckAtTheStableOffset(t, stableMax+200, 8)
	if !src.asked["clickstream"][0] {
		t.Errorf("the last stable offset of the partition that stands at it was not asked: %v", src.asked["clickstream"])
	}
	var all int
	for _, ps := range src.asked {
		all += len(ps)
	}
	if all > stableMax {
		t.Errorf("%d partitions asked, the bound is %d", all, stableMax)
	}
	if left := p.coll.Health().StableLeftOut; left != 201 { // 2200 of the group "wide" and the partition 0 of clickstream
		t.Errorf("the health says %d partitions left out, want 201", left)
	}
}

// movingSource is wideSource whose address answers for another cluster once it has read the last stable offsets.
type movingSource struct {
	*wideSource
	moved bool
}

func (s *movingSource) StableOffsetsOf(ctx context.Context, parts map[string][]int32) (map[string]map[int32]int64, error) {
	got, err := s.wideSource.StableOffsetsOf(ctx, parts)
	if s.stable[0] == 1496 {
		s.moved = true // the cluster that answers now is not the one that is read
	}
	return got, err
}

func (s *movingSource) ClusterID(ctx context.Context) (string, error) {
	if s.moved {
		return "another", nil
	}
	return s.wideSource.ClusterID(ctx)
}

// The last stable offsets are kept once the id of the cluster, read after them, is the one the history keeps: those read
// from an address that answers for another cluster by then are not kept, and what the first cluster gave stays.
func TestTheLastStableOffsetsReadFromAnotherClusterAreNotKept(t *testing.T) {
	p, src := stuckAtTheStableOffset(t, 3, 8)
	moving := &movingSource{wideSource: src}
	p.coll.SetSource(moving)
	kept := func() int64 {
		p.coll.bufMu.RLock()
		defer p.coll.bufMu.RUnlock()
		return p.coll.stable["clickstream"][0]
	}
	if got := kept(); got != 1495 {
		t.Fatalf("the last stable offset kept before the change: %d, want 1495", got)
	}
	src.stable[0] = 1496 // what the other cluster answers
	p.coll.CollectOffsets(p.ctx)
	if p.coll.ClusterChange() == nil {
		t.Errorf("the state of the cluster change was not raised: %+v", p.coll.Health())
	}
	if got := kept(); got != 1495 {
		t.Errorf("the last stable offset of the other cluster was kept: %d, want 1495", got)
	}
}
