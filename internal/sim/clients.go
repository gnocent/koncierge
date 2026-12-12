package sim

import (
	"fmt"
	"time"
)

// The preset clients is small and four groups whose clients change over ten days, for the screens that tell who arrived or left
// (the clients of a group, the machines): checkout-api goes from 3 to 5 members at ClientsGrow (two names never seen, one on a new address), report-builder
// from 4 members on 3 machines to 2 at ClientsShrink (two names gone, and the address of the third machine), event-fanout changes
// all its names each hour (names that change), inventory-sync keeps its static members and rebalances at ClientsRebalance (the
// holder of its partitions is the same for the days since). The other presets do not change.
const (
	ClientsRebalance = 7 * 24 * time.Hour            // the cluster is read for ten days; these are the dates from its start
	ClientsGrow      = 9*24*time.Hour + 20*time.Hour // four hours before the end of the history: new names, one on a new address, told in the last 24 h
	ClientsShrink    = 9*24*time.Hour + time.Hour    // the two names and the machine are seen for nine days, absent from then; judged gone 12 h later (store.ClientGoneMin), ten hours before the end
)

func clientsSpec() Spec {
	s := smallSpec()
	for i := range s.Groups { // the machines of the groups of small are drawn from the seed: fixed, so that clients-end finds the same ones
		s.Groups[i].Host = fmt.Sprintf("10.30.9.%d0", i+1)
	}
	s.Groups = append(s.Groups,
		GroupSpec{Name: "checkout-api", Topics: []string{"orders"}, Members: 3, Hosts: 3, Host: "10.30.1.10"},
		GroupSpec{Name: "report-builder", Topics: []string{"payments"}, Members: 4, Hosts: 3, Host: "10.30.2.10"},
		GroupSpec{Name: "event-fanout", Topics: []string{"clickstream"}, Members: 6, Hosts: 2, Host: "10.30.3.10", Churn: time.Hour},
		GroupSpec{Name: "inventory-sync", Topics: []string{"audit-log"}, Members: 2, Hosts: 2, Host: "10.30.4.10", Instances: []string{"inventory-pod-0", "inventory-pod-1"}},
	)
	s.Script = append(s.Script,
		Step{After: ClientsRebalance, Do: func(c *Cluster) { _ = c.SetGroupMembers("inventory-sync", 2) }},
		Step{After: ClientsGrow, Do: func(c *Cluster) { // the fourth member is on a fourth machine, a new address
			c.mu.Lock()
			c.byGroup["checkout-api"].hosts = 4
			c.mu.Unlock()
			_ = c.SetGroupMembers("checkout-api", 5)
		}},
		Step{After: ClientsShrink, Do: func(c *Cluster) { _ = c.SetGroupMembers("report-builder", 2) }},
	)
	return s
}

// The preset clients-end is the preset clients as it is after its ten days (ClientsHistory): checkout-api has its 5 members,
// report-builder its 2, and the names of event-fanout go on from the tenth day. It starts there and plays no step, for a server
// that starts on a history written by the preset clients (web/e2e/seed): nobody is seen gone or back at its first reading.
const ClientsHistory = 10 * 24 * time.Hour

func clientsEndSpec() Spec {
	s := clientsSpec()
	for i := range s.Groups {
		switch g := &s.Groups[i]; g.Name {
		case "checkout-api":
			g.Members, g.Hosts = 5, 4
		case "report-builder":
			g.Members = 2
		case "event-fanout":
			g.Aged = ClientsHistory
		}
	}
	s.Script = s.Script[:len(s.Script)-3] // the three steps of clientsSpec: all played
	return s
}
