package series

import (
	"fmt"
	"math/rand"
	"runtime"
	"sort"
	"testing"
)

func decodeKeyed(t *testing.T, k Keyed) Block {
	t.Helper()
	blk, err := Decode(k.Data)
	if err != nil {
		t.Fatalf("key %q: %v", k.Key, err)
	}
	if blk.Start != k.Start {
		t.Fatalf("key %q: block start %d, Keyed.Start %d", k.Key, blk.Start, k.Start)
	}
	return blk
}

func TestBufferAddInOrder(t *testing.T) {
	b := NewBuffer(15, 3600)
	start := int64(36000)
	want := missingSlice(240)
	cur := int64(1 << 40)
	r := rand.New(rand.NewSource(6))
	for i := 0; i < 240; i++ {
		if i%9 == 4 {
			continue // gap
		}
		cur += r.Int63n(2000) - 100 // mostly up, sometimes down
		ts := start + int64(i)*15 + r.Int63n(15)
		if !b.Add("p", ts, cur) {
			t.Fatalf("Add at slot %d rejected", i)
		}
		want[i] = cur
	}
	got, ok := b.Get("p")
	if !ok {
		t.Fatal("Get")
	}
	equalBlock(t, Block{Start: start, Step: 15, Vals: want}, got)
	if ts, v, ok := b.Last("p"); !ok || ts != start+239*15 || v != cur {
		t.Fatalf("Last = %d, %d, %v", ts, v, ok)
	}
	if b.Len() != 1 || len(b.Keys()) != 1 || b.Keys()[0] != "p" {
		t.Fatal("Len/Keys")
	}
	if b.Finished() != nil {
		t.Fatal("nothing finished yet")
	}
	d := b.Dirty()
	if len(d) != 1 {
		t.Fatalf("Dirty: %d", len(d))
	}
	equalBlock(t, got, decodeKeyed(t, d[0]))
	if len(b.Dirty()) != 0 {
		t.Fatal("Dirty must mark clean")
	}
}

func TestBufferOldValueIgnored(t *testing.T) {
	b := NewBuffer(15, 3600)
	if !b.Add("p", 36030, 5) || !b.Add("p", 36060, 6) {
		t.Fatal("Add")
	}
	if b.Add("p", 36059, 99) {
		t.Fatal("older slot accepted")
	}
	if b.Add("p", 36000, 99) {
		t.Fatal("older slot accepted")
	}
	if b.Add("p", 35999, 99) {
		t.Fatal("previous slice accepted")
	}
	if b.Add("p", 36075, Missing) {
		t.Fatal("Missing accepted")
	}
	if ts, v, _ := b.Last("p"); ts != 36060 || v != 6 {
		t.Fatalf("Last = %d, %d", ts, v)
	}
	// Same slot: the newer value replaces the older one and the delta chain
	// stays consistent.
	if !b.Add("p", 36074, 7) || !b.Add("p", 36075, 70) || !b.Add("p", 36089, 71) {
		t.Fatal("same slot")
	}
	got, _ := b.Get("p")
	want := missingSlice(6)
	want[2], want[4], want[5] = 5, 7, 71
	equalBlock(t, Block{Start: 36000, Step: 15, Vals: want}, got)
	if ts, v, _ := b.Last("p"); ts != 36075 || v != 71 {
		t.Fatalf("Last = %d, %d", ts, v)
	}
	// Replacing the very first measure.
	c := NewBuffer(60, 3600)
	c.Add("q", 0, 10)
	c.Add("q", 30, 20)
	c.Add("q", 60, 25)
	got, _ = c.Get("q")
	equalBlock(t, Block{Start: 0, Step: 60, Vals: []int64{20, 25}}, got)
}

