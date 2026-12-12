package clusters

import (
	"cmp"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// maxDiffItems bounds each list of a comparison; its total stays exact.
const maxDiffItems = 200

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

// TopologyDiff is what changed on a cluster between two dates.
type TopologyDiff struct {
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
	return d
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
	moves := map[[2]int32]int{}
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
		for j := range tp.Partitions {
			if op := partitionIn(old, tp.Partitions[j].ID); op != nil {
				diffPartition(d, tp.Name, op, &tp.Partitions[j], moves)
			}
		}
	}
	for i := range a.Topics {
		if is[a.Topics[i].Name] == nil {
			d.TopicsDeleted.add(a.Topics[i].Name)
		}
	}
	for k, n := range moves {
		d.Moves = append(d.Moves, DiffMove{k[0], k[1], n})
	}
	slices.SortFunc(d.Moves, func(x, y DiffMove) int {
		return cmp.Or(cmp.Compare(y.Count, x.Count), cmp.Compare(x.From, y.From), cmp.Compare(x.To, y.To))
	})
}

func diffPartition(d *TopologyDiff, topic string, a, b *source.Partition, moves map[[2]int32]int) {
	leader := a.Leader != b.Leader
	isr := !sameSet(a.ISR, b.ISR)
	replicas := !sameSet(a.Replicas, b.Replicas)
	if !leader && !isr && !replicas {
		return
	}
	if leader {
		d.Leaders++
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
	a, _, err := c.hist.StateAt(r.Context(), from)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	b, _, err := c.hist.StateAt(r.Context(), to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if a == nil || b == nil {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_data", "no reading of this cluster at that date"))
		return
	}
	api.WriteJSON(w, http.StatusOK, diffTopologies(a, b))
}
