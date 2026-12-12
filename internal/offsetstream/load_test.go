package offsetstream

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// loadRecords makes n commits of a large estate: groups groups of topics x
// partitions each, the offsets rising, one commit after the other round robin.
func loadRecords(n, groups, topics, partitions int, at time.Time) []*kgo.Record {
	recs := make([]*kgo.Record, 0, n)
	per := topics * partitions
	for i := 0; len(recs) < n; i++ {
		g := i % groups
		j := (i / groups) % per
		recs = append(recs, commitRecord(fmt.Sprintf("payments-consumer-%03d", g), fmt.Sprintf("payments.events.%d", j/partitions),
			int32(j%partitions), int64(i), at, 3))
	}
	return recs
}

// 200 000 commits on the 50 partitions of the topic, written while the reading
// is held, then read: the time the stream takes to catch up, the memory it
// holds, and the allocations. Wall time and allocations are those of the whole
// process, kfake serving the fetches and the client decoding them included; the
// cost of the stream alone is BenchmarkApply*.
func TestTheStreamReadsTwoHundredThousandCommitsOnFiftyPartitions(t *testing.T) {
	if testing.Short() {
		t.Skip("load test")
	}
	n, groups := 200_000, 200
	if raceEnabled {
		n = 20_000
	}
	f := newFakeCluster(t)
	s := f.start(Options{})
	ready(t, s)
	s.cl.PauseFetchTopics(Topic)
	recs := loadRecords(n, groups, 10, 10, time.Now())
	f.write(recs...)
	recs = nil

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	s.cl.ResumeFetchTopics(Topic)
	eventually(t, "every commit read", func() bool { return s.Status().Commits == uint64(n) })
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	runtime.GC()
	var held runtime.MemStats
	runtime.ReadMemStats(&held)

	st := s.Status()
	if st.Partitions != groups*100 || st.Groups != groups || st.Lag != 0 {
		t.Errorf("status: %+v", st)
	}
	var total uint64
	for _, g := range s.Snapshot().Groups {
		total += g.CommitsTotal
	}
	if total != uint64(n) {
		t.Errorf("%d commits counted in the groups, %d written", total, n)
	}
	t.Logf("%d commits in %s: %.0f commits/s; %.1f allocations and %.0f bytes allocated per commit (whole process); %d offsets held",
		n, took.Round(time.Millisecond), float64(n)/took.Seconds(),
		float64(after.Mallocs-before.Mallocs)/float64(n), float64(after.TotalAlloc-before.TotalAlloc)/float64(n), st.Partitions)
	t.Logf("heap after the load, written records released: %.1f MB (before: %.1f MB)",
		float64(held.HeapAlloc)/1e6, float64(before.HeapAlloc)/1e6)
}

// The memory of the offsets held, at the limit by default: a million offsets.
func TestAMillionOffsetsHeldTakeAFewTensOfBytesEach(t *testing.T) {
	if testing.Short() {
		t.Skip("memory test")
	}
	st, _ := newTestState()
	groups, per := 5000, 200
	if raceEnabled {
		groups = 500
	}
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for g := 0; g < groups; g++ {
		recs := make([]*kgo.Record, 0, per)
		for p := 0; p < per; p++ {
			recs = append(recs, commitRecord(fmt.Sprintf("payments-consumer-%05d", g), fmt.Sprintf("payments.events.%d", p/20), int32(p%20), int64(p), t0, 3))
		}
		st.feed(t0, recs...)
	}
	var held runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&held)
	entries := groups * per
	if s := st.status(t0); s.Partitions != entries || s.Groups != groups {
		t.Fatalf("status: %+v", s)
	}
	perEntry := float64(held.HeapAlloc-before.HeapAlloc) / float64(entries)
	t.Logf("%d offsets of %d groups: %.1f MB, %.1f bytes each", entries, groups, float64(held.HeapAlloc-before.HeapAlloc)/1e6, perEntry)
	if perEntry > 100 {
		t.Errorf("%.0f bytes per offset", perEntry)
	}
}

func applyBenchRecords() (*state, []*kgo.Record) {
	st, _ := newTestState()
	recs := loadRecords(20_000, 200, 10, 10, t0)
	st.feed(t0, recs...)
	return st, recs
}

// The cost of a commit of a partition already held, which is nearly all of them.
func BenchmarkApplyCommit(b *testing.B) {
	st, recs := applyBenchRecords()
	nowMs := t0.UnixMilli()
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		st.applyOne(recs[i], nowMs)
		if i++; i == len(recs) {
			i = 0
		}
	}
}

// The same, a whole fetch at a time, locks included.
func BenchmarkApplyFetchOf1000Commits(b *testing.B) {
	st, recs := applyBenchRecords()
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		st.apply(0, recs[i:i+1000], 0, t0)
		if i += 1000; i+1000 > len(recs) {
			i = 0
		}
	}
}
