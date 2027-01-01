package collector

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// lsoSource is the source of proofRig that also tells the last stable offset of the partitions of clickstream, as the
// test sets it (what a transaction left open holds back), and notes which partitions it was asked.
type lsoSource struct {
	*proofSource
	stable map[int32]int64
	err    error
	asked  map[int32]bool
}

func (s *lsoSource) StableOffsetsOf(_ context.Context, parts map[string][]int32) (map[string]map[int32]int64, error) {
	if s.err != nil {
		return nil, s.err
	}
	out := map[string]map[int32]int64{}
	for topic, ps := range parts {
		out[topic] = map[int32]int64{}
		for _, p := range ps {
			s.asked[p] = true
			if v, ok := s.stable[p]; ok {
				out[topic][p] = v
			}
		}
	}
	return out, nil
}

// stuckBehind plays what TestAPartitionThatHoldsAnOldMessageIsStalledAfterTheWindow plays, five messages that wait on
// the partition 0 while the others are read, with the source of the last stable offset set by set; it returns the
// partitions told stalled at the end of the seven minutes, and those that the source was asked.
func stuckBehind(t *testing.T, set func(s *lsoSource)) (stalled []int32, asked []int32) {
	t.Helper()
	_, stalled, asked = stuckWith(t, func(s *lsoSource) source.Source { set(s); return s }, nil)
	return stalled, asked
}

// stuckWith is stuckBehind with the source that wraps the one of the last stable offset given by build, and a hook
// called before each of the 28 cycles (its number, and the rig).
func stuckWith(t *testing.T, build func(s *lsoSource) source.Source, hook func(i int, p *proofRig)) (p *proofRig, stalled []int32, asked []int32) {
	t.Helper()
	p = newProofRig(t)
	src := &lsoSource{proofSource: p.src, stable: map[int32]int64{}, asked: map[int32]bool{}}
	p.coll.SetSource(build(src))
	p.coll.CollectTopology(p.ctx)
	p.src.ends[0], p.src.commits[0] = 1500, 1495
	p.advanced(0)
	for i := range 4 * 7 {
		for _, part := range []int32{1, 2} {
			p.src.ends[part] += 10
			p.src.commits[part] = p.src.ends[part]
			p.advanced(part)
		}
		if hook != nil {
			hook(i, p)
		}
		stalled = stalledParts(p.tick())
	}
	for part := range src.asked {
		asked = append(asked, part)
	}
	slices.Sort(asked)
	return p, stalled, asked
}

// A group that stands at the last stable offset of a partition has read all it can: the messages that wait beyond it
// are held by a transaction left open (a producer of Flink that has not committed), which no consumer of the group
// can read. It is not stalled, however long it waits; only the partition that stands still is asked.
func TestAGroupAtTheLastStableOffsetBehindAnOpenTransactionIsNotStalled(t *testing.T) {
	stalled, asked := stuckBehind(t, func(s *lsoSource) { s.stable[0] = 1495 })
	if len(stalled) != 0 {
		t.Errorf("stalled %v behind an open transaction", stalled)
	}
	if !slices.Equal(asked, []int32{0}) {
		t.Errorf("the last stable offset was asked of %v, of the partition that stands still alone", asked)
	}
}

// A group whose position is below the last stable offset has messages it could read and does not: it is stalled, as
// before; so is one whose last stable offset could not be read.
func TestAGroupBelowTheLastStableOffsetIsStalledAsBefore(t *testing.T) {
	stalled, _ := stuckBehind(t, func(s *lsoSource) { s.stable[0] = 1500 })
	if !slices.Equal(stalled, []int32{0}) {
		t.Errorf("stalled %v below the last stable offset, want [0]", stalled)
	}
	stalled, _ = stuckBehind(t, func(s *lsoSource) { s.err = errors.New("broker 2: request timed out") })
	if !slices.Equal(stalled, []int32{0}) {
		t.Errorf("stalled %v when the offset is not read, want [0]", stalled)
	}
}

