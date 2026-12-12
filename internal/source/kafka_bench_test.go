//go:build bench

package source

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

// TestKafkaBench reads the Docker bench (banc-consoles/, seeded) through
// the Kafka source and checks the structure it reports.
func TestKafkaBench(t *testing.T) {
	bootstrap := os.Getenv("KC_BOOTSTRAP")
	if bootstrap == "" {
		bootstrap = "localhost:29092"
	}
	cl, err := kafkaclient.New(config.Cluster{ID: "banc", Bootstrap: strings.Split(bootstrap, ","), ClientID: "koncierge-test"})
	if err != nil {
		t.Fatal(err)
	}
	src := NewKafka(cl, KafkaOptions{})
	defer src.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	topo, err := src.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(topo.Errors) > 0 {
		t.Errorf("topology errors: %v", topo.Errors)
	}
	if len(topo.Brokers) != 12 || topo.Brokers[0].Rack != "dc-a" || topo.Brokers[11].Rack != "dc-c" {
		t.Errorf("brokers: %+v", topo.Brokers)
	}
	if topo.Brokers[0].Config["min.insync.replicas"] != "2" || topo.Brokers[0].Config["default.replication.factor"] != "3" {
		t.Errorf("broker 1 config: %v", topo.Brokers[0].Config)
	}
	if topo.Quorum == nil || len(topo.Quorum.Voters) != 3 || topo.Quorum.Voters[0] != 1 || topo.Quorum.Voters[1] != 5 || topo.Quorum.Voters[2] != 9 || topo.Quorum.LeaderID <= 0 {
		t.Errorf("quorum: %+v", topo.Quorum)
	}
	hot := topo.Topic("hot-events")
	if hot == nil || len(hot.Partitions) != 3 || hot.MinISR != 2 {
		t.Fatalf("hot-events: %+v", hot)
	}
	for _, p := range hot.Partitions {
		for _, r := range p.Replicas {
			if r < 1 || r > 3 {
				t.Errorf("hot-events partition %d on broker %d", p.ID, r)
			}
		}
	}
	legacy := topo.Topic("legacy-events")
	if legacy == nil || legacy.MinISR != 1 || legacy.Config["min.insync.replicas"] != "1" || len(legacy.Partitions) != 2 || legacy.Partitions[0].Leader != 1 {
		t.Errorf("legacy-events: %+v", legacy)
	}
	orders := topo.Topic("orders")
	if orders == nil || len(orders.Partitions) != 6 {
		t.Fatalf("orders: %+v", orders)
	}
	for _, p := range orders.Partitions {
		racks := map[int32]bool{}
		for _, r := range p.Replicas {
			racks[(r-1)/4] = true
		}
		if len(racks) != 3 {
			t.Errorf("orders partition %d replicas %v span %d racks", p.ID, p.Replicas, len(racks))
		}
	}
	billing := topo.Group("billing")
	if billing == nil || billing.State != "Stable" || len(billing.Members) != 2 {
		t.Fatalf("billing: %+v", billing)
	}
	assigned := 0
	for _, m := range billing.Members {
		assigned += len(m.Assigned["orders"])
		if m.ClientHost == "" || m.ClientID == "" {
			t.Errorf("billing member: %+v", m)
		}
	}
	if assigned != 6 {
		t.Errorf("billing assignments cover %d partitions", assigned)
	}
	if analytics := topo.Group("analytics"); analytics == nil || analytics.State != "Empty" {
		t.Errorf("analytics: %+v", analytics)
	}
	if len(topo.LogDirs) != 12 || topo.LogDirs[0].Total <= 0 || topo.LogDirs[0].Usable <= 0 {
		t.Errorf("log dirs: %d %+v", len(topo.LogDirs), topo.LogDirs[:min(1, len(topo.LogDirs))])
	}
	if len(topo.ReplicaSizes) < 30 {
		t.Errorf("replica sizes: %d", len(topo.ReplicaSizes))
	}
	c := topo.Counts()
	if c.Brokers != 12 || c.Partitions < 30 || c.Offline != 0 || c.UnderReplicated != 0 || c.Groups < 4 {
		t.Errorf("counts: %+v", c)
	}

	s, err := src.Offsets(ctx, topo.TopicNames(), topo.GroupNames())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Errors) > 0 {
		t.Errorf("offsets errors: %v", s.Errors)
	}
	if len(s.End["orders"]) != 6 || len(s.Start["orders"]) != 6 || s.End["orders"][0] <= s.Start["orders"][0] {
		t.Errorf("orders offsets: end %v start %v", s.End["orders"], s.Start["orders"])
	}
	if len(s.Commits["analytics"]["orders"]) == 0 || len(s.Commits["billing"]["orders"]) != 6 {
		t.Errorf("commits: analytics %v billing %v", s.Commits["analytics"], s.Commits["billing"])
	}
	for p, c := range s.Commits["analytics"]["orders"] {
		if c > s.End["orders"][p] {
			t.Errorf("analytics commit %d > end %d on partition %d", c, s.End["orders"][p], p)
		}
	}
	// A second topology reading reuses the cached configs and log dirs.
	start := time.Now()
	if _, err := src.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	t.Logf("second topology in %s", time.Since(start))
}
