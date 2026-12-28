package clusters

import (
	"context"
	"testing"

	"koncierge/internal/operations"
	"koncierge/internal/store"
)

type seenList struct {
	Seen        []seenGroupOut `json:"seen"`
	SeenMore    int            `json:"seen_more"`
	JournalGone bool           `json:"seen_journal_missing"`
}

func countOf(l seenList, broker int32) (n int, last seenRestartOut) {
	for _, g := range l.Seen {
		for _, x := range g.Restarts {
			if x.Broker == broker {
				n++
				last = x
			}
		}
	}
	return
}

// The journal alone makes a line without check; a row of the table for the same restart (a few seconds apart) gives it its check
// and no second line, the date staying the journal's.
func TestOperationListSeenJournalLeads(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(48)
	var l seenList
	if st := r.get("/api/v1/clusters/demo/operations", &l); st != 200 {
		t.Fatalf("status %d", st)
	}
	n, one := countOf(l, 2)
	if n != 5 || one.State != seenJournalState || one.Back == 0 || one.How == "" || l.JournalGone {
		t.Fatalf("journal alone: %d %+v", n, l)
	}
	row := store.SeenRestart{Cluster: "demo", Broker: 2, Down: one.Down + 2000, Back: one.Back - 1000, State: operations.SeenChecked}
	if err := r.server.Store().PutSeenRestart(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	var l2 seenList
	r.get("/api/v1/clusters/demo/operations", &l2)
	n2, _ := countOf(l2, 2)
	checked := 0
	for _, g := range l2.Seen {
		for _, x := range g.Restarts {
			if x.Broker == 2 && x.State == operations.SeenChecked {
				checked++
				if x.Down != one.Down || x.Back != one.Back {
					t.Fatalf("the date is the journal's: %+v want %d-%d", x, one.Down, one.Back)
				}
			}
		}
	}
	if n2 != 5 || checked != 1 {
		t.Fatalf("same restart on both sides: %d lines, %d checked", n2, checked)
	}
}

// Rows of the table are grouped; past 200 the rest is counted.
func TestOperationListSeenCap(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	for i := range 201 {
		d := r.clk.Now().UnixMilli() - 500_000_000 + int64(i)*2_000_000 // 33 min apart: a group each
		row := store.SeenRestart{Cluster: "demo", Broker: int32(i%3 + 1), Down: d, Back: d + 60_000, State: operations.SeenChecked}
		if err := r.server.Store().PutSeenRestart(context.Background(), row); err != nil {
			t.Fatal(err)
		}
	}
	var l seenList
	r.get("/api/v1/clusters/demo/operations?from=0", &l)
	total := 0
	for _, g := range l.Seen {
		total += len(g.Restarts)
		if g.To == 0 || g.From == 0 {
			t.Fatalf("group: %+v", g)
		}
	}
	if total != seenListed || l.SeenMore != 1 {
		t.Fatalf("201 restarts: %d listed, %d more", total, l.SeenMore)
	}
}

// around?seen= : a date, a known group, a group whose brokers are back; done without history says it is missing.
func TestOperationAroundSeen(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	base := "/api/v1/clusters/demo/operations/around"
	long := r.clk.Now().UnixMilli() - 3*3600_000
	put := func(broker int32, down, back int64) {
		row := store.SeenRestart{Cluster: "demo", Broker: broker, Down: down, Back: back, State: operations.SeenChecked}
		if err := r.server.Store().PutSeenRestart(context.Background(), row); err != nil {
			t.Fatal(err)
		}
	}
	put(1, long, long+60_000)
	put(2, long+120_000, long+200_000)
	open := r.clk.Now().UnixMilli() - 3600_000
	put(3, open, 0)
	for url, want := range map[string]int{
		base + "?seen=x":                     400,
		base + "?seen=5":                     404,
		base + "?seen=" + itoa(open):         409,
		base + "?seen=" + itoa(long):         200,
		base + "?seen=" + itoa(long+120_000): 200,
	} {
		if st := r.get(url, nil); st != want {
			t.Fatalf("%s: %d, want %d", url, st, want)
		}
	}
	var a aroundOut
	r.get(base+"?seen="+itoa(long), &a)
	if a.State != aroundDone {
		t.Fatalf("%+v", a)
	}
	if c, _ := r.reg.Get("demo"); a.Missing != (c.History() == nil) {
		t.Fatalf("missing %v with history %v", a.Missing, c.History())
	}
}

// around?seen= finds the group by its date to the tolerance: the key of the list may differ from the table's by a few seconds
// (the journal leads for the date), it is not a 404.
func TestOperationAroundSeenKeyToTheTolerance(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(48)
	var l seenList
	r.get("/api/v1/clusters/demo/operations", &l)
	var from int64
	for _, g := range l.Seen {
		if g.To != 0 {
			from = g.From
			break
		}
	}
	if from == 0 {
		t.Fatalf("no closed group: %+v", l)
	}
	base := "/api/v1/clusters/demo/operations/around?seen="
	if st := r.get(base+itoa(from+5_000), nil); st != 200 {
		t.Fatalf("5 s from the key: %d", st)
	}
	if st := r.get(base+itoa(from+3600_000), nil); st != 404 {
		t.Fatalf("an hour from any group: %d", st)
	}
}

// Two rows of the table for one absence of the journal (a broker taken for back when its last replica left, then back for good) are one
// restart: one line, with the check of the row nearest to the journal.
func TestOperationListSeenReadsOneAbsenceOnce(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(48)
	var l seenList
	r.get("/api/v1/clusters/demo/operations", &l)
	n, one := countOf(l, 2)
	if one.Back-one.Down < 60_000 {
		t.Skip("restart too short to hold a false return")
	}
	st := r.server.Store()
	early := store.SeenRestart{Cluster: "demo", Broker: 2, Down: one.Down + 2000, Back: one.Down + (one.Back-one.Down)/2, State: operations.SeenWorse}
	real := store.SeenRestart{Cluster: "demo", Broker: 2, Down: one.Down + 1000, Back: one.Back - 1000, State: operations.SeenChecked}
	for _, row := range []store.SeenRestart{early, real} {
		if err := st.PutSeenRestart(context.Background(), row); err != nil {
			t.Fatal(err)
		}
	}
	var l2 seenList
	r.get("/api/v1/clusters/demo/operations", &l2)
	n2, got := countOf(l2, 2)
	worse := 0
	for _, g := range l2.Seen {
		for _, x := range g.Restarts {
			if x.Broker == 2 && x.State == operations.SeenWorse {
				worse++
			}
		}
	}
	if n2 != n || worse != 0 || got.State != operations.SeenChecked || got.Down != one.Down {
		t.Fatalf("one absence, one line: %d lines (was %d), %d worse, %+v", n2, n, worse, got)
	}
}
