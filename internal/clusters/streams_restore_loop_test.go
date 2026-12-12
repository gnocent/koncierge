package clusters

import (
	"sync/atomic"
	"testing"

	"koncierge/internal/store"
	"koncierge/internal/streams"
)

func TestStreamsRestoreLinesOpenConcludeAndResumeAfterARestart(t *testing.T) {
	starts := []streamsStart{{Receiver: "h1", At: 1000}, {Receiver: "h2", At: 2000}}
	calls := 0
	verdict := streams.VerdictOpen
	judge := func(st streamsStart) streams.Restore {
		calls++
		return streams.Restore{Receiver: st.Receiver, From: st.At, Verdict: verdict, Partitions: 1}
	}
	now := 3 * tDay
	// first pass: both start open
	lines := streamsRestoreLines("c", "app", starts, nil, judge, now, 99)
	if len(lines) != 2 || lines[0].Verdict != streams.VerdictOpen {
		t.Fatalf("lines: %+v", lines)
	}
	// after a restart: the store holds the open lines; they are judged again and concluded
	verdict = streams.VerdictKept
	lines = streamsRestoreLines("c", "app", starts, lines, judge, now, 99)
	if len(lines) != 2 || lines[0].Verdict != streams.VerdictKept {
		t.Fatalf("an open line is read again and concluded: %+v", lines)
	}
	// concluded: left alone
	before := calls
	if again := streamsRestoreLines("c", "app", starts, lines, judge, now, 99); len(again) != 0 || calls != before {
		t.Fatalf("a concluded line is not judged again: %+v", again)
	}
}

func TestStreamsRestoreLinesAnOpenLineWhosePositionsAreGoneSaysGapNeverADuration(t *testing.T) {
	old := store.StreamsRestore{Cluster: "c", App: "app", Receiver: "h1", FromMs: 1000, Verdict: streams.VerdictOpen}
	now := 10 * tDay
	lines := streamsRestoreLines("c", "app", nil, []store.StreamsRestore{old}, nil, now, 99)
	if len(lines) != 1 || lines[0].Verdict != streams.VerdictGap || lines[0].ToMs != 0 {
		t.Fatalf("lines: %+v", lines)
	}
	young := old
	young.FromMs = now - tMin
	if l := streamsRestoreLines("c", "app", nil, []store.StreamsRestore{young}, nil, now, 99); len(l) != 0 {
		t.Fatalf("a young open line waits: %+v", l)
	}
}

func TestStreamsRestoreLinesTheBytesAreThoseOfTheJudgement(t *testing.T) {
	starts := []streamsStart{{Receiver: "h1", At: 1000}}
	open := store.StreamsRestore{Cluster: "c", App: "app", Receiver: "h1", FromMs: 1000, Bytes: 500, Partitions: 1, Verdict: streams.VerdictOpen}
	judge := func(st streamsStart) streams.Restore {
		return streams.Restore{Receiver: st.Receiver, From: st.At, To: 5000, Bytes: 900, Partitions: 1, Verdict: streams.VerdictKept}
	}
	lines := streamsRestoreLines("c", "app", starts, []store.StreamsRestore{open}, judge, 3*tDay, 99)
	if len(lines) != 1 || lines[0].Bytes != 900 || lines[0].Verdict != streams.VerdictKept {
		t.Fatalf("the bytes are those of the judgement, not of the opening: %+v", lines)
	}
}

func TestStreamsRestoreLinesAPassJudgesAtMostItsBudgetTheMostRecentFirst(t *testing.T) {
	var starts []streamsStart
	for i := int64(1); i <= 5; i++ {
		starts = append(starts, streamsStart{Receiver: "h", At: i * 1000})
	}
	var judged []int64
	judge := func(st streamsStart) streams.Restore {
		judged = append(judged, st.At)
		return streams.Restore{Receiver: st.Receiver, From: st.At, Verdict: streams.VerdictKept}
	}
	lines := streamsRestoreLines("c", "app", starts, nil, judge, 3*tDay, 2)
	if len(judged) != 2 || len(lines) != 2 || judged[0] != 4000 || judged[1] != 5000 {
		t.Fatalf("two judged, the most recent: %v %+v", judged, lines)
	}
	judged = nil
	rest := streamsRestoreLines("c", "app", starts, lines, judge, 3*tDay, 2)
	if len(judged) != 2 || len(rest) != 2 {
		t.Fatalf("the next pass judges the next ones, not the concluded: %v", judged)
	}
}

func TestStreamsWindowOfKeepsTheSamplesOfOneStart(t *testing.T) {
	pos := map[string][]streams.Sample{"in/0": {{At: 1000}, {At: 2000}, {At: 3000}}}
	got := streamsWindowOf(pos, 2000, 3000)["in/0"]
	if len(got) != 2 || got[0].At != 2000 {
		t.Fatalf("window: %+v", got)
	}
}

// The starts older than the fiftieth line are the purged ones: they are not judged again.
func TestStreamsStartsKeptIgnoresTheStartsOlderThanTheFiftiethLine(t *testing.T) {
	var existing []store.StreamsRestore
	for i := 0; i < store.StreamsRestoreKeep; i++ {
		existing = append(existing, store.StreamsRestore{Receiver: "i", FromMs: int64(1000 - i)})
	}
	starts := []streamsStart{{Receiver: "i", At: 900}, {Receiver: "i", At: 951}, {Receiver: "i", At: 2000}}
	if got := streamsStartsKept(starts, existing); len(got) != 2 || got[0].At != 951 {
		t.Fatalf("starts: %+v", got)
	}
	if got := streamsStartsKept(starts, existing[:10]); len(got) != 3 {
		t.Fatalf("under the count nothing is dropped: %+v", got)
	}
}

