package sim

import (
	"context"
	"math"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/hostmetrics"
)

// A machine of FullHosts has its first data file system nearly full, and the Kafka of the
// simulation says the same of the log directory of that broker: the map and the problem
// of a full disk read the log directories, the node_exporter the file system.
func TestTheLogDirOfAFullHostIsFullLikeItsFileSystem(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("agents", clk)
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	used := map[int32]float64{}
	for _, d := range topo.LogDirs {
		if d.Total <= 0 {
			t.Fatalf("broker %d: %+v", d.Broker, d)
		}
		used[d.Broker] = 1 - float64(d.Usable)/float64(d.Total)
	}
	// Brokers 5 to 8 run on kafka-b, the machine that is nearly full: the first one only.
	if math.Abs(used[5]-0.92) > 0.001 {
		t.Errorf("broker 5 has its log directory at %.3f, its file system is at 92 %%", used[5])
	}
	for id, f := range used {
		if id != 5 && f > 0.5 {
			t.Errorf("broker %d has its log directory at %.3f", id, f)
		}
	}
	// What the node_exporter of the machine says of that file system is the same share.
	s, err := c.HostAgents().Read(context.Background(), hostmetrics.Endpoint{Host: "kafka-b"})
	if err != nil {
		t.Fatal(err)
	}
	size := s.Gauges[hostmetrics.Key{Metric: hostmetrics.FSSize, Item: "/data/broker-5"}]
	avail := s.Gauges[hostmetrics.Key{Metric: hostmetrics.FSAvail, Item: "/data/broker-5"}]
	if got := 1 - avail/size; math.Abs(got-used[5]) > 0.001 {
		t.Errorf("the file system is at %.3f, the log directory at %.3f", got, used[5])
	}
}
