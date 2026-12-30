package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strings"
)

// The ways in which an entry of the journal reached Koncierge (the "by where" blocks, exclusive).
const (
	ViaUI        = "ui"
	ViaAssistant = "assistant"
	ViaPlatform  = "platform"
)

// Budget of a search: the journal is read in slices of AuditSliceIDs numbers, and at most AuditBudgetIDs numbers are read in
// one call. A filter that keeps few entries (a text, an author) would otherwise read a year of journal to say "nothing".
const (
	AuditSliceIDs  = 100_000
	AuditBudgetIDs = 500_000
)

// TechnicalActors are the actors that Koncierge writes by itself: the system (its loops and its migrations), the command line, the
// door of the platform accesses and the jobs of the clusters. No account may bear one of these names, and "Mes actions" never holds them.
var TechnicalActors = []string{"system", "cli", "platform", "koncierge"}

// IsTechnicalActor says whether a name is one of TechnicalActors, whatever its case.
func IsTechnicalActor(name string) bool {
	for _, a := range TechnicalActors {
		if strings.EqualFold(strings.TrimSpace(name), a) {
			return true
		}
	}
	return false
}

// AuditQuery is the journal as the page asks for it: the scope of the reader, then the filters, all applied here.
type AuditQuery struct {
	Scope AuditScope
	// Nature keeps one nature (NatureGesture, NatureRead or NatureDenied; empty: all). Families keeps those families.
	Nature   string
	Families []string
	// Actor keeps the entries of one person. Mine keeps the entries of a person and those that name them as the requester
	// (an approval decided by someone else), but never a failed login, whose actor is the name that was typed.
	Actor, Mine string
	// Object keeps the entries on one object: the target after the cluster is the name, or starts with the name and a slash
	// (a partition of a topic).
	Object string
	// Text keeps the entries whose actor, action, target or details contain it, whatever the case.
	Text string
	// From and To bound the date of the entries, in milliseconds, both included (0: no bound).
	From, To int64
	// Clusters keeps the entries of these clusters (empty: any).
	Clusters []string
	// Via keeps one way in (ViaUI, ViaAssistant, ViaPlatform; empty: all).
	Via string
	// Before is the cursor: the entries older than this number (0: from the latest). Limit is the page.
	Before int64
	Limit  int
	// Hidden drops the entries of these clusters; Visible, when VisibleSet, keeps only those of these clusters. Both keep the entries
	// that have no cluster (a login, a token): "Mes actions" reads them, whatever the roles of the person.
	Hidden     []string
	Visible    []string
	VisibleSet bool
	// Budget replaces AuditBudgetIDs when it is not 0 (the tests).
	Budget, Slice int64
	// Clean, when set, is what the reader is shown of an entry: the text is searched again in it.
	Clean func(AuditEntry) AuditEntry
	// Keep, when set, decides on the entries that the scope does not hold back (the composed messages).
	Keep func(AuditEntry) bool
}

// shows says whether an entry that the SQL kept belongs to the page.
func (q AuditQuery) shows(a AuditEntry) bool {
	if q.Keep != nil && !q.Keep(a) {
		return false
	}
	if q.Text == "" || q.Clean == nil {
		return true
	}
	a = q.Clean(a)
	return strings.Contains(strings.ToLower(a.Actor+" "+a.Action+" "+a.Target+" "+string(a.Details)), strings.ToLower(q.Text))
}

// AuditPage is a page of the journal. Stopped says that the search used its budget before it found a whole page: Cursor
// is where to go on (Before), ScannedTo the date of the oldest entry read.
type AuditPage struct {
	Entries   []AuditEntry
	Stopped   bool
	Cursor    int64
	ScannedTo int64
}

// selective says whether the query holds a filter that the route did not have before the page of the journal of audit: only such a
// query can read a long way for little, and is bounded by the budget. One cluster was always a filter of the route; several are new.
func (q AuditQuery) selective() bool {
	return q.Nature != "" || len(q.Families) > 0 || q.Actor != "" || q.Mine != "" || q.Object != "" || q.Text != "" ||
		q.From > 0 || q.To > 0 || len(q.Clusters) > 1 || q.Via != "" || q.VisibleSet || len(q.Hidden) > 0
}

func jsonKey(key string) string {
	return `(CASE WHEN json_valid(details) THEN json_extract(details, '$.` + key + `') END)`
}

