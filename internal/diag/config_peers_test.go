package diag

import (
	"reflect"
	"testing"

	"koncierge/internal/source"
)

func peerBroker(id int32, at int64, kv ...string) source.Broker {
	b := source.Broker{ID: id, ConfigAt: at}
	if len(kv) > 0 {
		b.Config = map[string]string{}
	}
	for i := 0; i+1 < len(kv); i += 2 {
		b.Config[kv[i]] = kv[i+1]
	}
	return b
}

func TestConfigPeers(t *testing.T) {
	tests := []struct {
		name    string
		brokers []source.Broker
		tracked int
		read    int
		readAt  int64
		gaps    []ConfigGap
	}{
		{"none read", []source.Broker{peerBroker(1, 0), peerBroker(2, 0)}, 0, 0, 0, nil},
		{"one broker", []source.Broker{peerBroker(1, 50, "num.partitions", "3")}, 1, 1, 50, nil},
		{"identical", []source.Broker{peerBroker(1, 50, "a", "1"), peerBroker(2, 60, "a", "1")}, 1, 2, 50, nil},
		{"majority", []source.Broker{peerBroker(3, 50, "a", "2"), peerBroker(1, 50, "a", "1"), peerBroker(2, 50, "a", "1")}, 1, 3, 50,
			[]ConfigGap{{Key: "a", Majority: "1", Differ: []PeerValue{{Broker: 3, Value: "2"}}}}},
		{"tie of two", []source.Broker{peerBroker(2, 50, "a", "2"), peerBroker(1, 50, "a", "1")}, 1, 2, 50,
			[]ConfigGap{{Key: "a", Tie: true, Differ: []PeerValue{{Broker: 1, Value: "1"}, {Broker: 2, Value: "2"}}}}},
		{"three values", []source.Broker{peerBroker(1, 50, "a", "1"), peerBroker(2, 50, "a", "2"), peerBroker(3, 50, "a", "3")}, 1, 3, 50,
			[]ConfigGap{{Key: "a", Tie: true, Differ: []PeerValue{{Broker: 1, Value: "1"}, {Broker: 2, Value: "2"}, {Broker: 3, Value: "3"}}}}},
		{"absent at one broker", []source.Broker{peerBroker(1, 50, "a", "1", "b", "x"), peerBroker(2, 50, "a", "1", "b", "x"), peerBroker(3, 50, "a", "1")}, 2, 3, 50,
			[]ConfigGap{{Key: "b", Majority: "x", Differ: []PeerValue{{Broker: 3, Absent: true}}}}},
		{"absence is the majority", []source.Broker{peerBroker(1, 50, "a", "1", "z", "9"), peerBroker(2, 50, "z", "9"), peerBroker(3, 50, "z", "9"), peerBroker(4, 50, "z", "9")}, 2, 4, 50,
			[]ConfigGap{{Key: "a", MajorityAbsent: true, Differ: []PeerValue{{Broker: 1, Value: "1"}}}}},
		{"own keys left out", []source.Broker{peerBroker(1, 50, "broker.rack", "r1", "log.dirs", "/a", "listeners", "x", "advertised.listeners", "y", "node.id", "1",
			"process.roles", "broker", source.ThrottleKeys[0], "10"),
			peerBroker(2, 50, "broker.rack", "r2", "log.dirs", "/b", "listeners", "z", "advertised.listeners", "w", "node.id", "2",
				"process.roles", "broker,controller", source.ThrottleKeys[0], "20")}, 0, 2, 50, nil},
		{"unread broker left out", []source.Broker{peerBroker(1, 50, "a", "1"), peerBroker(2, 0), peerBroker(3, 70, "a", "2")}, 1, 2, 50,
			[]ConfigGap{{Key: "a", Tie: true, Differ: []PeerValue{{Broker: 1, Value: "1"}, {Broker: 3, Value: "2"}}}}},
		{"no date of reading", []source.Broker{peerBroker(1, 0, "a", "1"), peerBroker(2, 0, "a", "1")}, 1, 2, 999, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ComparePeers(tc.brokers, 999)
			if got.Tracked != tc.tracked || got.Brokers != tc.read || got.ReadAt != tc.readAt {
				t.Errorf("tracked %d brokers %d at %d, want %d %d %d", got.Tracked, got.Brokers, got.ReadAt, tc.tracked, tc.read, tc.readAt)
			}
			if tc.gaps == nil {
				tc.gaps = []ConfigGap{}
			}
			for i := range tc.gaps {
				tc.gaps[i].Domain = ConfigDomain(tc.gaps[i].Key)
			}
			if !reflect.DeepEqual(got.Gaps, tc.gaps) {
				t.Errorf("gaps %+v, want %+v", got.Gaps, tc.gaps)
			}
		})
	}
}

// Gaps come sorted by key and the answer does not depend on the order of the brokers.
func TestConfigPeersOrder(t *testing.T) {
	a := []source.Broker{peerBroker(1, 5, "b", "1", "a", "1"), peerBroker(2, 5, "b", "2", "a", "2"), peerBroker(3, 5, "b", "1", "a", "1")}
	b := []source.Broker{a[2], a[0], a[1]}
	ga, gb := ComparePeers(a, 0), ComparePeers(b, 0)
	if !reflect.DeepEqual(ga, gb) || len(ga.Gaps) != 2 || ga.Gaps[0].Key != "a" || ga.Gaps[1].Key != "b" {
		t.Errorf("%+v / %+v", ga, gb)
	}
	if f := ga.For(2); len(f.Gaps) != 2 || len(ga.For(1).Gaps) != 0 {
		t.Errorf("for: %+v", f)
	}
}

// The answer names the brokers compared, so that the broker left out (its configuration not read) is not told « identical to the others ».
func TestConfigPeersNamesTheBrokersCompared(t *testing.T) {
	tests := []struct {
		name    string
		brokers []source.Broker
		want    []int32
	}{
		{"all read", []source.Broker{peerBroker(3, 5, "a", "1"), peerBroker(1, 5, "a", "1")}, []int32{1, 3}},
		{"unread broker is not named", []source.Broker{peerBroker(1, 5, "a", "1"), peerBroker(2, 0), peerBroker(3, 5, "a", "1")}, []int32{1, 3}},
		{"only one other is read", []source.Broker{peerBroker(1, 0), peerBroker(2, 5, "a", "1")}, []int32{2}},
		{"none read", []source.Broker{peerBroker(1, 0), peerBroker(2, 0)}, []int32{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ComparePeers(tc.brokers, 999)
			if !reflect.DeepEqual(got.Compared, tc.want) || got.Brokers != len(tc.want) {
				t.Errorf("compared %v (%d brokers), want %v", got.Compared, got.Brokers, tc.want)
			}
			if f := got.For(1); !reflect.DeepEqual(f.Compared, tc.want) {
				t.Errorf("For keeps the brokers compared: %v", f.Compared)
			}
		})
	}
}
