package clusters

import (
	"net/http"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// noCluster names no cluster: the store reads all of them for an empty list, this list reads nothing.
const noCluster = "\x00"

// outgoingReader is what a caller reads of what left by the channels. It is applied before any count.
type outgoingReader struct {
	// operated are the clusters of the configuration that the caller operates, never empty.
	operated []string
	// mail says whether the caller reads a sent message, by the rule of the journal of the sent ones.
	mail func(store.MessageSent) bool
	// reserved says that the caller is neither an operator somewhere nor a super administrator. A message whose
	// clusters all left the configuration is still its author's: with one to read, the page is not reserved.
	reserved bool
	// scope says how many clusters operated holds: who operates nothing counts none, whatever stands in the list.
	scope outgoingScope
}

type outgoingScope struct {
	Clusters int  `json:"clusters"`
	All      bool `json:"all"`
}

func (h *handlers) outgoingReader(r *http.Request) outgoingReader {
	me := h.s.User(r)
	out := outgoingReader{
		mail:     func(m store.MessageSent) bool { return h.sentSeen(r, me, m) },
		reserved: !me.Super && !me.Operates(),
	}
	for _, c := range h.reg.List() {
		if me.RoleOn(c.Cfg.ID) == auth.RoleOperator {
			out.operated = append(out.operated, c.Cfg.ID)
		}
	}
	out.scope = outgoingScope{Clusters: len(out.operated), All: len(out.operated) > 0 && len(out.operated) == len(h.reg.List())}
	if len(out.operated) == 0 {
		out.operated = []string{noCluster}
	}
	return out
}
