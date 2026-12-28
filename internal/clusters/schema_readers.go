package clusters

import (
	"context"

	"koncierge/internal/diag"
	"koncierge/internal/registry/semdiff"
)

// Who reads a subject, and which side to update first, told with the preview of a level or of a registration (SCH-12). It is
// information: it lies outside the fingerprint (a group that changes state between the preview and the click does not make the
// gesture stale), and it reads the collection only, never the cluster.

// The order of an update that a level asks for (docs.confluent.io, schema-evolution).
const (
	orderConsumersFirst = "consumers_first" // BACKWARD: readers move to the new schema first
	orderProducersFirst = "producers_first" // FORWARD: writers move first
	orderAny            = "any"             // FULL: either
	orderNone           = "none"            // NONE: the registry checks nothing
)

// Why the readers are not told.
const (
	readersClusterUnread = "cluster_not_read"
	readersNotCollected  = "registry_not_collected"
)

// readersTopic is a topic tied to the subject, with what is produced into it and who reads it.
type readersTopic struct {
	Name    string             `json:"name"`
	Rate    *float64           `json:"rate,omitempty"`
	Readers []diag.TopicReader `json:"readers"`
}

// schemaReaders is what a preview says of who is concerned by the level of a subject.
type schemaReaders struct {
	// Order is the one the level, as it stands after the gesture, asks for; Level that level.
	Order string `json:"order"`
	Level string `json:"level"`
	// ReadAt is the reading of the cluster that the groups come from (ms).
	ReadAt int64          `json:"read_at,omitempty"`
	Topics []readersTopic `json:"topics,omitempty"`
	// Followers, for the global level, is how many subjects follow it (no level of their own); no list of groups.
	Followers *int `json:"followers,omitempty"`
	// Unknown is how many subjects were never detailed: whether they follow the global level is not known, they are not in Followers.
	Unknown int `json:"unknown,omitempty"`
	// Unavailable says why the topics and the groups are not told.
	Unavailable string `json:"unavailable,omitempty"`
}

// orderOfLevel is the order of the update that a level asks for.
func orderOfLevel(level string) string {
	switch level {
	case "BACKWARD", "BACKWARD_TRANSITIVE":
		return orderConsumersFirst
	case "FORWARD", "FORWARD_TRANSITIVE":
		return orderProducersFirst
	case "FULL", "FULL_TRANSITIVE":
		return orderAny
	}
	return orderNone
}

// orderOfVerdict is the order of the update that a change asks for, from what still reads what; "" when it is not judged.
func orderOfVerdict(v *semdiff.Verdict) string {
	switch {
	case v == nil || v.Partial:
		return ""
	case v.Backward && v.Forward:
		return orderAny
	case v.Backward:
		return orderConsumersFirst
	case v.Forward:
		return orderProducersFirst
	}
	return orderNone
}

// schemaReadersOf tells who reads a subject (all that follow the global level when subject is empty), for the given effective level.
func (c *Cluster) schemaReadersOf(ctx context.Context, subject, level string) *schemaReaders {
	out := &schemaReaders{Order: orderOfLevel(level), Level: level}
	snap := c.schemaSnapshot()
	if snap.Reading() || snap.Err != nil && snap.ListedMs == 0 {
		out.Unavailable = readersNotCollected
		return out
	}
	if subject == "" {
		n := 0
		for _, name := range snap.names.names {
			switch st := snap.subject[name]; {
			case snap.names.deleted[name]:
			case st.ReadMs == 0:
				out.Unknown++
			case st.Detail.OwnLevel == "":
				n++
			}
		}
		out.Followers = &n
		return out
	}
	latest := c.coll.Latest()
	if latest.Topology == nil {
		out.Unavailable = readersClusterUnread
		return out
	}
	out.ReadAt = latest.Topology.At
	topics, _ := topicsOfSubject(latest.Topology, subject)
	if len(topics) == 0 {
		return out
	}
	v := &view{Live: true, At: latest.Topology.At, Topology: latest.Topology, Snapshot: latest}
	in, err := c.input(ctx, v)
	if err != nil {
		out.Unavailable = readersClusterUnread
		return out
	}
	for _, topic := range topics {
		t := readersTopic{Name: topic, Readers: diag.TopicReaders(in, topic)}
		if rate, ok := in.Rates[topic]; ok && !in.RateUnknown[topic] {
			t.Rate = &rate
		}
		out.Topics = append(out.Topics, t)
	}
	return out
}