func TestBufferSliceRollover(t *testing.T) {
	b := NewBuffer(15, 3600)
	b.Add("p", 36000, 1)
	b.Add("p", 39585, 2) // last slot of the hour
	if f := b.Finished(); f != nil {
		t.Fatalf("finished early: %v", f)
	}
	b.Add("p", 39600, 3) // next hour
	f := b.Finished()
	if len(f) != 1 || f[0].Key != "p" || f[0].Start != 36000 {
		t.Fatalf("Finished = %+v", f)
	}
	fb := decodeKeyed(t, f[0])
	if fb.Len() != 240 || fb.Present() != 2 {
		t.Fatalf("finished block: len %d present %d", fb.Len(), fb.Present())
	}
	if v, _ := fb.At(36000); v != 1 {
		t.Fatal("finished block content")
	}
	if v, _ := fb.At(39585); v != 2 {
		t.Fatal("finished block content")
	}
	if b.Finished() != nil {
		t.Fatal("Finished must clear")
	}
	cur, _ := b.Get("p")
	equalBlock(t, Block{Start: 39600, Step: 15, Vals: []int64{3}}, cur)
	d := b.Dirty()
	if len(d) != 1 || d[0].Start != 39600 {
		t.Fatalf("Dirty after rollover = %+v", d)
	}
	equalBlock(t, cur, decodeKeyed(t, d[0]))
	// Skipping several slices: only one block is finished, for the slice
	// that had measures.
	b.Add("p", 39600+5*3600+45, 4)
	f = b.Finished()
	if len(f) != 1 || f[0].Start != 39600 {
		t.Fatalf("Finished = %+v", f)
	}
	cur, _ = b.Get("p")
	equalBlock(t, Block{Start: 39600 + 5*3600, Step: 15, Vals: []int64{Missing, Missing, Missing, 4}}, cur)
	if ts, v, _ := b.Last("p"); ts != 39600+5*3600+45 || v != 4 {
		t.Fatalf("Last = %d, %d", ts, v)
	}
}

func TestBufferDailySpan(t *testing.T) {
	b := NewBuffer(300, 86400)
	day := int64(1_799_971_200)
	b.Add("t", day+86399, 1)
	b.Add("t", day+86400, 2)
	f := b.Finished()
	if len(f) != 1 || f[0].Start != day {
		t.Fatalf("Finished = %+v", f)
	}
	fb := decodeKeyed(t, f[0])
	if fb.Len() != 288 || fb.Step != 300 {
		t.Fatalf("len %d step %d", fb.Len(), fb.Step)
	}
	if v, ok := fb.At(day + 86399); !ok || v != 1 {
		t.Fatal("At")
	}
}

func TestBufferKeys(t *testing.T) {
	b := NewBuffer(60, 3600)
	for i := 0; i < 5; i++ {
		b.Add(fmt.Sprintf("k%d", i), 100, int64(i))
	}
	keys := b.Keys()
	sort.Strings(keys)
	if b.Len() != 5 || fmt.Sprint(keys) != "[k0 k1 k2 k3 k4]" {
		t.Fatalf("Keys = %v", keys)
	}
	if _, ok := b.Get("absent"); ok {
		t.Fatal("unknown key")
	}
	if _, _, ok := b.Last("absent"); ok {
		t.Fatal("unknown key")
	}
	if d := b.Dirty(); len(d) != 5 {
		t.Fatalf("Dirty = %d", len(d))
	}
	if b.Bytes() <= 0 {
		t.Fatal("Bytes")
	}
	mustPanic(t, "step 0", func() { NewBuffer(0, 3600) })
	mustPanic(t, "span not a multiple", func() { NewBuffer(7, 3600) })
	mustPanic(t, "too many slots", func() { NewBuffer(1, 86400*2) })
}

