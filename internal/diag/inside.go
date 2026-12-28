package diag

import (
	"cmp"
	"slices"

	"koncierge/internal/source"
)

// ShareMovePoints is the move of the share of a topic, in points of the disk of the broker, from which the comparison says that the topic
// grew or shrank (the v31, lot A2).
const ShareMovePoints = 2.0

// Changes of a topic seen by the comparison of the inside of a broker.
const (
	InsideArrived = "arrived" // present now, absent before
	InsideGone    = "gone"    // present before, absent now
	InsideGrew    = "grew"
	InsideShrank  = "shrank"
)

// SizeFunc gives the size of the replica that a broker holds of a partition: known is false when it is not read (rights, no capture),
// estimated is true when it was deduced (the size of the partition shared between its replicas) and not read in the directories.
type SizeFunc func(topic string, p int32) (bytes int64, known, estimated bool)

// InsideRow is one replica of a broker, now and before.
type InsideRow struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	// Role is the role of the replica now (leader, follower, out_of_isr, adding), empty when the broker no longer holds it.
	Role          string `json:"role,omitempty"`
	Led           bool   `json:"led"`
	Present       bool   `json:"present"`
	PresentBefore bool   `json:"present_before"`
	LedBefore     bool   `json:"led_before"`
	Bytes         int64  `json:"bytes"`
	BytesBefore   int64  `json:"bytes_before"`
	Known         bool   `json:"known"`
	KnownBefore   bool   `json:"known_before"`
	Estimated     bool   `json:"estimated,omitempty"`
}

// InsideTopic is what a broker holds of a topic: the replicas, the bytes and their share of the disk of the broker.
type InsideTopic struct {
	Topic          string  `json:"topic"`
	Replicas       int     `json:"replicas"`
	ReplicasBefore int     `json:"replicas_before"`
	Led            int     `json:"led"`
	LedBefore      int     `json:"led_before"`
	Bytes          int64   `json:"bytes"`
	BytesBefore    int64   `json:"bytes_before"`
	Share          float64 `json:"share"`
	ShareBefore    float64 `json:"share_before"`
	// Growth is Bytes - BytesBefore (nil without a comparison or without sizes at both ends); GrowthShare is its part of the positive
	// growth of the broker (0 for a topic that did not grow).
	Growth      *int64  `json:"growth,omitempty"`
	GrowthShare float64 `json:"growth_share,omitempty"`
	// Unknown is the number of replicas whose size is not known: Bytes counts the others.
	Unknown   int  `json:"unknown,omitempty"`
	Estimated bool `json:"estimated,omitempty"`
	// Change is one of the Inside* constants, empty when nothing moved by ShareMovePoints.
	Change string `json:"change,omitempty"`
	// LedArrived is true when the broker leads partitions of the topic that it did not lead before while it already held the topic:
	// the write of the topic arrives on it.
	LedArrived bool `json:"led_arrived,omitempty"`
}

// Inside is the inside of a broker: its replicas and its topics, sorted by bytes, and the totals.
type Inside struct {
	Rows   []InsideRow   `json:"-"`
	Topics []InsideTopic `json:"topics"`
	// Total and TotalBefore are the bytes of the replicas of known size; Grown is the sum of the positive growths and Shrunk (negative)
	// the sum of the others, kept apart.
	Total       int64 `json:"total"`
	TotalBefore int64 `json:"total_before"`
	Grown       int64 `json:"grown"`
	Shrunk      int64 `json:"shrunk"`
	// Unknown is the number of replicas whose size is not known now.
	Unknown int `json:"unknown,omitempty"`
}

type insideKey struct {
	topic string
	p     int32
}

// roleOn is the role of the replica that broker id holds of p, "" when it holds none.
func roleOn(p *source.Partition, id int32) string {
	if !slices.Contains(p.Replicas, id) {
		return ""
	}
	switch {
	case p.Leader == id:
		return RoleLeader
	case slices.Contains(p.ISR, id):
		return RoleFollower
	case slices.Contains(p.Adding, id):
		return RoleAdding
	}
	return RoleOutOfISR
}

