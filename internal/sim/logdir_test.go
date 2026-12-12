package sim

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

func twoDirCluster(t *testing.T) (*Cluster, *clock.Manual) {
	t.Helper()
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{Seed: 7, SecondLogDir: true, Topics: []TopicSpec{
		{Name: "orders", Partitions: 24, RateMsgsPerSec: 200},
		{Name: "events", Partitions: 12, RateMsgsPerSec: 100},
	}}, clk)
	clk.Advance(30 * time.Minute)
	return c, clk
}

// inSecondDir counts the partitions whose replica on broker is in the second directory.
func inSecondDir(topo *source.Topology, broker int32) (n int) {
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if slices.Contains(p.Replicas, broker) && dirOf(tp.Name, p.ID) == 1 {
				n++
			}
		}
	}
	return n
}

func TestASecondLogDirHoldsHalfOfTheReplicas(t *testing.T) {
	c, _ := twoDirCluster(t)
	topo := read(t, c)
	if len(topo.LogDirs) != 24 {
		t.Fatalf("%d log dirs for 12 brokers", len(topo.LogDirs))
	}
	var total, usable int64
	for _, d := range topo.LogDirs {
		if d.Offline || d.Err != "" || d.Total != defaultDisk/2 {
			t.Errorf("log dir: %+v", d)
		}
		if d.Dir != defaultLogDir && d.Dir != secondLogDir {
			t.Errorf("dir %q", d.Dir)
		}
		total += d.Total
		usable += d.Usable
	}
	var sizes int64
	for _, r := range topo.ReplicaSizes {
		sizes += r.Size
	}
	if total != 12*defaultDisk || total-usable != sizes {
		t.Errorf("total %d, used %d, replicas %d", total, total-usable, sizes)
	}
	if got := topo.Brokers[0].Config["log.dirs"]; got != defaultLogDir+","+secondLogDir {
		t.Errorf("log.dirs: %q", got)
	}
}

// A failed directory: the broker stays up and says so on that directory only, its replicas there are offline, out of
// the ISR and no longer read, the leaders leave it; Errors stays empty. Back, the replicas copy and rejoin.
func TestALogDirOfflineTakesItsReplicasOut(t *testing.T) {
	c, clk := twoDirCluster(t)
	before := read(t, c)
	if inSecondDir(before, 1) == 0 {
		t.Fatal("broker 1 has no replica in its second directory")
	}
	if err := c.SetLogDirOffline(1); err != nil {
		t.Fatal(err)
	}
	topo := read(t, c)
	if len(topo.Errors) != 0 || !slices.ContainsFunc(topo.Brokers, func(b source.Broker) bool { return b.ID == 1 }) {
		t.Errorf("errors %v, brokers %v", topo.Errors, topo.Brokers)
	}
	for _, d := range topo.LogDirs {
		if want := d.Broker == 1 && d.Dir == secondLogDir; d.Offline != want || (want && (d.Err != "" || d.Total != -1)) {
			t.Errorf("log dir: %+v", d)
		}
	}
	for _, r := range topo.ReplicaSizes {
		if r.Broker == 1 && dirOf(r.Topic, r.Partition) == 1 {
			t.Errorf("a replica of a failed directory is read: %+v", r)
		}
	}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			off := slices.Contains(p.Offline, 1)
			if want := slices.Contains(p.Replicas, 1) && dirOf(tp.Name, p.ID) == 1; off != want {
				t.Errorf("%s/%d: offline %v, want %v", tp.Name, p.ID, p.Offline, want)
			}
			if off && (slices.Contains(p.ISR, 1) || p.Leader == 1) {
				t.Errorf("%s/%d: leader %d, ISR %v", tp.Name, p.ID, p.Leader, p.ISR)
			}
		}
	}
	// A restart of the broker does not bring the failed directory back.
	if err := c.BrokerDown(1); err != nil {
		t.Fatal(err)
	}
	if err := c.BrokerUp(1); err != nil {
		t.Fatal(err)
	}
	clk.Advance(2 * time.Hour)
	for _, tp := range read(t, c).Topics {
		for _, p := range tp.Partitions {
			if slices.Contains(p.ISR, 1) && dirOf(tp.Name, p.ID) == 1 {
				t.Errorf("%s/%d is back in the ISR with its directory failed", tp.Name, p.ID)
			}
		}
	}
	if err := c.SetLogDirOnline(1); err != nil {
		t.Fatal(err)
	}
	clk.Advance(2 * time.Hour)
	back := read(t, c)
	for _, d := range back.LogDirs {
		if d.Offline || d.Err != "" {
			t.Errorf("log dir: %+v", d)
		}
	}
	for _, tp := range back.Topics {
		for _, p := range tp.Partitions {
			if len(p.Offline) != 0 || len(p.ISR) != len(p.Replicas) {
				t.Errorf("%s/%d: offline %v, ISR %v of %v", tp.Name, p.ID, p.Offline, p.ISR, p.Replicas)
			}
		}
	}
}

func TestALogDirOfflineNeedsTheSecondDirectory(t *testing.T) {
	c, _ := preset(t, "small")
	if err := c.SetLogDirOffline(1); err == nil {
		t.Error("no error for a broker with one directory")
	}
	if err := c.SetLogDirOffline(99); err == nil {
		t.Error("no error for an unknown broker")
	}
}

// The sizes of every capture are read in it: their date is the capture's, and moves with it.
func TestLogDirsAtIsTheDateOfEveryReading(t *testing.T) {
	c, clk := twoDirCluster(t)
	first := read(t, c)
	if first.LogDirsAt != first.At || first.LogDirsAt == 0 {
		t.Errorf("sizes read at %d in a capture of %d", first.LogDirsAt, first.At)
	}
	clk.Advance(time.Minute)
	if second := read(t, c); second.LogDirsAt != second.At || second.LogDirsAt <= first.LogDirsAt {
		t.Errorf("sizes read at %d after %d, capture of %d", second.LogDirsAt, first.LogDirsAt, second.At)
	}
}

// With two directories every replica names its own, the same on every reading; with one, none does.
func TestEveryReplicaNamesItsLogDirWithTwo(t *testing.T) {
	c, _ := twoDirCluster(t)
	for _, r := range read(t, c).ReplicaSizes {
		if r.Dir != defaultLogDir && r.Dir != secondLogDir {
			t.Fatalf("replica %+v", r)
		}
	}
	one := NewSpec(Spec{Seed: 7, Topics: []TopicSpec{{Name: "orders", Partitions: 6, RateMsgsPerSec: 10}}}, clock.NewManual(t0))
	for _, r := range read(t, one).ReplicaSizes {
		if r.Dir != "" {
			t.Fatalf("replica %+v", r)
		}
	}
}
