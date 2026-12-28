package clusters

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

func diffBase() *source.Topology {
	t := &source.Topology{}
	for i := int32(1); i <= 4; i++ {
		t.Brokers = append(t.Brokers, source.Broker{ID: i, Host: fmt.Sprintf("h%d", (i+1)/2), Rack: "dc"})
	}
	t.Topics = []source.Topic{
		{Name: "a", MinISR: 2, Config: map[string]string{"retention.ms": "1"}, Partitions: []source.Partition{
			{ID: 0, Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}},
			{ID: 1, Leader: 2, Replicas: []int32{2, 3, 4}, ISR: []int32{2, 3, 4}},
		}},
		{Name: "gone", MinISR: 1, Partitions: []source.Partition{{ID: 0, Leader: 3, Replicas: []int32{3}, ISR: []int32{3}}}},
	}
	t.Groups = []source.Group{{Name: "g1", State: "Stable"}, {Name: "g2", State: "Empty"}}
	return t
}

func TestDiffNothing(t *testing.T) {
	d := diffTopologies(diffBase(), diffBase())
	if d.Partitions.Total+d.BrokersLeft.Total+d.BrokersJoined.Total+d.TopicsCreated.Total+d.TopicsDeleted.Total+d.GroupStates.Total != 0 || d.Moves != nil {
		t.Errorf("a difference between two equal readings: %+v", d)
	}
}

func TestDiffChanges(t *testing.T) {
	b := diffBase()
	// Broker 1 is gone: leader and ISR move, the others stay.
	b.Brokers = append(b.Brokers[1:], source.Broker{ID: 5, Host: "h3", Rack: "dc"})
	p0 := &b.Topics[0].Partitions[0]
	p0.Leader, p0.ISR = 2, []int32{2, 3}
	// A replica moves, from 4 to 5.
	p1 := &b.Topics[0].Partitions[1]
	p1.Replicas, p1.ISR = []int32{2, 3, 5}, []int32{2, 3, 5}
	b.Topics[0].Partitions = append(b.Topics[0].Partitions, source.Partition{ID: 2, Leader: 2, Replicas: []int32{2}, ISR: []int32{2}})
	b.Topics[0].Config = map[string]string{"retention.ms": "2", "cleanup.policy": "compact"}
	b.Topics[1] = source.Topic{Name: "new", Partitions: []source.Partition{{ID: 0, Leader: 2, Replicas: []int32{2}, ISR: []int32{2}}}}
	b.Groups = []source.Group{{Name: "g1", State: "Empty"}, {Name: "g3", State: "Stable"}}

	d := diffTopologies(diffBase(), b)
	if d.BrokersLeft.Total != 1 || d.BrokersLeft.Items[0].ID != 1 || d.BrokersJoined.Total != 1 || d.BrokersJoined.Items[0].ID != 5 {
		t.Errorf("brokers: %+v %+v", d.BrokersLeft, d.BrokersJoined)
	}
	if d.TopicsCreated.Items[0] != "new" || d.TopicsDeleted.Items[0] != "gone" {
		t.Errorf("topics: %+v %+v", d.TopicsCreated, d.TopicsDeleted)
	}
	if d.TopicPartitions.Total != 1 || d.TopicPartitions.Items[0].To != 3 {
		t.Errorf("partitions added: %+v", d.TopicPartitions)
	}
	if d.TopicConfigs.Total != 1 || len(d.TopicConfigs.Items[0].Changes) != 2 {
		t.Errorf("configs: %+v", d.TopicConfigs)
	}
	if d.Partitions.Total != 2 || d.Leaders != 1 || d.ISRs != 2 || d.Replicas != 1 {
		t.Errorf("partitions: %+v %d %d %d", d.Partitions, d.Leaders, d.ISRs, d.Replicas)
	}
	if len(d.Moves) != 1 || d.Moves[0] != (DiffMove{4, 5, 1}) {
		t.Errorf("moves: %+v", d.Moves)
	}
	if len(d.Losses) != 1 {
		t.Fatalf("losses: %+v", d.Losses)
	}
	l := d.Losses[0]
	if l.ID != 1 || l.Replicas != 1 || l.Leaders != 1 || l.Offline != 0 || l.UnderMin != 0 || !l.Lost.Items[0].Leader || len(l.Lost.Items[0].ISR) != 2 {
		t.Errorf("loss: %+v", l)
	}
	if d.GroupsCreated.Items[0] != "g3" || d.GroupsDeleted.Items[0] != "g2" || d.GroupStates.Items[0] != (DiffState{"g1", "Stable", "Empty"}) {
		t.Errorf("groups: %+v %+v %+v", d.GroupsCreated, d.GroupsDeleted, d.GroupStates)
	}
}

