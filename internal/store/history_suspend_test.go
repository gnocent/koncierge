package store

import (
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

// methodKind says what a method of History does to the files.
type methodKind string

const (
	kindRead  methodKind = "read"  // reads the files, or none: unchanged while the history is suspended
	kindWrite methodKind = "write" // writes a file: says ErrSuspended while the history is suspended
	// kindLifecycle opens and closes the history, or suspends it: Close must still work suspended, to release
	// the files at the stop (closing the last connection of a database folds its WAL back, it stores nothing new).
	kindLifecycle methodKind = "lifecycle"
)

// historyMethods classifies each exported method of *History. A method that is not here fails
// TestEveryHistoryMethodIsClassified: a write added later cannot forget the lock of the suspension.
var historyMethods = map[string]methodKind{
	"Behind":                 kindRead,
	"BrokerConfigs":          kindRead,
	"Captures":               kindRead,
	"OpenIssue":              kindWrite,
	"CloseIssue":             kindWrite,
	"CloseAllOpen":           kindWrite,
	"CarryIssues":            kindWrite,
	"MarkIssueRun":           kindWrite,
	"OpenIssues":             kindRead,
	"RunStartedIn":           kindRead,
	"IssueLevels":            kindRead,
	"Close":                  kindLifecycle,
	"Compact":                kindWrite,
	"ConnectReadOf":          kindRead,
	"ConnectStateOf":         kindRead,
	"ConnectStates":          kindRead,
	"CountEventsBySubject":   kindRead,
	"CountEvents":            kindRead,
	"CountEventFacts":        kindRead,
	"CountEventColumns":      kindRead,
	"DeleteConnectState":     kindWrite,
	"OldestEvent":            kindRead,
	"PutConnectStates":       kindWrite,
	"DeclareGap":             kindLifecycle, // keeps a request in memory, served by the next line stored
	"Dir":                    kindRead,
	"EachSeriesBlock":        kindRead,
	"EachSeriesBlockUnder":   kindRead,
	"CountEventObjects":      kindRead,
	"EventCells":             kindRead,
	"FollowedRestart":        kindRead,
	"EventGroups":            kindRead,
	"FirstCapture":           kindRead,
	"FirstCaptureRead":       kindRead,
	"FirstCaptureQuiet":      kindRead,
	"JournalSince":           kindRead,
	"GroupMembersOver":       kindRead,
	"GroupsSeen":             kindRead,
	"InternalTopicLives":     kindRead,
	"DeleteLastActivity":     kindWrite,
	"EventTally":             kindRead,
	"NewestStamps":           kindRead,
	"PutNewestStamps":        kindWrite,
	"Events":                 kindRead,
	"EventsAfter":            kindRead,
	"GetSeries":              kindRead,
	"Ingest":                 kindWrite,
	"IngestWith":             kindWrite,
	"JournalStart":           kindRead,
	"KafkaID":                kindRead,
	"KnownBrokers":           kindRead,
	"StaleSpans":             kindRead,
	"LastCapture":            kindRead,
	"LastGroups":             kindRead,
	"LastActivity":           kindRead,
	"LastEvent":              kindRead,
	"LastReadCapture":        kindRead,
	"GroupActive":            kindRead,
	"Marks":                  kindRead,
	"MetaResume":             kindRead,
	"PartitionHistory":       kindRead,
	"TopicPartitionHistory":  kindRead,
	"Probe":                  kindWrite,
	"PruneSeries":            kindWrite,
	"PutGroupActive":         kindWrite,
	"PutLastActivity":        kindWrite,
	"PutMarks":               kindWrite,
	"PutSeries":              kindWrite,
	"RebalanceCounts":        kindRead,
	"RebalanceDates":         kindRead,
	"GroupHolders":           kindRead,
	"RecordEvent":            kindWrite,
	"RecordEvents":           kindWrite,
	"RecordFailure":          kindWrite,
	"Resume":                 kindLifecycle,
	"Retention":              kindWrite,
	"SearchEvents":           kindRead,
	"SearchEventsBudget":     kindRead,
	"SeriesBlocks":           kindRead,
	"SeriesKeys":             kindRead,
	"SeriesSlices":           kindRead,
	"SeriesSlicesOf":         kindRead,
	"SetGapOver":             kindRead, // keeps a number in memory
	"CaptureAt":              kindRead,
	"CloseAbsent":            kindWrite,
	"StateAt":                kindRead,
	"Suspend":                kindLifecycle,
	"Suspended":              kindRead,
	"Timeline":               kindRead,
	"Weeks":                  kindRead,
	"PutSchemaFollow":        kindWrite,
	"PutSchemaSubjectStates": kindWrite,
	"SchemaChanges":          kindRead,
	"SchemaLastChanges":      kindRead,
	"CanRecordEvents":        kindRead,
	"SchemaFollow":           kindRead,
	"SchemaSubjectStates":    kindRead,
	"UpsertSchemaChange":     kindWrite,
	"LoadClientSeen":         kindWrite, // reads, and renews the instant of the write in the same transaction
	"PutClientSeen":          kindWrite,
}

func TestEveryHistoryMethodIsClassified(t *testing.T) {
	typ := reflect.TypeOf(&History{})
	seen := map[string]bool{}
	for i := range typ.NumMethod() {
		name := typ.Method(i).Name
		seen[name] = true
		if _, ok := historyMethods[name]; !ok {
			t.Errorf("(*History).%s is not in historyMethods: say whether it reads or writes, and a write must begin with h.writing()", name)
		}
	}
	for name := range historyMethods {
		if !seen[name] {
			t.Errorf("historyMethods lists %s, which (*History) does not have", name)
		}
	}
}

// writeCalls calls each write with arguments that would have it write something, and readCalls each read.
// The table of historyMethods and these two agree, or TestSuspendedCallsMatchTheClassification fails.
var writeCalls = map[string]func(e *henv) error{
	"Ingest": func(e *henv) error {
		_, _, err := e.h.Ingest(e.ctx, next(baseTopo(hist0.UnixMilli()), 8*24*time.Hour), CaptureOK, time.Second)
		return err
	},
	"IngestWith": func(e *henv) error {
		_, _, err := e.h.IngestWith(e.ctx, next(baseTopo(hist0.UnixMilli()), 8*24*time.Hour), CaptureOK, time.Second, nil)
		return err
	},
	"CloseAbsent": func(e *henv) error {
		_, err := e.h.CloseAbsent(e.ctx, Capture{TS: hist0.UnixMilli() + 60_000}, []string{"orders"})
		return err
	},
	"RecordFailure": func(e *henv) error { return e.h.RecordFailure(e.ctx, hist0.UnixMilli()+2*60_000, errors.New("down")) },
	"RecordEvent": func(e *henv) error {
		_, err := e.h.RecordEvent(e.ctx, EvConnectorFailed, SevWarn, "main/sink", 0, nil)
		return err
	},
	"RecordEvents": func(e *henv) error {
		_, err := e.h.RecordEvents(e.ctx, 0, []NewEvent{{Type: EvConnectorFailed, Severity: SevWarn, Subject: "main/sink"}})
		return err
	},
	"PutSeries": func(e *henv) error {
		// A week with no file yet: a write that went through would create it.
		return e.h.PutSeries(e.ctx, "end", []SeriesBlock{{Key: "k", Start: hist0.Add(15 * 24 * time.Hour).Unix(), Step: 10, Data: []byte("x")}})
	},
	"PutNewestStamps": func(e *henv) error {
		return e.h.PutNewestStamps(e.ctx, []NewestStamp{{Topic: "t", Partition: 1, At: 2, Offset: 3, End: 4, ReadAt: 5}}, nil)
	},
	"PutClientSeen": func(e *henv) error {
		return e.h.PutClientSeen(e.ctx, []ClientSeen{{Kind: ClientKindHost, Name: "h", FirstMs: 1}}, nil)
	},
	"LoadClientSeen": func(e *henv) error { _, err := e.h.LoadClientSeen(e.ctx); return err },
	"PutMarks":       func(e *henv) error { return e.h.PutMarks(e.ctx, []byte("other marks")) },
	"PutConnectStates": func(e *henv) error {
		return e.h.PutConnectStates(e.ctx, []ConnectState{{Name: "a", FirstState: "{}", State: "{}", Config: "{}"}}, ConnectRead{Connect: "main", SinceMs: 1, OkMs: 1}, nil)
	},
	"DeleteConnectState": func(e *henv) error { return e.h.DeleteConnectState(e.ctx, "main", "a") },
	"PutGroupActive":     func(e *henv) error { return e.h.PutGroupActive(e.ctx, map[string]int64{"other": 1}) },
	"PutLastActivity": func(e *henv) error {
		return e.h.PutLastActivity(e.ctx, []Activity{{Kind: "topic", Name: "other", What: "write", At: 1}})
	},
	"DeleteLastActivity": func(e *henv) error {
		return e.h.DeleteLastActivity(e.ctx, []Activity{{Kind: "topic", Name: "other", What: "write"}})
	},
	"PruneSeries": func(e *henv) error {
		_, err := e.h.PruneSeries(e.ctx, "end", 10, hist0.Add(time.Hour).Unix())
		return err
	},
	"Retention": func(e *henv) error { return e.h.Retention(e.ctx, hist0.Add(400*24*time.Hour).UnixMilli()) },
	"Compact":   func(e *henv) error { return e.h.Compact(e.ctx, hist0.Add(400*24*time.Hour).UnixMilli()) },
	"Probe":     func(e *henv) error { return e.h.Probe(e.ctx) },
	"PutSchemaFollow": func(e *henv) error {
		return e.h.PutSchemaFollow(e.ctx, SchemaFollow{SinceMs: 1, GlobalLevel: "NONE", UpdatedMs: 2})
	},
	"PutSchemaSubjectStates": func(e *henv) error {
		return e.h.PutSchemaSubjectStates(e.ctx, []SchemaSubjectState{{Subject: "other", FirstMs: 1, ReadMs: 1, State: "{}"}}, nil, nil)
	},
	"UpsertSchemaChange": func(e *henv) error {
		_, err := e.h.UpsertSchemaChange(e.ctx, SchemaChange{Subject: "other", Kind: SchemaRegistered, Version: 1, Source: SchemaSourceBefore})
		return err
	},
	"OpenIssue": func(e *henv) error {
		return e.h.OpenIssue(e.ctx, "k", "kind", IssueHigh, hist0.UnixMilli()+8*24*3_600_000)
	},
	"CloseIssue": func(e *henv) error {
		return e.h.CloseIssue(e.ctx, "k", hist0.UnixMilli()+8*24*3_600_000)
	},
	"CloseAllOpen": func(e *henv) error {
		return e.h.CloseAllOpen(e.ctx, hist0.UnixMilli()+8*24*3_600_000)
	},
	"CarryIssues": func(e *henv) error {
		return e.h.CarryIssues(e.ctx, hist0.UnixMilli()+8*24*3_600_000)
	},
	"MarkIssueRun": func(e *henv) error {
		return e.h.MarkIssueRun(e.ctx, 0, hist0.UnixMilli()+8*24*3_600_000)
	},
}

var readCalls = map[string]func(e *henv) error{
	"Behind": func(e *henv) error {
		_, err := e.h.Behind(e.ctx, baseTopo(hist0.UnixMilli()))
		return err
	},
	"OpenIssues": func(e *henv) error {
		_, err := e.h.OpenIssues(e.ctx)
		return err
	},
	"RunStartedIn": func(e *henv) error {
		_, err := e.h.RunStartedIn(e.ctx, hist0.UnixMilli(), hist0.UnixMilli()+3_600_000)
		return err
	},
	"IssueLevels": func(e *henv) error {
		_, err := e.h.IssueLevels(e.ctx, hist0.UnixMilli(), hist0.UnixMilli()+3_600_000, 4)
		return err
	},
	"Captures": func(e *henv) error {
		cs, err := e.h.Captures(e.ctx, 0, hist0.UnixMilli()+3_600_000, 10)
		return wantRows(err, len(cs))
	},
	"Dir": func(e *henv) error { return wantRows(nil, len(e.h.Dir())) },
	"EachSeriesBlock": func(e *henv) error {
		n := 0
		err := e.h.EachSeriesBlock(e.ctx, "end", 10, 0, hist0.Unix()+3600, func(SeriesBlock) error { n++; return nil })
		return wantRows(err, n)
	},
	"EachSeriesBlockUnder": func(e *henv) error {
		n := 0
		err := e.h.EachSeriesBlockUnder(e.ctx, "end", "k", 10, 0, hist0.Unix()+3600, func(SeriesBlock) error { n++; return nil })
		return wantRows(err, n)
	},
	"CountEventObjects": func(e *henv) error {
		return e.h.CountEventObjects(e.ctx, 0, hist0.UnixMilli()+3_600_000, EventFilter{}, map[[2]string]EventObject{})
	},
	"FollowedRestart": func(e *henv) error {
		_, _, err := e.h.FollowedRestart(e.ctx, 1)
		return err
	},
	"EventCells": func(e *henv) error {
		_, err := e.h.EventCells(e.ctx, 0, hist0.UnixMilli()+3_600_000, EventFilter{}, 3_600_000, 0)
		return err
	},
	"EventGroups": func(e *henv) error {
		g, _, err := e.h.EventGroups(e.ctx, 0, hist0.UnixMilli()+3_600_000, EventFilter{}, 10)
		return wantRows(err, len(g))
	},
	"NewestStamps": func(e *henv) error {
		s, err := e.h.NewestStamps(e.ctx)
		return wantRows(err, len(s))
	},
	"EventTally": func(e *henv) error {
		t, err := e.h.EventTally(e.ctx, 0, hist0.UnixMilli()+3_600_000, hist0.UnixMilli()+3_600_000, nil)
		return wantRows(err, len(t.ByType))
	},
	"Events": func(e *henv) error {
		ev, _, err := e.h.Events(e.ctx, 0, hist0.UnixMilli()+3_600_000, nil, 10, nil)
		return wantRows(err, len(ev))
	},
	"EventsAfter": func(e *henv) error {
		f, err := e.h.EventsAfter(e.ctx, EventCursor{}, 10)
		return wantRows(err, len(f.Events))
	},
	"FirstCapture": func(e *henv) error {
		ts, err := e.h.FirstCapture(e.ctx)
		return wantRows(err, int(ts))
	},
	"JournalSince": func(e *henv) error {
		ts, err := e.h.JournalSince(e.ctx)
		return wantRows(err, int(ts))
	},
	"FirstCaptureRead": func(e *henv) error {
		ts, err := e.h.FirstCaptureRead(e.ctx)
		return wantRows(err, int(ts))
	},
	"FirstCaptureQuiet": func(e *henv) error {
		ts, err := e.h.FirstCaptureQuiet(e.ctx)
		return wantRows(err, int(ts))
	},
	"GroupMembersOver": func(e *henv) error {
		_, _, err := e.h.GroupMembersOver(e.ctx, "g", 0, hist0.UnixMilli()+3_600_000) // no group in this setup: no rows
		return err
	},
	"GroupsSeen": func(e *henv) error { _, err := e.h.GroupsSeen(e.ctx, 0, hist0.UnixMilli()+3_600_000); return err },
	"InternalTopicLives": func(e *henv) error {
		_, err := e.h.InternalTopicLives(e.ctx, 0, hist0.UnixMilli()+3_600_000)
		return err
	},
	"GetSeries": func(e *henv) error {
		b, err := e.h.GetSeries(e.ctx, "end", "k", 0, hist0.Unix()+3600)
		return wantRows(err, len(b))
	},
	"JournalStart": func(e *henv) error { e.h.JournalStart(); return nil },
	"KafkaID": func(e *henv) error {
		id, err := e.h.KafkaID(e.ctx)
		return wantRows(err, len(id))
	},
	"BrokerConfigs": func(e *henv) error {
		rows, err := e.h.BrokerConfigs(e.ctx, 0, hist0.UnixMilli()+60_000)
		return wantRows(err, len(rows))
	},
	"StaleSpans": func(e *henv) error {
		_, err := e.h.StaleSpans(e.ctx, hist0.UnixMilli(), hist0.UnixMilli()+60_000)
		return err
	},
	"KnownBrokers": func(e *henv) error {
		b, err := e.h.KnownBrokers(e.ctx, hist0.UnixMilli()+60_000)
		return wantRows(err, len(b))
	},
	"GroupHolders": func(e *henv) error {
		_, err := e.h.GroupHolders(e.ctx, "g", hist0.UnixMilli())
		return err
	},
	"RebalanceCounts": func(e *henv) error {
		_, _, err := e.h.RebalanceCounts(e.ctx, 0, hist0.UnixMilli()+3_600_000)
		return err
	},
	"RebalanceDates": func(e *henv) error {
		_, _, err := e.h.RebalanceDates(e.ctx, 0, hist0.UnixMilli()+3_600_000)
		return err
	},
	"LastGroups": func(e *henv) error {
		g, err := e.h.LastGroups(e.ctx)
		return wantRows(err, len(g))
	},
	"LastCapture": func(e *henv) error {
		c, err := e.h.LastCapture(e.ctx)
		if err == nil && c == nil {
			err = errors.New("no capture")
		}
		return err
	},
	"LastActivity": func(e *henv) error { _, err := e.h.LastActivity(e.ctx); return err }, // none written: no rows
	"LastEvent":    func(e *henv) error { _, _, err := e.h.LastEvent(e.ctx); return err },
	"LastReadCapture": func(e *henv) error {
		c, err := e.h.LastReadCapture(e.ctx)
		if err == nil && c == nil {
			err = errors.New("no capture")
		}
		return err
	},
	"MetaResume": func(e *henv) error { _, err := e.h.MetaResume(e.ctx); return err }, // none to resume from: no rows
	"Marks": func(e *henv) error {
		m, err := e.h.Marks(e.ctx)
		return wantRows(err, len(m))
	},
	"GroupActive": func(e *henv) error {
		m, err := e.h.GroupActive(e.ctx)
		return wantRows(err, len(m))
	},
	// Empty by nature in this history: only the failure of a read is looked for.
	"ConnectStates":  func(e *henv) error { _, _, _, err := e.h.ConnectStates(e.ctx, "main"); return err },
	"ConnectStateOf": func(e *henv) error { _, _, err := e.h.ConnectStateOf(e.ctx, "main", "a"); return err },
	"ConnectReadOf":  func(e *henv) error { _, _, err := e.h.ConnectReadOf(e.ctx, "main"); return err },
	"OldestEvent": func(e *henv) error {
		_, _, err := e.h.OldestEvent(e.ctx, EventFilter{Types: []string{EvConnectorFailed}})
		return err
	},
	"CountEvents": func(e *henv) error {
		_, _, err := e.h.CountEvents(e.ctx, 0, hist0.UnixMilli()+3_600_000, EventFilter{})
		return err
	},
	"CountEventColumns": func(e *henv) error {
		_, err := e.h.CountEventColumns(e.ctx, 0, hist0.UnixMilli()+3_600_000, EventFilter{}, 3_600_000, 0)
		return err
	},
	"CountEventFacts": func(e *henv) error {
		_, _, err := e.h.CountEventFacts(e.ctx, 0, hist0.UnixMilli()+3_600_000, EventFilter{})
		return err
	},
	"CountEventsBySubject": func(e *henv) error {
		_, err := e.h.CountEventsBySubject(e.ctx, 0, hist0.UnixMilli()+3_600_000, []string{EvConnectorFailed}, "main/")
		return err
	},
	"PartitionHistory": func(e *henv) error {
		p, err := e.h.PartitionHistory(e.ctx, "orders", 0, 0, hist0.UnixMilli()+3_600_000)
		return wantRows(err, len(p))
	},
	"TopicPartitionHistory": func(e *henv) error {
		_, _, err := e.h.TopicPartitionHistory(e.ctx, "orders", 0, hist0.UnixMilli()+3_600_000) // no partition changed in this setup
		return err
	},
	"SearchEvents": func(e *henv) error {
		ev, _, err := e.h.SearchEvents(e.ctx, 0, hist0.UnixMilli()+3_600_000, EventFilter{}, 10, nil)
		return wantRows(err, len(ev))
	},
	"SearchEventsBudget": func(e *henv) error {
		ev, _, _, err := e.h.SearchEventsBudget(e.ctx, 0, hist0.UnixMilli()+3_600_000, EventFilter{Text: " ", Budget: 10}, 10, nil)
		return wantRows(err, len(ev))
	},
	"SeriesBlocks": func(e *henv) error {
		b, err := e.h.SeriesBlocks(e.ctx, "end", 10, 0, hist0.Unix()+3600)
		return wantRows(err, len(b))
	},
	"SeriesKeys": func(e *henv) error {
		k, err := e.h.SeriesKeys(e.ctx, "end", 0, hist0.Unix()+3600)
		return wantRows(err, len(k))
	},
	"SeriesSlices": func(e *henv) error {
		b, err := e.h.SeriesSlices(e.ctx, "end", "k", 10, 0, hist0.Unix()+3600)
		return wantRows(err, len(b))
	},
	"SeriesSlicesOf": func(e *henv) error {
		m, err := e.h.SeriesSlicesOf(e.ctx, "end", []string{"k"}, 10, 0, hist0.Unix()+3600)
		return wantRows(err, len(m))
	},
	"SetGapOver": func(e *henv) error { e.h.SetGapOver(time.Minute); return nil },
	"CaptureAt": func(e *henv) error {
		c, err := e.h.CaptureAt(e.ctx, hist0.UnixMilli()+60_000)
		if err == nil && c == nil {
			err = errors.New("no capture")
		}
		return err
	},
	"StateAt": func(e *henv) error {
		topo, _, err := e.h.StateAt(e.ctx, hist0.UnixMilli()+60_000)
		if err == nil && topo == nil {
			err = errors.New("no state")
		}
		return err
	},
	"Suspended": func(e *henv) error {
		if !e.h.Suspended() {
			return errors.New("not suspended")
		}
		return nil
	},
	"Timeline": func(e *henv) error {
		b, err := e.h.Timeline(e.ctx, hist0.UnixMilli(), hist0.UnixMilli()+3_600_000, 4)
		return wantRows(err, len(b))
	},
	// the registry of schemas has nothing written in this setup: the reads answer without an error, which a suspension does not change
	"SchemaChanges":       func(e *henv) error { _, err := e.h.SchemaChanges(e.ctx, "orders-value"); return err },
	"SchemaLastChanges":   func(e *henv) error { _, err := e.h.SchemaLastChanges(e.ctx, 0); return err },
	"CanRecordEvents":     func(e *henv) error { _, err := e.h.CanRecordEvents(e.ctx); return err },
	"SchemaFollow":        func(e *henv) error { _, err := e.h.SchemaFollow(e.ctx); return err },
	"SchemaSubjectStates": func(e *henv) error { _, err := e.h.SchemaSubjectStates(e.ctx); return err },
	"Weeks": func(e *henv) error {
		if len(e.h.Weeks()) == 0 {
			return errors.New("no week")
		}
		return nil
	},
}

// wantRows turns a read that answered nothing into an error: the data was there before the suspension and is
// there after it. Some answers are empty by nature (the marks of a series that was not given): those are
// left to the caller, which does not ask.
func wantRows(err error, n int) error {
	if err == nil && n == 0 {
		return errors.New("an empty answer")
	}
	return err
}

func TestSuspendedCallsMatchTheClassification(t *testing.T) {
	for name, kind := range historyMethods {
		_, w := writeCalls[name]
		_, r := readCalls[name]
		switch {
		case kind == kindWrite && !w:
			t.Errorf("%s is a write with no call in writeCalls", name)
		case kind == kindRead && !r:
			t.Errorf("%s is a read with no call in readCalls", name)
		case kind != kindWrite && w, kind != kindRead && r:
			t.Errorf("%s is %s but has a call of another kind", name, kind)
		}
	}
	for name := range writeCalls {
		if historyMethods[name] != kindWrite {
			t.Errorf("writeCalls has %s, which is not a write", name)
		}
	}
	for name := range readCalls {
		if historyMethods[name] != kindRead {
			t.Errorf("readCalls has %s, which is not a read", name)
		}
	}
}

// fileState is what a file of the directory was when it was looked at.
type fileState struct {
	size int64
	mod  time.Time
}

// dirState lists every file under dir (the -wal and -shm ones included) with its size and date of change.
func dirState(t *testing.T, dir string) map[string]fileState {
	t.Helper()
	out := map[string]fileState{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out[p] = fileState{info.Size(), info.ModTime()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// changedFiles names the files that appeared, vanished, grew or were written between two states.
func changedFiles(before, after map[string]fileState) []string {
	var out []string
	for p, b := range before {
		if a, ok := after[p]; !ok || a.size != b.size || !a.mod.Equal(b.mod) {
			out = append(out, filepath.Base(p))
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, filepath.Base(p))
		}
	}
	sort.Strings(out)
	return out
}

// filledHistory is a history with captures, an event, series, marks and a probe, so that each file of the
// directory exists and each write has something to change.
func filledHistory(t *testing.T) *henv {
	t.Helper()
	e := newHEnv(t)
	first := baseTopo(hist0.UnixMilli())
	e.ingest(first, CaptureOK)
	e.ingest(next(first, 30*time.Second), CaptureOK)
	if _, err := e.h.RecordEvent(e.ctx, EvConnectorFailed, SevWarn, "main/sink", 0, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.h.PutSeries(e.ctx, "end", []SeriesBlock{{Key: "k", Start: hist0.Unix(), Step: 10, Data: []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	if err := e.h.PutMarks(e.ctx, []byte("marks")); err != nil {
		t.Fatal(err)
	}
	if err := e.h.PutNewestStamps(e.ctx, []NewestStamp{{Topic: "t", At: 1, Offset: 2, End: 3, ReadAt: 4}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.h.PutGroupActive(e.ctx, map[string]int64{"g": 1}); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Probe(e.ctx); err != nil {
		t.Fatal(err)
	}
	return e
}

// Suspended, each write says ErrSuspended and leaves every file of the directory as it was; resumed, it writes.
func TestSuspendedWritesTouchNothing(t *testing.T) {
	e := filledHistory(t)
	if e.h.Suspended() {
		t.Fatal("a history opens suspended")
	}
	e.h.Suspend()
	e.h.Suspend() // twice is once
	if !e.h.Suspended() {
		t.Fatal("not suspended after Suspend")
	}
	before := dirState(t, e.h.Dir())
	if len(before) < 3 {
		t.Fatalf("the directory should hold the week, its WAL and the marks: %v", before)
	}
	names := make([]string, 0, len(writeCalls))
	for name := range writeCalls {
		names = append(names, name)
	}
	sort.Strings(names)
	time.Sleep(20 * time.Millisecond) // longer than the grain of the dates of the files
	for _, name := range names {
		if err := writeCalls[name](e); !errors.Is(err, ErrSuspended) {
			t.Errorf("%s suspended: %v, want ErrSuspended", name, err)
		}
		after := dirState(t, e.h.Dir())
		if changed := changedFiles(before, after); len(changed) > 0 {
			t.Errorf("%s suspended changed the files: %v", name, changed)
			before = after // one report per method
		}
	}

	e.h.Resume()
	if e.h.Suspended() {
		t.Fatal("still suspended after Resume")
	}
	if _, _, err := e.h.Ingest(e.ctx, next(baseTopo(hist0.UnixMilli()), time.Minute), CaptureOK, time.Second); err != nil {
		t.Errorf("a write after Resume: %v", err)
	}
	for _, name := range []string{"Probe", "PutMarks", "RecordFailure", "PutSeries"} {
		if err := writeCalls[name](e); err != nil {
			t.Errorf("%s after Resume: %v", name, err)
		}
	}
}

// The reads answer during the suspension as they did before it, and Close still works.
func TestSuspendedReadsAnswer(t *testing.T) {
	e := filledHistory(t)
	e.h.Suspend()
	var names []string
	for name := range readCalls {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := readCalls[name](e); err != nil {
			t.Errorf("%s suspended: %v", name, err)
		}
	}
	if m, err := e.h.Marks(e.ctx); err != nil || string(m) != "marks" {
		t.Errorf("marks suspended: %q %v", m, err)
	}
	if err := e.h.Close(); err != nil {
		t.Errorf("close suspended: %v", err)
	}
}

// Suspend waits for the write under way, and the next one is refused.
func TestSuspendWaitsForTheWriteUnderWay(t *testing.T) {
	e := filledHistory(t)
	done, err := e.h.writing() // a write that has begun
	if err != nil {
		t.Fatal(err)
	}
	suspended := make(chan struct{})
	go func() { e.h.Suspend(); close(suspended) }()
	select {
	case <-suspended:
		t.Fatal("Suspend returned while a write was under way")
	case <-time.After(50 * time.Millisecond):
	}
	done()
	select {
	case <-suspended:
	case <-time.After(5 * time.Second):
		t.Fatal("Suspend did not return after the write ended")
	}
	if _, err := e.h.writing(); !errors.Is(err, ErrSuspended) {
		t.Errorf("a write after Suspend: %v", err)
	}
}
