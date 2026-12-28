package clusters

import (
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// What a list of groups says of how they are coordinated and how their load is shared: the coordinator (and whether it can be reached),
// the balance between the members, and the filters on them (host, net, coordinator, broker, balance).

// groupBalanceOut is the balance of a group in a list: the state, the busiest member's share, and the members with no partition.
type groupBalanceOut struct {
	State  string   `json:"state"`
	WorstX *float64 `json:"worst_x,omitempty"`
	Idle   int      `json:"idle,omitempty"`
}

// balanceStates are the values of the filter balance, in the order of the blocks.
var balanceStates = []string{diag.BalanceBalanced, diag.BalanceUnbalanced, diag.BalanceIdle, diag.BalanceNoMember, diag.BalanceUnmeasured, diag.BalanceNotApplicable}

// rateOf gives the rate at which a partition is written, live (over the last 6 minutes of the ends of the logs, the same window as the lists); at a date there is
// none, and every group is unmeasured there.
func (v *view) partitionRate() func(topic string, p int32) (float64, bool) {
	if !v.Live {
		return func(string, int32) (float64, bool) { return 0, false }
	}
	return v.Snapshot.Rate
}

// partitionLag gives the lag of a group on a partition, live; unknown at a date.
func (v *view) partitionLag() func(group, topic string, p int32) (int64, bool) {
	if !v.Live {
		return func(string, string, int32) (int64, bool) { return 0, false }
	}
	return v.Snapshot.Lag
}

func balanceOut(b diag.Balance) *groupBalanceOut {
	return &groupBalanceOut{State: b.State, WorstX: b.WorstX, Idle: b.Idle}
}

// coordinatorFilter reads coordinator=<id> (the identifier of a broker, 0 allowed).
func coordinatorParam(r *http.Request) (*int32, error) {
	v := r.URL.Query().Get("coordinator")
	if v == "" {
		return nil, nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 0 {
		return nil, api.BadRequest("invalid coordinator=" + v + " (expected a broker identifier)")
	}
	id := int32(n)
	return &id, nil
}

// brokersParam reads broker=1,2 (or repeated): the identifiers of brokers; one that is no broker of the cluster gives no group.
func brokersParam(r *http.Request) ([]int32, error) {
	var out []int32
	for _, v := range r.URL.Query()["broker"] {
		for _, s := range strings.Split(v, ",") {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			n, err := strconv.ParseInt(s, 10, 32)
			if err != nil || n < 0 {
				return nil, api.BadRequest("invalid broker=" + s + " (expected broker identifiers, separated by commas)")
			}
			if !slices.Contains(out, int32(n)) {
				out = append(out, int32(n))
			}
		}
	}
	return out, nil
}

// netParam reads net=<CIDR>: the groups that have a member on that subnet.
func netParam(r *http.Request) (*netip.Prefix, error) {
	v := strings.TrimSpace(r.URL.Query().Get("net"))
	if v == "" {
		return nil, nil
	}
	p, err := netip.ParsePrefix(v)
	if err != nil {
		return nil, api.BadRequest("invalid net=" + v + " (expected a CIDR such as 10.20.3.0/24)")
	}
	p = p.Masked()
	return &p, nil
}

// inNet says whether an address (as a member declared it) is on a subnet.
func inNet(p netip.Prefix, host string) bool {
	a, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(diag.CleanHost(host), "["), "]"))
	if err != nil {
		return false
	}
	return p.Contains(a.WithZone("").Unmap())
}

// where are the filters of a list that are not blocks: they say where a group runs and what coordinates it.
type groupWhere struct {
	host        string
	net         *netip.Prefix
	coordinator *int32
	brokers     []int32
}

func (w groupWhere) any() bool {
	return w.host != "" || w.net != nil || w.coordinator != nil || len(w.brokers) > 0
}

func groupWhereOf(r *http.Request) (w groupWhere, err error) {
	w.host = diag.CleanHost(r.URL.Query().Get("host"))
	if w.net, err = netParam(r); err != nil {
		return w, err
	}
	if w.coordinator, err = coordinatorParam(r); err != nil {
		return w, err
	}
	w.brokers, err = brokersParam(r)
	return w, err
}

// exposure gives, for each group, the brokers that lead a partition it has a position on (diag.BrokerGroups, one pass), when the filter
// broker is on.
func (w groupWhere) exposure(v *view) map[string]map[int32]bool {
	if len(w.brokers) == 0 {
		return nil
	}
	var off *source.OffsetsSample
	if v.Live {
		off = v.Snapshot.Offsets
	}
	out := map[string]map[int32]bool{}
	for id, list := range diag.BrokerGroups(v.Topology, off, v.partitionLag()) {
		if !slices.Contains(w.brokers, id) {
			continue
		}
		for _, bg := range list {
			if bg.Partitions == 0 {
				continue
			}
			if out[bg.Group] == nil {
				out[bg.Group] = map[int32]bool{}
			}
			out[bg.Group][id] = true
		}
	}
	return out
}

// keeps says whether a group is where the filters say; every filter given must hold (the brokers: any of them).
func (w groupWhere) keeps(g *source.Group, exposed map[string]map[int32]bool) bool {
	if w.coordinator != nil && g.Coordinator != *w.coordinator {
		return false
	}
	if w.host != "" && !slices.ContainsFunc(g.Members, func(m source.Member) bool { return diag.CleanHost(m.ClientHost) == w.host }) {
		return false
	}
	if w.net != nil && !slices.ContainsFunc(g.Members, func(m source.Member) bool { return inNet(*w.net, m.ClientHost) }) {
		return false
	}
	if len(w.brokers) > 0 && len(exposed[g.Name]) == 0 {
		return false
	}
	return true
}

// hereOf counts the members of a group that are where host or net say, and whether its leader is one of them.
func (w groupWhere) hereOf(g *source.Group, leaders *leaderResolver) (int, bool) {
	here := func(m source.Member) bool {
		return (w.host == "" || diag.CleanHost(m.ClientHost) == w.host) && (w.net == nil || inNet(*w.net, m.ClientHost))
	}
	n := 0
	for _, m := range g.Members {
		if here(m) {
			n++
		}
	}
	if n == 0 || leaders == nil {
		return n, false
	}
	lo, _ := leaders.of(g)
	if lo == nil {
		return n, false
	}
	for _, m := range g.Members {
		if m.ID == lo.Member {
			return n, here(m)
		}
	}
	return n, false
}
