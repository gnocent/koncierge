package store

// scopeWhere is the condition of a scope on the table audit, as text that continues a WHERE clause (it starts with " AND ", or
// is empty when the scope keeps everything) and the arguments it takes, in order. The page of the journal and the filters that
// come with it all take their scope from here, so that no filter reads wider than the person may.
func scopeWhere(sc AuditScope) (string, []any) {
	var args []any
	starts := func(prefix string) string {
		args = append(args, len(prefix), prefix)
		return `coalesce(substr(target, 1, ?) = ?, 0)`
	}
	// The scope of the reader: a condition (the arguments it takes are added as it is written).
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
		return scope, scopeArgs
	}
	var q string
	door := `(substr(action, 1, 9) = 'platform.' AND target = ?)`
	delegated := `coalesce(CASE WHEN json_valid(details) THEN json_extract(details, '$.platform') END, '') = ?`
	if sc.Door && sc.Prefix == "" {
		// The door, or (the scope and the entries for a person).
		q += ` AND (` + door + ` OR (1=1` + scope + ` AND ` + delegated + `))`
		args = append(args, sc.Platform)
		args = append(args, scopeArgs...)
		args = append(args, sc.Platform)
	} else {
		q += ` AND ((` + door + ` OR ` + delegated + `)` + scope + `)`
		args = append(args, sc.Platform, sc.Platform)
		args = append(args, scopeArgs...)
	}
	return q, args
}
