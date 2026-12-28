package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/store"
)

// The values of show= on the journal: everything, what was done (gestures), what was read, what the collection saw change,
// what was refused.
const (
	ShowAll     = "all"
	ShowActions = "actions"
	ShowReads   = "reads"
	ShowChanges = "changes"
	ShowDenied  = "denied"
)

// auditParams are the filters of the page of the journal, read from the address and checked. Nothing here widens what a
// person may read: the scope of the caller is added by the handler.
type auditParams struct {
	Show string
	// Query holds the filters that the store applies (not the scope, the cursor or the page).
	Query store.AuditQuery
	// Unknown says actor=unknown: only the changes that no gesture explains, so no gesture at all.
	Unknown bool
	// Clusters are the clusters asked for, in the order of the address.
	Clusters []string
}

// maxAuditText bounds the text searched (the search reads the whole journal by slices).
const maxAuditText = 200

func parseAuditFilters(r *http.Request) (auditParams, error) {
	q := r.URL.Query()
	p := auditParams{Show: ShowAll}
	if v := q.Get("show"); v != "" {
		if !slices.Contains([]string{ShowAll, ShowActions, ShowReads, ShowChanges, ShowDenied}, v) {
			return p, BadRequest("invalid show=" + v + " (expected all, actions, reads, changes or denied)")
		}
		p.Show = v
	}
	switch p.Show {
	case ShowActions:
		p.Query.Nature = store.NatureGesture
	case ShowReads:
		p.Query.Nature = store.NatureRead
	case ShowDenied:
		p.Query.Nature = store.NatureDenied
	case ShowChanges:
		p.Query.Nature = store.NatureChange // no entry of the journal has it: only the changes are read
	}
	for _, k := range q["kind"] {
		if !slices.Contains(store.AuditFamilies, k) {
			return p, BadRequest("invalid kind=" + k + " (expected " + strings.Join(store.AuditFamilies, ", ") + ")")
		}
		if !slices.Contains(p.Query.Families, k) {
			p.Query.Families = append(p.Query.Families, k)
		}
	}
	if a := q.Get("actor"); a == "unknown" {
		p.Unknown = true
	} else {
		p.Query.Actor = a
	}
	p.Query.Object = q.Get("object")
	if p.Query.Text = q.Get("q"); len(p.Query.Text) > maxAuditText {
		return p, BadRequest("q= is too long (" + strconv.Itoa(maxAuditText) + " characters at most)")
	}
	var err error
	if p.Query.From, err = auditTime(q.Get("from"), "from"); err != nil {
		return p, err
	}
	if p.Query.To, err = auditTime(q.Get("to"), "to"); err != nil {
		return p, err
	}
	if p.Query.From > 0 && p.Query.To > 0 && p.Query.From > p.Query.To {
		return p, BadRequest("from= is after to=")
	}
	for _, c := range q["cluster"] {
		if c != "" && !slices.Contains(p.Clusters, c) {
			p.Clusters = append(p.Clusters, c)
		}
	}
	return p, nil
}

// ParseAuditFilters reads the filters of the journal for a route of another package: the query they make, the show asked for
// and whether the author is unknown.
func ParseAuditFilters(r *http.Request) (store.AuditQuery, string, bool, error) {
	p, err := parseAuditFilters(r)
	return p.Query, p.Show, p.Unknown, err
}

// auditTime reads a date in epoch milliseconds (empty: none).
func auditTime(v, name string) (int64, error) {
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, BadRequest("invalid " + name + "=" + v + " (expected epoch milliseconds)")
	}
	return n, nil
}
