// Package chronicle holds the pure part of the chronicle of an object: what the object is, who its neighbours are
// (one hop, from a topology), and, later, how what happened around it is put in order.
package chronicle

// Kinds of object. A connector is named connect/<name> in the events, as elsewhere.
const (
	KindCluster   = "cluster"
	KindBroker    = "broker"
	KindTopic     = "topic"
	KindGroup     = "group"
	KindConnector = "connector"
)

// Relations of a neighbour to the object that was asked for (one hop only).
const (
	RelSelf       = "self"
	RelReadBy     = "read_by"   // a group that has a member assigned to the topic
	RelReads      = "reads"     // a topic that a group reads
	RelHostedBy   = "hosted_by" // a broker that holds a replica of a partition of the topic
	RelLeads      = "leads"     // a broker that leads a partition of the topic or of what the group reads
	RelCoordinate = "coordinates"
)

// MaxNear is how many neighbours are kept; the rest is counted.
const MaxNear = 200

// Object is something that has a chronicle.
type Object struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Near is an object close to the one asked for, with how.
type Near struct {
	Object
	Relation string `json:"relation"`
}