// A client that commits the offset after the last message it read (franz-go, librdkafka) stops before the marker that
// closes the last transaction, one offset below the last stable offset that a transaction left open after it holds
// back: it has read all it can, as the lag of one message of the end is not a proof either (laggingOf). Two offsets
// below it, there is a message that it could read.
func TestAGroupOneOffsetBelowTheLastStableOffsetHasReadAllItCan(t *testing.T) {
	stalled, _ := stuckBehind(t, func(s *lsoSource) { s.stable[0] = 1496 })
	if len(stalled) != 0 {
		t.Errorf("stalled %v one offset below the last stable offset (the marker of a transaction)", stalled)
	}
	stalled, _ = stuckBehind(t, func(s *lsoSource) { s.stable[0] = 1497 })
	if !slices.Equal(stalled, []int32{0}) {
		t.Errorf("stalled %v two offsets below the last stable offset, want [0]", stalled)
	}
}

// leftSource is the source of the last stable offset that also says whether anything is left to read from a position
// (LeftAsker): the answer is what the test sets, and every question is kept.
type leftSource struct {
	*lsoSource
	none, sure atomic.Bool
	mu         sync.Mutex
	asks       []leftAsk
}

type leftAsk struct{ from, end int64 }

func (s *leftSource) NothingLeft(_ context.Context, _ string, partition int32, from, end int64) (to int64, none, sure bool) {
	if partition != 0 {
		return from, false, false
	}
	s.mu.Lock()
	s.asks = append(s.asks, leftAsk{from, end})
	s.mu.Unlock()
	if none = s.none.Load() && s.sure.Load(); none {
		return end, true, true
	}
	return from, false, s.sure.Load()
}

func (s *leftSource) asked() []leftAsk {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asks)
}

// behindAnAbort plays stuckBehind with a source that answers the question of what is left to read from the position
// 1495 of the partition 0, which a transaction aborted of 4 messages and its marker (1495 to 1499) separate from the last
// stable offset, 1500; hook is called before each cycle.
func behindAnAbort(t *testing.T, none, sure bool, hook func(i int, s *leftSource)) (stalled []int32, src *leftSource) {
	t.Helper()
	_, stalled, _ = stuckWith(t, func(s *lsoSource) source.Source {
		s.stable[0] = 1500
		src = &leftSource{lsoSource: s}
		src.none.Store(none)
		src.sure.Store(sure)
		return src
	}, func(i int, _ *proofRig) {
		if hook != nil {
			hook(i, src)
		}
	})
	return stalled, src
}

// A group that has read all of a partition but the messages of a transaction aborted, which nobody is given, stands
// N+1 below the last stable offset: Kafka says there is nothing left to read from its position, it is not stalled.
func TestAGroupBehindAnAbortedTransactionIsNotStalled(t *testing.T) {
	stalled, _ := behindAnAbort(t, true, true, nil)
	if len(stalled) != 0 {
		t.Errorf("stalled %v behind a transaction aborted", stalled)
	}
}

// With messages to read, or an answer that did not come, the group is stalled as before; and what did not come is asked
// again at the next cycle.
func TestAGroupWithSomethingToReadBelowTheLastStableOffsetIsStalled(t *testing.T) {
	stalled, src := behindAnAbort(t, false, true, nil)
	if !slices.Equal(stalled, []int32{0}) {
		t.Errorf("stalled %v with something to read, want [0]", stalled)
	}
	if n := len(src.asked()); n != 1 {
		t.Errorf("asked %d times while the position does not move, want 1 (a no stays true)", n)
	}
	stalled, src = behindAnAbort(t, false, false, nil)
	if !slices.Equal(stalled, []int32{0}) {
		t.Errorf("stalled %v for an answer that did not come, want [0]", stalled)
	}
	if n := len(src.asked()); n < 5 {
		t.Errorf("asked %d times, an answer not sure is not kept: it is asked at each cycle", n)
	}
	// The answer comes at last: from then it counts.
	stalled, _ = behindAnAbort(t, true, false, func(i int, s *leftSource) {
		if i == 20 {
			s.sure.Store(true)
		}
	})
	if len(stalled) != 0 {
		t.Errorf("stalled %v once the answer came", stalled)
	}
}

