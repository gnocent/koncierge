package diag

import (
	"cmp"
	"math"
	"slices"

	"koncierge/internal/source"
)

// What a broker carries, by topic or by family: what is written to the partitions it leads and what it copies, in
// messages (measured) and in bytes (messages times the mean size of a message of the topic: an estimate). A value not
// measured is absent, never 0; a sum that leaves something out is Partial and is a floor.
const (
	flowTopics      = 10 // rows of topics, the last one for the others when there are more
	flowFamilies    = 8  // rows of families, the others apart
	flowFamiliesAt  = 40 // topics held above which the rows are families
	flowFirstParts  = 60 // partitions listed on the first row
	flowOtherParts  = 12 // and on each of the others
	flowHotLeads    = 3
	flowHotOfMedian = 2.0
	flowHotShare    = 30.0
)

// The rows of a BrokerFlow.
const (
	FlowByTopic  = "topic"
	FlowByFamily = "family"
)

// BrokerFlowInput is what the caller read. In, Mean and Size are those of LoadInputs and of the sizes of the replicas
// of the broker; Rack is the rack of each broker and Racks their order.
type BrokerFlowInput struct {
	Topology *source.Topology
	Broker   int32
	In       func(topic string, p int32) (float64, bool)
	Mean     func(topic string) (int64, bool)
	Size     SizeFunc
	Rack     map[int32]string
	Racks    []string
	Family   func(topic string) string
	// Readers are the consumer groups that read a partition the broker leads; Consume is what a group reads of one, in
	// messages per second. ReadUnknown says why the consumers may read elsewhere than on the leader: no rate is then told.
	Readers     []BrokerFlowReader
	Consume     func(group, topic string, p int32) (float64, bool)
	ReadUnknown string
}

// BrokerFlow is the answer. Shares are in percent.
type BrokerFlow struct {
	Messages        *float64          `json:"messages,omitempty"` // written to the partitions led, per second
	MessagesPartial bool              `json:"messages_partial,omitempty"`
	By              string            `json:"by"`
	Rows            []BrokerFlowRow   `json:"rows"`
	Others          *BrokerFlowOthers `json:"others,omitempty"`
	SharesPartial   bool              `json:"shares_partial,omitempty"`
	CopiedIn        []BrokerFlowRack  `json:"copied_in"`
	CopiedOut       []BrokerFlowRack  `json:"copied_out"`
	// The consumer groups of BrokerFlowInput.Readers, those that need a look first.
	Groups       []BrokerFlowGroup       `json:"groups"`
	GroupsOthers *BrokerFlowGroupsOthers `json:"groups_others,omitempty"`
	GroupsTotal  int                     `json:"groups_total"`
	GroupsLate   int                     `json:"groups_late"`
	ReadUnknown  string                  `json:"read_unknown,omitempty"`
}

// BrokerFlowSums is what a row and the others both add up.
type BrokerFlowSums struct {
	Leads       int      `json:"leads"`
	Copies      int      `json:"copies"`
	Size        *int64   `json:"size,omitempty"` // bytes of the replicas of this broker
	SizePartial bool     `json:"size_partial,omitempty"`
	Messages    *float64 `json:"messages,omitempty"`
	Bytes       *float64 `json:"bytes,omitempty"`
	CopiedIn    *float64 `json:"copied_in,omitempty"`  // bytes per second
	CopiedOut   *float64 `json:"copied_out,omitempty"` // bytes per second, once for each copy
	Partial     bool     `json:"partial,omitempty"`
}

// BrokerFlowRow is a topic, or a family.
type BrokerFlowRow struct {
	Name   string `json:"name"`
	Topics int    `json:"topics,omitempty"` // by family only
	Of     int    `json:"of,omitempty"`     // partitions of the topic, by topic only
	BrokerFlowSums
	DiskShare *float64         `json:"disk_share,omitempty"` // of the place that the replicas of the broker take
	Share     *float64         `json:"share,omitempty"`      // of the bytes written that are measured
	Parts     []BrokerFlowPart `json:"parts,omitempty"`
	Hot       *BrokerFlowHot   `json:"hot,omitempty"`
}

// BrokerFlowOthers sums the rows that the list does not name.
type BrokerFlowOthers struct {
	Count int `json:"count"`
	BrokerFlowSums
}

// BrokerFlowPart is a partition of a topic that the broker holds.
type BrokerFlowPart struct {
	ID       int32    `json:"id"`
	Leads    bool     `json:"leads"`
	Messages *float64 `json:"messages,omitempty"`
}