// Same name, another topic: deleted then created, as the journal says.
func TestDiffTopicCreatedAgain(t *testing.T) {
	a, b := diffBase(), diffBase()
	a.Topics[0].ID, b.Topics[0].ID = "first", "second"
	b.Topics[0].Partitions[0].Replicas = []int32{1, 2, 4}
	d := diffTopologies(a, b)
	if d.TopicsCreated.Total != 1 || d.TopicsCreated.Items[0] != "a" || d.TopicsDeleted.Total != 1 || d.TopicsDeleted.Items[0] != "a" {
		t.Errorf("topics: %+v %+v", d.TopicsCreated, d.TopicsDeleted)
	}
	if d.Moves != nil || d.Replicas != 0 {
		t.Errorf("replicas of another topic: %+v", d.Moves)
	}
}

func TestDiffOrderOfReplicasIsNoChange(t *testing.T) {
	b := diffBase()
	b.Topics[0].Partitions[0].Replicas = []int32{3, 2, 1}
	b.Topics[0].Partitions[0].ISR = []int32{2, 1, 3}
	if d := diffTopologies(diffBase(), b); d.Partitions.Total != 0 {
		t.Errorf("%+v", d.Partitions)
	}
}

func TestDiffLossOffline(t *testing.T) {
	a := diffBase()
	b := diffBase()
	b.Brokers = b.Brokers[:2] // 3 and 4 gone
	p := &b.Topics[1].Partitions[0]
	p.Leader, p.ISR = -1, []int32{}
	q := &b.Topics[0].Partitions[1]
	q.ISR = []int32{2}
	d := diffTopologies(a, b)
	if len(d.Losses) != 2 {
		t.Fatalf("%+v", d.Losses)
	}
	three := d.Losses[0]
	if three.Replicas != 3 || three.Offline != 1 || three.UnderMin != 2 {
		t.Errorf("broker 3: %+v", three)
	}
}

// A broker emptied before it left holds nothing at the second date, whatever it held at the first.
func TestDiffLossHeldNow(t *testing.T) {
	a, b := diffBase(), diffBase()
	b.Brokers = b.Brokers[1:]
	if d := diffTopologies(a, b); d.Losses[0].HeldNow == 0 {
		t.Errorf("still assigned: %+v", d.Losses[0])
	}
	for i := range b.Topics {
		for j := range b.Topics[i].Partitions {
			p := &b.Topics[i].Partitions[j]
			p.Replicas = slices.DeleteFunc(slices.Clone(p.Replicas), func(id int32) bool { return id == a.Brokers[0].ID })
		}
	}
	if l := diffTopologies(a, b).Losses[0]; l.HeldNow != 0 || l.Replicas == 0 {
		t.Errorf("reassigned: %+v", l)
	}
}

func TestDiffLists(t *testing.T) {
	var l diffList[int]
	for i := range maxDiffItems + 5 {
		l.add(i)
	}
	if l.Total != maxDiffItems+5 || len(l.Items) != maxDiffItems {
		t.Errorf("%d, %d", l.Total, len(l.Items))
	}
}

