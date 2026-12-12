package clusters

import (
	"testing"

	"koncierge/internal/store"
)

// A journal that cannot be read is said (seen_journal_missing), and what the table of the restarts holds is listed all the same.
func TestOperationListSeenJournalUnreadable(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(48)
	var before seenList
	if st := r.get("/api/v1/clusters/demo/operations", &before); st != 200 {
		t.Fatalf("status %d", st)
	}
	if n, _ := countOf(before, 2); n != 5 || before.JournalGone {
		t.Fatalf("journal read: %d lines, gone %v", n, before.JournalGone)
	}
	if err := r.c.hist.Close(); err != nil {
		t.Fatal(err)
	}
	var l seenList
	if st := r.get("/api/v1/clusters/demo/operations", &l); st != 200 {
		t.Fatalf("an unreadable journal is no error of the list: %d", st)
	}
	if !l.JournalGone {
		t.Fatalf("an unreadable journal is not said: %+v", l)
	}
	if n, _ := countOf(l, 2); n != 0 {
		t.Fatalf("lines without the journal and without a row: %d", n)
	}
}

// A journal read in part (the log of the metadata is refused, the history is read) lists the restarts it holds and says that it
// is incomplete; read in full it does not.
func TestOperationListSeenJournalReadInPart(t *testing.T) {
	r, ctl := metaRig(t)
	r.untilMetaLog("live")
	now := r.clk.Now().UnixMilli()
	ev := []store.NewEvent{{Type: store.EvBrokerRestarted, Severity: store.SevInfo, Subject: "2", Details: map[string]any{"down_ms": 60_000, "how": "unknown"}}}
	if ok, err := r.c.hist.RecordEvents(r.ctx, now, ev); err != nil || !ok {
		t.Fatalf("event: %v %v", ok, err)
	}
	var full seenList
	if st := r.get("/api/v1/clusters/demo/operations", &full); st != 200 {
		t.Fatalf("status %d", st)
	}
	if n, _ := countOf(full, 2); n != 1 || full.JournalGone {
		t.Fatalf("journal read in full: %d lines, gone %v", n, full.JournalGone)
	}
	ctl.Refuse(true, false)
	r.untilMetaLog("denied")
	var part seenList
	r.get("/api/v1/clusters/demo/operations", &part)
	if n, _ := countOf(part, 2); n != 1 || !part.JournalGone {
		t.Fatalf("journal read in part: %d lines, gone %v", n, part.JournalGone)
	}
}
