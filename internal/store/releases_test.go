package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestReleasesAreWrittenReadAndPurged(t *testing.T) {
	ctx := context.Background()
	st := openOps(t)
	add := func(c string, b int32, from int64, line, patch string) {
		t.Helper()
		if err := st.AddRelease(ctx, BrokerRelease{Cluster: c, Broker: b, From: from, Line: line, Patch: patch, Source: ReleaseFromAgent}); err != nil {
			t.Fatal(err)
		}
	}
	add("c", 1, 100, "3.9", "")
	add("c", 1, 300, "4.0", "4.0.2")
	add("c", 2, 100, "3.9", "3.9.1")
	add("other", 1, 100, "3.8", "")

	last, err := st.LastReleases(ctx, "c")
	if err != nil || len(last) != 2 || last[1].Line != "4.0" || last[1].From != 300 || last[2].Patch != "3.9.1" {
		t.Fatalf("last %+v, %v", last, err)
	}
	// [200, 250]: the row of 100 still holds for broker 1; [200, 300]: both rows of broker 1.
	got, err := st.Releases(ctx, "c", 200, 250)
	if err != nil || len(got) != 2 || got[0].From != 100 || got[1].Broker != 2 {
		t.Fatalf("window 200-250: %+v, %v", got, err)
	}
	if got, _ = st.Releases(ctx, "c", 200, 300); len(got) != 3 {
		t.Fatalf("window 200-300: %+v", got)
	}
	if got, _ = st.Releases(ctx, "c", 301, 0); len(got) != 2 || got[0].Line != "4.0" {
		t.Fatalf("window after the change: %+v", got)
	}

	// A first reading learns its patch without a new span; a broker without a row is left alone.
	if err := st.CompleteRelease(ctx, "c", 1, "4.0", "4.0.1", ReleaseFromAgent); err != nil {
		t.Fatal(err)
	}
	if err := st.CompleteRelease(ctx, "c", 9, "4.0", "4.0.1", ReleaseFromAgent); err != nil {
		t.Fatal(err)
	}
	if last, _ = st.LastReleases(ctx, "c"); last[1].Patch != "4.0.1" || len(last) != 2 {
		t.Fatalf("completed %+v", last)
	}

	// The purge drops the spans that ended before the date, never the last row of a broker, never another cluster.
	if n, err := st.PurgeReleases(ctx, "c", 250); err != nil || n != 0 {
		t.Fatalf("purge 250: %d, %v", n, err)
	}
	if n, err := st.PurgeReleases(ctx, "c", 300); err != nil || n != 0 {
		t.Fatalf("purge 300 (the span ends at 300): %d, %v", n, err)
	}
	if n, err := st.PurgeReleases(ctx, "c", 400); err != nil || n != 1 {
		t.Fatalf("purge 400: %d, %v", n, err)
	}
	if got, _ = st.Releases(ctx, "c", 0, 0); len(got) != 2 {
		t.Fatalf("after the purge: %+v", got)
	}
	if got, _ = st.Releases(ctx, "other", 0, 0); len(got) != 1 {
		t.Fatalf("other cluster: %+v", got)
	}
}

// A base of before the step migrates and gets the table.
func TestReleaseSchemaOnAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(5000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if last, err := st.LastReleases(ctx, "c"); err != nil || len(last) != 0 {
		t.Fatalf("%v %v", last, err)
	}
}
