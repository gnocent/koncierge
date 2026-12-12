package collector

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// marksTemplate gives what a partition remembers after cycles readings, a cycle apart, whose end
// grows by rate messages each time (none: a quiet partition).
func marksTemplate(cycles int, cycle time.Duration, rate int64) marks {
	var m marks
	at, end := start.UnixMilli(), int64(0)
	for range cycles {
		end += rate
		m = m.observe(end, at, at+300+rand.Int64N(200))
		at += cycle.Milliseconds() + rand.Int64N(2000) - 1000
	}
	return m
}

// marksEstate makes the memory of 100,000 partitions (25,000 topics of four), each with the marks of a
// partition of its own rate, from a few messages a cycle to 500.
func marksEstate(cycles int, cycle time.Duration, active bool) (map[string]*topicMarks, int) {
	templates := make([]marks, 500)
	for i := range templates {
		rate := int64(0)
		if active {
			rate = int64(i + 1)
		}
		templates[i] = marksTemplate(cycles, cycle, rate)
	}
	ends := make(map[string]*topicMarks, 25_000)
	total := 0
	for i := range 25_000 {
		parts := make(map[int32]marks, 4)
		for p := range int32(4) {
			n := i*4 + int(p)
			m := slices.Clone(templates[n%len(templates)])
			base := int64(n) * 1_000_003
			for j := range m {
				m[j].end += base
			}
			parts[p] = m
			total += len(m)
		}
		ends[fmt.Sprintf("team-%05d.events", i)] = &topicMarks{seen: 1, parts: parts}
	}
	return ends, total
}

func fileBytes(pattern string) int64 {
	files, _ := filepath.Glob(pattern)
	var n int64
	for _, f := range files {
		if info, err := os.Stat(f); err == nil {
			n += info.Size()
		}
	}
	return n
}

// TestMarksWriteCost is what a write of the end marks costs at 100,000 partitions, on a disk of
// this machine: the encoding (during which the collection cannot add a reading: it holds the read
// lock of the buffers), the row of marks.db written whole, the files that SQLite leaves, the reading
// back at a restart. The marks are those of partitions read every 30 s, quiet or moving, from one
// hour to the fortnight at which they are all full.
//
//	KONCIERGE_LOAD=1 go test -run TestMarksWriteCost -v -timeout 30m ./internal/collector/
//
// KONCIERGE_MARKS_DIR puts marks.db elsewhere than in a temporary directory.
func TestMarksWriteCost(t *testing.T) {
	if os.Getenv("KONCIERGE_LOAD") == "" {
		t.Skip("KONCIERGE_LOAD not set")
	}
	ctx := context.Background()
	cfg := loadConfig("large")
	const cycle = 30 * time.Second
	for _, tc := range []struct {
		name   string
		cycles int
		active bool
	}{
		{"quiet partitions", 2 * 24 * 120, false},
		{"moving, 1 hour of readings", 120, true},
		{"moving, 24 hours", 24 * 120, true},
		{"moving, 15 days (the memory is full)", 15 * 24 * 120, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := os.Getenv("KONCIERGE_MARKS_DIR")
			if dir == "" {
				dir = t.TempDir()
			} else {
				dir = filepath.Join(dir, fmt.Sprint(time.Now().UnixNano()))
				defer os.RemoveAll(dir)
			}
			ends, total := marksEstate(tc.cycles, cycle, tc.active)
			hist, err := store.OpenHistory(ctx, dir, "marks", clock.NewManual(start), cfg.Retention)
			if err != nil {
				t.Fatal(err)
			}
			defer hist.Close()
			pattern := filepath.Join(hist.Dir(), "marks.db*")

			var encodes []time.Duration
			var data []byte
			for range 3 {
				b := time.Now()
				data = encodeEnds(ends)
				encodes = append(encodes, time.Since(b))
			}
			var puts []time.Duration
			for i := range 6 { // the first creates the row, the next replace it, as the hourly writes do
				b := time.Now()
				if err := hist.PutMarks(ctx, data); err != nil {
					t.Fatal(err)
				}
				puts = append(puts, time.Since(b))
				if i == 0 {
					t.Logf("fact: marks %q: after the first write, marks.db and its journal hold %.1f MiB", tc.name, float64(fileBytes(pattern))/(1<<20))
				}
			}
			var held runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&held)
			b := time.Now()
			back, err := decodeEnds(data)
			decode := time.Since(b)
			if err != nil || len(back) != len(ends) {
				t.Fatalf("read back: %d topics, %v", len(back), err)
			}
			mib := float64(len(data)) / (1 << 20)
			t.Logf("fact: marks %q: %d marks for 100,000 partitions (%.1f each), %.1f MiB written whole; encoding %s (the buffers are read-locked that long); "+
				"write into marks.db %s the first time, then %s at best, %s at worst; the files after 6 writes %.1f MiB; reading back at a restart %s; memory held by the marks %d MiB",
				tc.name, total, float64(total)/100_000, mib, slices.Min(encodes).Round(time.Millisecond),
				puts[0].Round(time.Millisecond), slices.Min(puts[1:]).Round(time.Millisecond), slices.Max(puts[1:]).Round(time.Millisecond),
				float64(fileBytes(pattern))/(1<<20), decode.Round(time.Millisecond), held.HeapAlloc>>20)
			t.Logf("fact: marks %q: handed to SQLite a day: %.1f GiB hourly (24 writes), %.1f GiB at one write every 5 minutes (288)", tc.name, 24*mib/1024, 288*mib/1024)
			runtime.KeepAlive(ends)
		})
	}
}