// where is the condition of the filters (not the scope) and its arguments.
func (q AuditQuery) where() (string, []any) {
	var w string
	var args []any
	if q.Nature != "" {
		w += ` AND ` + AuditNatureSQL + ` = ?`
		args = append(args, q.Nature)
	}
	if len(q.Families) > 0 {
		w += ` AND ` + AuditFamilySQL + ` IN (` + placeholders(len(q.Families)) + `)`
		for _, f := range q.Families {
			args = append(args, f)
		}
	}
	if q.Actor != "" {
		w += ` AND actor = ?`
		args = append(args, q.Actor)
	}
	if q.Mine != "" {
		// The technical actors (what Koncierge does by itself, the command line, an access of the platform) are never "mine", whatever
		// a person is called: an account that bears one of those names, made before they were reserved, reads none of it.
		tech := placeholders(len(TechnicalActors))
		w += ` AND ((actor = ? AND lower(actor) NOT IN (` + tech + `) AND action NOT IN ('login.failure', 'login.ldap_unavailable')) OR (requested_by = ? AND lower(requested_by) NOT IN (` + tech + `)))`
		args = append(args, q.Mine)
		for _, a := range TechnicalActors {
			args = append(args, a)
		}
		args = append(args, q.Mine)
		for _, a := range TechnicalActors {
			args = append(args, a)
		}
	}
	if q.Object != "" {
		w += ` AND (subject = ? OR substr(subject, 1, ?) = ?)`
		args = append(args, q.Object, len(q.Object)+1, q.Object+"/")
	}
	if q.Text != "" {
		w += ` AND instr(lower(actor || ' ' || action || ' ' || coalesce(target, '') || ' ' || coalesce(details, '')), lower(?)) > 0`
		args = append(args, q.Text)
	}
	if q.From > 0 {
		w += ` AND ts >= ?`
		args = append(args, q.From)
	}
	if q.To > 0 {
		w += ` AND ts <= ?`
		args = append(args, q.To)
	}
	if len(q.Clusters) > 0 {
		in := placeholders(len(q.Clusters))
		w += ` AND (cluster IN (` + in + `) OR (cluster IS NULL AND ` + auditBareActions + ` AND target IN (` + in + `)))`
		for range 2 {
			for _, c := range q.Clusters {
				args = append(args, c)
			}
		}
	}
	if len(q.Hidden) > 0 {
		w += ` AND (cluster IS NULL OR cluster NOT IN (` + placeholders(len(q.Hidden)) + `))`
		for _, c := range q.Hidden {
			args = append(args, c)
		}
	}
	// Some older lines have the bare name of the cluster as their target: they have no cluster, so neither list holds them back.
	bare := slices.Clone(q.Hidden)
	for _, p := range q.Scope.Except {
		bare = append(bare, strings.TrimSuffix(p, "/"))
	}
	if len(bare) > 0 {
		w += ` AND (target IS NULL OR target NOT IN (` + placeholders(len(bare)) + `))`
		for _, c := range bare {
			args = append(args, c)
		}
	}
	if q.VisibleSet {
		w += ` AND NOT (` + auditBareActions + ` AND cluster IS NULL AND coalesce(target, '') <> ''`
		if len(q.Visible) > 0 {
			w += ` AND coalesce(target, '') NOT IN (` + placeholders(len(q.Visible)) + `)`
			for _, c := range q.Visible {
				args = append(args, c)
			}
		}
		w += `)`
		if len(q.Visible) == 0 {
			w += ` AND cluster IS NULL`
		} else {
			w += ` AND (cluster IS NULL OR cluster IN (` + placeholders(len(q.Visible)) + `))`
			for _, c := range q.Visible {
				args = append(args, c)
			}
		}
	}
	platform := `coalesce(` + jsonKey("platform") + `, '') <> ''`
	assistant := `(action = 'assistant.tool' OR coalesce(` + jsonKey("via") + `, '') = 'assistant' OR coalesce(` + jsonKey("token") + `, '') <> '')`
	switch q.Via {
	case ViaPlatform:
		w += ` AND ` + platform
	case ViaAssistant:
		w += ` AND NOT ` + platform + ` AND ` + assistant
	case ViaUI:
		w += ` AND NOT ` + platform + ` AND NOT ` + assistant
	}
	return w, args
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// AuditsFind reads the journal for the page: the entries that the scope and the filters keep, newest first, a page of
// q.Limit, from the cursor. It reads by slices of numbers and stops at the budget (the page then says where to go on). The
// date bounds also bound the numbers read (the dates of the entries grow with their numbers), so that a period that ends the
// search says so instead of using the budget.
func (s *Store) AuditsFind(ctx context.Context, q AuditQuery) (AuditPage, error) {
	limit := q.Limit
	if limit <= 0 || limit > MaxAuditPage {
		limit = MaxAuditPage
	}
	budget, slice := q.Budget, q.Slice
	if budget <= 0 {
		budget = AuditBudgetIDs
	}
	if slice <= 0 {
		slice = AuditSliceIDs
	}
	// The old contract (the scope, one cluster, the cursor and the page, nothing else) never stops on a budget: it reads on until
	// the page is full, as the route always did.
	if !q.selective() {
		budget = math.MaxInt64
	}
	// Two queries, not one: SQLite answers a lone max(id) or min(id) from the end of the table, and scans it for both at once.
	var top, floor sql.NullInt64
	if err := s.rdb.QueryRowContext(ctx, `SELECT max(id) FROM audit`).Scan(&top); err != nil {
		return AuditPage{}, err
	}
	if err := s.rdb.QueryRowContext(ctx, `SELECT min(id) FROM audit`).Scan(&floor); err != nil {
		return AuditPage{}, err
	}
	page := AuditPage{Entries: []AuditEntry{}}
	if !top.Valid {
		return page, nil
	}
	hi := top.Int64 + 1 // the numbers read are below hi
	if q.Before > 0 && q.Before < hi {
		hi = q.Before
	}
	lo := floor.Int64 // and from lo
	if q.From > 0 {
		var n sql.NullInt64
		if err := s.rdb.QueryRowContext(ctx, `SELECT min(id) FROM audit INDEXED BY audit_ts WHERE ts >= ?`, q.From).Scan(&n); err != nil {
			return AuditPage{}, err
		}
		if !n.Valid {
			return page, nil
		}
		lo = max(lo, n.Int64)
	}
	// A period that reaches the newest date leaves nothing out above: finding so is one seek, the highest number of a period a
	// walk through all of it.
	newest := int64(0)
	if q.To > 0 {
		if err := s.rdb.QueryRowContext(ctx, `SELECT max(ts) FROM audit`).Scan(&newest); err != nil {
			return AuditPage{}, err
		}
	}
	if q.To > 0 && q.To < newest {
		var n sql.NullInt64
		if err := s.rdb.QueryRowContext(ctx, `SELECT max(id) FROM audit INDEXED BY audit_ts WHERE ts <= ?`, q.To).Scan(&n); err != nil {
			return AuditPage{}, err
		}
		if !n.Valid {
			return page, nil
		}
		hi = min(hi, n.Int64+1)
	}
	scope, scopeArgs := scopeWhere(q.Scope)
	filters, filterArgs := q.where()
	read := int64(0)
	for hi > lo && len(page.Entries) < limit {
		if read >= budget {
			page.Stopped, page.Cursor = true, hi
			s.rdb.QueryRowContext(ctx, `SELECT ts FROM audit WHERE id >= ? ORDER BY id LIMIT 1`, hi).Scan(&page.ScannedTo)
			return page, nil
		}
		from := max(lo, hi-min(slice, budget-read))
		args := append(append(append([]any{}, scopeArgs...), filterArgs...), from, hi, limit)
		rows, err := s.rdb.QueryContext(ctx, `SELECT id, ts, actor, action, coalesce(target, ''), coalesce(details, '') FROM audit WHERE 1=1`+scope+filters+
			` AND id >= ? AND id < ? ORDER BY id DESC LIMIT ?`, args...)
		if err != nil {
			return AuditPage{}, err
		}
		got, last := 0, int64(0)
		for len(page.Entries) < limit && rows.Next() {
			var a AuditEntry
			var details string
			if err := rows.Scan(&a.ID, &a.Ts, &a.Actor, &a.Action, &a.Target, &details); err != nil {
				rows.Close()
				return AuditPage{}, err
			}
			if details != "" {
				a.Details = json.RawMessage(details)
			}
			a.Nature, a.Family = ClassifyAudit(a.Action, a.Details)
			got, last = got+1, a.ID
			if q.shows(a) {
				page.Entries = append(page.Entries, a)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return AuditPage{}, err
		}
		if len(page.Entries) >= limit {
			break // the page is full: the cursor is its last entry
		}
		next := from
		if got == limit {
			next = last // entries were dropped: the slice may hold more
		}
		read += hi - next
		hi = next
	}
	return page, nil
}

// AuditNearPage reads, in one query, the gestures of Koncierge that went through on some clusters between two dates (ms, both
// included): the entries "action.<kind>" that ended well (not begun, failed or taken in part), oldest first, and those failed or taken
// in part that Kafka did not answer (state "unknown"): they may have been done. A page of changes
// is tied to its gestures from this list, never one query for each change. It needs no scope: it answers the page that
// already holds the changes the caller may read.
func (s *Store) AuditNearPage(ctx context.Context, clusters []string, from, to int64) ([]AuditEntry, error) {
	if len(clusters) == 0 || to < from {
		return nil, nil
	}
	args := make([]any, 0, len(clusters)+2)
	for _, c := range clusters {
		args = append(args, c)
	}
	args = append(args, from, to)
	// By the date: the window is short, and SQLite would otherwise read the index of the cluster, a fortieth of the table or more.
	rows, err := s.rdb.QueryContext(ctx, `SELECT id, ts, actor, action, coalesce(target, ''), coalesce(details, '') FROM audit INDEXED BY audit_ts
		WHERE cluster IN (`+placeholders(len(clusters))+`) AND ts >= ? AND ts <= ?
		AND substr(action, 1, 7) = 'action.' AND substr(action, 1, 15) <> 'action.started.'
		AND (`+auditEndedOrUnsure+`)
		ORDER BY ts, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var a AuditEntry
		var details string
		if err := rows.Scan(&a.ID, &a.Ts, &a.Actor, &a.Action, &a.Target, &details); err != nil {
			return nil, err
		}
		if details != "" {
			a.Details = json.RawMessage(details)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
