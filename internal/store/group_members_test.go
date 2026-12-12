package store

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestGroupMembersOverGivesIntervalsAndRefusedIsUnknown(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 5*time.Minute)
	second.Group("billing").Members = append(second.Group("billing").Members, source.Member{ID: "mX", ClientID: "c", ClientHost: "/10.0.0.9"})
	e.ingest(second, CaptureOK)
	third := next(second, 5*time.Minute)
	g := third.Group("billing")
	g.ProtocolType, g.Members = "", nil // listed, not described
	e.ingest(third, CaptureOK)
	fourth := next(third, 5*time.Minute)

	from, to := first.At, fourth.At
	spans, trunc, err := e.h.GroupMembersOver(e.ctx, "billing", from, to)
	if err != nil || trunc {
		t.Fatalf("%v %v", err, trunc)
	}
	if len(spans) < 2 {
		t.Fatalf("spans %+v", spans)
	}
	last := spans[len(spans)-1]
	if last.ProtocolType != "" || len(last.Members) != 0 || last.To != to {
		t.Fatalf("the refused interval stays unknown and open to the end: %+v", last)
	}
	if spans[0].From != from || spans[0].ProtocolType == "" {
		t.Fatalf("first %+v", spans[0])
	}
	for i := 1; i < len(spans); i++ {
		if spans[i].From < spans[i-1].To-1 {
			t.Fatalf("overlap %+v", spans)
		}
	}
	// a period before everything: nothing
	if s, _, _ := e.h.GroupMembersOver(e.ctx, "billing", from-int64(48*time.Hour/time.Millisecond), from-1); len(s) != 0 {
		t.Fatalf("%+v", s)
	}
	seen, err := e.h.GroupsSeen(e.ctx, from, to)
	if err != nil || len(seen) < 1 {
		t.Fatalf("%v %v", seen, err)
	}
}

func TestGroupsSeenReadsTheIndexAloneAndKeepsItsAnswer(t *testing.T) {
	e, first := exactEnv(t)
	d, err := e.h.week(e.ctx, e.h.weekList()[0], false)
	if err != nil || d == nil {
		t.Fatalf("%v", err)
	}
	var plan string
	err = queryRows(e.ctx, d.r, `EXPLAIN QUERY PLAN SELECT DISTINCT name FROM group_iv WHERE valid_from < ? AND (valid_to IS NULL OR valid_to > ?)`,
		[]any{first.At + 1, first.At}, func(r *sql.Rows) error {
			var id, parent, unused int
			var detail string
			if err := r.Scan(&id, &parent, &unused, &detail); err != nil {
				return err
			}
			plan += detail + ";"
			return nil
		})
	if err != nil || !strings.Contains(plan, "COVERING INDEX group_iv_span") {
		t.Fatalf("plan %q (%v)", plan, err)
	}
	seen, err := e.h.GroupsSeen(e.ctx, first.At, first.At+1)
	if err != nil || len(seen) == 0 {
		t.Fatalf("%v %v", seen, err)
	}
}

// An existing week opened without the index does not get it built at its opening.
func TestOpeningAnOldWeekDoesNotBuildTheGroupIndex(t *testing.T) {
	e, _ := exactEnv(t)
	wk := e.h.weekList()[0]
	d, err := e.h.week(e.ctx, wk, false)
	if err != nil || d == nil {
		t.Fatalf("%v", err)
	}
	if _, err := d.w.ExecContext(e.ctx, `DROP INDEX group_iv_span`); err != nil {
		t.Fatal(err)
	}
	d.w.Close()
	d.r.Close()
	e.h.mu.Lock()
	delete(e.h.weeks, wk.Key)
	e.h.mu.Unlock()
	d, err = e.h.week(e.ctx, wk, false)
	if err != nil || d == nil {
		t.Fatalf("%v", err)
	}
	n := 0
	_ = queryRows(e.ctx, d.r, `SELECT 1 FROM sqlite_master WHERE name = 'group_iv_span'`, nil, func(r *sql.Rows) error { n++; return nil })
	if n != 0 {
		t.Fatal("the index was built at the opening")
	}
}

// A closed week without the index is read once: the second pass does not scan it again, and gives the same names.
func TestGroupsSeenReadsAClosedWeekWithoutIndexOnce(t *testing.T) {
	e, first := exactEnv(t)
	wk := e.h.weekList()[0]
	d, err := e.h.week(e.ctx, wk, false)
	if err != nil || d == nil {
		t.Fatalf("%v", err)
	}
	if _, err := d.w.ExecContext(e.ctx, `DROP INDEX group_iv_span`); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(time.Duration(wk.ToMs-first.At)*time.Millisecond + time.Hour) // the week is closed
	one, err := e.h.GroupsSeen(e.ctx, first.At, first.At+1)
	if err != nil || len(one) == 0 {
		t.Fatalf("%v %v", one, err)
	}
	two, err := e.h.GroupsSeen(e.ctx, first.At, first.At+1)
	if err != nil || strings.Join(one, ",") != strings.Join(two, ",") || d.namesReads != 1 {
		t.Fatalf("%v %v %v reads %d", one, two, err, d.namesReads)
	}
}
