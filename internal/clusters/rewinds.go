package clusters

import (
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/store"
)

// auditTrail boxes the audit trail given to a cluster, for an atomic pointer.
type auditTrail struct{ connecthistory.Audits }

// readAudits gives the collector of each cluster the audit trail, where a rewind of the positions of a
// group finds out whether Koncierge wrote them (see collector.rewindAuthor), and gives it to the cluster, where
// the changes of its connectors find the gesture that explains them (see connecthistory.Attribute).
func (r *Registry) readAudits(st *store.Store) {
	for _, c := range r.list {
		c.audits.Store(&auditTrail{st})
		if c.coll != nil {
			c.coll.SetAudits(st)
		}
	}
}
