package diag

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// threeRacks puts brokers 1 to 4 in dc-a, 5 to 8 in dc-b, 9 to 12 in dc-c and
// the witness 99 alone.
func threeRacks(id int32) string {
	if id == 99 {
		return "dc-z"
	}
	return "dc-" + string(rune('a'+(id-1)/4))
}

// lateBench is twelve brokers on six machines (h1 to h6, two brokers each),
// and the broker 99, which leads one partition for each late broker: the
// replica of that broker is out of the ISR.
func lateBench(rack func(int32) string, late ...int32) Input {
	topo := &source.Topology{}
	for id := int32(1); id <= 12; id++ {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id, Host: fmt.Sprintf("h%d", (id+1)/2), Port: 9092, Rack: rack(id)})
	}
	topo.Brokers = append(topo.Brokers, source.Broker{ID: 99, Host: "hz", Port: 9092, Rack: rack(99)})
	tp := source.Topic{Name: "t", MinISR: 1}
	for _, id := range late {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: id, Leader: 99, Replicas: []int32{99, id}, ISR: []int32{99}})
	}
	topo.Topics = []source.Topic{tp}
	return Input{Topology: topo, Known: known(topo)}
}

func lateIssues(issues []Issue) []Issue {
	var out []Issue
	for _, iss := range issues {
		if iss.Kind == KindOutOfISR {
			out = append(out, iss)
		}
	}
	return out
}

func ids(issues []Issue) []string {
	out := make([]string, len(issues))
	for i, iss := range issues {
		out[i] = iss.ID
	}
	slices.Sort(out)
	return out
}

func noRack(int32) string { return "" }

func numberedRacks(id int32) string { return strconv.Itoa(int((id-1)/4) + 1) }

// Brokers that lag together are one line: the rack, the machine, or the
// broker when it lags alone.
func TestLateReplicasAreGroupedByDomain(t *testing.T) {
	cases := []struct {
		name string
		rack func(int32) string
		late []int32
		want []string
	}{
		{"a whole rack", threeRacks, []int32{1, 2, 3, 4}, []string{"replicas_out_of_isr:rack:dc-a"}},
		{"a rack catching up", threeRacks, []int32{1, 3}, []string{"replicas_out_of_isr:rack:dc-a"}},
		{"a whole machine", threeRacks, []int32{5, 6}, []string{"replicas_out_of_isr:machine:h3"}},
		{"two machines of two racks", threeRacks, []int32{1, 2, 5, 6}, []string{"replicas_out_of_isr:machine:h1", "replicas_out_of_isr:machine:h3"}},
		{"two racks", threeRacks, []int32{1, 2, 3, 4, 5, 6, 7, 8}, []string{"replicas_out_of_isr:rack:dc-a", "replicas_out_of_isr:rack:dc-b"}},
		{"brokers of two racks", threeRacks, []int32{1, 5}, []string{"replicas_out_of_isr:1", "replicas_out_of_isr:5"}},
		{"one broker", threeRacks, []int32{7}, []string{"replicas_out_of_isr:7"}},
		{"a rack and a broker elsewhere", threeRacks, []int32{1, 2, 3, 4, 9}, []string{"replicas_out_of_isr:9", "replicas_out_of_isr:rack:dc-a"}},
		{"no racks, one machine", noRack, []int32{1, 2}, []string{"replicas_out_of_isr:machine:h1"}},
		{"no racks, two machines", noRack, []int32{1, 3}, []string{"replicas_out_of_isr:1", "replicas_out_of_isr:3"}},
		// A rack named like a broker is not that broker.
		{"racks numbered like brokers", numberedRacks, []int32{2, 5, 6, 7}, []string{"replicas_out_of_isr:2", "replicas_out_of_isr:rack:2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := lateIssues(Issues(lateBench(c.rack, c.late...)))
			if !slices.Equal(ids(got), c.want) {
				t.Errorf("issues %v, want %v", ids(got), c.want)
			}
		})
	}
}

