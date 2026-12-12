package store

import (
	"context"
	"reflect"
	"testing"
)

// oldScopeQuery is the condition of a scope as AuditsIn wrote it before it moved to scopeWhere: the reference that the new
// one must give the same entries as.
func oldScopeQuery(sc AuditScope) (string, []any) {
	q := ``
	var args []any
	starts := func(prefix string) string {
		args = append(args, len(prefix), prefix)
		return `coalesce(substr(target, 1, ?) = ?, 0)`
	}
	scope := ``
	if sc.Prefix != "" {
		scope += ` AND ` + starts(sc.Prefix)
	}
	if sc.Only != nil {
		if len(sc.Only) == 0 {
			scope += ` AND 0`
		} else {
			scope += ` AND (`
			for i, p := range sc.Only {
				if i > 0 {
					scope += ` OR `
				}
				scope += starts(p)
			}
			scope += `)`
		}
	}
	for _, p := range sc.Except {
		scope += ` AND NOT ` + starts(p)
	}
	scopeArgs := args
	args = nil
	if sc.Platform == "" {
		q += scope
		args = scopeArgs
	} else {
		door := `(substr(action, 1, 9) = 'platform.' AND target = ?)`
		delegated := `coalesce(CASE WHEN json_valid(details) THEN json_extract(details, '$.platform') END, '') = ?`
		if sc.Door && sc.Prefix == "" {
			q += ` AND (` + door + ` OR (1=1` + scope + ` AND ` + delegated + `))`
			args = append(args, sc.Platform)
			args = append(args, scopeArgs...)
			args = append(args, sc.Platform)
		} else {
			q += ` AND ((` + door + ` OR ` + delegated + `)` + scope + `)`
			args = append(args, sc.Platform, sc.Platform)
			args = append(args, scopeArgs...)
		}
	}
	return q, args
}

func scopeIDs(t *testing.T, st *Store, where string, args []any) []int64 {
	t.Helper()
	rows, err := st.rdb.QueryContext(context.Background(), `SELECT id FROM audit WHERE 1=1`+where+` ORDER BY id DESC`, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	return ids
}

// scopeWhere keeps the entries that the condition of AuditsIn kept, for each form of scope, on one set of entries; and the
// entries AuditsIn serves are those.
func TestAuditScopeWhereEqualsTheOldCondition(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	st.Audit(ctx, "admin", "platform.create", "agent", nil)
	st.Audit(ctx, "platform", "platform.refused_address", "agent", map[string]string{"address": "10.9.9.9"})
	st.Audit(ctx, "bob", "assistant.tool", "banc/list_topics", map[string]any{"platform": "agent"})
	st.Audit(ctx, "bob", "assistant.tool", "list_clusters", map[string]any{"platform": "agent"})
	st.Audit(ctx, "bob", "assistant.tool", "other/list_topics", map[string]any{"platform": "other"})
	st.Audit(ctx, "admin", "topic.create", "banc/orders", nil)
	st.Audit(ctx, "admin", "topic.create", "atelier/orders", nil)
	st.Audit(ctx, "admin", "topic.create", "bancal/orders", nil)
	st.Audit(ctx, "admin", "login", "", nil)
	st.Audit(ctx, "admin", "session.revoke", "bob", nil)
	for name, sc := range map[string]AuditScope{
		"everything":        {},
		"prefix":            {Prefix: "banc/"},
		"only empty":        {Only: []string{}},
		"only one":          {Only: []string{"banc/"}},
		"only two":          {Only: []string{"banc/", "atelier/"}},
		"except":            {Except: []string{"banc/"}},
		"only and except":   {Only: []string{"banc/", "atelier/"}, Except: []string{"atelier/"}},
		"platform":          {Platform: "agent"},
		"platform, only":    {Platform: "agent", Only: []string{"banc/"}},
		"platform, none":    {Platform: "agent", Only: []string{}},
		"platform, except":  {Platform: "agent", Except: []string{"banc/"}},
		"door":              {Platform: "agent", Door: true},
		"door, none":        {Platform: "agent", Door: true, Only: []string{}},
		"door, only":        {Platform: "agent", Door: true, Only: []string{"banc/"}},
		"door, except":      {Platform: "agent", Door: true, Except: []string{"banc/"}},
		"door and prefix":   {Platform: "agent", Door: true, Prefix: "banc/"},
		"platform, prefix":  {Platform: "agent", Prefix: "banc/"},
		"unknown access":    {Platform: "nobody"},
		"prefix, only, exc": {Prefix: "banc", Only: []string{"banc/"}, Except: []string{"banc/x"}},
	} {
		ow, oa := oldScopeQuery(sc)
		nw, na := scopeWhere(sc)
		if ow != nw || !reflect.DeepEqual(oa, na) {
			t.Errorf("%s: condition changed:\n old %s %v\n new %s %v", name, ow, oa, nw, na)
		}
		want := scopeIDs(t, st, ow, oa)
		got, err := st.AuditsIn(ctx, sc, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, e := range got {
			ids = append(ids, e.ID)
		}
		if !reflect.DeepEqual(ids, want) {
			t.Errorf("%s: AuditsIn %v, the old condition %v", name, ids, want)
		}
	}
	if got, _ := st.AuditsIn(ctx, AuditScope{Only: []string{"banc/"}}, 100, 0); len(got) != 2 {
		t.Errorf("a reader of banc/ must not read bancal/: %d entries, want 2", len(got))
	}
}
