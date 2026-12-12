package collector

import (
	"testing"

	"koncierge/internal/source"
)

// G5: when a coordinator did not answer (GroupsIncomplete), a group listed and described is still read; one not listed stays unobserved.
func TestClientsListedAndDescribedGroupIsReadWhenGroupsIncomplete(t *testing.T) {
	r := newRig(t)
	t0 := int64(1_800_000_000_000)
	grp := func(name string) source.Group {
		return source.Group{Name: name, Members: []source.Member{{ClientID: "app-1", ClientHost: "/10.0.0.1"}}}
	}
	r.coll.observeClients(&source.Topology{At: t0, Groups: []source.Group{grp("g"), grp("h")}})
	r.coll.observeClients(&source.Topology{At: t0 + hMs, GroupsIncomplete: true, Groups: []source.Group{grp("g")}})
	r.coll.clientMu.Lock()
	defer r.coll.clientMu.Unlock()
	g, h := r.coll.clients.groups["g"], r.coll.clients.groups["h"]
	if g.since.LastMs != t0+hMs {
		t.Errorf("g listed and described was not read: last %d h after t0", (g.since.LastMs-t0)/hMs)
	}
	if h.since.LastMs != t0 || h.since.JudgedMs != t0+hMs {
		t.Errorf("h not listed was read or not moved on: last %d judged %d (h after t0)", (h.since.LastMs-t0)/hMs, (h.since.JudgedMs-t0)/hMs)
	}
}
