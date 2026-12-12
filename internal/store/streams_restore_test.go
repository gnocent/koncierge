package store

import (
	"context"
	"testing"
)

func TestStreamsRestoreWriteConcludeBoundAndPurge(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	line := StreamsRestore{Cluster: "c", App: "a", Receiver: "i1", FromMs: 1000, Verdict: "open"}
	if err := st.SaveStreamsRestores(ctx, []StreamsRestore{line}); err != nil {
		t.Fatal(err)
	}
	line.ToMs, line.Bytes, line.Partitions, line.Verdict = 9000, 5, 2, "kept"
	if err := st.SaveStreamsRestores(ctx, []StreamsRestore{line}); err != nil {
		t.Fatal(err)
	}
	got, err := st.StreamsRestores(ctx, "c", "a")
	if err != nil || len(got) != 1 || got[0].Verdict != "kept" || got[0].ToMs != 9000 {
		t.Fatalf("%+v %v", got, err)
	}
	if err := st.SaveStreamsRestores(ctx, []StreamsRestore{{Cluster: "c", App: "a", Receiver: "i1", FromMs: 2000, Verdict: "nope"}}); err == nil {
		t.Fatal("an unknown verdict is refused")
	}
	var many []StreamsRestore
	for i := 0; i < 80; i++ {
		many = append(many, StreamsRestore{Cluster: "c", App: "b", Receiver: "i", FromMs: int64(10_000 + i), Verdict: "short"})
	}
	if err := st.SaveStreamsRestores(ctx, many); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.StreamsRestores(ctx, "c", "b"); len(got) != StreamsRestoreKeep || got[0].FromMs != 10_079 {
		t.Fatalf("%d lines, first %+v", len(got), got[0])
	}
	if got, _ = st.StreamsRestores(ctx, "c", "a"); len(got) != 1 {
		t.Fatalf("the other application is kept: %+v", got)
	}
	if err := st.PurgeStreamsRestores(ctx, StreamsRestoreAgeMs+10_040); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.StreamsRestores(ctx, "c", "b"); len(got) != 40 {
		t.Fatalf("purge left %d", len(got))
	}
}

// The purge at the count of lines keeps the restorations that were kept, however old.
func TestStreamsRestoreTheCountPurgeKeepsTheKeptLines(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	lines := []StreamsRestore{{Cluster: "c", App: "a", Receiver: "i", FromMs: 1, ToMs: 9, Verdict: "kept"}}
	for i := 0; i < StreamsRestoreKeep+5; i++ {
		lines = append(lines, StreamsRestore{Cluster: "c", App: "a", Receiver: "i", FromMs: int64(100 + i), Verdict: "short"})
	}
	if err := st.SaveStreamsRestores(ctx, lines); err != nil {
		t.Fatal(err)
	}
	got, _ := st.StreamsRestores(ctx, "c", "a")
	if len(got) != StreamsRestoreKeep+1 || got[len(got)-1].Verdict != "kept" {
		t.Fatalf("%d lines, last %+v", len(got), got[len(got)-1])
	}
}

// The lines that say kept are bounded apart, to the newest StreamsRestoreKeep.
func TestStreamsRestoreTheKeptLinesAreBoundedApart(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	var lines []StreamsRestore
	for i := 0; i < StreamsRestoreKeep+10; i++ {
		lines = append(lines, StreamsRestore{Cluster: "c", App: "a", Receiver: "i", FromMs: int64(i + 1), ToMs: 9, Verdict: "kept"})
	}
	if err := st.SaveStreamsRestores(ctx, lines); err != nil {
		t.Fatal(err)
	}
	got, _ := st.StreamsRestores(ctx, "c", "a")
	if len(got) != StreamsRestoreKeep || got[len(got)-1].FromMs != 11 {
		t.Fatalf("%d lines, oldest %+v", len(got), got[len(got)-1])
	}
}