func TestBufferManyKeysRoundTrip(t *testing.T) {
	// Many keys, random gaps and rollovers: every finished and dirty block
	// must decode to exactly what was added.
	const keys = 200
	b := NewBuffer(15, 3600)
	r := rand.New(rand.NewSource(7))
	type kv struct{ t, v int64 }
	added := make(map[string][]kv)
	cur := make([]int64, keys)
	start := int64(36000)
	for slot := 0; slot < 600; slot++ {
		for k := 0; k < keys; k++ {
			if r.Intn(10) == 0 {
				continue
			}
			key := fmt.Sprintf("topic-%d/%d", k%7, k)
			cur[k] += r.Int63n(10000) - 500
			ts := start + int64(slot)*15
			if !b.Add(key, ts, cur[k]) {
				t.Fatalf("Add %s %d", key, ts)
			}
			added[key] = append(added[key], kv{ts, cur[k]})
		}
	}
	blocks := map[string][]Block{}
	for _, f := range append(b.Finished(), b.Dirty()...) {
		blocks[f.Key] = append(blocks[f.Key], decodeKeyed(t, f))
	}
	for key, pts := range added {
		m := Merge(blocks[key]...)
		got := m.Points(start, start+600*15)
		if len(got) != len(pts) {
			t.Fatalf("%s: %d points, want %d", key, len(got), len(pts))
		}
		for i := range pts {
			if got[i].T != pts[i].t || got[i].V != pts[i].v {
				t.Fatalf("%s point %d: got %+v, want %+v", key, i, got[i], pts[i])
			}
		}
	}
}

func TestBufferMemoryPerMeasure(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("100 000 keys x 240 measures: skipped under -short and -race")
	}
	const keys, slots = 100_000, 240
	names := make([]string, keys)
	for i := range names {
		names[i] = fmt.Sprintf("topic-%05d/%d", i/10, i%10)
	}
	cur := make([]int64, keys)
	r := rand.New(rand.NewSource(8))
	for i := range cur {
		cur[i] = r.Int63n(1 << 40)
	}
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	b := NewBuffer(15, 3600)
	start := HourStart(1_800_000_000)
	for s := 0; s < slots; s++ {
		ts := start + int64(s)*15
		for k, name := range names {
			cur[k] += r.Int63n(1000)
			b.Add(name, ts, cur[k])
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&m1)
	live := int64(m1.HeapAlloc) - int64(m0.HeapAlloc)
	per := float64(live) / float64(keys*slots)
	t.Logf("%d keys x %d measures: %.1f MB live, %.2f bytes per measure (Bytes() says %.2f)",
		keys, slots, float64(live)/1e6, per, float64(b.Bytes())/float64(keys*slots))
	if per > 4 {
		t.Fatalf("%.2f bytes per measure, want <= 4", per)
	}
	d := b.Dirty()
	enc := 0
	for _, k := range d {
		enc += len(k.Data)
	}
	t.Logf("Dirty: %d blocks, %.2f encoded bytes per measure", len(d), float64(enc)/float64(keys*slots))
	runtime.KeepAlive(names)
}

func BenchmarkBufferAdd(b *testing.B) {
	const keys = 100_000
	names := make([]string, keys)
	for i := range names {
		names[i] = fmt.Sprintf("topic-%05d/%d", i/10, i%10)
	}
	buf := NewBuffer(15, 3600)
	r := rand.New(rand.NewSource(9))
	ts := HourStart(1_800_000_000)
	var v int64
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		k := i % keys
		if k == 0 {
			ts += 15
			v = r.Int63n(1000)
			if ts%3600 == 0 {
				buf.Finished()
			}
		}
		buf.Add(names[k], ts, v+int64(k))
	}
}