func TestDiffRoute(t *testing.T) {
	r := newRig(t)
	r.run(4)
	from := r.clk.Now()
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	var d TopologyDiff
	url := "/api/v1/clusters/demo/diff?from=%d&to=%d"
	if status := r.get(fmt.Sprintf(url, from.UnixMilli(), r.clk.Now().UnixMilli()), &d); status != http.StatusOK {
		t.Fatalf("diff: %d", status)
	}
	if d.BrokersLeft.Total != 4 || len(d.Losses) != 4 || d.Leaders == 0 || d.ISRs == 0 {
		t.Errorf("diff: %+v", d)
	}
	if status := r.get(fmt.Sprintf(url, from.Add(-24*time.Hour).UnixMilli(), r.clk.Now().UnixMilli()), nil); status != http.StatusNotFound {
		t.Errorf("before the first capture: %d", status)
	}
}

// The leaders and what each broker holds are counted on every partition, not on the listed ones.
func TestDiffLeadsCountEveryPartition(t *testing.T) {
	a, b := diffBase(), diffBase()
	n := maxDiffItems + 50
	for i := range n {
		p := source.Partition{ID: int32(i), Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}
		a.Topics = append(a.Topics, source.Topic{Name: fmt.Sprintf("t%03d", i), Partitions: []source.Partition{p}})
		p.Leader = 2
		b.Topics = append(b.Topics, source.Topic{Name: fmt.Sprintf("t%03d", i), Partitions: []source.Partition{p}})
	}
	b.Brokers = append(b.Brokers[1:], source.Broker{ID: 5, Host: "h3", Rack: "dc"})
	d := diffTopologies(a, b)
	if len(d.Leads) != 1 || d.Leads[0] != (DiffMove{1, 2, n}) {
		t.Errorf("leads: %+v", d.Leads)
	}
	if len(d.Figures) != 5 {
		t.Fatalf("figures: %+v", d.Figures)
	}
	one, two, five := d.Figures[0], d.Figures[1], d.Figures[4]
	if one.ID != 1 || one.Host != "h1" || one.Is != nil || one.Was == nil || *one.Was != (DiffHeld{n + 1, n + 1}) {
		t.Errorf("broker 1: %+v %+v", one, one.Was)
	}
	if two.Was == nil || two.Is == nil || *two.Was != (DiffHeld{n + 2, 1}) || *two.Is != (DiffHeld{n + 2, n + 1}) {
		t.Errorf("broker 2: %+v %+v", two.Was, two.Is)
	}
	if five.ID != 5 || five.Was != nil || five.Is == nil || *five.Is != (DiffHeld{}) {
		t.Errorf("broker 5: %+v %+v", five.Was, five.Is)
	}
}

// A broker set aside at the last reading is dated as on the map; a comparison that ends before says nothing of it.
func TestDiffSaysAMuteBroker(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: mute\n")
	from := r.clk.Now()
	r.run(1)
	before := r.clk.Now()
	for range 8 {
		r.clk.Advance(30 * time.Second)
		r.run(2)
	}
	url := "/api/v1/clusters/demo/diff?from=%d&to=%d"
	var d TopologyDiff
	if status := r.get(fmt.Sprintf(url, from.UnixMilli(), r.clk.Now().UnixMilli()), &d); status != http.StatusOK {
		t.Fatalf("diff: %d", status)
	}
	for _, f := range d.Figures {
		if mute := f.ID == 7; mute != (f.StaleSince > 0) || mute != (f.ValuesAt > 0) {
			t.Errorf("broker %d: stale since %d, values at %d", f.ID, f.StaleSince, f.ValuesAt)
		}
	}
	d = TopologyDiff{}
	if status := r.get(fmt.Sprintf(url, from.UnixMilli(), before.UnixMilli()), &d); status != http.StatusOK {
		t.Fatalf("diff before: %d", status)
	}
	for _, f := range d.Figures {
		if f.StaleSince != 0 || f.ValuesAt != 0 {
			t.Errorf("before the silence, broker %d: %d %d", f.ID, f.StaleSince, f.ValuesAt)
		}
	}
}