// One question while nothing moves, and a new one when the last stable offset advances.
func TestTheQuestionOfWhatIsLeftIsAskedAgainWhenTheLastStableOffsetAdvances(t *testing.T) {
	stalled, src := behindAnAbort(t, true, true, nil)
	if asks := src.asked(); len(stalled) != 0 || len(asks) != 1 || asks[0] != (leftAsk{1495, 1500}) {
		t.Errorf("stalled %v, asked %v, want one question from 1495 to 1500", stalled, asks)
	}
	_, src = behindAnAbort(t, true, true, func(i int, s *leftSource) {
		if i == 24 {
			s.stable[0] = 1502 // the end moved with another transaction closed
		}
	})
	if asks := src.asked(); len(asks) != 2 || asks[1] != (leftAsk{1500, 1502}) {
		t.Errorf("asked %v, want a second question to 1502", asks)
	}
	// A cycle that gives no last stable offset at all forgets nothing: what was read is not asked again after it.
	stalled, src = behindAnAbort(t, true, true, func(i int, s *leftSource) {
		s.err = nil
		if i == 24 {
			s.err = errors.New("broker 2: request timed out")
		}
	})
	if asks := src.asked(); len(stalled) != 0 || len(asks) != 1 {
		t.Errorf("stalled %v, asked %v, want one question", stalled, asks)
	}
}

// A second group that stands one offset below the first, on the same partition, has a message to read: the position
// asked is that of the smaller lag, and the last stable offset that follows leaves the other stalled.
func TestASecondGroupOneOffsetBelowStaysStalled(t *testing.T) {
	var src *leftSource
	p, stalled, _ := stuckWith(t, func(s *lsoSource) source.Source {
		s.stable[0] = 1500
		src = &leftSource{lsoSource: s}
		src.none.Store(true)
		src.sure.Store(true)
		return &lowerSource{leftSource: src}
	}, func(i int, p *proofRig) {
		p.fs.mu.Lock()
		defer p.fs.mu.Unlock()
		info := p.fs.groups["app"]
		info.Name = "late"
		p.fs.groups["late"] = info
		p.fs.advances["late"] = []offsetstream.PartitionAdvance(nil)
		for _, a := range p.fs.advances["app"] {
			p.fs.advances["late"] = append(p.fs.advances["late"], a)
		}
	})
	if len(stalled) != 0 {
		t.Errorf("the group at 1495 is stalled: %v", stalled)
	}
	if got := stalledParts(p.coll.Live().Activity["late"]); !slices.Equal(got, []int32{0}) {
		t.Errorf("the group at 1494 is stalled on %v, want [0]", got)
	}
	if asks := src.asked(); len(asks) != 1 || asks[0].from != 1495 {
		t.Errorf("asked %v, want one question from 1495", asks)
	}
}

// lowerSource adds to leftSource a group "late" that stands at 1494 of the partition 0 of clickstream.
type lowerSource struct{ *leftSource }

func (s *lowerSource) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.leftSource.lsoSource.proofSource.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.Groups = append(topo.Groups, source.Group{Name: "late", State: "Stable", Type: "classic", ProtocolType: "consumer", Protocol: "range",
		Members: []source.Member{{ID: "m2", ClientID: "late-1", ClientHost: "10.0.0.3", Assigned: map[string][]int32{"clickstream": {0}}}}})
	slices.SortFunc(topo.Groups, func(a, b source.Group) int { return strings.Compare(a.Name, b.Name) })
	return topo, nil
}

