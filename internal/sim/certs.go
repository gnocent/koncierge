package sim

import (
	"slices"
	"time"
)

// CertSpec is the end of one certificate that a simulated cluster is known by, in the terms of what the
// collector reads: the kind of source (broker, controller, registry, connect, agent, client or authority),
// its address or file, what a file serves, and the certificate of the chain that ends first.
type CertSpec struct {
	Source string
	Target string
	// For says what a file serves (cluster, controller, registry, connect:<name>, agent:brokers, agent:hosts).
	For     string
	Subject string
	// Role is leaf, intermediate or root; empty is leaf.
	Role string
	// In is how long after the creation of the cluster the certificate ends, on the clock of the
	// simulator: negative for one that has already ended.
	In time.Duration
}

// CertEnd is a certificate of a simulated cluster with its end as a date.
type CertEnd struct {
	Source, Target, For, Subject, Role string
	NotAfter                           time.Time
}

// certEnds dates the certificates of a spec from the creation of the cluster.
func certEnds(specs []CertSpec, now time.Time) []CertEnd {
	out := make([]CertEnd, 0, len(specs))
	for _, s := range specs {
		role := s.Role
		if role == "" {
			role = "leaf"
		}
		out = append(out, CertEnd{Source: s.Source, Target: s.Target, For: s.For, Subject: s.Subject, Role: role, NotAfter: now.Add(s.In)})
	}
	return out
}

// CertEnds gives the certificates that the cluster is known by, as the collector of a real one would read
// them; none for a preset that does not simulate any.
func (c *Cluster) CertEnds() []CertEnd { return slices.Clone(c.certs) }

// The ends of the simulated certificates are half a day past a whole number of days, so that "in 6 days"
// stays true for the half day that the cluster is up, whatever the way the days are counted.
const certHalfDay = 12 * time.Hour

// kafka4Certs gives the preset kafka4 the certificates and their expiry dates: a client certificate of
// Koncierge near its end, brokers and an authority file within the warning, eight brokers that share
// their renewal, a certificate of the Schema Registry that has ended, and a very long host name.
func kafka4Certs(s *Spec) {
	day := 24 * time.Hour
	at := func(days int) time.Duration { return time.Duration(days)*day + certHalfDay }
	s.Certs = []CertSpec{
		{Source: "client", Target: "/etc/koncierge/tls/client.pem", For: "cluster", Subject: "CN=koncierge-prod", In: at(6)},
		{Source: "broker", Target: "kafka-dc1-03.exemple.net:9093", Subject: "CN=kafka-dc1-03.exemple.net", In: at(27)},
		{Source: "authority", Target: "/etc/koncierge/tls/ca-interne.pem", For: "cluster", Subject: "CN=ca-interne", Role: "root", In: at(29)},
		{Source: "broker", Target: "kafka-dc3-12.paiements-prod.region-nord.exemple.net:9093", Subject: "CN=kafka-dc3-12.paiements-prod.region-nord.exemple.net", In: at(25)},
		{Source: "registry", Target: "schema-registry.exemple.net:8081", For: "registry", Subject: "CN=schema-registry.exemple.net", In: -at(2)},
	}
	for i := 1; i <= 8; i++ {
		host := "kafka-dc2-0" + string(rune('0'+i)) + ".exemple.net:9093"
		s.Certs = append(s.Certs, CertSpec{Source: "broker", Target: host, Subject: "CN=kafka-dc2.exemple.net", In: at(20)})
	}
}