// The next pass goes on from the application where the budget stopped: all are visited, from there.
func TestStreamsRestoreAppRotatesFromWhereThePassStopped(t *testing.T) {
	var got []int
	for j := 0; j < 3; j++ {
		got = append(got, streamsRestoreApp(3, 2, j))
	}
	if got[0] != 2 || got[1] != 0 || got[2] != 1 {
		t.Fatalf("order: %v", got)
	}
}

// An open line that the judgement finds the same is not written again; one that changed is.
func TestStreamsRestoreLinesWritesOnlyWhatChanges(t *testing.T) {
	starts := []streamsStart{{Receiver: "h1", At: 1000}}
	to := int64(0)
	judge := func(st streamsStart) streams.Restore {
		return streams.Restore{Receiver: st.Receiver, From: st.At, To: to, Verdict: streams.VerdictOpen, Partitions: 1}
	}
	first := streamsRestoreLines("c", "app", starts, nil, judge, tDay, 99)
	if again := streamsRestoreLines("c", "app", starts, first, judge, tDay, 99); len(again) != 0 {
		t.Fatalf("the same line is not written again: %+v", again)
	}
	to = 5000
	if again := streamsRestoreLines("c", "app", starts, first, judge, tDay, 99); len(again) != 1 || again[0].ToMs != 5000 {
		t.Fatalf("a line that moved is written: %+v", again)
	}
}

// Two applications, the first uses the whole budget: the second is served first by the next pass, and the first is not
// starved after it.
func TestStreamsRestoreRotateServesTheSecondApplicationAtTheNextPass(t *testing.T) {
	var from atomic.Int64
	var visited []int
	visit := func(i, budget int) int {
		visited = append(visited, i)
		return budget // the whole of what is left
	}
	streamsRestoreRotate(2, &from, 20, visit)
	if len(visited) != 1 || visited[0] != 0 || from.Load() != 1 {
		t.Fatalf("pass 1: visited %v, next from %d", visited, from.Load())
	}
	visited = nil
	streamsRestoreRotate(2, &from, 20, visit)
	if len(visited) != 1 || visited[0] != 1 || from.Load() != 0 {
		t.Fatalf("pass 2: visited %v, next from %d", visited, from.Load())
	}
}

// The last application used up the budget: the next pass starts with it, it is not forgotten at the end of the round.
func TestStreamsRestoreRotateStartsAgainWithTheLastApplicationThatUsedTheBudget(t *testing.T) {
	var from atomic.Int64
	used := []int{5, 5, 10}
	streamsRestoreRotate(3, &from, 20, func(i, budget int) int { return used[i] })
	if from.Load() != 2 {
		t.Fatalf("next from %d", from.Load())
	}
}

// The starts with no line are judged before the open ones, then the most recent first.
func TestStreamsRestoreToJudgeStartsWithoutLineBeforeTheOpenOnes(t *testing.T) {
	starts := []streamsStart{{Receiver: "a", At: 3000}, {Receiver: "a", At: 2000}, {Receiver: "a", At: 1000}}
	existing := []store.StreamsRestore{{Receiver: "a", FromMs: 3000, Verdict: streams.VerdictOpen}}
	got := streamsRestoreToJudge(starts, existing, 2)
	if len(got) != 2 || got[0].At != 2000 || got[1].At != 1000 {
		t.Fatalf("%+v", got)
	}
	if got = streamsRestoreToJudge(starts, existing, 3); got[2].At != 3000 {
		t.Fatalf("%+v", got)
	}
}

// A start as old as the oldest line kept, with no line, is dropped; with a line, it stays.
func TestStreamsStartsKeptDropsTheStartAtTheOldestLineWithoutLine(t *testing.T) {
	var existing []store.StreamsRestore
	for i := 0; i < store.StreamsRestoreKeep; i++ {
		existing = append(existing, store.StreamsRestore{Receiver: "i", FromMs: int64(1000 - i)})
	}
	oldest := existing[store.StreamsRestoreKeep-1].FromMs
	got := streamsStartsKept([]streamsStart{{Receiver: "j", At: oldest}, {Receiver: "i", At: oldest}}, existing)
	if len(got) != 1 || got[0].Receiver != "i" {
		t.Fatalf("%+v", got)
	}
}

// A pass made during a delay of the collection reads up to the last capture, not up to now: the restoration stays open.
func TestStreamsReadToStopsAtTheLastCaptureThatRead(t *testing.T) {
	const at = int64(1_000_000)
	if got := streamsReadTo(at+streamsRestoreWindowMs+5, at); got != at+streamsRestoreWindowMs {
		t.Fatalf("the window: %d", got)
	}
	if got := streamsReadTo(at+3_000, at); got != at+3_000 {
		t.Fatalf("the last capture: %d", got)
	}
}

// With no capture that read the cluster known, nothing is read after the start: the line stays open.
func TestStreamsReadToWithNoKnownCaptureIsTheStart(t *testing.T) {
	const at = int64(1_000_000)
	if got := streamsReadTo(0, at); got != at {
		t.Fatalf("no capture known: %d, want %d", got, at)
	}
}
