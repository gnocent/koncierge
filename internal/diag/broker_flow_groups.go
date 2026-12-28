package diag

import (
	"cmp"
	"maps"
	"slices"

	"koncierge/internal/source"
)

// flowGroups is the number of consumer groups that a BrokerFlow names.
const flowGroupsNamed = 24

// BrokerFlowReader is a consumer group as the board of the groups judges it, with the partitions it reads among those
// the broker leads. Behind and Late are those of the whole group.
type BrokerFlowReader struct {
	Group       string
	Verdict     string
	Behind      *Behind
	Late        bool
	Level       *Level
	LastAdvance int64
	Partitions  []source.PartitionRef
}

// BrokerFlowGroup is a consumer group and what it reads from the broker.
type BrokerFlowGroup struct {
	Name        string           `json:"name"`
	Messages    *float64         `json:"messages,omitempty"`
	Bytes       *float64         `json:"bytes,omitempty"`
	From        []BrokerFlowFrom `json:"from,omitempty"`
	Verdict     string           `json:"verdict,omitempty"`
	Behind      *Behind          `json:"behind,omitempty"`
	Late        bool             `json:"late,omitempty"`
	Level       *Level           `json:"level,omitempty"`
	LastAdvance int64            `json:"last_advance,omitempty"`
	Partial     bool             `json:"partial,omitempty"`
}

// BrokerFlowFrom is the part of a group that comes from a row; Row is empty for the rows that are not named.
type BrokerFlowFrom struct {
	Row   string  `json:"row,omitempty"`
	Bytes float64 `json:"bytes"`
}

// BrokerFlowGroupsOthers sums the groups that the list does not name.
type BrokerFlowGroupsOthers struct {
	Count   int      `json:"count"`
	Late    int      `json:"late"`
	Bytes   *float64 `json:"bytes,omitempty"`
	Partial bool     `json:"partial,omitempty"`
}

// flowGroups adds the consumer groups to out: the stopped first, then the late from the one that waits longest, then by
// bytes, messages and name.
func flowGroups(in BrokerFlowInput, shown map[string]string, out *BrokerFlow) {
	out.Groups, out.ReadUnknown, out.GroupsTotal = []BrokerFlowGroup{}, in.ReadUnknown, len(in.Readers)
	type read struct {
		BrokerFlowGroup
		msgs, bytes flowSum
	}
	all := make([]read, 0, len(in.Readers))
	means := map[string]int64{}
	for _, rd := range in.Readers {
		g := read{BrokerFlowGroup: BrokerFlowGroup{Name: rd.Group, Verdict: rd.Verdict, Behind: rd.Behind, Late: rd.Late, Level: rd.Level, LastAdvance: rd.LastAdvance}}
		if rd.Late {
			out.GroupsLate++
		}
		from := map[string]float64{}
		for _, p := range rd.Partitions {
			if in.ReadUnknown != "" {
				break
			}
			mean, ok := means[p.Topic]
			if !ok {
				mean = -1
				if m, known := in.Mean(p.Topic); known {
					mean = m
				}
				means[p.Topic] = mean
			}
			msgs, bytes := -1.0, -1.0
			if v, known := in.Consume(rd.Group, p.Topic, p.Partition); known {
				msgs = v
				switch {
				case v == 0:
					bytes = 0
				case mean >= 0:
					bytes = v * float64(mean)
				}
			}
			g.msgs.add(msgs)
			g.bytes.add(bytes)
			if bytes > 0 {
				from[shown[p.Topic]] += bytes
			}
		}
		if in.ReadUnknown == "" {
			g.Messages, g.Bytes, g.Partial = g.msgs.value(), g.bytes.value(), g.msgs.partial() || g.bytes.partial()
			// The rows in their order, what is not named last.
			for _, name := range slices.SortedFunc(maps.Keys(from), func(a, b string) int {
				at := func(n string) int {
					if n == "" {
						return len(out.Rows)
					}
					return slices.IndexFunc(out.Rows, func(r BrokerFlowRow) bool { return r.Name == n })
				}
				return cmp.Compare(at(a), at(b))
			}) {
				g.From = append(g.From, BrokerFlowFrom{Row: name, Bytes: from[name]})
			}
		}
		all = append(all, g)
	}
	rank := func(g read) (int, int64) {
		switch {
		case g.Verdict == VerdictStopped:
			return 0, 0
		case g.Late && g.Behind != nil:
			return 1, -g.Behind.Age()
		}
		return 2, 0
	}
	or := func(v *float64) float64 {
		if v == nil {
			return -1
		}
		return *v
	}
	slices.SortFunc(all, func(a, b read) int {
		ra, aa := rank(a)
		rb, ab := rank(b)
		return cmp.Or(cmp.Compare(ra, rb), cmp.Compare(aa, ab), cmp.Compare(or(b.Bytes), or(a.Bytes)),
			cmp.Compare(or(b.Messages), or(a.Messages)), cmp.Compare(a.Name, b.Name))
	})
	for _, g := range all[:min(len(all), flowGroupsNamed)] {
		out.Groups = append(out.Groups, g.BrokerFlowGroup)
	}
	if len(all) > flowGroupsNamed {
		o := &BrokerFlowGroupsOthers{Count: len(all) - flowGroupsNamed}
		var sum flowSum
		for _, g := range all[flowGroupsNamed:] {
			sum.merge(g.bytes)
			if g.Late {
				o.Late++
			}
		}
		if in.ReadUnknown == "" {
			o.Bytes, o.Partial = sum.value(), sum.partial()
		}
		out.GroupsOthers = o
	}
}
