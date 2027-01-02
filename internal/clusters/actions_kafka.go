package clusters

import (
	"net"
	"slices"
	"strconv"

	"koncierge/internal/security"
	"koncierge/internal/source"
)

// placeholderBroker stands for the address of a broker that no reading gave yet.
const placeholderBroker = "<broker:port>"

// kafkaOut is the command of the tools of Kafka that does what a gesture on the rights, the accounts or the quotas
// does. It is a copy for the person who previews: it goes in the answer to the preview only, never in the fingerprint,
// a request that waits, the journal or the audit trail, and never holds a password (File, the content of the file that
// an account reads, says <password>).
type kafkaOut struct {
	Command string `json:"command"`
	File    string `json:"file,omitempty"`
	// Traced says that the Journal sees the change when it is made that way: only the ACLs are followed, and
	// only while their follow-up works.
	Traced bool `json:"traced"`
}

// brokerAddress is the address that a command names: the first broker of the last topology read, or the placeholder
// (the accounts and the quotas do not read the topology).
func (c *Cluster) brokerAddress() string {
	if c.coll == nil {
		return placeholderBroker
	}
	t := c.coll.Latest().Topology
	if t == nil || len(t.Brokers) == 0 {
		return placeholderBroker
	}
	return brokerAt(t.Brokers)
}

func brokerAt(brokers []source.Broker) string {
	first := slices.MinFunc(brokers, func(a, b source.Broker) int { return int(a.ID - b.ID) })
	if first.Host == "" || first.Port == 0 {
		return placeholderBroker
	}
	return net.JoinHostPort(first.Host, strconv.Itoa(int(first.Port)))
}

// withKafka gives the plan its command, once the preview is computed: none while something blocks the plan (a command
// that Koncierge refuses is not given), and none for a gesture that has no such command.
func (c *Cluster) withKafka(plan planOut, p *prepared) planOut {
	if p.kafka == nil || len(plan.Blockers) > 0 {
		return plan
	}
	k := p.kafka(c.brokerAddress())
	if k.Command == "" {
		return plan
	}
	k.Traced = isACLKind(plan.Kind) && c.coll != nil && c.coll.ACLTracking().State == security.StateOK
	plan.Kafka = &k
	return plan
}

func isACLKind(kind string) bool { return kind == actACLCreate || kind == actACLDelete }
