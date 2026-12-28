package collector

import (
	"testing"

	"koncierge/internal/source"
)

// The share of the disk of a broker is that of its fullest log directory, as the problem
// disk_full reads it, kept in thousandths next to the bytes used: the curve of a broker
// shows a disk at 92 % as 92 %, whatever the other directories hold.
func TestTheDiskShareOfABrokerIsThatOfItsFullestLogDir(t *testing.T) {
	r := newRig(t)
	r.coll.feedTopology(&source.Topology{At: start.UnixMilli(),
		Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}},
		LogDirs: []source.LogDir{
			{Broker: 1, Dir: "/a", Total: 1000, Usable: 900},
			{Broker: 1, Dir: "/b", Total: 1000, Usable: 77}, // 92.3 % used
			{Broker: 1, Dir: "/c", Total: 8000, Usable: 7900},
			{Broker: 2, Dir: "/a", Total: 2000, Usable: 500},
			{Broker: 2, Dir: "/b", Err: "offline", Total: -1, Usable: -1},
			{Broker: 3, Dir: "/a", Total: -1, Usable: -1}, // Kafka before 3.3
			{Broker: 4, Dir: "/a", Err: "no answer", Total: -1, Usable: -1},
		},
	})
	if _, v, ok := r.coll.aggBrokerDiskRatio.Last("1"); !ok || v != 923 {
		t.Errorf("broker 1: %d, want 923 thousandths", v)
	}
	// A directory missing makes the sum of the others a floor: no point rather than a broker that seems to shrink.
	for _, id := range []string{"2", "3", "4"} {
		if _, v, ok := r.coll.aggBrokerDiskRatio.Last(id); ok {
			t.Errorf("broker %s says nothing of its disk, not %d", id, v)
		}
	}
	// The bytes used are still kept, added up over the directories.
	if _, used, ok := r.coll.aggBrokerDisk.Last("1"); !ok || used != 100+923+100 {
		t.Errorf("bytes used by broker 1: %d", used)
	}
}

// The share is kept like the other slices of a day: it survives a restart.
func TestTheDiskShareOfABrokerIsKept(t *testing.T) {
	r := newRig(t)
	r.coll.feedTopology(&source.Topology{At: start.UnixMilli(),
		Brokers: []source.Broker{{ID: 1}},
		LogDirs: []source.LogDir{{Broker: 1, Dir: "/a", Total: 1000, Usable: 80}},
	})
	r.coll.flush(r.ctx)
	r.open()
	b, err := r.coll.Series(r.ctx, KindBrokerDiskRatio, "1", StepAgg, start.Unix()-3600, start.Unix()+3600)
	if err != nil {
		t.Fatal(err)
	}
	if pts := b.Points(start.Unix()-3600, start.Unix()+3600); len(pts) != 1 || pts[0].V != 920 {
		t.Errorf("after a restart: %+v", pts)
	}
}

// Two directories on one disk are one disk: the bytes used are counted once, and a directory that fails leaves no point.
func TestTwoLogDirsOnOneDiskCountOnce(t *testing.T) {
	r := newRig(t)
	r.coll.feedTopology(&source.Topology{At: start.UnixMilli(),
		Brokers: []source.Broker{{ID: 1}},
		LogDirs: []source.LogDir{{Broker: 1, Dir: "/a", Total: 1000, Usable: 400}, {Broker: 1, Dir: "/b", Total: 1000, Usable: 400}},
	})
	if _, used, ok := r.coll.aggBrokerDisk.Last("1"); !ok || used != 600 {
		t.Errorf("bytes used by a broker with two directories on one disk: %d, want 600", used)
	}
}