func TestAWholeRackLateIsOneIssueNamingIt(t *testing.T) {
	got := lateIssues(Issues(lateBench(threeRacks, 1, 2, 3, 4)))
	if len(got) != 1 {
		t.Fatalf("issues: %+v", got)
	}
	iss := got[0]
	if iss.Subject != "dc-a" || iss.Severity != Warn || iss.Focus.Rack != "dc-a" || iss.Focus.Machine != "" {
		t.Errorf("subject and focus: %+v", iss)
	}
	if !slices.Equal(iss.Focus.Brokers, []int32{1, 2, 3, 4}) || !slices.Equal(iss.Focus.Topics, []string{"t"}) {
		t.Errorf("focus: %+v", iss.Focus)
	}
	if iss.Counts != (Counts{Brokers: 4, Partitions: 4, UnderReplicated: 4}) {
		t.Errorf("counts: %+v", iss.Counts)
	}
	if len(iss.Items) != 1 || iss.Items[0] != (Item{Name: "t", Value: 4}) || iss.Total != 1 {
		t.Errorf("items: %+v total %d", iss.Items, iss.Total)
	}
}

func TestAMachineLateIsOneIssueNamingIt(t *testing.T) {
	got := lateIssues(Issues(lateBench(threeRacks, 5, 6)))
	if len(got) != 1 {
		t.Fatalf("issues: %+v", got)
	}
	iss := got[0]
	if iss.Subject != "h3" || iss.Focus.Machine != "h3" || iss.Focus.Rack != "" || iss.Counts.Brokers != 2 || iss.Counts.Partitions != 2 {
		t.Errorf("machine: %+v", iss)
	}
}

// A broker alone keeps the line it always had.
func TestALoneLateBrokerKeepsItsLine(t *testing.T) {
	got := lateIssues(Issues(lateBench(threeRacks, 7)))
	if len(got) != 1 {
		t.Fatalf("issues: %+v", got)
	}
	iss := got[0]
	if iss.ID != KindOutOfISR+":7" || iss.Subject != "7" || iss.Counts.Brokers != 0 || iss.Counts.UnderReplicated != 1 || !slices.Equal(iss.Focus.Brokers, []int32{7}) || iss.Focus.Rack != "" || iss.Focus.Machine != "" {
		t.Errorf("broker: %+v", iss)
	}
}

// A hundred brokers late are one line, not a hundred.
func TestAHundredLateBrokersAreOneIssue(t *testing.T) {
	topo := &source.Topology{}
	tp := source.Topic{Name: "t", MinISR: 1}
	for id := int32(1); id <= 100; id++ {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id, Host: fmt.Sprintf("h%d", (id+3)/4), Port: 9092, Rack: "dc-a"})
		tp.Partitions = append(tp.Partitions, source.Partition{ID: id, Leader: 200, Replicas: []int32{200, id}, ISR: []int32{200}})
	}
	topo.Brokers = append(topo.Brokers, source.Broker{ID: 200, Host: "hz", Port: 9092, Rack: "dc-b"})
	topo.Topics = []source.Topic{tp}
	got := lateIssues(Issues(Input{Topology: topo, Known: known(topo)}))
	if len(got) != 1 || got[0].Subject != "dc-a" || got[0].Counts.Brokers != 100 || got[0].Counts.Partitions != 100 || len(got[0].Focus.Brokers) != 100 {
		t.Errorf("issues: %+v", got)
	}
}

// A rack back from an outage, read from the simulator: its brokers catch up
// together, and are one line named after the rack while they do.
func TestARackBackFromTheSimulator(t *testing.T) {
	spec, err := sim.Preset("small")
	if err != nil {
		t.Fatal(err)
	}
	spec.MachinesPerRack = 2
	spec.BrokersPerMachine = 2
	spec.Topics = []sim.TopicSpec{{Name: "t", Partitions: 24, RF: 3}}
	spec.Groups = nil
	spec.Script = nil
	c := sim.NewSpec(spec, clock.NewManual(t0))
	kn := known(read(t, c))
	if err := c.RackDown("dc-a"); err != nil {
		t.Fatal(err)
	}
	if err := c.RackUp("dc-a"); err != nil {
		t.Fatal(err)
	}
	got := lateIssues(Issues(Input{Topology: read(t, c), Known: kn}))
	if len(got) != 1 || got[0].Subject != "dc-a" || got[0].Focus.Rack != "dc-a" || got[0].Counts.Brokers != 4 {
		t.Errorf("issues: %+v", got)
	}
}
