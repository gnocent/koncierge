package collector

import (
	"context"
	"errors"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type newestSource struct {
	source.Source
	stamps map[source.PartitionRef]kafkaclient.Newest // what is answered; a partition not in it does not answer
	asked  [][]source.PartitionRef
	err    error
	// inAsk runs inside the request, before it answers: what happens while a slice is in flight.
	inAsk func()
}

func (s *newestSource) NewestOf(_ context.Context, parts map[string][]int32) (map[string]map[int32]kafkaclient.Newest, error) {
	if s.inAsk != nil {
		s.inAsk()
	}
	var ask []source.PartitionRef
	out := map[string]map[int32]kafkaclient.Newest{}
	for topic, ps := range parts {
		for _, p := range ps {
			ref := source.PartitionRef{Topic: topic, Partition: p}
			ask = append(ask, ref)
			if n, ok := s.stamps[ref]; ok {
				if out[topic] == nil {
					out[topic] = map[int32]kafkaclient.Newest{}
				}
				out[topic][p] = n
			}
		}
	}
	s.asked = append(s.asked, ask)
	return out, s.err
}

func newestRig(t *testing.T) (*rig, *newestSource) {
	r := newRig(t)
	src := &newestSource{Source: r.sim, stamps: map[source.PartitionRef]kafkaclient.Newest{}}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectOffsets(r.ctx)
	for topic, ps := range r.coll.Latest().Offsets.End {
		for p := range ps {
			src.stamps[source.PartitionRef{Topic: topic, Partition: p}] = kafkaclient.Newest{At: r.clk.Now().UnixMilli() - 1000, Offset: 5}
		}
	}
	return r, src
}

// Every partition is asked once, a partition that does not answer is asked again after a minute, then two, and what was read
// is kept across a restart and is not asked again.
func TestNewestTourReadsEachPartitionOnceAndRetriesTheFailed(t *testing.T) {
	r, src := newestRig(t)
	total := 0
	for _, ps := range r.coll.Latest().Offsets.End {
		total += len(ps)
	}
	var lost source.PartitionRef
	for topic, ps := range r.coll.Latest().Offsets.End {
		for p := range ps {
			lost = source.PartitionRef{Topic: topic, Partition: p}
		}
	}
	saved := src.stamps[lost]
	delete(src.stamps, lost)
	r.coll.CollectNewest(r.ctx)
	if got, tot, _ := r.coll.NewestTour(); tot != total || got != total-1 {
		t.Fatalf("tour %d of %d, want %d of %d", got, tot, total-1, total)
	}
	r.coll.CollectNewest(r.ctx) // too early for the one that failed
	if len(src.asked) != 1 {
		t.Fatalf("asked %d times, once expected", len(src.asked))
	}
	r.clk.Advance(61 * time.Second)
	src.stamps[lost] = saved
	r.coll.CollectNewest(r.ctx)
	if len(src.asked) != 2 || len(src.asked[1]) != 1 || src.asked[1][0] != lost {
		t.Fatalf("second ask %v, want the lost partition alone", src.asked)
	}
	if _, ok := r.coll.NewestStamp(lost.Topic, lost.Partition); !ok {
		t.Error("the partition read is not kept")
	}
	r.open() // restart: the stamps come back, nothing is asked again
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectOffsets(r.ctx)
	r.coll.CollectNewest(r.ctx)
	if len(src.asked) != 2 {
		t.Errorf("asked again after a restart: %v", src.asked[2:])
	}
	if got, tot, _ := r.coll.NewestTour(); got != total || tot != total {
		t.Errorf("after restart %d of %d", got, tot)
	}
}

// A source that does not know the request is not asked again; a source that fails keeps nothing.
func TestNewestTourStopsOnAnOldBrokerAndKeepsNothingOnAnError(t *testing.T) {
	r, src := newestRig(t)
	src.err = errors.New("broker down")
	src.stamps = map[source.PartitionRef]kafkaclient.Newest{}
	r.coll.CollectNewest(r.ctx)
	if got, _, _ := r.coll.NewestTour(); got != 0 {
		t.Errorf("%d kept after an error", got)
	}
	src.err = kafkaclient.ErrNewestUnsupported
	r.clk.Advance(2 * time.Hour)
	r.coll.CollectNewest(r.ctx)
	if r.coll.NewestReadable() {
		t.Error("a broker too old is still waited for")
	}
	// The cluster may be upgraded: the next slice asks again, and a source that answers lifts the stop.
	n := len(src.asked)
	r.coll.CollectNewest(r.ctx)
	if len(src.asked) != n+1 {
		t.Error("not asked again after the answer that the broker is too old")
	}
	src.err = nil
	r.coll.CollectNewest(r.ctx)
	if !r.coll.NewestReadable() {
		t.Error("still unreadable after a source that answers")
	}
}

func TestPickNewestOrdersAndBounds(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	ms := now.UnixMilli()
	offs := &source.OffsetsSample{End: map[string]map[int32]int64{}, Start: map[string]map[int32]int64{}}
	rows := map[newestKey]store.NewestStamp{}
	offs.End["new"], offs.Start["new"] = map[int32]int64{}, map[int32]int64{}
	for p := range int32(260) {
		offs.End["new"][p] = 10
	}
	for p := range int32(60) { // 60 messages in the future, read two hours ago
		k := newestKey{Topic: "fut", Partition: p}
		if offs.End["fut"] == nil {
			offs.End["fut"], offs.Start["fut"] = map[int32]int64{}, map[int32]int64{}
		}
		offs.End["fut"][p] = 10
		rows[k] = store.NewestStamp{Topic: "fut", Partition: p, At: ms + 4*24*3600*1000, Offset: 3, End: 10, ReadAt: ms - 2*3600*1000}
	}
	got := pickNewest(time.Hour, now, offs, rows, nil)
	if len(got) != 200 || got[0].class != 0 {
		t.Fatalf("%d picked, first of class %d", len(got), got[0].class)
	}
	// Without the never read: the futures, 50 at most.
	delete(offs.End, "new")
	if got = pickNewest(time.Hour, now, offs, rows, nil); len(got) != 50 {
		t.Errorf("%d futures picked, 50 expected", len(got))
	}
	// A read of less than an hour is not asked again; a message gone, or an end that moved before 24 h, is judged as said.
	rows = map[newestKey]store.NewestStamp{
		{Topic: "a", Partition: 0}: {Topic: "a", Partition: 0, At: ms - 1000, Offset: 5, End: 10, ReadAt: ms - 3600*1000},    // nothing moved
		{Topic: "a", Partition: 1}: {Topic: "a", Partition: 1, At: ms - 1000, Offset: 5, End: 10, ReadAt: ms - 3600*1000},    // end moved, less than 24 h: kept
		{Topic: "a", Partition: 2}: {Topic: "a", Partition: 2, At: ms - 1000, Offset: 5, End: 10, ReadAt: ms - 3600*1000},    // start past the message
		{Topic: "a", Partition: 3}: {Topic: "a", Partition: 3, At: ms - 1000, Offset: 5, End: 10, ReadAt: ms - 25*3600*1000}, // end moved, more than 24 h
		{Topic: "a", Partition: 4}: {Topic: "a", Partition: 4, At: -1, Offset: -1, End: 0, ReadAt: ms - 3600*1000},           // was empty, is not
	}
	offs = &source.OffsetsSample{End: map[string]map[int32]int64{"a": {0: 10, 1: 20, 2: 10, 3: 20, 4: 3}}, Start: map[string]map[int32]int64{"a": {2: 6}}}
	got = pickNewest(time.Hour, now, offs, rows, map[newestKey]newestFail{{Topic: "a", Partition: 4}: {next: now.Add(time.Minute)}})
	if len(got) != 2 || got[0].key.Partition != 3 || got[1].key.Partition != 2 {
		t.Errorf("picked %+v, want the partitions 3 (older reading) then 2; the 4 waits for its date", got)
	}
}

// The address that answers for another cluster while a slice is in flight: nothing of it is kept.
func TestNewestTourKeepsNothingWhenTheClusterChangesInFlight(t *testing.T) {
	r, id := newIDRig(t, "first")
	src := &newestSource{Source: id, stamps: map[source.PartitionRef]kafkaclient.Newest{}}
	r.coll.SetSource(src)
	r.run(2)
	for topic, ps := range r.coll.Latest().Offsets.End {
		for p := range ps {
			src.stamps[source.PartitionRef{Topic: topic, Partition: p}] = kafkaclient.Newest{At: 1, Offset: 1}
		}
	}
	src.inAsk = func() { id.answer("second", nil) }
	r.coll.CollectNewest(r.ctx)
	if len(src.asked) != 1 {
		t.Fatalf("asked %d times", len(src.asked))
	}
	if got, _, _ := r.coll.NewestTour(); got != 0 {
		t.Errorf("%d stamps kept from another cluster", got)
	}
	if rows, _ := r.hist.NewestStamps(r.ctx); len(rows) != 0 {
		t.Errorf("%d stamps written", len(rows))
	}
}

// A refused partition is said denied, keeps no stamp, and is cleared by the first reading that succeeds; a source without
// the request, or too old, is not waited for.
func TestNewestDeniedIsKeptThenClearedAndReadableFollowsTheSource(t *testing.T) {
	r, src := newestRig(t)
	var ref source.PartitionRef
	for ref = range src.stamps {
		break
	}
	src.stamps[ref] = kafkaclient.Newest{At: -1, Offset: -1, Denied: true}
	r.coll.CollectNewest(r.ctx)
	if !r.coll.NewestDenied(ref.Topic, ref.Partition) {
		t.Fatal("the refusal is not kept")
	}
	if _, ok := r.coll.NewestStamp(ref.Topic, ref.Partition); ok {
		t.Error("a refusal is not a stamp")
	}
	// The tour counts it as answered: the first reading ends when the others are read, not never.
	if got, tot, eta := r.coll.NewestTour(); got != tot || eta != 0 {
		t.Errorf("tour %d of %d, eta %d ms: a refused partition holds the first reading", got, tot, eta)
	}
	src.stamps[ref] = kafkaclient.Newest{At: 1, Offset: 1}
	r.clk.Advance(2 * time.Hour)
	r.coll.CollectNewest(r.ctx)
	if r.coll.NewestDenied(ref.Topic, ref.Partition) {
		t.Error("the refusal stays after a reading that succeeded")
	}
	if !r.coll.NewestReadable() {
		t.Error("readable source said unreadable")
	}
	r, src = newestRig(t)
	src.err = kafkaclient.ErrNewestUnsupported
	r.coll.CollectNewest(r.ctx)
	if r.coll.NewestReadable() {
		t.Error("a broker too old is still waited for")
	}
}

// A message dated in the future that the retention has purged is read again at once, not an hour after the reading.
func TestPickNewestReadsAGoneFutureMessageAtOnce(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	ms := now.UnixMilli()
	rows := map[newestKey]store.NewestStamp{
		{Topic: "a", Partition: 0}: {Topic: "a", Partition: 0, At: ms + 4*24*3600*1000, Offset: 5, End: 10, ReadAt: ms - 10*60*1000},
	}
	offs := &source.OffsetsSample{End: map[string]map[int32]int64{"a": {0: 10}}, Start: map[string]map[int32]int64{"a": {0: 6}}}
	if got := pickNewest(time.Hour, now, offs, rows, nil); len(got) != 1 || got[0].class != 2 {
		t.Errorf("picked %+v", got)
	}
}

// The readers of the largest timestamps are not held while the slice is written to the history.
func TestNewestReadersDoNotWaitForTheWrite(t *testing.T) {
	r, _ := newestRig(t)
	entered, release := make(chan struct{}), make(chan struct{})
	r.coll.newest.put = func(context.Context, []store.NewestStamp, []newestKey) error {
		close(entered)
		<-release
		return nil
	}
	done := make(chan struct{})
	go func() { r.coll.CollectNewest(r.ctx); close(done) }()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the slice was not written")
	}
	read := make(chan struct{})
	go func() { r.coll.NewestStamp("x", 0); close(read) }()
	select {
	case <-read:
	case <-time.After(2 * time.Second):
		t.Error("a reader waits for the write")
	}
	close(release)
	<-done
}

