package store

import "strings"

// Some actions wrote the bare name of their cluster as their target: a recheck of the rights of Koncierge, and the saves of
// the dashboard of a cluster. Their lines are still in the journals, and every reading attaches them to that cluster.
const auditBareActions = `action IN ('koncierge.rights.refresh', 'dashboard.save')`

// auditClusterSQL is the cluster of an entry, NULL when it has none.
const auditClusterSQL = `coalesce(cluster, CASE WHEN ` + auditBareActions + ` THEN nullif(target, '') END)`

// CutTarget gives the cluster of an entry and the object it bears on; found is false when the entry names no cluster, and
// the object is then the whole target.
func CutTarget(action, target string) (cluster, object string, found bool) {
	if cluster, object, found = strings.Cut(target, "/"); found {
		return cluster, object, true
	}
	if target != "" && (action == "koncierge.rights.refresh" || action == DashboardAuditAction) {
		return target, "", true
	}
	return "", target, false
}
