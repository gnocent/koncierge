package model

import (
	"testing"

	"koncierge/internal/config"
)

func bench() []Broker {
	var bs []Broker
	for id := int32(1); id <= 12; id++ {
		letter := string(rune('a' + (id-1)/4))
		bs = append(bs, Broker{ID: id, Host: "kafka-" + letter, Port: 9092 + (id-1)%4, Rack: "dc-" + letter})
	}
	return bs
}

func TestGroupBrokersByAdvertisedHost(t *testing.T) {
	brokers, racks := GroupBrokers(bench(), config.Hosts{})
	if len(racks) != 3 {
		t.Fatalf("racks = %d", len(racks))
	}
	for i, rack := range racks {
		want := "dc-" + string(rune('a'+i))
		if rack.Name != want || len(rack.Machines) != 1 || rack.Machines[0].Name != "kafka-"+string(rune('a'+i)) || len(rack.Machines[0].Brokers) != 4 {
			t.Errorf("rack %d: %+v", i, rack)
		}
	}
	if brokers[4].Machine != "kafka-b" {
		t.Errorf("broker 5 machine = %q", brokers[4].Machine)
	}
}

func TestGroupBrokersByPattern(t *testing.T) {
	bs := []Broker{
		{ID: 1, Host: "kafka-dc1-01-b1.bank.local", Rack: "dc1"},
		{ID: 2, Host: "kafka-dc1-01-b2.bank.local", Rack: "dc1"},
		{ID: 3, Host: "kafka-dc2-01-b1.bank.local", Rack: "dc2"},
	}
	_, racks := GroupBrokers(bs, config.Hosts{Pattern: `^(?P<host>kafka-[a-z0-9]+-[0-9]+)-b[0-9]+`})
	if len(racks) != 2 || len(racks[0].Machines) != 1 || racks[0].Machines[0].Name != "kafka-dc1-01" || len(racks[0].Machines[0].Brokers) != 2 {
		t.Errorf("pattern grouping: %+v", racks)
	}
	_, racks = GroupBrokers(bs, config.Hosts{Pattern: `^([a-z]+-[a-z0-9]+-[0-9]+)`})
	if racks[0].Machines[0].Name != "kafka-dc1-01" {
		t.Errorf("first group: %+v", racks)
	}
}

func TestGroupBrokersByMap(t *testing.T) {
	bs := []Broker{{ID: 1, Host: "10.0.0.1", Rack: "dc1"}, {ID: 2, Host: "10.0.0.2", Rack: "dc1"}}
	_, racks := GroupBrokers(bs, config.Hosts{Map: map[int32]string{1: "m1", 2: "m1"}})
	if len(racks[0].Machines) != 1 || racks[0].Machines[0].Name != "m1" {
		t.Errorf("map grouping: %+v", racks)
	}
}

func TestGroupBrokersWithoutRack(t *testing.T) {
	bs := []Broker{{ID: 2, Host: "", Port: 9092}, {ID: 1, Host: "", Port: 9092}}
	brokers, racks := GroupBrokers(bs, config.Hosts{})
	if brokers[0].ID != 1 || brokers[0].Machine != "broker-1" || len(racks) != 1 || racks[0].Name != "" || len(racks[0].Machines) != 2 {
		t.Errorf("no rack: %+v %+v", brokers, racks)
	}
}