// OutOfISRBy counts, by broker, the replicas outside the ISR (neither leader, in the ISR nor being added): what
// MapBroker.OutOfISR says of the moment. A broker that is down is in no ISR, so all its replicas count.
func OutOfISRBy(t *source.Topology) map[int32]int64 {
	out := map[int32]int64{}
	for i := range t.Topics {
		for j := range t.Topics[i].Partitions {
			p := &t.Topics[i].Partitions[j]
			for _, r := range p.Replicas {
				if roleOn(p, r) == RoleOutOfISR {
					out[r]++
				}
			}
		}
	}
	return out
}

// BrokerInside says what a broker holds, topic by topic, and, when then is not nil, what it held at that other date. sizeNow and sizeThen
// give the sizes at each end (sizeThen may be nil: no size before). The result is the same whatever the order of the topology.
func BrokerInside(now, then *source.Topology, sizeNow, sizeThen SizeFunc, id int32) Inside {
	return BrokerInsideIn(now, then, sizeNow, sizeThen, id, nil)
}

// ReplicasInDir gives the replicas that a broker holds in one of its log directories (keys of source.PartitionKey), from the last
// reading of the sizes. The bool is false when the broker has no such directory.
func ReplicasInDir(t *source.Topology, id int32, dir string) (map[string]bool, bool) {
	var dirs int
	var known bool
	for _, d := range t.LogDirs {
		if d.Broker == id {
			dirs++
			known = known || d.Dir == dir
		}
	}
	if !known {
		return nil, false
	}
	set := map[string]bool{}
	for _, s := range t.ReplicaSizes {
		if s.Broker == id && (dirs == 1 || s.Dir == dir) {
			set[source.PartitionKey(s.Topic, s.Partition)] = true
		}
	}
	return set, true
}

// BrokerInsideIn is BrokerInside restricted, when only is not nil, to the replicas that it holds (live only: then is nil).
func BrokerInsideIn(now, then *source.Topology, sizeNow, sizeThen SizeFunc, id int32, only map[string]bool) Inside {
	rows := map[insideKey]*InsideRow{}
	get := func(topic string, p int32) *InsideRow {
		k := insideKey{topic, p}
		if rows[k] == nil {
			rows[k] = &InsideRow{Topic: topic, Partition: p}
		}
		return rows[k]
	}
	if now != nil {
		for i := range now.Topics {
			tp := &now.Topics[i]
			for j := range tp.Partitions {
				p := &tp.Partitions[j]
				role := roleOn(p, id)
				if role == "" || (only != nil && !only[source.PartitionKey(tp.Name, p.ID)]) {
					continue
				}
				r := get(tp.Name, p.ID)
				r.Role, r.Present, r.Led = role, true, role == RoleLeader
				if sizeNow != nil {
					r.Bytes, r.Known, r.Estimated = sizeNow(tp.Name, p.ID)
				}
			}
		}
	}
	if then != nil {
		for i := range then.Topics {
			tp := &then.Topics[i]
			for j := range tp.Partitions {
				p := &tp.Partitions[j]
				role := roleOn(p, id)
				if role == "" {
					continue
				}
				r := get(tp.Name, p.ID)
				r.PresentBefore, r.LedBefore = true, role == RoleLeader
				if sizeThen != nil {
					var est bool
					r.BytesBefore, r.KnownBefore, est = sizeThen(tp.Name, p.ID)
					r.Estimated = r.Estimated || est
				}
			}
		}
	}
	var out Inside
	byTopic := map[string]*InsideTopic{}
	// The topics with a replica held before whose size was not known before: their growth would be made of a hole.
	holeBefore := map[string]bool{}
	for _, r := range rows {
		if r.PresentBefore && !r.KnownBefore {
			holeBefore[r.Topic] = true
		}
		out.Rows = append(out.Rows, *r)
		t := byTopic[r.Topic]
		if t == nil {
			t = &InsideTopic{Topic: r.Topic}
			byTopic[r.Topic] = t
		}
		if r.Present {
			t.Replicas++
			if r.Led {
				t.Led++
			}
			if r.Known {
				t.Bytes += r.Bytes
				out.Total += r.Bytes
			} else {
				t.Unknown++
				out.Unknown++
			}
		}
		if r.PresentBefore {
			t.ReplicasBefore++
			if r.LedBefore {
				t.LedBefore++
			}
			if r.KnownBefore {
				t.BytesBefore += r.BytesBefore
				out.TotalBefore += r.BytesBefore
			}
		}
		t.Estimated = t.Estimated || r.Estimated
	}
	slices.SortFunc(out.Rows, func(a, b InsideRow) int {
		return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	for _, t := range byTopic {
		if out.Total > 0 {
			t.Share = float64(t.Bytes) / float64(out.Total) * 100
		}
		if out.TotalBefore > 0 {
			t.ShareBefore = float64(t.BytesBefore) / float64(out.TotalBefore) * 100
		}
		if then != nil && t.Unknown == 0 && !holeBefore[t.Topic] {
			g := t.Bytes - t.BytesBefore
			t.Growth = &g
			if g > 0 {
				out.Grown += g
			} else {
				out.Shrunk += g
			}
		}
		out.Topics = append(out.Topics, *t)
	}
	for i := range out.Topics {
		t := &out.Topics[i]
		if t.Growth != nil && *t.Growth > 0 && out.Grown > 0 {
			t.GrowthShare = float64(*t.Growth) / float64(out.Grown) * 100
		}
		if then == nil {
			continue
		}
		switch {
		case t.Replicas > 0 && t.ReplicasBefore == 0:
			t.Change = InsideArrived
		case t.Replicas == 0 && t.ReplicasBefore > 0:
			t.Change = InsideGone
		case t.Share-t.ShareBefore >= ShareMovePoints:
			t.Change = InsideGrew
		case t.ShareBefore-t.Share >= ShareMovePoints:
			t.Change = InsideShrank
		}
		t.LedArrived = t.ReplicasBefore > 0 && t.Led > 0 && t.LedBefore == 0
	}
	slices.SortFunc(out.Topics, func(a, b InsideTopic) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Topic, b.Topic))
	})
	return out
}

