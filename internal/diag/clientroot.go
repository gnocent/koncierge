package diag

import (
	"net/netip"
	"regexp"
	"strings"
)

// NoClientID is the root of a member that declares no client.id.
const NoClientID = "(sans client.id)"

var (
	// the suffix that Kafka Streams adds to the client.id of each of its threads
	streamThread = regexp.MustCompile(`-StreamThread-\d+-(restore-)?consumer$`)
	uuidSuffix   = regexp.MustCompile(`[-_.]?[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	numberSuffix = regexp.MustCompile(`[-_.]\d+$`)
)

// ClientRoot is what the client.ids of the instances of one application have in common: the Kafka Streams thread suffix is removed,
// then every UUID (and the separator before it), then a number at the end (-3, _3, .3). A client.id that is empty is NoClientID. A
// client.id that is only a number or a UUID keeps itself, never an empty root.
func ClientRoot(id string) string {
	if id == "" {
		return NoClientID
	}
	root := streamThread.ReplaceAllString(id, "")
	if r := uuidSuffix.ReplaceAllString(root, ""); r != "" {
		root = r
	}
	if r := numberSuffix.ReplaceAllString(root, ""); r != "" {
		root = r
	}
	return root
}

// ClientName is the name that "new" and "gone" follow (B3c): the Kafka Streams thread suffix and every UUID are removed like
// ClientRoot does, but the number at the end stays, so that orders-enricher-4 is its own client (its root is known already). An
// empty client.id is NoClientID; one that is only a UUID keeps itself.
func ClientName(id string) string {
	if id == "" {
		return NoClientID
	}
	name := streamThread.ReplaceAllString(id, "")
	if n := uuidSuffix.ReplaceAllString(name, ""); n != "" {
		name = n
	}
	return name
}

// The widths of the grouping of the machines: group_by 24 is a /24 for an IPv4 address (a /64 for IPv6), 16 a /16 (a /48), 0 none.
const (
	NetBy24 = 24
	NetBy16 = 16
	NetNone = 0
)

// NetOf is the subnet of a member's address, as the pseudo-rack of the clients: "10.20.3.0/24". The address comes as the coordinator wrote
// it (a leading "/" is ignored). ok is false for what is not an IP address (a name); the none grouping gives "" and true.
func NetOf(host string, groupBy int) (string, bool) {
	host = strings.TrimPrefix(strings.TrimSpace(host), "/")
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	a, err := netip.ParseAddr(host)
	if err != nil {
		return "", false
	}
	a = a.WithZone("").Unmap()
	if groupBy == NetNone {
		return "", true
	}
	bits := 24
	if a.Is6() {
		bits = 64
	}
	if groupBy == NetBy16 {
		bits = 16
		if a.Is6() {
			bits = 48
		}
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return "", false
	}
	return p.String(), true
}

// CleanHost is an address without the "/" that Kafka writes before it.
func CleanHost(host string) string { return strings.TrimPrefix(strings.TrimSpace(host), "/") }
