package store

import (
	"context"
	"database/sql"
	"sort"
)

// AuditCount is a name and how many entries bear it.
type AuditCount struct {
	Name  string
	Count int
}

// AuditColumn is one column of the strip of time: the entries from Start (ms) for the width asked, by nature.
type AuditColumn struct {
	Start    int64
	Natures  map[string]int
	Total    int
	ByFamily map[string]int
}

// AuditCounts is what the summary of the journal counts, for one query: the same filters and the same scope as the list, so that
// every sum is the number of lines the list would give.
type AuditCounts struct {
	Total    int
	Natures  map[string]int // by nature
	Families map[string]int // by type of action (family), the entries that have none left out
	Actors   []AuditCount   // the first ones, most entries first, then by name
	Clusters []AuditCount   // all of them, most entries first, then by name; the entries that have none are not counted
	Columns  []AuditColumn  // by width, oldest first, only those that hold entries
}

// AuditCountsOptions says what AuditCounts computes beyond the totals.
type AuditCountsOptions struct {
	// Width of a column in ms (0: no column). Actors is how many authors are kept (0: none).
	Width  int64
	Actors int
	// Offset (ms, east of UTC) lays the columns on the days (and hours) of the viewer, not on those of UTC.
	Offset int64
}

// AuditCounts counts the journal that q describes (its scope and its filters; the cursor, the page and the budget are not read).
// When q bounds the date, every query is forced onto the index of the date: without it SQLite takes the index of the author and
// reads the whole table (2.2 s for the first authors of the last 24 hours, against a few ms).
func (s *Store) AuditCounts(ctx context.Context, q AuditQuery, o AuditCountsOptions) (AuditCounts, error) {
	scope, scopeArgs := scopeWhere(q.Scope)
	filters, filterArgs := q.where()
	args := append(append([]any{}, scopeArgs...), filterArgs...)
	from := countsFrom(q)
	where := ` WHERE 1=1` + scope + filters
	out := AuditCounts{Natures: map[string]int{}, Families: map[string]int{}}

	group := func(expr string, each func(name string, n int)) error {
		rows, err := s.rdb.QueryContext(ctx, groupSQL(expr, from, where), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name sql.NullString
			var n int
			if err := rows.Scan(&name, &n); err != nil {
				return err
			}
			each(name.String, n)
		}
		return rows.Err()
	}
	if err := group(AuditNatureSQL, func(name string, n int) { out.Natures[name] = n; out.Total += n }); err != nil {
		return out, err
	}
	if err := group(AuditFamilySQL, func(name string, n int) {
		if name != "" {
			out.Families[name] = n
		}
	}); err != nil {
		return out, err
	}
	if err := group(`cluster`, func(name string, n int) {
		if name != "" {
			out.Clusters = append(out.Clusters, AuditCount{name, n})
		}
	}); err != nil {
		return out, err
	}
	sortCounts(out.Clusters)
	if o.Actors > 0 {
		if err := group(`actor`, func(name string, n int) { out.Actors = append(out.Actors, AuditCount{name, n}) }); err != nil {
			return out, err
		}
		sortCounts(out.Actors)
		if len(out.Actors) > o.Actors {
			out.Actors = out.Actors[:o.Actors]
		}
	}
	if o.Width > 0 {
		rows, err := s.rdb.QueryContext(ctx, `SELECT ((ts + ?) / ?) * ? - ?, `+AuditNatureSQL+`, `+AuditFamilySQL+`, count(*)`+from+where+` GROUP BY 1, 2, 3 ORDER BY 1`,
			append([]any{o.Offset, o.Width, o.Width, o.Offset}, args...)...)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var start int64
			var nature string
			var family sql.NullString
			var n int
			if err := rows.Scan(&start, &nature, &family, &n); err != nil {
				return out, err
			}
			if len(out.Columns) == 0 || out.Columns[len(out.Columns)-1].Start != start {
				out.Columns = append(out.Columns, AuditColumn{Start: start, Natures: map[string]int{}, ByFamily: map[string]int{}})
			}
			c := &out.Columns[len(out.Columns)-1]
			c.Natures[nature] += n
			c.Total += n
			if family.String != "" {
				c.ByFamily[family.String] += n
			}
		}
		if err := rows.Err(); err != nil {
			return out, err
		}
	}
	return out, nil
}

// countsFrom is the FROM of every count: forced onto the index of the date when q bounds the date.
func countsFrom(q AuditQuery) string {
	if q.From > 0 || q.To > 0 {
		return ` FROM audit INDEXED BY audit_ts`
	}
	return ` FROM audit`
}

// groupSQL is the query of one count by expr (the one that AuditCounts runs).
func groupSQL(expr, from, where string) string {
	return `SELECT ` + expr + `, count(*)` + from + where + ` GROUP BY 1`
}

func sortCounts(c []AuditCount) {
	sort.Slice(c, func(i, j int) bool {
		return c[i].Count > c[j].Count || c[i].Count == c[j].Count && c[i].Name < c[j].Name
	})
}

// AuditOldest is the date (ms) of the oldest entry that q's scope reads (its scope, "Mes actions", the hidden and visible clusters;
// no other filter), false when it holds none.
func (s *Store) AuditOldest(ctx context.Context, q AuditQuery) (int64, bool, error) {
	q = AuditQuery{Scope: q.Scope, Mine: q.Mine, Hidden: q.Hidden, Visible: q.Visible, VisibleSet: q.VisibleSet}
	scope, scopeArgs := scopeWhere(q.Scope)
	filters, filterArgs := q.where()
	var ts sql.NullInt64
	if err := s.rdb.QueryRowContext(ctx, `SELECT min(ts) FROM audit WHERE 1=1`+scope+filters, append(scopeArgs, filterArgs...)...).Scan(&ts); err != nil {
		return 0, false, err
	}
	return ts.Int64, ts.Valid, nil
}