// BrokerFlowHot is the partition led that takes much more than the others of its topic.
type BrokerFlowHot struct {
	Partition int32   `json:"partition"`
	Messages  float64 `json:"messages"`
	Share     float64 `json:"share"` // of the messages of the partitions led
}

// BrokerFlowRack is what is copied from, or to, the brokers of a rack; First is the part of the first row.
type BrokerFlowRack struct {
	Rack    string   `json:"rack"`
	Bytes   *float64 `json:"bytes,omitempty"`
	First   *float64 `json:"first,omitempty"`
	Partial bool     `json:"partial,omitempty"`
}

// flowSum adds values of which some are not measured.
type flowSum struct {
	v       float64
	missing bool
}

// add counts a value of a PartitionLoad, -1 when not measured.
func (s *flowSum) add(v float64) {
	if v < 0 {
		s.missing = true
		return
	}
	s.v += v
}

func (s *flowSum) merge(o flowSum) { s.v, s.missing = s.v+o.v, s.missing || o.missing }

// value is nil when a part is missing and nothing else counts: "at least 0" says nothing.
func (s flowSum) value() *float64 {
	if s.missing && s.v == 0 {
		return nil
	}
	v := s.v
	return &v
}

func (s flowSum) partial() bool { return s.missing && s.v > 0 }

// flowAcc is a row being added up.
type flowAcc struct {
	name                         string
	topics, of, leads, copies    int
	size, sized, unsized         int64
	msgs, bytes, copyIn, copyOut flowSum
	rackIn, rackOut              map[string]*flowSum
	parts                        []BrokerFlowPart
}

func (a *flowAcc) merge(o *flowAcc) {
	a.topics += o.topics
	a.leads += o.leads
	a.copies += o.copies
	a.size, a.sized, a.unsized = a.size+o.size, a.sized+o.sized, a.unsized+o.unsized
	a.msgs.merge(o.msgs)
	a.bytes.merge(o.bytes)
	a.copyIn.merge(o.copyIn)
	a.copyOut.merge(o.copyOut)
	for _, m := range []struct{ to, from map[string]*flowSum }{{a.rackIn, o.rackIn}, {a.rackOut, o.rackOut}} {
		for rack, s := range m.from {
			rackSum(m.to, rack).merge(*s)
		}
	}
}

func rackSum(m map[string]*flowSum, rack string) *flowSum {
	if m[rack] == nil {
		m[rack] = &flowSum{}
	}
	return m[rack]
}

func newFlowAcc(name string) *flowAcc {
	return &flowAcc{name: name, rackIn: map[string]*flowSum{}, rackOut: map[string]*flowSum{}}
}

func (a *flowAcc) sums() BrokerFlowSums {
	out := BrokerFlowSums{Leads: a.leads, Copies: a.copies, Messages: a.msgs.value(), Bytes: a.bytes.value(),
		CopiedIn: a.copyIn.value(), CopiedOut: a.copyOut.value(),
		Partial: a.msgs.partial() || a.bytes.partial() || a.copyIn.partial() || a.copyOut.partial()}
	if a.sized > 0 {
		size := a.size
		out.Size, out.SizePartial = &size, a.unsized > 0
	}
	return out
}

