package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// BenchmarkClientSeen measures what an hourly write and a start cost at the bounds of the plan: 20 000 addresses and
// 500 names in each of 200 groups (120 000 rows), one transaction. A measure, not a threshold: it reports the time of
// the first write (every row new), of an hourly write (every row changed, the worst case), of a start (the whole table
// moved and rewritten), and the growth of marks.db with its journal.
func BenchmarkClientSeen(b *testing.B) {
	ctx := context.Background()
	for range b.N {
		dir := b.TempDir()
		clk := clock.NewManual(time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC))
		h, err := OpenHistory(ctx, dir, "c", clk, config.Retention{})
		if err != nil {
			b.Fatal(err)
		}
		at := clk.Now().UnixMilli()
		var rows []ClientSeen
		for i := 0; i < 20000; i++ {
			rows = append(rows, ClientSeen{Kind: ClientKindHost, Name: fmt.Sprintf("10.%d.%d.%d", i>>16, (i>>8)&255, i&255), FirstMs: at, LastMs: at, JudgedMs: at, Days: 3, Grps: `["g001","g002","g003"]`})
		}
		for g := 0; g < 200; g++ {
			grp := fmt.Sprintf("group-%03d", g)
			rows = append(rows, ClientSeen{Kind: ClientKindSince, Grp: grp, FirstMs: at, LastMs: at, JudgedMs: at})
			for i := 0; i < 500; i++ {
				rows = append(rows, ClientSeen{Kind: ClientKindClient, Grp: grp, Name: fmt.Sprintf("payments-ledger-writer-%d", i), FirstMs: at, LastMs: at, JudgedMs: at, Days: 3, GapMaxMs: 60000})
			}
		}
		size := func() int64 {
			var n int64
			for _, f := range []string{"marks.db", "marks.db-wal", "marks.db-journal"} {
				if st, err := os.Stat(dir + "/clusters/c/" + f); err == nil {
					n += st.Size()
				}
			}
			return n
		}
		t0 := time.Now()
		if err := h.PutClientSeen(ctx, rows, nil); err != nil {
			b.Fatal(err)
		}
		first := time.Since(t0)
		s0 := size()
		clk.Advance(time.Hour)
		for i := range rows {
			rows[i].LastMs += 3_600_000
			rows[i].JudgedMs += 3_600_000
		}
		t0 = time.Now()
		if err := h.PutClientSeen(ctx, rows, nil); err != nil {
			b.Fatal(err)
		}
		hourly := time.Since(t0)
		grow := size() - s0
		b.Logf("marks.db with its journal: %d bytes after the first write, %d after the hourly one", s0, size())
		h.Close()
		clk.Advance(3 * time.Hour)
		h, err = OpenHistory(ctx, dir, "c", clk, config.Retention{})
		if err != nil {
			b.Fatal(err)
		}
		t0 = time.Now()
		got, err := h.LoadClientSeen(ctx)
		if err != nil {
			b.Fatal(err)
		}
		start := time.Since(t0)
		t0 = time.Now()
		if err := h.PutClientSeen(ctx, got, nil); err != nil {
			b.Fatal(err)
		}
		rewrite := time.Since(t0)
		h.Close()
		b.Logf("%d rows: first write %v, hourly write (all changed) %v, marks.db growth of that write %d bytes, start (load and shift) %v, rewrite of the whole table %v", len(rows), first, hourly, grow, start, rewrite)
	}
}