func BenchmarkBufferDirty(b *testing.B) {
	const keys, slots = 100_000, 240
	names := make([]string, keys)
	for i := range names {
		names[i] = fmt.Sprintf("topic-%05d/%d", i/10, i%10)
	}
	buf := NewBuffer(15, 3600)
	r := rand.New(rand.NewSource(10))
	start := HourStart(1_800_000_000)
	cur := make([]int64, keys)
	for s := 0; s < slots; s++ {
		for k, name := range names {
			cur[k] += r.Int63n(1000)
			buf.Add(name, start+int64(s)*15, cur[k])
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		for _, e := range buf.entries {
			e.dirty = true
		}
		b.StartTimer()
		if d := buf.Dirty(); len(d) != keys {
			b.Fatalf("Dirty = %d", len(d))
		}
	}
}

// The block of a slice that has just closed is still the buffer's until the caller takes it with
// Finished: a reader of the measures of that slice finds it with Pending, and no longer once taken.
func TestBufferPendingBlocksAreReadUntilTaken(t *testing.T) {
	b := NewBuffer(300, 86400)
	day := int64(1793000000) / 86400 * 86400
	b.Add("a", day+86100, 7)    // 23:55
	b.Add("b", day+86100, 9)    // another key
	b.Add("a", day+86400+60, 8) // the next day closes the slice of a
	if got, ok := b.Get("a"); !ok || got.Start != day+86400 {
		t.Fatalf("the block in progress: %+v", got)
	}
	pend := b.Pending([]string{"a", "b", "c"})
	if len(pend) != 1 || len(pend["a"]) != 1 {
		t.Fatalf("pending: %v", pend)
	}
	if v, ok := pend["a"][0].At(day + 86100); !ok || v != 7 {
		t.Errorf("the closed slice: %v %v", v, ok)
	}
	if got := b.Finished(); len(got) != 1 {
		t.Fatalf("finished: %d", len(got))
	}
	if pend := b.Pending([]string{"a"}); len(pend) != 0 {
		t.Errorf("a block taken is no longer pending: %v", pend)
	}
	// A write that failed gives it back.
	b.Restore([]Keyed{{Key: "a", Data: Encode(day, 300, append(missingSlice(287), 7)), Start: day}})
	if pend := b.Pending([]string{"a"}); len(pend["a"]) != 1 {
		t.Errorf("a block given back: %v", pend)
	}
}

// PendingUnder gives the pending blocks of the keys of a prefix, oldest first, and does not decode the
// others: at a change of hour every key of the cluster closes at once.
func TestBufferPendingUnderTestsTheKeyBeforeItDecodes(t *testing.T) {
	b := NewBuffer(300, 86400)
	day := int64(1793000000) / 86400 * 86400
	for _, key := range []string{"t/0", "t/1", "u/0"} {
		b.Add(key, day+86100, 7)
		b.Add(key, day+86400+60, 8) // closes the slice of the day
	}
	for i := range b.finished {
		if b.finished[i].Key == "u/0" {
			b.finished[i].Data = []byte{0xff} // a block that cannot be decoded: it must not be touched
		}
	}
	got := b.PendingUnder("t/")
	if len(got) != 2 || got[0].Key != "t/0" || got[1].Key != "t/1" {
		t.Fatalf("pending under t/: %v", got)
	}
	if v, ok := got[0].At(day + 86100); !ok || v != 7 {
		t.Errorf("the closed slice: %v %v", v, ok)
	}
	if got := b.PendingUnder("none/"); len(got) != 0 {
		t.Errorf("no key: %v", got)
	}
}

// A block taken with Finished and held while it is written is still pending, before the ones that
// closed since, until Release.
func TestBufferHeldBlocksArePendingUntilReleased(t *testing.T) {
	b := NewBuffer(300, 86400)
	day := int64(1793000000) / 86400 * 86400
	b.Add("a", day+86100, 7)
	b.Add("a", day+86400+60, 8)
	taken := b.Finished()
	b.Hold(taken)
	if pend := b.Pending([]string{"a"}); len(pend["a"]) != 1 {
		t.Fatalf("a block being written: %v", pend)
	}
	b.Add("a", day+2*86400+60, 9) // the next slice closes while the first is written
	got := b.PendingUnder("a")
	if len(got) != 2 || got[0].Start != day || got[1].Start != day+86400 {
		t.Fatalf("pending in time order: %+v", got)
	}
	b.Release()
	if got := b.PendingUnder("a"); len(got) != 1 {
		t.Errorf("after the release only the slice closed since stays: %d", len(got))
	}
}

func TestBufferSweep(t *testing.T) {
	b := NewBuffer(60, 3600)
	// "old" is flushed (clean) in the hour 0, "dirty" has a measure not flushed, "closed" closed its hour 0.
	b.Add("old", 100, 1)
	b.Add("dirty", 100, 2)
	b.Add("closed", 100, 3)
	b.Add("closed", 3700, 4) // closes the block of hour 0, opens hour 1
	b.Dirty()
	b.Add("dirty", 200, 5)
	b.Add("fresh", 3700, 6)
	if n := b.Sweep(3600); n != 1 {
		t.Fatalf("Sweep = %d, want only old", n)
	}
	keys := b.Keys()
	sort.Strings(keys)
	if fmt.Sprint(keys) != "[closed dirty fresh]" {
		t.Fatalf("keys after Sweep = %v", keys)
	}
	if _, _, ok := b.Last("old"); ok {
		t.Fatal("old is still there")
	}
	if p := b.Pending([]string{"closed"}); len(p["closed"]) != 1 {
		t.Fatalf("the closed block must stay, got %v", p)
	}
	if got := b.Finished(); len(got) != 1 || got[0].Key != "closed" {
		t.Fatalf("Finished = %v", got)
	}
	// A key that comes back starts a new entry.
	if !b.Add("old", 7300, 9) {
		t.Fatal("old must be accepted again")
	}
	if _, v, ok := b.Last("old"); !ok || v != 9 {
		t.Fatalf("old = %v %v", v, ok)
	}
}

// EachSince gives the measures of the block in progress that Get gives, from the date asked, and where the block starts.
func TestEachSinceGivesTheMeasuresOfTheBlockInProgress(t *testing.T) {
	b := NewBuffer(15, 3600)
	b.Add("k", 3600+15, 100)
	b.Add("k", 3600+45, 90) // a fall
	b.Add("k", 3600+60, 400)
	var got [][2]int64
	start, ok := b.EachSince("k", 3600+30, func(at, v int64) { got = append(got, [2]int64{at, v}) })
	if !ok || start != 3600 || len(got) != 2 || got[0] != [2]int64{3645, 90} || got[1] != [2]int64{3660, 400} {
		t.Errorf("EachSince = %v from %d (%v), want [{3645 90} {3660 400}] from 3600", got, start, ok)
	}
	if _, ok := b.EachSince("absent", 0, func(int64, int64) { t.Error("called") }); ok {
		t.Error("a key without a block is said to have one")
	}
}

func TestKeptBlocksAreReadableUntilTheirSliceIsForgotten(t *testing.T) {
	b := NewBuffer(15, 3600)
	b.Add("k", 100, 5)
	b.Add("k", 3700, 6)
	closed := b.Finished()
	if len(b.Kept("k")) != 0 {
		t.Fatal("nothing kept yet")
	}
	before := b.Bytes()
	b.Keep(closed)
	if got := b.Kept("k"); len(got) != 1 {
		t.Fatalf("kept %d blocks, want 1", len(got))
	} else if v, ok := got[0].At(90); !ok || v != 5 {
		t.Fatalf("kept block at 90: %d %v", v, ok)
	}
	if b.Bytes() <= before {
		t.Error("kept blocks do not count in Bytes")
	}
	b.Forget(3599)
	if len(b.Kept("k")) != 1 {
		t.Error("forgotten too early")
	}
	b.Forget(3600)
	if len(b.Kept("k")) != 0 || b.Bytes() != before {
		t.Error("still kept after Forget")
	}
}

// Unholding everything leaves no array behind: the old one is not kept until the next Hold.
func TestUnholdOfEverythingKeepsNoArray(t *testing.T) {
	b := NewBuffer(300, 86400)
	day := int64(1793000000) / 86400 * 86400
	b.Add("a", day+86100, 7)
	b.Add("a", day+86400+60, 8)
	taken := b.Finished()
	b.Hold(taken)
	b.Unhold(taken)
	if b.writing != nil {
		t.Errorf("writing is %d long with capacity %d, want nil", len(b.writing), cap(b.writing))
	}
}
