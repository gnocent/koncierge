package clusters

import "testing"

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