// TopicShare is one topic on a broker: its bytes there, its share of the broker and its replicas.
type TopicShare struct {
	Topic    string  `json:"topic"`
	Bytes    int64   `json:"bytes"`
	Share    float64 `json:"share"`
	Replicas int     `json:"replicas"`
}

// LargestTopics gives the n topics that hold the most bytes on a broker, from the sizes of the last reading of its directories (empty
// when they were not read).
func LargestTopics(t *source.Topology, broker int32, n int) []TopicShare {
	by := map[string]*TopicShare{}
	for _, s := range t.ReplicaSizes {
		if s.Broker != broker {
			continue
		}
		e := by[s.Topic]
		if e == nil {
			e = &TopicShare{Topic: s.Topic}
			by[s.Topic] = e
		}
		e.Bytes += s.Size
		e.Replicas++
	}
	out := make([]TopicShare, 0, len(by))
	for _, e := range by {
		out = append(out, *e)
	}
	rankShares(out)
	if n >= 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// largestByBroker is LargestTopics of every broker, in one pass over the sizes. They are sorted by topic: the topic of a
// size is the last one its broker was given.
func largestByBroker(t *source.Topology) map[int32][]TopicShare {
	by := map[int32][]TopicShare{}
	for _, s := range t.ReplicaSizes {
		of := by[s.Broker]
		if n := len(of); n == 0 || of[n-1].Topic != s.Topic {
			of = append(of, TopicShare{Topic: s.Topic})
		}
		e := &of[len(of)-1]
		e.Bytes += s.Size
		e.Replicas++
		by[s.Broker] = of
	}
	for _, of := range by {
		rankShares(of)
	}
	return by
}

// rankShares sorts the topics of one broker, the biggest first, and gives each its share of what it holds.
func rankShares(of []TopicShare) {
	var total int64
	for _, e := range of {
		total += e.Bytes
	}
	if total > 0 {
		for i := range of {
			of[i].Share = float64(of[i].Bytes) / float64(total) * 100
		}
	}
	slices.SortFunc(of, func(a, b TopicShare) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Topic, b.Topic))
	})
}
