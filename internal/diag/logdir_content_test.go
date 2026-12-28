package diag

import (
	"testing"

	"koncierge/internal/source"
)

func contentTopo(dirs []source.LogDir, sizes []source.ReplicaSize) *source.Topology {
	return &source.Topology{
		LogDirs:      dirs,
		ReplicaSizes: sizes,
		Topics: []source.Topic{{Name: "a", Partitions: []source.Partition{
			{ID: 0, Leader: 1}, {ID: 1, Leader: 2}, {ID: 2, Leader: 1}}}},
	}
}

func TestLogDirContentOneDirectoryTakesEveryReplica(t *testing.T) {
	got := LogDirContent(contentTopo(
		[]source.LogDir{{Broker: 1, Dir: "/d", Total: 100, Usable: 50}},
		[]source.ReplicaSize{{Topic: "a", Partition: 0, Broker: 1, Size: 10}, {Topic: "a", Partition: 1, Broker: 1, Size: 5}, {Topic: "a", Partition: 1, Broker: 2, Size: 7}}), 1)
	if len(got) != 1 || got[0].Replicas != 2 || got[0].Led != 1 || got[0].Bytes != 15 || got[0].SameDisk {
		t.Errorf("%+v", got)
	}
}

func TestLogDirContentSeveralDirectoriesAndOffline(t *testing.T) {
	got := LogDirContent(contentTopo(
		[]source.LogDir{{Broker: 1, Dir: "/b", Total: -1, Usable: -1, Offline: true}, {Broker: 1, Dir: "/a", Total: 100, Usable: 50}},
		[]source.ReplicaSize{
			{Topic: "a", Partition: 0, Broker: 1, Size: 10, Dir: "/a"},
			{Topic: "a", Partition: 1, Broker: 1, Size: 5, Dir: "/b"},
			{Topic: "a", Partition: 2, Broker: 1, Size: 3, Dir: "/a"},
			{Topic: "a", Partition: 2, Broker: 1, Size: 9}}), 1)
	if len(got) != 2 || got[0].Dir != "/a" || got[0].Replicas != 2 || got[0].Led != 2 || got[0].Bytes != 13 {
		t.Fatalf("%+v", got)
	}
	if !got[1].Offline || got[1].Replicas != 1 || got[1].Led != 0 || got[1].SameDisk || got[0].SameDisk {
		t.Errorf("%+v", got[1])
	}
	if LogDirContent(contentTopo(nil, nil), 9) != nil {
		t.Error("a broker without directory read has no content")
	}
}

func TestSameDiskNeedsTheFreeSpaceToo(t *testing.T) {
	a := source.LogDir{Broker: 1, Dir: "/a", Total: 1000000, Usable: 400000}
	same := source.LogDir{Broker: 1, Dir: "/b", Total: 1000000, Usable: 400500}
	model := source.LogDir{Broker: 1, Dir: "/c", Total: 1000000, Usable: 700000}
	none := &source.Topology{}
	if !none.SameDisk(a, same) || none.SameDisk(a, model) || none.SameDisk(a, source.LogDir{Broker: 1, Total: -1, Usable: -1}) {
		t.Error("same disk")
	}
	got := LogDirContent(contentTopo([]source.LogDir{a, same, model}, nil), 1)
	if !got[0].SameDisk || !got[1].SameDisk || got[2].SameDisk {
		t.Errorf("%+v", got)
	}
}

// A directory that was not read (Err) or that is offline with no size kept says nothing about its content: nil, not 0.
func TestBrokerLogDirsSaysNothingOfADirectoryThatWasNotRead(t *testing.T) {
	topo := &source.Topology{
		LogDirs: []source.LogDir{
			{Broker: 1, Err: "describe log dirs: not authorized"},
			{Broker: 2, Dir: "/off", Offline: true},
			{Broker: 3, Dir: "/ok", Total: 100, Usable: 50},
		},
		ReplicaSizes: []source.ReplicaSize{{Topic: "t", Partition: 0, Broker: 3, Size: 10}},
	}
	for _, id := range []int32{1, 2} {
		d := BrokerLogDirs(topo, id)
		if len(d) != 1 || d[0].Replicas != nil || d[0].Led != nil || d[0].Bytes != nil {
			t.Errorf("broker %d: %+v, want no figures", id, d)
		}
	}
	if d := BrokerLogDirs(topo, 3); len(d) != 1 || d[0].Replicas == nil || *d[0].Replicas != 1 {
		t.Errorf("broker 3: %+v, want one replica", d)
	}
}