func (s *lowerSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.leftSource.lsoSource.proofSource.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	o.Commits["late"] = map[string]map[int32]int64{"clickstream": {0: 1494}}
	return o, nil
}

// At most leftMax partitions are asked in a cycle, those of the smallest lags first, four at a time, and the answers
// that are sure alone are kept.
func TestAskLeftIsBounded(t *testing.T) {
	s := &source.OffsetsSample{End: map[string]map[int32]int64{"t": {}}}
	got := map[string]map[int32]int64{"t": {}}
	pos := map[source.PartitionRef]int64{}
	for p := range int32(30) {
		s.End["t"][p] = 1000
		pos[source.PartitionRef{Topic: "t", Partition: p}] = 900 + int64(p) // lag 100 - p: the last ones come first
		got["t"][p] = 1000
	}
	asker := &boundAsker{}
	memo := askLeft(context.Background(), asker, s, got, pos, nil)
	if asker.calls.Load() != leftMax || len(memo) != leftMax {
		t.Errorf("%d questions, %d kept, want %d", asker.calls.Load(), len(memo), leftMax)
	}
	if asker.peak.Load() > leftParallel {
		t.Errorf("%d questions at once, want %d at most", asker.peak.Load(), leftParallel)
	}
	for p := range int32(30) {
		_, kept := memo[source.PartitionRef{Topic: "t", Partition: p}]
		if kept != (p >= 10) {
			t.Errorf("partition %d: kept %v", p, kept)
		}
		if p >= 10 && got["t"][p] != 901+int64(p) {
			t.Errorf("partition %d: last stable offset %d, want %d", p, got["t"][p], 901+int64(p))
		}
	}
	// At the next cycle what was answered is not asked again: the ten left out come next.
	before := asker.calls.Load()
	again := map[string]map[int32]int64{"t": {}}
	for p := range int32(30) {
		again["t"][p] = 1000
	}
	memo = askLeft(context.Background(), asker, s, again, pos, memo)
	if n := asker.calls.Load() - before; n != 10 || len(memo) != 30 {
		t.Errorf("%d more questions, %d kept, want 10 and 30", n, len(memo))
	}
}

// startAsker answers that nothing is left, and keeps the position each question starts from.
type startAsker struct {
	mu   sync.Mutex
	from []int64
}

func (a *startAsker) NothingLeft(_ context.Context, _ string, _ int32, from, end int64) (int64, bool, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.from = append(a.from, from)
	return end, true, true
}

// A group that stands under the start of the log, whose messages are purged to the last stable offset: nothing is left to
// read and nothing is asked, so it is not stalled.
func TestAskLeftDoesNotAskWhenTheLogIsPurgedToTheEnd(t *testing.T) {
	s := &source.OffsetsSample{End: map[string]map[int32]int64{"t": {0: 1000}}, Start: map[string]map[int32]int64{"t": {0: 999}}}
	got := map[string]map[int32]int64{"t": {0: 1000}}
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	asker := &startAsker{}
	memo := askLeft(context.Background(), asker, s, got, map[source.PartitionRef]int64{ref: 100}, nil)
	if len(asker.from) != 0 || len(memo) != 0 {
		t.Errorf("asked from %v, kept %d: the whole log is purged", asker.from, len(memo))
	}
	if got["t"][0] != 101 {
		t.Errorf("last stable offset %d, want 101: nothing left to read", got["t"][0])
	}
}