// BuildBrokerFlow adds up what the broker carries. A copy counts as in the estimate of the traffic of the brokers: every
// replica but the leader that is not offline.
func BuildBrokerFlow(in BrokerFlowInput) BrokerFlow {
	out := BrokerFlow{By: FlowByTopic, Rows: []BrokerFlowRow{}, CopiedIn: []BrokerFlowRack{}, CopiedOut: []BrokerFlowRack{}}
	held := map[string]*source.Topic{}
	families := map[string]bool{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if slices.ContainsFunc(tp.Partitions, func(p source.Partition) bool { return slices.Contains(p.Replicas, in.Broker) }) {
			held[tp.Name] = tp
			families[in.Family(tp.Name)] = true
		}
	}
	if len(held) > flowFamiliesAt && len(families) > 1 {
		out.By = FlowByFamily
	}
	up := in.Topology.Broker(in.Broker) != nil

	rows := map[string]*flowAcc{}
	row := func(topic string) *flowAcc {
		name := topic
		if out.By == FlowByFamily {
			name = in.Family(topic)
		}
		if rows[name] == nil {
			rows[name] = newFlowAcc(name)
		}
		return rows[name]
	}
	for name, tp := range held {
		a := row(name)
		a.topics++
		if out.By == FlowByTopic {
			a.of = len(tp.Partitions)
		}
	}
	offline := map[source.PartitionRef][]int32{}
	for name, tp := range held {
		for _, p := range tp.Partitions {
			if len(p.Offline) > 0 {
				offline[source.PartitionRef{Topic: name, Partition: p.ID}] = p.Offline
			}
		}
	}
	var total flowSum
	loads := PartitionLoads(in.Topology, LoadInputs{In: in.In, Mean: in.Mean}, func(topic string) bool { return held[topic] != nil })
	for _, l := range loads {
		if !slices.Contains(l.Replicas, in.Broker) {
			continue
		}
		a := row(l.Topic)
		if b, ok, _ := in.Size(l.Topic, l.Partition); ok {
			a.size, a.sized = a.size+b, a.sized+1
		} else {
			a.unsized++
		}
		leads := l.Leader == in.Broker
		if out.By == FlowByTopic {
			part := BrokerFlowPart{ID: l.Partition, Leads: leads}
			if v := l.MsgIn; v >= 0 {
				part.Messages = &v
			}
			a.parts = append(a.parts, part)
		}
		off := offline[source.PartitionRef{Topic: l.Topic, Partition: l.Partition}]
		if !leads {
			a.copies++
			if up && l.Leader >= 0 && !slices.Contains(off, in.Broker) {
				a.copyIn.add(l.BytesIn)
				rackSum(a.rackIn, in.Rack[l.Leader]).add(l.BytesIn)
			}
			continue
		}
		a.leads++
		a.msgs.add(l.MsgIn)
		a.bytes.add(l.BytesIn)
		total.add(l.MsgIn)
		for _, f := range l.Replicas {
			if f != l.Leader && !slices.Contains(off, f) {
				a.copyOut.add(l.BytesIn)
				rackSum(a.rackOut, in.Rack[f]).add(l.BytesIn)
			}
		}
	}
	out.Messages, out.MessagesPartial = total.value(), total.partial()

	whole := newFlowAcc("")
	sorted := make([]*flowAcc, 0, len(rows))
	for _, a := range rows {
		sorted = append(sorted, a)
		whole.merge(a)
	}
	key := func(s flowSum) float64 {
		if v := s.value(); v != nil {
			return *v
		}
		return -1
	}
	slices.SortFunc(sorted, func(x, y *flowAcc) int {
		return cmp.Or(cmp.Compare(key(y.bytes), key(x.bytes)), cmp.Compare(key(y.msgs), key(x.msgs)), cmp.Compare(y.size, x.size), cmp.Compare(x.name, y.name))
	})
	named := len(sorted)
	switch {
	case out.By == FlowByFamily:
		named = min(named, flowFamilies)
	case named > flowTopics:
		named = flowTopics - 1
	}
	out.SharesPartial = whole.bytes.missing
	for i, a := range sorted[:named] {
		r := BrokerFlowRow{Name: a.name, Of: a.of, BrokerFlowSums: a.sums()}
		if out.By == FlowByFamily {
			r.Topics = a.topics
		}
		if r.Size != nil && whole.unsized == 0 && whole.size > 0 {
			s := 100 * float64(a.size) / float64(whole.size)
			r.DiskShare = &s
		}
		if r.Bytes != nil && !a.bytes.missing && whole.bytes.v > 0 {
			s := 100 * a.bytes.v / whole.bytes.v
			r.Share = &s
		}
		limit := flowOtherParts
		if i == 0 {
			limit = flowFirstParts
		}
		r.Hot = hotPart(a.parts)
		if len(a.parts) <= limit {
			r.Parts = sortedParts(a.parts)
		}
		out.Rows = append(out.Rows, r)
	}
	if named < len(sorted) {
		rest := newFlowAcc("")
		for _, a := range sorted[named:] {
			rest.merge(a)
		}
		out.Others = &BrokerFlowOthers{Count: len(sorted) - named, BrokerFlowSums: rest.sums()}
	}
	racks := func(all map[string]*flowSum, first func(*flowAcc) map[string]*flowSum) []BrokerFlowRack {
		list := []BrokerFlowRack{}
		for _, name := range in.Racks {
			s := all[name]
			if s == nil {
				continue
			}
			r := BrokerFlowRack{Rack: name, Bytes: s.value(), Partial: s.partial()}
			if r.Bytes != nil {
				var f flowSum
				if x := first(sorted[0])[name]; x != nil {
					f = *x
				}
				r.First = f.value()
			}
			list = append(list, r)
		}
		return list
	}
	out.CopiedIn = racks(whole.rackIn, func(a *flowAcc) map[string]*flowSum { return a.rackIn })
	out.CopiedOut = racks(whole.rackOut, func(a *flowAcc) map[string]*flowSum { return a.rackOut })
	shown := map[string]string{} // the row of each topic that the list names
	for _, r := range out.Rows {
		for topic := range held {
			if topic == r.Name && out.By == FlowByTopic || out.By == FlowByFamily && in.Family(topic) == r.Name {
				shown[topic] = r.Name
			}
		}
	}
	flowGroups(in, shown, &out)
	return out
}

