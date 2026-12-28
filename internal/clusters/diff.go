package clusters

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// maxDiffItems bounds each list of a comparison; its total stays exact.
const maxDiffItems = 200

// maxDiffTopics bounds the topics detailed by partition.
const maxDiffTopics = 10

// diffList is a list cut at maxDiffItems, with its true length.
type diffList[T any] struct {
	Total int `json:"total"`
	Items []T `json:"items,omitempty"`
}

func (l *diffList[T]) add(v T) {
	l.Total++
	if len(l.Items) < maxDiffItems {
		l.Items = append(l.Items, v)
	}
}

// DiffBroker is a broker that came or went.
type DiffBroker struct {
	ID   int32  `json:"id"`
	Host string `json:"host"`
	Rack string `json:"rack"`
}

// DiffConfig is a topic whose configuration changed, in the words of the journal.
type DiffConfig struct {
	Name    string              `json:"name"`
	Changes []map[string]string `json:"changes"`
}

// DiffCount is a topic whose partitions were added.
type DiffCount struct {
	Name string `json:"name"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

// DiffPartition is a partition that differs between the two dates.
type DiffPartition struct {
	Topic        string  `json:"topic"`
	Partition    int32   `json:"partition"`
	LeaderFrom   int32   `json:"leader_from"`
	LeaderTo     int32   `json:"leader_to"`
	ISRFrom      []int32 `json:"isr_from"`
	ISRTo        []int32 `json:"isr_to"`
	ReplicasFrom []int32 `json:"replicas_from"`
	ReplicasTo   []int32 `json:"replicas_to"`
}

// DiffMove is how many replicas went from a broker to another; -1 on one side
// is a replica added or removed without a counterpart.
type DiffMove struct {
	From  int32 `json:"from"`
	To    int32 `json:"to"`
	Count int   `json:"count"`
}

// DiffLoss is what a broker gone held at the first date, and what remains of
// it at the second.
type DiffLoss struct {
	DiffBroker
	Replicas int                       `json:"replicas"`
	HeldNow  int                       `json:"held_now"` // replicas still assigned to it at the second date
	Leaders  int                       `json:"leaders"`
	Offline  int                       `json:"offline"`   // partitions without a leader at the second date
	UnderMin int                       `json:"under_min"` // partitions under min.insync.replicas at the second date
	Lost     diffList[DiffLostReplica] `json:"lost"`
}

// DiffLostReplica is a replica of a broker gone.
type DiffLostReplica struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	Leader    bool    `json:"leader"` // it led the partition
	ISR       []int32 `json:"isr"`    // what remains in sync at the second date
}

// DiffState is a group whose state changed.
type DiffState struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

// DiffTopic is a topic with the partitions whose replicas or leader changed.
type DiffTopic struct {
	Name       string     `json:"name"`
	Partitions int        `json:"partitions"`
	Changed    int        `json:"changed"`
	Parts      []DiffPart `json:"parts"`
}

// DiffPart is one of them.
type DiffPart struct {
	P          int32   `json:"p"`
	Was        []int32 `json:"was"`
	Is         []int32 `json:"is"`
	LeaderFrom int32   `json:"leader_from"`
	LeaderTo   int32   `json:"leader_to"`
}

// DiffHeld is what a broker holds at one date.
type DiffHeld struct {
	Replicas int `json:"replicas"`
	Leaders  int `json:"leaders"`
}

// DiffFigure is a broker at both dates; a side is absent when the broker was not there.
type DiffFigure struct {
	DiffBroker
	Was    *DiffHeld `json:"was,omitempty"`
	Is     *DiffHeld `json:"is,omitempty"`
	LeftMs int64     `json:"left_ms,omitempty"` // the last departure of the period
	// As on the map, and only when the second date is now.
	StaleSince int64 `json:"stale_since,omitempty"`
	ValuesAt   int64 `json:"values_at,omitempty"`
}

// TopologyDiff is what changed on a cluster between two dates.
type TopologyDiff struct {
	// The dates of the two readings compared, each the last one before the date asked, and the rhythm of the
	// collection: a reading far before its date does not say the cluster of that date.
	FromAt  int64 `json:"from_at"`
	ToAt    int64 `json:"to_at"`
	EveryMs int64 `json:"every_ms"`

	BrokersJoined diffList[DiffBroker] `json:"brokers_joined"`
	BrokersLeft   diffList[DiffBroker] `json:"brokers_left"`
	Losses        []DiffLoss           `json:"losses,omitempty"`

	TopicsCreated   diffList[string]     `json:"topics_created"`
	TopicsDeleted   diffList[string]     `json:"topics_deleted"`
	TopicConfigs    diffList[DiffConfig] `json:"topic_configs"`
	TopicPartitions diffList[DiffCount]  `json:"topic_partitions"`

	Partitions diffList[DiffPartition] `json:"partitions"`
	Leaders    int                     `json:"leaders"`  // partitions whose leader changed
	ISRs       int                     `json:"isrs"`     // whose ISR changed
	Replicas   int                     `json:"replicas"` // whose replicas changed
	Moves      []DiffMove              `json:"moves,omitempty"`
	Topics     diffList[DiffTopic]     `json:"topics"`
	Figures    []DiffFigure            `json:"figures"`
	Leads      []DiffMove              `json:"leads,omitempty"` // leaders that went from a broker to another; -1 is none

	GroupsCreated diffList[string]    `json:"groups_created"`
	GroupsDeleted diffList[string]    `json:"groups_deleted"`
	GroupStates   diffList[DiffState] `json:"group_states"`
}

// diffTopologies compares two readings. Comparing replica sets keeps a replica
// that only changed place in the list out of the moves.
func diffTopologies(a, b *source.Topology) *TopologyDiff {
	d := &TopologyDiff{}
	diffBrokers(d, a, b)
	diffTopics(d, a, b)
	diffGroups(d, a, b)
	diffFigures(d, a, b)
	return d
}

func diffFigures(d *TopologyDiff, a, b *source.Topology) {
	was, is := heldAt(a), heldAt(b)
	all := map[int32]DiffBroker{}
	for _, t := range []*source.Topology{a, b} { // the second date names the host and the rack
		for i := range t.Brokers {
			br := &t.Brokers[i]
			all[br.ID] = DiffBroker{br.ID, br.Host, br.Rack}
		}
	}
	d.Figures = make([]DiffFigure, 0, len(all))
	for _, id := range slices.Sorted(maps.Keys(all)) {
		d.Figures = append(d.Figures, DiffFigure{DiffBroker: all[id], Was: was[id], Is: is[id]})
	}
}

// heldAt counts the replicas and leaders of each broker of a reading, over every partition.
func heldAt(t *source.Topology) map[int32]*DiffHeld {
	out := make(map[int32]*DiffHeld, len(t.Brokers))
	for i := range t.Brokers {
		out[t.Brokers[i].ID] = &DiffHeld{}
	}
	for i := range t.Topics {
		for _, p := range t.Topics[i].Partitions {
			for _, id := range p.Replicas {
				if h := out[id]; h != nil {
					h.Replicas++
				}
			}
			if h := out[p.Leader]; h != nil {
				h.Leaders++
			}
		}
	}
	return out
}

func diffBrokers(d *TopologyDiff, a, b *source.Topology) {
	was := make(map[int32]bool, len(a.Brokers))
	for i := range a.Brokers {
		was[a.Brokers[i].ID] = true
	}
	is := make(map[int32]bool, len(b.Brokers))
	for i := range b.Brokers {
		br := &b.Brokers[i]
		is[br.ID] = true
		if !was[br.ID] {
			d.BrokersJoined.add(DiffBroker{br.ID, br.Host, br.Rack})
		}
	}
	for i := range a.Brokers {
		br := &a.Brokers[i]
		if !is[br.ID] {
			one := DiffBroker{br.ID, br.Host, br.Rack}
			d.BrokersLeft.add(one)
			d.Losses = append(d.Losses, diffLoss(one, a, b))
		}
	}
}

func diffLoss(br DiffBroker, a, b *source.Topology) DiffLoss {
	loss := DiffLoss{DiffBroker: br}
	loss.HeldNow = heldOn(b, br.ID)
	now := topicIndex(b)
	for i := range a.Topics {
		tp := &a.Topics[i]
		later := now[tp.Name]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if !slices.Contains(p.Replicas, br.ID) {
				continue
			}
			loss.Replicas++
			lost := DiffLostReplica{Topic: tp.Name, Partition: p.ID, Leader: p.Leader == br.ID, ISR: []int32{}}
			if lost.Leader {
				loss.Leaders++
			}
			if q := partitionIn(later, p.ID); q != nil {
				lost.ISR = q.ISR
				if q.Leader < 0 {
					loss.Offline++
				}
				if int32(len(q.ISR)) < later.MinISR {
					loss.UnderMin++
				}
			}
			loss.Lost.add(lost)
		}
	}
	return loss
}

// heldOn counts the replicas a reading assigns to a broker, listed in it or not.
func heldOn(t *source.Topology, id int32) int {
	n := 0
	for i := range t.Topics {
		for _, p := range t.Topics[i].Partitions {
			if slices.Contains(p.Replicas, id) {
				n++
			}
		}
	}
	return n
}

func topicIndex(t *source.Topology) map[string]*source.Topic {
	out := make(map[string]*source.Topic, len(t.Topics))
	for i := range t.Topics {
		out[t.Topics[i].Name] = &t.Topics[i]
	}
	return out
}

// partitionIn finds a partition by id: they are sorted, and usually in place.
func partitionIn(tp *source.Topic, id int32) *source.Partition {
	if tp == nil {
		return nil
	}
	if i := int(id); i < len(tp.Partitions) && tp.Partitions[i].ID == id {
		return &tp.Partitions[i]
	}
	for i := range tp.Partitions {
		if tp.Partitions[i].ID == id {
			return &tp.Partitions[i]
		}
	}
	return nil
}

func diffTopics(d *TopologyDiff, a, b *source.Topology) {
	was, is := topicIndex(a), topicIndex(b)
	moves, leads := map[[2]int32]int{}, map[[2]int32]int{}
	for i := range b.Topics {
		tp := &b.Topics[i]
		old := was[tp.Name]
		if old == nil {
			d.TopicsCreated.add(tp.Name)
			continue
		}
		if old.ID != "" && tp.ID != "" && old.ID != tp.ID { // deleted and created between the two dates
			d.TopicsCreated.add(tp.Name)
			d.TopicsDeleted.add(tp.Name)
			continue
		}
		if changes := store.DiffMaps(old.Config, tp.Config); len(changes) > 0 {
			d.TopicConfigs.add(DiffConfig{tp.Name, changes})
		}
		if len(tp.Partitions) > len(old.Partitions) {
			d.TopicPartitions.add(DiffCount{tp.Name, len(old.Partitions), len(tp.Partitions)})
		}
		moved := DiffTopic{Name: tp.Name, Partitions: len(tp.Partitions)}
		for j := range tp.Partitions {
			q := &tp.Partitions[j]
			op := partitionIn(old, q.ID)
			if op == nil {
				continue
			}
			diffPartition(d, tp.Name, op, q, moves, leads)
			if op.Leader != q.Leader || !sameSet(op.Replicas, q.Replicas) {
				moved.Changed++
				if len(moved.Parts) < maxDiffItems {
					moved.Parts = append(moved.Parts, DiffPart{q.ID, op.Replicas, q.Replicas, op.Leader, q.Leader})
				}
			}
		}
		if moved.Changed > 0 {
			d.Topics.Items = append(d.Topics.Items, moved)
		}
	}
	for i := range a.Topics {
		if is[a.Topics[i].Name] == nil {
			d.TopicsDeleted.add(a.Topics[i].Name)
		}
	}
	d.Moves, d.Leads = diffRanked(moves), diffRanked(leads)
	slices.SortFunc(d.Topics.Items, func(x, y DiffTopic) int {
		return cmp.Or(cmp.Compare(y.Changed, x.Changed), cmp.Compare(x.Name, y.Name))
	})
	d.Topics.Total = len(d.Topics.Items)
	d.Topics.Items = d.Topics.Items[:min(d.Topics.Total, maxDiffTopics)]
}

// diffRanked lists the pairs of brokers, the most counted first.
func diffRanked(counts map[[2]int32]int) []DiffMove {
	var out []DiffMove
	for k, n := range counts {
		out = append(out, DiffMove{k[0], k[1], n})
	}
	slices.SortFunc(out, func(x, y DiffMove) int {
		return cmp.Or(cmp.Compare(y.Count, x.Count), cmp.Compare(x.From, y.From), cmp.Compare(x.To, y.To))
	})
	return out
}

func diffPartition(d *TopologyDiff, topic string, a, b *source.Partition, moves, leads map[[2]int32]int) {
	leader := a.Leader != b.Leader
	isr := !sameSet(a.ISR, b.ISR)
	replicas := !sameSet(a.Replicas, b.Replicas)
	if !leader && !isr && !replicas {
		return
	}
	if leader {
		d.Leaders++
		leads[[2]int32{a.Leader, b.Leader}]++
	}
	if isr {
		d.ISRs++
	}
	if replicas {
		d.Replicas++
		left, came := minus(a.Replicas, b.Replicas), minus(b.Replicas, a.Replicas)
		for i := range max(len(left), len(came)) {
			from, to := int32(-1), int32(-1)
			if i < len(left) {
				from = left[i]
			}
			if i < len(came) {
				to = came[i]
			}
			moves[[2]int32{from, to}]++
		}
	}
	d.Partitions.add(DiffPartition{topic, b.ID, a.Leader, b.Leader, a.ISR, b.ISR, a.Replicas, b.Replicas})
}

func sameSet(a, b []int32) bool {
	return len(a) == len(b) && len(minus(a, b)) == 0
}

// minus lists what is in a and not in b, in the order of a.
func minus(a, b []int32) []int32 {
	var out []int32
	for _, v := range a {
		if !slices.Contains(b, v) {
			out = append(out, v)
		}
	}
	return out
}

func diffGroups(d *TopologyDiff, a, b *source.Topology) {
	was := make(map[string]*source.Group, len(a.Groups))
	for i := range a.Groups {
		was[a.Groups[i].Name] = &a.Groups[i]
	}
	is := make(map[string]bool, len(b.Groups))
	for i := range b.Groups {
		g := &b.Groups[i]
		is[g.Name] = true
		old := was[g.Name]
		if old == nil {
			d.GroupsCreated.add(g.Name)
		} else if old.State != g.State {
			d.GroupStates.add(DiffState{g.Name, old.State, g.State})
		}
	}
	for i := range a.Groups {
		if !is[a.Groups[i].Name] {
			d.GroupsDeleted.add(a.Groups[i].Name)
		}
	}
}

// dateLeft gives each broker the date of its last departure; the events come newest first.
func dateLeft(figures []DiffFigure, left []store.Event) {
	at := map[string]int64{}
	for _, e := range left {
		if at[e.Subject] == 0 {
			at[e.Subject] = e.TsHi
		}
	}
	for i := range figures {
		figures[i].LeftMs = at[strconv.Itoa(int(figures[i].ID))]
	}
}

// diff compares the cluster at two dates.
func (h *handlers) diff(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, ok := h.window(w, r, 3600*1000)
	if !ok {
		return
	}
	a, first, err := c.hist.StateAt(r.Context(), from)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	b, read, err := c.hist.StateAt(r.Context(), to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if a == nil || b == nil {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_data", "no reading of this cluster at that date"))
		return
	}
	d := diffTopologies(a, b)
	d.FromAt, d.ToAt, d.EveryMs = first.TS, read.TS, c.seenEvery()
	left, _, err := c.hist.Events(r.Context(), from, to, []string{store.EvBrokerLeft}, 5000, nil)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	dateLeft(d.Figures, left)
	if snap := c.coll.Latest(); snap.Topology != nil && read.TS >= snap.Topology.At {
		for i := range d.Figures {
			s := snap.Stale[d.Figures[i].ID]
			d.Figures[i].StaleSince, d.Figures[i].ValuesAt = s.Since, s.ValuesAt
		}
	}
	api.WriteJSON(w, http.StatusOK, d)
}