// The answer dates the two readings it compared: after an outage they are the same one, far from the dates asked.
func TestDiffDatesItsReadings(t *testing.T) {
	r := newRig(t)
	r.run(4)
	last := r.clk.Now()
	r.clk.Advance(5 * time.Hour)
	var d TopologyDiff
	url := "/api/v1/clusters/demo/diff?from=%d&to=%d"
	if status := r.get(fmt.Sprintf(url, last.Add(time.Hour).UnixMilli(), last.Add(4*time.Hour).UnixMilli()), &d); status != http.StatusOK {
		t.Fatalf("diff: %d", status)
	}
	if d.FromAt == 0 || d.FromAt != d.ToAt || d.ToAt > last.UnixMilli() || d.EveryMs <= 0 {
		t.Errorf("readings: %d %d, every %d", d.FromAt, d.ToAt, d.EveryMs)
	}
}

// The ten topics that changed most, the most first; the ISR alone moves no replica.
func TestDiffTopics(t *testing.T) {
	a, b := diffBase(), diffBase()
	add := func(name string, partitions, changed int) {
		was, is := source.Topic{Name: name}, source.Topic{Name: name}
		for i := range partitions {
			p := source.Partition{ID: int32(i), Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}
			was.Partitions = append(was.Partitions, p)
			if i < changed {
				p.Leader, p.Replicas, p.ISR = 3, []int32{3, 2}, []int32{3, 2}
			}
			is.Partitions = append(is.Partitions, p)
		}
		a.Topics, b.Topics = append(a.Topics, was), append(b.Topics, is)
	}
	add("wide", maxDiffItems+20, maxDiffItems+10)
	for i := range 11 {
		add(fmt.Sprintf("t%02d", i), 20, i+1)
	}
	b.Topics[0].Partitions[0].ISR = []int32{1} // "a": out of sync only
	d := diffTopologies(a, b)
	if d.Topics.Total != 12 || len(d.Topics.Items) != maxDiffTopics {
		t.Fatalf("topics: %d, %d listed", d.Topics.Total, len(d.Topics.Items))
	}
	wide, next := d.Topics.Items[0], d.Topics.Items[1]
	if wide.Name != "wide" || wide.Partitions != maxDiffItems+20 || wide.Changed != maxDiffItems+10 || len(wide.Parts) != maxDiffItems {
		t.Errorf("wide: %s %d %d, %d parts", wide.Name, wide.Partitions, wide.Changed, len(wide.Parts))
	}
	if next.Name != "t10" || next.Changed != 11 {
		t.Errorf("second: %+v", next)
	}
	p := next.Parts[0]
	if p.P != 0 || p.LeaderFrom != 1 || p.LeaderTo != 3 || !slices.Equal(p.Was, []int32{1, 2}) || !slices.Equal(p.Is, []int32{3, 2}) {
		t.Errorf("part: %+v", p)
	}
}

// A broker that left is dated; it has only what it held before.
func TestDiffLeftAt(t *testing.T) {
	r := newRig(t)
	r.run(4)
	from := r.clk.Now()
	r.clk.Advance(time.Minute)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	down := r.clk.Now()
	r.run(4)
	var d TopologyDiff
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/diff?from=%d&to=%d", from.UnixMilli(), r.clk.Now().UnixMilli()), &d); status != http.StatusOK {
		t.Fatalf("diff: %d", status)
	}
	for _, f := range d.Figures {
		switch {
		case f.ID != 2 && f.LeftMs != 0:
			t.Errorf("broker %d left at %d", f.ID, f.LeftMs)
		case f.ID == 2 && (f.Is != nil || f.Was == nil || f.LeftMs < down.UnixMilli() || f.LeftMs > r.clk.Now().UnixMilli()):
			t.Errorf("broker 2: %+v", f)
		}
	}
}
