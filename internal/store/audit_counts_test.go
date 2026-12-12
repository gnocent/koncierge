package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Every sum is the number of lines that the list gives for the same query.
func TestAuditCountsEqualTheList(t *testing.T) {
	ctx := context.Background()
	st := findStore(t)
	atelier := AuditScope{Only: []string{"atelier/"}}
	for name, q := range map[string]AuditQuery{
		"all":      {},
		"scope":    {Scope: atelier},
		"actor":    {Actor: "alice"},
		"cluster":  {Clusters: []string{"rewind"}},
		"object":   {Object: "orders"},
		"text":     {Text: "approval."},
		"via":      {Via: ViaUI},
		"families": {Families: []string{FamilyTopics, FamilyGroups}},
		"period":   {From: t0.Add(3 * time.Minute).UnixMilli(), To: t0.Add(5 * time.Minute).UnixMilli()},
		"mine":     {Mine: "carol"},
	} {
		page, err := st.AuditsFind(ctx, q)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		c, err := st.AuditCounts(ctx, q, AuditCountsOptions{Width: int64(time.Minute / time.Millisecond), Actors: 8})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.Total != len(page.Entries) {
			t.Errorf("%s: total %d, list %d", name, c.Total, len(page.Entries))
		}
		sum := func(m map[string]int) (n int) {
			for _, v := range m {
				n += v
			}
			return
		}
		cols, actors := 0, 0
		for _, col := range c.Columns {
			cols += col.Total
			if sum(col.Natures) != col.Total {
				t.Errorf("%s: a column %+v does not add up", name, col)
			}
		}
		for _, a := range c.Actors {
			actors += a.Count
		}
		if cols != c.Total || sum(c.Natures) != c.Total || actors != c.Total {
			t.Errorf("%s: columns %d, natures %d, actors %d, total %d", name, cols, sum(c.Natures), actors, c.Total)
		}
		for nature, n := range c.Natures {
			want, err := st.AuditsFind(ctx, func() AuditQuery { x := q; x.Nature = nature; return x }())
			if err != nil || len(want.Entries) != n {
				t.Errorf("%s: nature %s counts %d, list %d (%v)", name, nature, n, len(want.Entries), err)
			}
		}
		for _, cl := range c.Clusters {
			want, _ := st.AuditsFind(ctx, func() AuditQuery { x := q; x.Clusters = []string{cl.Name}; return x }())
			if len(want.Entries) != cl.Count {
				t.Errorf("%s: cluster %s counts %d, list %d", name, cl.Name, cl.Count, len(want.Entries))
			}
		}
	}
	c, _ := st.AuditCounts(ctx, AuditQuery{}, AuditCountsOptions{Actors: 2})
	if len(c.Actors) != 2 || c.Actors[0].Name != "alice" || c.Actors[0].Count != 5 {
		t.Errorf("first authors: %+v", c.Actors)
	}
}

// A period counts by the index of the date, never by the one of the author: the plan is read on the SQL that AuditCounts runs.
func TestAuditCountsUseTheIndexOfTheDate(t *testing.T) {
	st := findStore(t)
	q := AuditQuery{From: 1, To: 2}
	scope, scopeArgs := scopeWhere(q.Scope)
	filters, filterArgs := q.where()
	for _, expr := range []string{`actor`, `cluster`, AuditNatureSQL} {
		rows, err := st.rdb.Query(`EXPLAIN QUERY PLAN `+groupSQL(expr, countsFrom(q), ` WHERE 1=1`+scope+filters), append(scopeArgs, filterArgs...)...)
		if err != nil {
			t.Fatal(err)
		}
		var plan string
		for rows.Next() {
			var a, b, c int
			var d string
			if err := rows.Scan(&a, &b, &c, &d); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			plan += d + "\n"
		}
		rows.Close()
		if !strings.Contains(plan, "audit_ts") || strings.Contains(plan, "audit_actor") {
			t.Errorf("%s: plan: %s", expr, plan)
		}
	}
	if from := countsFrom(AuditQuery{}); strings.Contains(from, "INDEXED") {
		t.Errorf("without a period the index is left to the planner: %s", from)
	}
}

// The oldest entry is the one of the scope, and of "Mes actions": never the date of the whole journal.
func TestAuditOldestFollowsTheScope(t *testing.T) {
	ctx := context.Background()
	st := findStore(t)
	all, ok, err := st.AuditOldest(ctx, AuditQuery{})
	if err != nil || !ok {
		t.Fatalf("all: %v %v", ok, err)
	}
	mine, ok, err := st.AuditOldest(ctx, AuditQuery{Mine: "carol"})
	if err != nil || !ok || mine <= all {
		t.Errorf("mine: %d (journal %d) %v %v", mine, all, ok, err)
	}
	if _, ok, _ := st.AuditOldest(ctx, AuditQuery{Mine: "nobody"}); ok {
		t.Errorf("a person with no entry has an oldest one")
	}
	if _, ok, _ := st.AuditOldest(ctx, AuditQuery{Scope: AuditScope{Only: []string{}}}); ok {
		t.Errorf("an empty scope has an oldest one")
	}
	rw, ok, _ := st.AuditOldest(ctx, AuditQuery{Scope: AuditScope{Only: []string{"rewind/"}}})
	if !ok || rw <= all {
		t.Errorf("rewind: %d (journal %d)", rw, all)
	}
}

// The columns of the days lie on the days of the viewer: with an offset east of UTC, an entry just before midnight UTC is in the
// next day, and the start of a column is a midnight of the viewer.
func TestAuditCountsColumnsFollowTheOffset(t *testing.T) {
	ctx := context.Background()
	st := findStore(t)
	const day = int64(24 * time.Hour / time.Millisecond)
	off := 2 * int64(time.Hour/time.Millisecond)
	utc, err := st.AuditCounts(ctx, AuditQuery{}, AuditCountsOptions{Width: day})
	if err != nil {
		t.Fatal(err)
	}
	east, err := st.AuditCounts(ctx, AuditQuery{}, AuditCountsOptions{Width: day, Offset: off})
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, c := range east.Columns {
		if (c.Start+off)%day != 0 {
			t.Errorf("a column starts at %d, not at a midnight of the viewer", c.Start)
		}
		total += c.Total
	}
	if total != utc.Total {
		t.Errorf("columns add up to %d, total %d", total, utc.Total)
	}
	for _, c := range utc.Columns {
		if c.Start%day != 0 {
			t.Errorf("a column of UTC starts at %d", c.Start)
		}
	}
}