// A log purged in part is read from its first position. A start that moves within what was read asks nothing again; past it,
// the reading goes on from the new start.
func TestAskLeftStartsFromTheStartOfThePurgedLog(t *testing.T) {
	s := &source.OffsetsSample{End: map[string]map[int32]int64{"t": {0: 1000}}, Start: map[string]map[int32]int64{"t": {0: 500}}}
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	pos := map[source.PartitionRef]int64{ref: 100}
	got := func() map[string]map[int32]int64 { return map[string]map[int32]int64{"t": {0: 1000}} }
	asker := &startAsker{}
	memo := askLeft(context.Background(), asker, s, got(), pos, nil)
	s.Start["t"][0] = 600
	g := got()
	askLeft(context.Background(), asker, s, g, pos, memo)
	if !slices.Equal(asker.from, []int64{500}) || g["t"][0] != 101 {
		t.Errorf("asked from %v (want [500] once), last stable offset %d (want 101)", asker.from, g["t"][0])
	}
	// A long stretch read up to 700 only, and the start moves to 650, then to 800.
	part := &readAsker{to: 700}
	s.Start["t"][0] = 500
	memo = askLeft(context.Background(), part, s, got(), pos, nil)
	for _, c := range []struct{ start, from int64 }{{650, 700}, {800, 800}} {
		s.Start["t"][0] = c.start
		part.from = 0
		askLeft(context.Background(), part, s, got(), pos, memo)
		if part.from != c.from {
			t.Errorf("start at %d: read from %d, want %d", c.start, part.from, c.from)
		}
	}
}

