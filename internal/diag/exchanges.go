package diag

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"koncierge/internal/source"
)

// The state of a consumer group among the exchanges.
const (
	ExchangeLate    = "late"
	ExchangeStopped = "stopped"
	ExchangeOK      = "ok"
)

// maxExchanged is how many families and how many consumer groups are named; the rest makes one line.
const maxExchanged = 12

// ExchangeInput is what Exchanges reads. Every rate is by partition, so that it is counted at the leader that the
// partition really has.
type ExchangeInput struct {
	Topology *source.Topology
	// Produced is the production of a partition in messages per second; false when it is not measured.
	Produced func(topic string, partition int32) (float64, bool)
	Reads    []ExchangeRead
	// PerMsg is the mean size of a message of a topic: every rate is then in bytes per second, and a topic without a size
	// is not measured. Nil keeps messages per second.
	PerMsg func(topic string) (float64, bool)
	Family func(topic string) string
	// Declared are the topics that a Connect cluster declares as internal (see Input.Declared).
	Declared map[string]string
	// State is ExchangeLate, ExchangeStopped or ExchangeOK.
	State func(group string) string
	// Gone are the brokers that are lost: they are drawn absent, without a rate.
	Gone []ExchangeGone
	// Only narrows the exchanges to one family, one topic or one consumer group (see ExchangeOnly).
	Only ExchangeOnly
	// NoBytesInNone makes a rate of 0 message 0 byte even for a topic without a size.
	NoBytesInNone bool
}

// ExchangeOnly narrows the exchanges; empty keeps everything. A family or a topic keeps its topics and the consumer groups that
// read them, and the families are then those topics one by one; a consumer group keeps what it reads (the topics it reads,
// grouped by family), its own line and its own racks: the copies are not its own, so they stay empty.
type ExchangeOnly struct{ Family, Topic, Group string }

// ExchangeGone is a lost broker and its rack.
type ExchangeGone struct {
	ID   int32
	Rack string
}

// GoneBrokers are the lost brokers (see LostBrokers) with the racks they had.
func GoneBrokers(in Input) []ExchangeGone {
	if in.Topology == nil {
		return nil
	}
	l := newLayout(in)
	var out []ExchangeGone
	for _, id := range l.ids {
		if l.brokers[id].lost {
			out = append(out, ExchangeGone{id, l.brokers[id].rack})
		}
	}
	return out
}

// ExchangeRead is one partition that a consumer group reads, in messages per second; Rate is nil when not measured.
type ExchangeRead struct {
	Group, Topic string
	Partition    int32
	Rate         *float64
}

// Exchange is who writes to the cluster, through which brokers, who reads it and what is copied between racks. A rate
// that is absent is not measured; the partitions without a leader have none, Leaderless counts them.
// A sum that lacks some of its partitions says how many (Unmeasured): in bytes, those of a topic without a size.
type Exchange struct {
	Total    ExchangeTotal    `json:"total"`
	Families []ExchangeFamily `json:"families"`
	Groups   []ExchangeGroup  `json:"groups"`
	Racks    []ExchangeRack   `json:"racks"`
	ToRack   []ExchangeFlow   `json:"to_rack"`
	FromRack []ExchangeFlow   `json:"from_rack"`
	Copies   []ExchangeCopy   `json:"copies"`
}

type ExchangeTotal struct {
	In             *float64 `json:"in,omitempty"`
	Read           *float64 `json:"read,omitempty"`
	InUnmeasured   int      `json:"in_unmeasured,omitempty"`
	ReadUnmeasured int      `json:"read_unmeasured,omitempty"`
	Leaderless     int      `json:"leaderless,omitempty"`
	// ReadDeduced says that some read was placed at the copy that a rack-aware broker serves, deduced and never observed
	// (only the consumer is told which copy answers its Fetch).
	ReadDeduced bool `json:"read_deduced,omitempty"`
	// Topics are all the topics of the cluster, Technical those of them that are technical (Technical): the families are cut, these are whole.
	Topics    int `json:"topics"`
	Technical int `json:"technical"`
}