// hotPart is the partition led that stands out: of three or more, all measured, twice their median and 30 % of their sum.
func hotPart(parts []BrokerFlowPart) *BrokerFlowHot {
	var rates []float64
	var top BrokerFlowPart
	var sum float64
	for _, p := range parts {
		if !p.Leads {
			continue
		}
		if p.Messages == nil {
			return nil
		}
		rates = append(rates, *p.Messages)
		sum += *p.Messages
		if top.Messages == nil || *p.Messages > *top.Messages {
			top = p
		}
	}
	if len(rates) < flowHotLeads {
		return nil
	}
	ratio, _, ok := Skew(rates)
	// Without a ratio the median is null: the share alone decides.
	if sum == 0 || (ok && ratio < flowHotOfMedian) || 100**top.Messages/sum < flowHotShare {
		return nil
	}
	return &BrokerFlowHot{Partition: top.ID, Messages: *top.Messages, Share: 100 * *top.Messages / sum}
}

// sortedParts puts the partitions led first, the most written before, then the copies by number.
func sortedParts(parts []BrokerFlowPart) []BrokerFlowPart {
	rate := func(p BrokerFlowPart) float64 {
		if p.Leads && p.Messages != nil {
			return *p.Messages
		}
		return -1
	}
	slices.SortFunc(parts, func(x, y BrokerFlowPart) int {
		if x.Leads != y.Leads {
			if x.Leads {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(rate(y), rate(x)), cmp.Compare(x.ID, y.ID))
	})
	return parts
}

// BrokerFlowDisk is a log directory of the broker. Total and Used are absent when they were not read, never 0; Level is
// "warn" from the disk target of the cluster, "bad" near full, "" below or unknown.
type BrokerFlowDisk struct {
	Dir      string `json:"dir"`
	Total    *int64 `json:"total,omitempty"`
	Used     *int64 `json:"used,omitempty"`
	Offline  bool   `json:"offline,omitempty"`
	SameDisk bool   `json:"same_disk,omitempty"`
	Level    string `json:"level,omitempty"`
	FullAt   int64  `json:"full_at,omitempty"` // the day it is full (ms), of the fullest directory only, given by the caller
}

// DiskLimits are the percents from which a disk is a warning, then a problem.
type DiskLimits struct {
	Warn int `json:"warn"`
	Bad  int `json:"bad"`
}

// BrokerFlowLimits gives the limits of a disk target in percent; 0 is the default one.
func BrokerFlowLimits(target int) DiskLimits {
	if target <= 0 {
		target = int(math.Round(100 * DiskFullWarn))
	}
	return DiskLimits{Warn: target, Bad: int(math.Round(100 * diskFullSevere))}
}

// BrokerFlowDisks lists the log directories of the broker, by name.
func BrokerFlowDisks(t *source.Topology, broker int32, target int) []BrokerFlowDisk {
	var dirs []source.LogDir
	for _, d := range t.LogDirs {
		if d.Broker == broker {
			dirs = append(dirs, d)
		}
	}
	slices.SortFunc(dirs, func(a, b source.LogDir) int { return cmp.Compare(a.Dir, b.Dir) })
	limits := BrokerFlowLimits(target)
	out := []BrokerFlowDisk{}
	for i, d := range dirs {
		x := BrokerFlowDisk{Dir: d.Dir, Offline: d.Offline}
		for j, o := range dirs {
			x.SameDisk = x.SameDisk || (i != j && t.SameDisk(d, o))
		}
		if d.Total > 0 {
			total := d.Total
			x.Total = &total
			if d.Usable >= 0 {
				used := d.Total - d.Usable
				x.Used = &used
				switch percent := 100 * float64(used) / float64(total); {
				case percent >= float64(limits.Bad):
					x.Level = LevelBad
				case percent >= float64(limits.Warn):
					x.Level = LevelWarn
				}
			}
		}
		out = append(out, x)
	}
	return out
}
