package store

import (
	"context"
	"database/sql"
	"math"
	"slices"
	"sort"

	"koncierge/internal/source"
)

// MaxGroupSpans bounds what is read of one group over a period; above it the answer says Truncated and the
// caller takes the period for unknown.
const MaxGroupSpans = 2000

// GroupSpan is one interval of the history of a group: what its members were between two readings.
type GroupSpan struct {
	From, To     int64 // ms; To is the end of the period for the interval still open
	State        string
	ProtocolType string // empty: the group was listed but not described (refused or failed): unknown, not empty
	Members      []source.Member
}

// GroupMembersOver gives the intervals of the group name that overlap [from, to] (ms), oldest first, clipped to
// the period. An interval whose protocol type is empty is unknown (the reading was refused or failed): it is not
// "no member". truncated says that more than MaxGroupSpans intervals exist: the list is cut and not to be trusted.
func (h *History) GroupMembersOver(ctx context.Context, name string, from, to int64) (spans []GroupSpan, truncated bool, err error) {
	weeks, err := h.weeksBetween(ctx, from, to)
	if err != nil {
		return nil, false, err
	}
	byFrom := map[int64]GroupSpan{}
	closed := map[int64]bool{}
	for _, d := range weeks {
		err := queryRows(ctx, d.r, `SELECT state, protocol_type, members_json, valid_from, valid_to FROM group_iv
			WHERE name = ? AND valid_from < ? AND (valid_to IS NULL OR valid_to > ?) ORDER BY valid_from LIMIT ?`,
			[]any{name, to, from, MaxGroupSpans + 1}, func(r *sql.Rows) error {
				var s GroupSpan
				var members string
				var proto sql.NullString
				var end sql.NullInt64
				if err := r.Scan(&s.State, &proto, &members, &s.From, &end); err != nil {
					return err
				}
				s.ProtocolType, s.Members = proto.String, parseMembers(members)
				s.To = to
				if end.Valid && end.Int64 < to {
					s.To = end.Int64
				}
				// a week that keeps the key frame of the one before repeats its open interval: the closed copy wins
				if _, seen := byFrom[s.From]; seen && closed[s.From] && !end.Valid {
					return nil
				}
				byFrom[s.From] = s
				closed[s.From] = end.Valid
				return nil
			})
		if err != nil {
			return nil, false, err
		}
	}
	for _, s := range byFrom {
		if s.From < from {
			s.From = from
		}
		spans = append(spans, s)
	}
	sort.Slice(spans, func(a, b int) bool { return spans[a].From < spans[b].From })
	if len(spans) > MaxGroupSpans {
		return slices.Clone(spans[:MaxGroupSpans]), true, nil
	}
	return spans, false, nil
}

// groupIv is one interval of existence of a group.
type groupIv struct {
	name     string
	from, to int64 // to is math.MaxInt64 while open
}

// ivs gives the intervals of a week. A closed week without the index is read once and kept: its file does not change,
// and a scan of it at every call is what the index spares. The week being written, with or without the index, is read
// each time (the index is not built on it: it is left, and the scan is what it costs).
func (h *History) ivs(ctx context.Context, d *weekDB, from, to int64) ([]groupIv, error) {
	scan := func(q string, args []any) ([]groupIv, error) {
		var out []groupIv
		err := queryRows(ctx, d.r, q, args, func(r *sql.Rows) error {
			var v groupIv
			var end sql.NullInt64
			if err := r.Scan(&v.name, &v.from, &end); err != nil {
				return err
			}
			v.to = math.MaxInt64
			if end.Valid {
				v.to = end.Int64
			}
			out = append(out, v)
			return nil
		})
		return out, err
	}
	indexed := false
	if err := queryRows(ctx, d.r, `SELECT 1 FROM sqlite_master WHERE name = 'group_iv_span'`, nil, func(*sql.Rows) error { indexed = true; return nil }); err != nil {
		return nil, err
	}
	if indexed || d.ToMs > h.clock.Now().UnixMilli() {
		return scan(`SELECT DISTINCT name, valid_from, valid_to FROM group_iv WHERE valid_from < ? AND (valid_to IS NULL OR valid_to > ?)`, []any{to, from})
	}
	d.namesMu.Lock()
	defer d.namesMu.Unlock()
	if !d.namesRead {
		all, err := scan(`SELECT DISTINCT name, valid_from, valid_to FROM group_iv`, nil)
		if err != nil {
			return nil, err
		}
		d.names, d.namesRead = all, true
		d.namesReads++
	}
	return slices.Clone(d.names), nil
}

// GroupsSeen lists the groups that existed at some time in [from, to] (ms), sorted: a group that is gone still is
// one the application had.
func (h *History) GroupsSeen(ctx context.Context, from, to int64) ([]string, error) {
	weeks, err := h.weeksBetween(ctx, from, to)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, d := range weeks {
		ivs, err := h.ivs(ctx, d, from, to)
		if err != nil {
			return nil, err
		}
		for _, v := range ivs {
			if v.from < to && v.to > from {
				seen[v.name] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}
