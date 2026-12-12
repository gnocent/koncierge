package diag

import (
	"testing"

	"koncierge/internal/source"
)

// The map shows the fullest log directory of a broker, as the problem disk_full reads it
// (the largest share used of its directories): a sum would hide a full disk behind an
// empty one, and the map would look calm while the problem is open.
func TestTheMapShowsTheFullestLogDirOfABroker(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1, Host: "h1", Port: 9092}, {ID: 2, Host: "h2", Port: 9092}, {ID: 3, Host: "h3", Port: 9092}, {ID: 4, Host: "h4", Port: 9092}}}
	topo.LogDirs = []source.LogDir{
		{Broker: 1, Dir: "/a", Total: 1000, Usable: 900},
		{Broker: 1, Dir: "/b", Total: 1000, Usable: 40}, // 96 % used
		{Broker: 1, Dir: "/c", Total: 4000, Usable: 3900},
		{Broker: 2, Dir: "/a", Total: 1000, Usable: 500},
		{Broker: 2, Dir: "/b", Total: -1, Usable: -1, Err: "offline"}, // not read: not an empty disk
		{Broker: 3, Dir: "/a", Total: -1, Usable: -1},                 // Kafka before 3.3 does not say
		{Broker: 4, Dir: "/a", Total: 0, Usable: 0},
	}
	in := Input{Topology: topo}
	got := map[int32]MapBroker{}
	for _, r := range BuildMap(in).Racks {
		for _, m := range r.Machines {
			for _, b := range m.Brokers {
				got[b.ID] = b
			}
		}
	}
	if b := got[1]; b.DiskTotal != 1000 || b.DiskUsable != 40 {
		t.Errorf("broker 1 holds the directory at 96 %%: %d usable of %d", b.DiskUsable, b.DiskTotal)
	}
	if b := got[2]; b.DiskTotal != 1000 || b.DiskUsable != 500 {
		t.Errorf("broker 2 has one directory read: %d usable of %d", b.DiskUsable, b.DiskTotal)
	}
	for _, id := range []int32{3, 4} {
		if b := got[id]; b.DiskTotal != -1 || b.DiskUsable != -1 {
			t.Errorf("broker %d says nothing of its disk: %d usable of %d", id, b.DiskUsable, b.DiskTotal)
		}
	}
	// The map and the problem tell the same share.
	iss := byKind(Issues(in), KindDiskFull)
	if iss == nil || len(iss.Items) != 1 || iss.Items[0].Name != "1" {
		t.Fatalf("disk full: %+v", iss)
	}
	if b := got[1]; iss.Items[0].Value != int64((1-float64(b.DiskUsable)/float64(b.DiskTotal))*100) {
		t.Errorf("the problem says %d %%, the map %d usable of %d", iss.Items[0].Value, b.DiskUsable, b.DiskTotal)
	}
}