// ExchangeFamily is a family of topics, or with Others all those not named.
type ExchangeFamily struct {
	Name   string `json:"name"`
	Others bool   `json:"others,omitempty"`
	Topics int    `json:"topics"`
	// Technical counts, among Topics, those of Kafka, Kafka Streams, Connect and the registry (Technical).
	Technical  int      `json:"technical"`
	Rate       *float64 `json:"rate,omitempty"`
	Unmeasured int      `json:"unmeasured,omitempty"`
}

// ExchangeGroup is one consumer group, or with Others the Groups not named, which have no state.
type ExchangeGroup struct {
	Name   string   `json:"name"`
	Others bool     `json:"others,omitempty"`
	Groups int      `json:"groups"`
	Rate   *float64 `json:"rate,omitempty"`
	State  string   `json:"state,omitempty"`
	// Unmeasured counts the partitions read, a group at a time.
	Unmeasured int `json:"unmeasured,omitempty"`
}

type ExchangeRack struct {
	Name       string           `json:"name"`
	Rate       *float64         `json:"rate,omitempty"`
	Brokers    []ExchangeBroker `json:"brokers"`
	Unmeasured int              `json:"unmeasured,omitempty"`
	// Absent: every broker of the rack is lost.
	Absent bool `json:"absent,omitempty"`
}

type ExchangeBroker struct {
	ID         int32    `json:"id"`
	Rate       *float64 `json:"rate,omitempty"`
	Unmeasured int      `json:"unmeasured,omitempty"`
	Absent     bool     `json:"absent,omitempty"`
}

// ExchangeFlow joins a rack to a family (to_rack) or to a consumer group (from_rack); the name is empty for the line of
// the others.
type ExchangeFlow struct {
	Family string  `json:"family,omitempty"`
	Group  string  `json:"group,omitempty"`
	Others bool    `json:"others,omitempty"`
	Rack   string  `json:"rack"`
	Rate   float64 `json:"rate"`
}

// ExchangeCopy is what the followers in sync of the rack To copy from the leaders of the rack From, which may be the same.
// It is estimated: what is produced, once for each follower.
type ExchangeCopy struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Rate is in messages per second; absent when no topic the link carries has a known rate, which is not 0.
	Rate *float64 `json:"rate,omitempty"`
	// Copies counts the replicas the link carries and OutOfSync those whose follower is not in the ISR, counted as the
	// flow counts them (ReplicaLinks), whatever the rate.
	Copies    int `json:"copies"`
	OutOfSync int `json:"out_of_sync"`
}

// exchanged is a sum of rates, known once one of them is.
type exchanged struct {
	rate    float64
	known   bool
	missing int // partitions that are not in rate
}

func (e *exchanged) add(o exchanged) {
	e.rate += o.rate
	e.known = e.known || o.known
	e.missing += o.missing
}

func (e exchanged) value() *float64 {
	if !e.known {
		return nil
	}
	return &e.rate
}

// exchangeLine is a family or a consumer group while it is summed; racks is its rate by rack of the leader.
type exchangeLine struct {
	name      string
	count     int
	technical int
	sum       exchanged
	racks     map[string]float64
}

func (l *exchangeLine) add(rack string, rate float64) {
	l.sum.add(exchanged{rate: rate, known: true})
	if l.racks == nil {
		l.racks = map[string]float64{}
	}
	l.racks[rack] += rate
}

