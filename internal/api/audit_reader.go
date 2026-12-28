package api

import (
	"encoding/json"
	"net/http"
	"slices"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// AuditReader is what one person may read of the journal. Every reading of it starts here: the scope goes into the query before
// anything is counted or computed.
type AuditReader struct {
	me       auth.User
	mine     bool
	scope    store.AuditScope
	clusters []string
	known    func(string) bool // nil: every cluster named is taken as configured
}

// AuditReader gives the reader of the journal for this request, or of "my actions" with mine; false when it has been refused (the
// answer is written).
func (s *Server) AuditReader(w http.ResponseWriter, r *http.Request, mine bool) (AuditReader, bool) {
	filters, err := parseAuditFilters(r)
	if err != nil {
		s.Fail(w, r, err)
		return AuditReader{}, false
	}
	me := s.User(r)
	rd := AuditReader{me: me, mine: mine, clusters: filters.Clusters, known: s.known}
	if mine {
		for _, c := range filters.Clusters {
			if s.hidden(me, c) {
				WriteError(w, http.StatusNotFound, "not_found", "unknown cluster")
				return AuditReader{}, false
			}
		}
		return rd, true
	}
	// One platform access: a condition added to the scope of the caller, which sees nothing more by it, except the lines of
	// the door of that access (platform.*, whose target is its name) for a super administrator of a session, operator or not:
	// the link of the settings leads there. The entries done for a person stay in the scope of the operator.
	platform := r.URL.Query().Get("platform")
	if !me.Operates() && !(me.Super && platform != "") {
		s.deniedBy(r, me, "", "operator")
		WriteError(w, http.StatusForbidden, "forbidden", "operator role required")
		return AuditReader{}, false
	}
	for _, c := range filters.Clusters {
		// The journal of a cluster is for its operators; whoever does not see it is told it is not there.
		switch {
		case s.hidden(me, c):
			WriteError(w, http.StatusNotFound, "not_found", "unknown cluster")
			return AuditReader{}, false
		case me.RoleOn(c) != auth.RoleOperator:
			s.deniedBy(r, me, c, "operator")
			WriteError(w, http.StatusForbidden, "forbidden", "operator role required")
			return AuditReader{}, false
		}
	}
	rd.scope = auditScope(me)
	if len(filters.Clusters) == 1 {
		rd.scope.Prefix = filters.Clusters[0] + "/"
	}
	if rd.scope.Platform = platform; platform != "" && me.Super {
		rd.scope.Door = true
	}
	return rd, true
}

// ClusterAuditReader is the reader of the journal of one cluster for me; false when me does not operate it, and then the
// journal is not to be read at all.
func (s *Server) ClusterAuditReader(me auth.User, cluster string) (AuditReader, bool) {
	if me.RoleOn(cluster) != auth.RoleOperator {
		return AuditReader{}, false
	}
	rd := AuditReader{me: me, clusters: []string{cluster}, scope: auditScope(me), known: s.known}
	rd.scope.Prefix = cluster + "/"
	return rd, true
}

// Query puts the scope of the reader, and the clusters asked for, on a query.
func (a AuditReader) Query(q store.AuditQuery) store.AuditQuery {
	q.Clusters, q.Clean = a.clusters, a.Clean
	if a.mine {
		q.Actor, q.Mine = "", a.me.Name
		q.Hidden, q.Visible, q.VisibleSet = mineScope(a.me)
		return q
	}
	q.Scope, q.Keep = a.scope, a.Keep
	return q
}

// Keep says whether an entry that the query gave may be shown: the composed messages name no target, so the query does not hold
// them back. "My actions" are the reader's own.
func (a AuditReader) Keep(e store.AuditEntry) bool {
	return a.mine || !messageEntryHidden(a.me, e.Actor, e.Action, e.Details, a.known)
}

// Clean takes out of an entry the names of the clusters that the reader has no role on.
func (a AuditReader) Clean(e store.AuditEntry) store.AuditEntry {
	e.Details = visibleClusters(a.me, e.Details)
	return e
}

// Sees says whether the reader may read what bears on a cluster; "" stands for an entry that has none.
func (a AuditReader) Sees(cluster string) bool {
	switch {
	case a.mine:
		return cluster == "" || a.me.RoleOn(cluster) != auth.RoleNone
	case cluster == "":
		return a.scope.Only == nil
	}
	return a.me.RoleOn(cluster) == auth.RoleOperator
}

// counted is Keep on the entries that AuditCounts reads one by one.
func (a AuditReader) counted() func(store.AuditEntry) bool {
	if a.mine {
		return nil
	}
	return a.Keep
}

// pruneClusters drops the clusters that the reader has no role on from a map of roles by cluster, or from a list of them;
// false when there is neither.
func pruneClusters(me auth.User, raw json.RawMessage) (json.RawMessage, bool) {
	var clusters map[string]json.RawMessage
	if json.Unmarshal(raw, &clusters) != nil {
		var list []string
		if json.Unmarshal(raw, &list) != nil {
			return raw, false
		}
		list = slices.DeleteFunc(list, func(id string) bool { return me.RoleOn(id) == auth.RoleNone })
		out, err := json.Marshal(list)
		return out, err == nil
	}
	for id := range clusters {
		if me.RoleOn(id) == auth.RoleNone {
			delete(clusters, id)
		}
	}
	out, err := json.Marshal(clusters)
	return out, err == nil
}
