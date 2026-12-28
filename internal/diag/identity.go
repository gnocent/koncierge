package diag

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/source"
)

// The keys of the configuration of a broker that say who it is on the network (kept by the source, read by DescribeConfigs).
const (
	keyListeners    = "listeners"
	keyAdvertised   = "advertised.listeners"
	keyProtocolMap  = "listener.security.protocol.map"
	keyInterBroker  = "inter.broker.listener.name"
	minIdentityPeer = 3 // fewer brokers than this: nothing to be different from
)

// Where the addresses of an identity were read.
const (
	IdentityAdvertised = "advertised" // advertised.listeners
	IdentityListeners  = "listeners"  // listeners, advertised.listeners not set
	IdentityCollected  = "collected"  // the address the cluster gave the collection: the keys were not read
)

// What makes a broker different from its peers.
const (
	OddDomain    = "domain"    // its domain is not the one of the majority
	OddAddress   = "address"   // an IP address where the majority has a name, or the opposite
	OddPort      = "port"      // a port that is not the one that a strict majority shares
	OddListeners = "listeners" // another set of listener names
)

// Listener is one address that a broker announces.
type Listener struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int32  `json:"port"`
	Protocol string `json:"protocol,omitempty"`
	// IP says that Host is an address, not a name.
	IP bool `json:"ip,omitempty"`
}

// Identity is who a broker is on the network: the addresses it announces, which one the brokers use between themselves, and in what it
// differs from its peers.
type Identity struct {
	Source    string     `json:"source"`
	Listeners []Listener `json:"listeners"`
	// Inter is the listener of the replication (inter.broker.listener.name), empty when not read.
	Inter string `json:"inter,omitempty"`
	// Odd lists what differs from the peers, empty when nothing does or when there are fewer than three brokers.
	Odd []string `json:"odd,omitempty"`
	// Unaddressed says that the keys were read and announce no host: there is nothing to compare, which is not
	// the same as not read.
	Unaddressed bool `json:"-"`
}

// main is the address that stands for the broker in the comparison: the one of the replication, else the first.
func (i Identity) main() (Listener, bool) {
	for _, l := range i.Listeners {
		if i.Inter != "" && l.Name == i.Inter {
			return l, true
		}
	}
	if len(i.Listeners) > 0 {
		return i.Listeners[0], true
	}
	return Listener{}, false
}

func (l Listener) domain() string {
	if l.IP {
		return ""
	}
	if _, rest, ok := strings.Cut(l.Host, "."); ok {
		return rest
	}
	return ""
}

// parseListeners reads "NAME://host:port,NAME2://host:port" with the protocols of "NAME:PROTOCOL,...".
func parseListeners(s, protocols string) []Listener {
	proto := map[string]string{}
	for _, kv := range strings.Split(protocols, ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(kv), ":"); ok {
			proto[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	var out []Listener
	for _, part := range strings.Split(s, ",") {
		name, addr, ok := strings.Cut(strings.TrimSpace(part), "://")
		if !ok {
			continue
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil || host == "" { // "PLAINTEXT://:9092" binds every interface: no address to tell
			continue
		}
		n, _ := strconv.Atoi(port)
		l := Listener{Name: name, Host: host, Port: int32(n), Protocol: proto[name]}
		if _, err := netip.ParseAddr(host); err == nil {
			l.IP = true
		}
		out = append(out, l)
	}
	return out
}

// Identities gives the identity of every broker of the topology, with what sets it apart from its peers.
func Identities(t *source.Topology) map[int32]Identity {
	out := make(map[int32]Identity, len(t.Brokers))
	for i := range t.Brokers {
		b := &t.Brokers[i]
		id := Identity{Source: IdentityCollected, Inter: b.Config[keyInterBroker]}
		switch {
		case b.Config[keyAdvertised] != "":
			id.Source, id.Listeners = IdentityAdvertised, parseListeners(b.Config[keyAdvertised], b.Config[keyProtocolMap])
		case b.Config[keyListeners] != "":
			id.Source, id.Listeners = IdentityListeners, parseListeners(b.Config[keyListeners], b.Config[keyProtocolMap])
		}
		if len(id.Listeners) == 0 {
			id.Source, id.Unaddressed = IdentityCollected, id.Source != IdentityCollected
			if b.Host != "" {
				l := Listener{Host: b.Host, Port: b.Port}
				if _, err := netip.ParseAddr(b.Host); err == nil {
					l.IP = true
				}
				id.Listeners = []Listener{l}
			}
		}
		out[b.ID] = id
	}
	if len(t.Brokers) < minIdentityPeer {
		return out
	}
	// The value of each broker for each trait, then the value that a strict majority shares.
	type trait struct {
		kind string
		of   func(Identity) (string, bool)
	}
	traits := []trait{
		{OddDomain, func(i Identity) (string, bool) { l, ok := i.main(); return l.domain(), ok }},
		{OddAddress, func(i Identity) (string, bool) { l, ok := i.main(); return strconv.FormatBool(l.IP), ok }},
		{OddPort, func(i Identity) (string, bool) { l, ok := i.main(); return strconv.Itoa(int(l.Port)), ok }},
		{OddListeners, func(i Identity) (string, bool) {
			names := make([]string, len(i.Listeners))
			for k, l := range i.Listeners {
				names[k] = l.Name
			}
			slices.Sort(names)
			return strings.Join(names, ","), true
		}},
	}
	for _, tr := range traits {
		// A broker whose listeners are only the host the collection knows it by says nothing of its network: no trait counts it or marks it.
		of := func(i Identity) (string, bool) {
			if i.Source == IdentityCollected {
				return "", false
			}
			return tr.of(i)
		}
		count := map[string]int{}
		n := 0
		for _, id := range out {
			if v, ok := of(id); ok {
				count[v]++
				n++
			}
		}
		if n < minIdentityPeer {
			continue
		}
		major, has := "", false
		for v, c := range count {
			if c*2 > n {
				major, has = v, true
			}
		}
		if !has {
			continue
		}
		for bid, id := range out {
			if v, ok := of(id); ok && v != major {
				id.Odd = append(id.Odd, tr.kind)
				out[bid] = id
			}
		}
	}
	return out
}