// The count of the tour and the stamps that may be in the future are made once for a state of the stamps and follow it: a
// reading, a refusal and a message gone change them at the next call, none is recounted in between.
func TestNewestTourAndAheadAreKeptAndFollowTheStamps(t *testing.T) {
	r, src := newestRig(t)
	var ref source.PartitionRef
	for ref = range src.stamps {
		break
	}
	now := r.clk.Now().UnixMilli()
	src.stamps[ref] = kafkaclient.Newest{At: now + 48*3600*1000, Offset: 3}
	if got, tot, _ := r.coll.NewestTour(); got != 0 || tot == 0 {
		t.Fatalf("before any reading: %d of %d", got, tot)
	}
	if len(r.coll.NewestAhead()) != 0 {
		t.Fatal("stamps before any reading")
	}
	r.coll.CollectNewest(r.ctx)
	got, tot, _ := r.coll.NewestTour()
	if got != tot {
		t.Fatalf("after a reading: %d of %d", got, tot)
	}
	ahead := r.coll.NewestAhead()
	if len(ahead) != 1 || ahead[0].Topic != ref.Topic || ahead[0].Partition != ref.Partition {
		t.Fatalf("ahead %+v, want the one partition dated in the future", ahead)
	}
	if again := r.coll.NewestAhead(); len(again) != 1 || &again[0] != &ahead[0] {
		t.Error("the list is made again with no change of the stamps")
	}
	// The message is read again and is no more in the future: the list follows.
	src.stamps[ref] = kafkaclient.Newest{At: now - 1000, Offset: 3}
	r.clk.Advance(2 * time.Hour)
	r.coll.CollectNewest(r.ctx)
	if len(r.coll.NewestAhead()) != 0 {
		t.Errorf("ahead %+v after the date came back", r.coll.NewestAhead())
	}
}