// The time of a cycle spent by four partitions that do not answer: the ones not asked keep what is known of them, and what
// is known of a partition whose last stable offset did not come holds too.
func TestAskLeftHoldsWhatItCouldNotAsk(t *testing.T) {
	s, pos, _ := thirtyBehind()
	for ref := range pos {
		if ref.Partition < 10 {
			delete(pos, ref)
		}
	}
	at := func(lso int64) map[string]map[int32]int64 {
		g := map[string]map[int32]int64{"t": {}}
		for ref := range pos {
			g["t"][ref.Partition] = lso
		}
		return g
	}
	memo := askLeft(context.Background(), &turnAsker{from: map[int32][]int64{}}, s, at(1000), pos, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mute := &muteAsker{spent: cancel}
	got := at(1010)
	delete(got["t"], 10)
	next := askLeft(ctx, mute, s, got, pos, memo)
	blocked := 0
	for _, lso := range got["t"] {
		if lso == 1010 {
			blocked++
		}
	}
	if n := int(mute.calls.Load()); n != leftParallel || blocked != n || len(next) != len(pos) {
		t.Errorf("%d asked, %d shown blocked, %d kept of %d", n, blocked, len(next), len(pos))
	}
	for ref, m := range next {
		if m.read != 1000 {
			t.Errorf("partition %d: read again from %d", ref.Partition, m.read)
		}
	}
	// Nothing known and no time left: nothing is noted, they are the first of the next cycle.
	if first := askLeft(ctx, mute, s, at(1010), pos, nil); len(first) != 0 {
		t.Errorf("%d noted as asked without a question", len(first))
	}
}

// muteAsker answers nothing before the end of the time given, which comes when leftParallel questions wait.
type muteAsker struct {
	calls atomic.Int32
	spent func()
}

func (a *muteAsker) NothingLeft(ctx context.Context, _ string, _ int32, from, _ int64) (int64, bool, bool) {
	if a.calls.Add(1) == leftParallel {
		a.spent()
	}
	<-ctx.Done()
	return from, false, false
}

type boundAsker struct {
	calls, now, peak atomic.Int32
}

func (a *boundAsker) NothingLeft(ctx context.Context, _ string, _ int32, _, end int64) (int64, bool, bool) {
	a.calls.Add(1)
	n := a.now.Add(1)
	for {
		p := a.peak.Load()
		if n <= p || a.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(time.Millisecond)
	a.now.Add(-1)
	return end, true, true
}

// failAsker answers nothing for the partitions from failFrom (and says whether they are refused), and gives the others a sure answer.
type failAsker struct {
	failFrom int32
	denied   bool
	asked    []int32
	mu       sync.Mutex
}

func (a *failAsker) NothingLeft(_ context.Context, _ string, p int32, from, end int64) (int64, bool, bool) {
	a.mu.Lock()
	a.asked = append(a.asked, p)
	a.mu.Unlock()
	if p < a.failFrom {
		return end, true, true
	}
	return from, false, false
}

func (a *failAsker) LeftDenied(_ string, p int32) bool { return a.denied && p >= a.failFrom }

func (a *failAsker) take() []int32 {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := slices.Sorted(slices.Values(a.asked))
	a.asked = nil
	return out
}

func thirtyBehind() (*source.OffsetsSample, map[source.PartitionRef]int64, func() map[string]map[int32]int64) {
	s := &source.OffsetsSample{End: map[string]map[int32]int64{"t": {}}}
	pos := map[source.PartitionRef]int64{}
	for p := range int32(30) {
		s.End["t"][p] = 1000
		pos[source.PartitionRef{Topic: "t", Partition: p}] = 900 + int64(p)
	}
	got := func() map[string]map[int32]int64 {
		g := map[string]map[int32]int64{"t": {}}
		for p := range int32(30) {
			g["t"][p] = 1000
		}
		return g
	}
	return s, pos, got
}

// Twenty partitions that get no answer do not take the places of the others at each cycle: the ten others are asked at the
// next one, and the twenty come after them.
func TestAskLeftAsksAfterThePartitionsThatFailedTheOnesThatDidNot(t *testing.T) {
	s, pos, got := thirtyBehind()
	asker := &failAsker{failFrom: 10} // the lags are smallest for the greatest partitions: the twenty from 10 to 29 are asked first
	memo := askLeft(context.Background(), asker, s, got(), pos, nil)
	if n := len(asker.take()); n != leftMax {
		t.Fatalf("%d questions at the first cycle, want %d", n, leftMax)
	}
	memo = askLeft(context.Background(), asker, s, got(), pos, memo)
	asked := asker.take()
	want := []int32{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	if !slices.Equal(asked[:10], want) || len(asked) != leftMax {
		t.Errorf("asked at the second cycle %v, want %v, then ten that failed", asked, want)
	}
	if len(memo) != 30 {
		t.Errorf("%d kept, want the thirty", len(memo))
	}
}

// When none of thirty gets an answer, the one asked the longest ago comes first: no partition is left out for good.
func TestAskLeftTakesTurnsAmongThePartitionsThatFailed(t *testing.T) {
	s, pos, got := thirtyBehind()
	asker := &failAsker{}
	var memo map[source.PartitionRef]leftMemo
	times := map[int32]int{}
	for range 4 {
		memo = askLeft(context.Background(), asker, s, got(), pos, memo)
		for _, p := range asker.take() {
			times[p]++
		}
	}
	for p := range int32(30) {
		if times[p] < 2 {
			t.Errorf("partition %d asked %d times in four cycles, want two at least", p, times[p])
		}
	}
}

// What was read once and gives nothing is not read again: the next question starts where the last one stopped, behind a
// producer that aborts again and again, on a stretch too long for one question, after a question that failed. When the log
// does not hold that position any more, cut back under it, everything is asked from the position of the group again.
func TestAskLeftReadsOnlyWhatWasNotRead(t *testing.T) {
	ref := source.PartitionRef{Topic: "t", Partition: 0}
	s := &source.OffsetsSample{End: map[string]map[int32]int64{"t": {0: 2000}}}
	pos := map[source.PartitionRef]int64{ref: 100}
	asker := &readAsker{}
	var memo map[source.PartitionRef]leftMemo
	for i, c := range []struct {
		lso, to    int64
		none, sure bool
		from, got  int64 // from 0: not asked
	}{
		{1000, 400, false, false, 100, 1000}, // a long stretch, a little at a time
		{1000, 800, false, false, 400, 1000},
		{1000, 1000, true, true, 800, 101},
		{1000, 0, false, false, 0, 101},        // still good
		{1010, 1000, false, false, 1000, 1010}, // the question failed
		{1020, 1020, true, true, 1000, 101},    // what was added
		{900, 900, true, true, 100, 101},       // the log was cut back, seen in the offsets
		{950, 0, false, true, 900, 950},        // cut back since: the position read up to does not exist
		{950, 950, true, true, 100, 101},       // so from the position again
		{1000, 960, false, true, 950, 1000},    // a message at last
		{1100, 0, false, false, 0, 1100},       // a no stays true while the position does not move
		{960, 960, true, true, 100, 101},       // but not when what was read is gone
	} {
		asker.to, asker.none, asker.sure, asker.from = c.to, c.none, c.sure, 0
		got := map[string]map[int32]int64{"t": {0: c.lso}}
		memo = askLeft(context.Background(), asker, s, got, pos, memo)
		if asker.from != c.from || got["t"][0] != c.got {
			t.Errorf("%d, up to %d: read from %d, want %d; last stable offset %d, want %d", i, c.lso, asker.from, c.from, got["t"][0], c.got)
		}
	}
}

// readAsker gives the answer set, and keeps where the last reading started.
type readAsker struct {
	to         int64
	none, sure bool
	from       int64
}

func (a *readAsker) NothingLeft(_ context.Context, _ string, _ int32, from, _ int64) (int64, bool, bool) {
	a.from = from
	return a.to, a.none, a.sure
}

// Thirty partitions behind a producer that aborts at every cycle: twenty are asked in a cycle, in turn, and the ones that
// wait keep what is known of them: none shows blocked again, and none is read from the start again.
func TestAskLeftTakesTurnsBehindAProducerThatAborts(t *testing.T) {
	s, pos, _ := thirtyBehind()
	asker := &turnAsker{from: map[int32][]int64{}}
	var memo map[source.PartitionRef]leftMemo
	for cycle := range int64(6) {
		got := map[string]map[int32]int64{"t": {}}
		for p := range int32(30) {
			got["t"][p] = 1000 + 10*cycle
		}
		memo = askLeft(context.Background(), asker, s, got, pos, memo)
		for p := range int32(30) {
			if cycle > 0 && got["t"][p] != 901+int64(p) {
				t.Errorf("cycle %d, partition %d: last stable offset %d, it shows blocked", cycle, p, got["t"][p])
			}
		}
	}
	for p := range int32(30) {
		from := asker.from[p]
		if len(from) < 3 || from[0] != 900+int64(p) || slices.ContainsFunc(from[1:], func(o int64) bool { return o < 1000 }) {
			t.Errorf("partition %d read from %v, want three times at least and only once from its position", p, from)
		}
	}
}

// turnAsker says that nothing is left, and keeps where the readings of each partition started.
type turnAsker struct {
	mu   sync.Mutex
	from map[int32][]int64
}

func (a *turnAsker) NothingLeft(_ context.Context, _ string, p int32, from, end int64) (int64, bool, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.from[p] = append(a.from[p], from)
	return end, true, true
}

// A partition whose reading is refused is not asked again for ten minutes.
func TestAskLeftLeavesAPartitionThatIsRefusedForTenMinutes(t *testing.T) {
	s, pos, got := thirtyBehind()
	asker := &failAsker{failFrom: 10, denied: true}
	memo := askLeft(context.Background(), asker, s, got(), pos, nil)
	asker.take()
	memo = askLeft(context.Background(), asker, s, got(), pos, memo)
	if asked := asker.take(); slices.ContainsFunc(asked, func(p int32) bool { return p >= 10 }) {
		t.Errorf("asked %v: the partitions refused are not asked again at once", asked)
	}
	for ref, m := range memo {
		if m.failed {
			m.at = m.at.Add(-deniedWait - time.Second)
			memo[ref] = m
		}
	}
	askLeft(context.Background(), asker, s, got(), pos, memo)
	if asked := asker.take(); !slices.ContainsFunc(asked, func(p int32) bool { return p >= 10 }) {
		t.Errorf("asked %v: after ten minutes the partitions refused are asked again", asked)
	}
}