// exchangeTop keeps the heaviest lines, the unmeasured last, and gathers the rest into one, nil when there is none.
func exchangeTop(lines map[string]*exchangeLine) (top []*exchangeLine, others *exchangeLine) {
	top = slices.SortedFunc(maps.Values(lines), func(a, b *exchangeLine) int {
		if a.sum.known != b.sum.known {
			if a.sum.known {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.sum.rate, a.sum.rate), strings.Compare(a.name, b.name))
	})
	if len(top) <= maxExchanged {
		return top, nil
	}
	others = &exchangeLine{racks: map[string]float64{}}
	for _, l := range top[maxExchanged:] {
		others.count += l.count
		others.technical += l.technical
		others.sum.add(l.sum)
		for rack, r := range l.racks {
			others.racks[rack] += r
		}
	}
	return top[:maxExchanged], others
}

// Exchanges sums the rates of the partitions by family, consumer group, broker and rack.
func Exchanges(in ExchangeInput) Exchange {
	rackOf := map[int32]string{}
	for _, b := range in.Topology.Brokers {
		rackOf[b.ID] = b.Rack
	}
	size := func(topic string) (float64, bool) {
		if in.PerMsg == nil {
			return 1, true
		}
		return in.PerMsg(topic)
	}

	only := in.Only
	byTopic := only.Family != "" || only.Topic != ""
	var read1 map[string]bool
	if only.Group != "" {
		read1 = map[string]bool{}
		for _, rd := range in.Reads {
			if rd.Group == only.Group {
				read1[rd.Topic] = true
			}
		}
	}
	keep := func(topic, family string) bool {
		switch {
		case only.Topic != "" && topic != only.Topic, only.Family != "" && family != only.Family:
			return false
		case read1 != nil:
			return read1[topic]
		}
		return true
	}

	type topicAt struct {
		partitions []source.Partition
		size       float64
		sized      bool
	}
	topics := make(map[string]topicAt, len(in.Topology.Topics))
	families := map[string]*exchangeLine{}
	brokers := map[int32]*exchanged{}
	copies := map[[2]string]float64{}
	var total, read exchanged
	leaderless, allTopics, technicalTopics := 0, 0, 0
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		name := in.Family(tp.Name)
		if !keep(tp.Name, name) {
			continue
		}
		at := topicAt{partitions: tp.Partitions}
		at.size, at.sized = size(tp.Name)
		topics[tp.Name] = at
		if byTopic {
			name = tp.Name
		}
		fam := families[name]
		if fam == nil {
			fam = &exchangeLine{name: name}
			families[name] = fam
		}
		fam.count++
		isTechnical := Technical(tp, in.Declared)
		if isTechnical {
			fam.technical++
			technicalTopics++
		}
		allTopics++
		for _, p := range tp.Partitions {
			rack, ok := rackOf[p.Leader]
			if !ok {
				leaderless++
				continue
			}
			b := brokers[p.Leader]
			if b == nil {
				b = &exchanged{}
				brokers[p.Leader] = b
			}
			r, known := in.Produced(tp.Name, p.ID)
			if !known || !at.sized && !(in.NoBytesInNone && r == 0) {
				lacks := exchanged{missing: 1}
				b.add(lacks)
				total.add(lacks)
				fam.sum.add(lacks)
				continue
			}
			r *= at.size
			b.add(exchanged{rate: r, known: true})
			total.add(exchanged{rate: r, known: true})
			fam.add(rack, r)
			for _, id := range p.Replicas {
				if to, ok := rackOf[id]; ok && only.Group == "" && copiesFromLeader(&p, id) {
					copies[[2]string{rack, to}] += r
				}
			}
		}
	}

	// A broker that lets consumers read the copy of their rack serves a read from the follower of the rack of the member
	// that holds the partition, as the flow draws it (ReadCopy); the others, and a reader of a rack that is not known, from the leader.
	aware := map[int32]bool{}
	for _, b := range in.Topology.Brokers {
		if strings.TrimSpace(b.Config["replica.selector.class"]) == source.RackAwareSelector {
			aware[b.ID] = true
		}
	}
	deduced := false

	groups := map[string]*exchangeLine{}
	// The partitions of a topic that a group reads follow each other: both are looked up once for them.
	var g *exchangeLine
	var grp *source.Group
	var at topicAt
	var topic string
	var holders map[int32][]int
	for _, rd := range in.Reads {
		if only.Group != "" && rd.Group != only.Group {
			continue
		}
		if byTopic {
			if _, kept := topics[rd.Topic]; !kept {
				continue // narrowed to a family or a topic, the groups are those that read it
			}
		}
		if g == nil || g.name != rd.Group {
			if g = groups[rd.Group]; g == nil {
				g = &exchangeLine{name: rd.Group, count: 1}
				groups[rd.Group] = g
			}
			grp, topic = in.Topology.Group(rd.Group), ""
		}
		if topic != rd.Topic {
			topic, at = rd.Topic, topics[rd.Topic]
			holders = nil
			// A share group reads from the leaders: the copy of a rack is a consumer's of the classic protocol.
			if len(aware) > 0 && grp != nil && grp.Type != "share" {
				holders = owners(grp, rd.Topic)
			}
		}
		// A partition is nearly always at the place of its number: a topic of thousands of them is not searched.
		i := int(rd.Partition)
		if i < 0 || i >= len(at.partitions) || at.partitions[i].ID != rd.Partition {
			i = slices.IndexFunc(at.partitions, func(p source.Partition) bool { return p.ID == rd.Partition })
		}
		if i < 0 {
			continue
		}
		part := &at.partitions[i]
		if _, ok := rackOf[part.Leader]; !ok {
			continue
		}
		if rd.Rate == nil || !at.sized && !(in.NoBytesInNone && *rd.Rate == 0) {
			g.sum.add(exchanged{missing: 1})
			read.add(exchanged{missing: 1})
			continue
		}
		r := *rd.Rate * at.size
		readerRack := ""
		if m := holders[rd.Partition]; len(m) == 1 {
			readerRack = grp.Members[m[0]].Rack
		}
		copies, _ := ReadCopy(part, readerRack, aware[part.Leader], rackOf)
		deduced = deduced || aware[part.Leader]
		for _, id := range copies {
			g.add(rackOf[id], r/float64(len(copies)))
		}
		read.add(exchanged{rate: r, known: true})
	}

	out := Exchange{
		Total:    ExchangeTotal{In: total.value(), Read: read.value(), InUnmeasured: total.missing, ReadUnmeasured: read.missing, Leaderless: leaderless, ReadDeduced: deduced, Topics: allTopics, Technical: technicalTopics},
		Families: []ExchangeFamily{}, Groups: []ExchangeGroup{}, Racks: []ExchangeRack{},
		ToRack: []ExchangeFlow{}, FromRack: []ExchangeFlow{}, Copies: []ExchangeCopy{},
	}

	top, others := exchangeTop(families)
	for _, l := range top {
		out.Families = append(out.Families, ExchangeFamily{Name: l.name, Topics: l.count, Technical: l.technical, Rate: l.sum.value(), Unmeasured: l.sum.missing})
		for _, rack := range slices.Sorted(maps.Keys(l.racks)) {
			out.ToRack = append(out.ToRack, ExchangeFlow{Family: l.name, Rack: rack, Rate: l.racks[rack]})
		}
	}
	if others != nil {
		out.Families = append(out.Families, ExchangeFamily{Others: true, Topics: others.count, Technical: others.technical, Rate: others.sum.value(), Unmeasured: others.sum.missing})
		for _, rack := range slices.Sorted(maps.Keys(others.racks)) {
			out.ToRack = append(out.ToRack, ExchangeFlow{Others: true, Rack: rack, Rate: others.racks[rack]})
		}
	}

	top, others = exchangeTop(groups)
	for _, l := range top {
		out.Groups = append(out.Groups, ExchangeGroup{Name: l.name, Groups: 1, Rate: l.sum.value(), State: in.State(l.name), Unmeasured: l.sum.missing})
		for _, rack := range slices.Sorted(maps.Keys(l.racks)) {
			out.FromRack = append(out.FromRack, ExchangeFlow{Group: l.name, Rack: rack, Rate: l.racks[rack]})
		}
	}
	if others != nil {
		out.Groups = append(out.Groups, ExchangeGroup{Others: true, Groups: others.count, Rate: others.sum.value(), Unmeasured: others.sum.missing})
		for _, rack := range slices.Sorted(maps.Keys(others.racks)) {
			out.FromRack = append(out.FromRack, ExchangeFlow{Others: true, Rack: rack, Rate: others.racks[rack]})
		}
	}

	// A broker that leads nothing is at 0 as soon as something is measured; one whose partitions are not, is unknown.
	racks := map[string][]ExchangeBroker{}
	sums := map[string]exchanged{}
	for _, b := range in.Topology.Brokers {
		e := exchanged{known: total.known}
		if led := brokers[b.ID]; led != nil {
			e = *led
		}
		racks[b.Rack] = append(racks[b.Rack], ExchangeBroker{ID: b.ID, Rate: e.value(), Unmeasured: e.missing})
		s := sums[b.Rack]
		s.add(e)
		sums[b.Rack] = s
	}
	present := map[string]bool{}
	for name := range racks {
		present[name] = true
	}
	for _, g := range in.Gone {
		if _, listed := rackOf[g.ID]; !listed {
			racks[g.Rack] = append(racks[g.Rack], ExchangeBroker{ID: g.ID, Absent: true})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(racks)) {
		slices.SortFunc(racks[name], func(a, b ExchangeBroker) int { return cmp.Compare(a.ID, b.ID) })
		out.Racks = append(out.Racks, ExchangeRack{Name: name, Rate: sums[name].value(), Brokers: racks[name], Unmeasured: sums[name].missing, Absent: !present[name]})
	}
	// Every link of copies is served, with or without a rate: a copy that is late carries no measured flow when its topic's rate is not known.
	counted := map[[2]string]ReplicaLink{}
	topicsAll := make([]*source.Topic, 0, len(in.Topology.Topics))
	for i := range in.Topology.Topics {
		if tp := &in.Topology.Topics[i]; only.Group == "" && keep(tp.Name, in.Family(tp.Name)) {
			topicsAll = append(topicsAll, tp)
		}
	}
	links := map[[2]string]bool{}
	for k := range copies {
		links[k] = true
	}
	for _, l := range ReplicaLinks(topicsAll, func(string) (float64, bool) { return 0, false }, rackOf).Racks {
		k := [2]string{l.From, l.To}
		counted[k] = l
		if l.Partitions > 0 {
			links[k] = true
		}
	}
	for _, k := range slices.SortedFunc(maps.Keys(links), func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }) {
		l := counted[k]
		c := ExchangeCopy{From: k[0], To: k[1], Copies: l.Partitions, OutOfSync: l.OutOfSync}
		if r, ok := copies[k]; ok {
			c.Rate = &r
		}
		out.Copies = append(out.Copies, c)
	}
	return out
}

// ShareReads lists, for each share group of the topology, the partitions of the topics its members hold, with no rate:
// a share group has no commit, so what it reads is not measured. The exchanges name it and count it apart.
func ShareReads(t *source.Topology) []ExchangeRead {
	var out []ExchangeRead
	for i := range t.Groups {
		g := &t.Groups[i]
		if g.Type != "share" {
			continue
		}
		topics := map[string]bool{}
		for _, m := range g.Members {
			for topic := range m.Assigned {
				topics[topic] = true
			}
		}
		for _, name := range slices.Sorted(maps.Keys(topics)) {
			if tp := t.Topic(name); tp != nil {
				for _, p := range tp.Partitions {
					out = append(out, ExchangeRead{Group: g.Name, Topic: name, Partition: p.ID})
				}
			}
		}
	}
	return out
}
