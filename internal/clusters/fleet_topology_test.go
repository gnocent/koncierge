package clusters

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/sim"
)

// The miniature lists every broker once, under its rack and host, with the share of its fullest disk; nothing before a
// first reading.
func TestFleetTopologyFromTheLastReading(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	if r.c.topologyOf() != nil {
		t.Error("a topology before a first reading")
	}
	r.run(2)
	topo := r.c.topologyOf()
	if topo == nil || len(topo.Racks) < 2 {
		t.Fatalf("%+v", topo)
	}
	disks := map[int32]int{}
	for _, d := range r.c.diskPercents() {
		disks[d.Broker] = d.Percent
	}
	seen := map[int32]bool{}
	for i, rack := range topo.Racks {
		if rack.Name == "" || (i > 0 && rack.Name < topo.Racks[i-1].Name) {
			t.Errorf("rack %q out of order or nameless", rack.Name)
		}
		for _, h := range rack.Hosts {
			for _, b := range h.Brokers {
				if seen[b.ID] || !b.Online {
					t.Errorf("broker %d: twice or offline", b.ID)
				}
				seen[b.ID] = true
				if want, ok := disks[b.ID]; ok != (b.Disk != nil) || (ok && *b.Disk != want) {
					t.Errorf("broker %d disk %v, want %d (%v)", b.ID, b.Disk, want, ok)
				}
			}
		}
	}
	if n := len(r.c.coll.Latest().Topology.Brokers); len(seen) != n {
		t.Errorf("%d brokers drawn of %d", len(seen), n)
	}
}

// A cluster that declares no rack has one rack without a name.
func TestFleetTopologyWithoutRack(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: kafka4\n")
	r.run(2)
	topo := r.c.topologyOf()
	if topo == nil || len(topo.Racks) == 0 {
		t.Fatalf("%+v", topo)
	}
	named := 0
	for _, rk := range topo.Racks {
		if rk.Name != "" {
			named++
		}
	}
	if named != 0 && len(topo.Racks) != named {
		t.Errorf("a nameless rack beside named ones: %+v", topo.Racks)
	}
}

// The hosts of the miniature are the machines of the configuration, not the advertised addresses.
func TestFleetTopologyGroupsByMachine(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	ids := []int32{}
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		ids = append(ids, b.ID)
	}
	r.c.Cfg.Hosts.Map = map[int32]string{}
	for _, id := range ids {
		r.c.Cfg.Hosts.Map[id] = "box"
	}
	n := 0
	for _, rack := range r.c.topologyOf().Racks {
		if len(rack.Hosts) != 1 || rack.Hosts[0].Name != "box" {
			t.Errorf("rack %q: %+v, want the one machine box", rack.Name, rack.Hosts)
		}
		for _, h := range rack.Hosts {
			n += len(h.Brokers)
		}
	}
	if n != len(ids) {
		t.Errorf("%d brokers drawn of %d", n, len(ids))
	}
}

// A broker that Kafka no longer lists stays in its rack, offline.
func TestFleetTopologyKeepsALostBroker(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(4)
	before := map[int32]string{}
	for _, rack := range r.c.topologyOf().Racks {
		for _, h := range rack.Hosts {
			for _, b := range h.Brokers {
				before[b.ID] = rack.Name
			}
		}
	}
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	found := false
	for _, rack := range r.c.topologyOf().Racks {
		for _, h := range rack.Hosts {
			for _, b := range h.Brokers {
				if b.ID == 2 {
					found = true
					if b.Online || rack.Name != before[2] {
						t.Errorf("broker 2: online %v in rack %q, want offline in %q", b.Online, rack.Name, before[2])
					}
				} else if !b.Online {
					t.Errorf("broker %d offline", b.ID)
				}
			}
		}
	}
	if !found {
		t.Error("broker 2 vanished from the miniature")
	}
}

// A lost cluster that Koncierge has not read since it started keeps its shape, from its last capture: the broker that was
// gone then is offline, and no disk is said.
func TestTheShapeOfALostClusterComesFromTheHistory(t *testing.T) {
	ctx, dir, clk := context.Background(), t.TempDir(), clock.NewManual(t0)
	cfg, err := config.Parse([]byte("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n"))
	if err != nil {
		t.Fatal(err)
	}
	open := func() *Cluster {
		reg := New(cfg.Clusters)
		if err := reg.Open(ctx, dir, clk, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(reg.Close)
		c, _ := reg.Get("demo")
		return c
	}
	read := func(c *Cluster) {
		for range 2 {
			c.coll.CollectTopology(ctx)
			c.coll.CollectOffsets(ctx)
			clk.Advance(time.Minute)
		}
	}
	first := open()
	read(first)
	if err := first.src.(*sim.Cluster).BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	read(first)

	c := open()
	c.health = func() collector.Health {
		return collector.Health{LastTopologyAt: clk.Now().UnixMilli(), TopologyError: "dial tcp: refused"}
	}
	if _, _, err := c.liveIssues(ctx); err != nil {
		t.Fatal(err)
	}
	if m := c.fleetNow(); m.State != StateUnreachable || c.coll.Latest().Topology != nil {
		t.Fatalf("not a lost cluster after a restart: %+v", m)
	}
	topo := c.topologyOf()
	if topo == nil || len(topo.Racks) < 2 {
		t.Fatalf("%+v", topo)
	}
	lost := 0
	for _, rack := range topo.Racks {
		for _, h := range rack.Hosts {
			for _, b := range h.Brokers {
				if b.Online == (b.ID == 2) || b.Disk != nil {
					t.Errorf("broker %d: online %v, disk %v", b.ID, b.Online, b.Disk)
				}
				if b.ID == 2 {
					lost++
				}
			}
		}
	}
	if lost != 1 {
		t.Errorf("broker 2 drawn %d times", lost)
	}
}
