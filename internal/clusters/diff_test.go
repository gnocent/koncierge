package clusters

import (
	"fmt"
	"net/http"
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
