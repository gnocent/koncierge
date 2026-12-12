package diag

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/source"
)

func idBroker(id int32, advertised string, extra ...string) source.Broker {
	cfg := map[string]string{}
	if advertised != "" {
		cfg["advertised.listeners"] = advertised
	}
	for i := 0; i+1 < len(extra); i += 2 {
		cfg[extra[i]] = extra[i+1]
	}
	return source.Broker{ID: id, Host: fmt.Sprintf("h%d", id), Port: 9092, Config: cfg}
}

func oddOf(brokers ...source.Broker) map[int32][]string {
	out := map[int32][]string{}
	for id, i := range Identities(&source.Topology{Brokers: brokers}) {
		out[id] = i.Odd
	}
	return out
}

func TestIdentityFourBrokersPerMachineOnConsecutivePortsAreNotOdd(t *testing.T) {
	var bs []source.Broker
	for i := range 4 {
		bs = append(bs, idBroker(int32(i+1), fmt.Sprintf("PLAINTEXT://kafka-a.dc1.example:%d", 9092+i)))
	}
	for id, odd := range oddOf(bs...) {
		if len(odd) != 0 {
			t.Errorf("broker %d: %v", id, odd)
		}
	}
	three := []source.Broker{idBroker(1, "PLAINTEXT://k.dc1.example:9092"), idBroker(2, "PLAINTEXT://k.dc1.example:9093"), idBroker(3, "PLAINTEXT://k.dc1.example:9094")}
	for id, odd := range oddOf(three...) {
		if len(odd) != 0 {
			t.Errorf("three on a host, broker %d: %v", id, odd)
		}
	}
}

func TestIdentityTheOddOneOutIsSignalled(t *testing.T) {
	var bs []source.Broker
	for i := 1; i <= 11; i++ {
		bs = append(bs, idBroker(int32(i), fmt.Sprintf("PLAINTEXT://k%d.dc1.example:9092", i)))
	}
	bs = append(bs, idBroker(12, "PLAINTEXT://k12.dc1.example:19092"))
	odd := oddOf(bs...)
	if !slices.Equal(odd[12], []string{OddPort}) || len(odd[1]) != 0 {
		t.Fatalf("port: %v", odd)
	}
	bs[4] = idBroker(5, "PLAINTEXT://10.1.2.5:9092")
	bs[5] = idBroker(6, "PLAINTEXT://k6.other.example:9092")
	bs[6] = idBroker(7, "PLAINTEXT://k7.dc1.example:9092,SSL://k7.dc1.example:9093")
	odd = oddOf(bs...)
	if !slices.Contains(odd[5], OddAddress) || !slices.Contains(odd[5], OddDomain) {
		t.Errorf("ip: %v", odd[5])
	}
	if !slices.Equal(odd[6], []string{OddDomain}) {
		t.Errorf("domain: %v", odd[6])
	}
	if !slices.Equal(odd[7], []string{OddListeners}) {
		t.Errorf("listener names: %v", odd[7])
	}
}

func TestIdentityTheReplicationListenerIsTheOneCompared(t *testing.T) {
	adv := func(id int32, repl string) source.Broker {
		return idBroker(id, fmt.Sprintf("CLIENT://k%d.dc1.example:9092,REPL://%s:9093", id, repl), "inter.broker.listener.name", "REPL")
	}
	odd := oddOf(adv(1, "k1.dc1.example"), adv(2, "k2.dc1.example"), adv(3, "10.0.0.3"))
	if !slices.Contains(odd[3], OddAddress) || len(odd[1]) != 0 {
		t.Fatalf("%v", odd)
	}
}

func TestIdentityWithTwoBrokersOrWithoutKeys(t *testing.T) {
	if odd := oddOf(idBroker(1, "PLAINTEXT://a:1"), idBroker(2, "PLAINTEXT://10.0.0.1:2")); len(odd[1])+len(odd[2]) != 0 {
		t.Errorf("two brokers: %v", odd)
	}
	ids := Identities(&source.Topology{Brokers: []source.Broker{idBroker(1, ""), idBroker(2, ""), idBroker(3, "")}})
	if i := ids[1]; i.Source != IdentityCollected || len(i.Listeners) != 1 || i.Listeners[0].Host != "h1" || len(i.Odd) != 0 {
		t.Errorf("keys not read: %+v", i)
	}
	if i := Identities(&source.Topology{Brokers: []source.Broker{idBroker(1, "", "listeners", "PLAINTEXT://:9092")}})[1]; i.Source != IdentityCollected {
		t.Errorf("a listener without a host says nothing: %+v", i)
	}
}

func TestIdentityParsesIPv6AndProtocols(t *testing.T) {
	ls := parseListeners("EXT://[fd00::1]:9093,INT://k:9092", "EXT:SSL,INT:PLAINTEXT")
	if len(ls) != 2 || !ls[0].IP || ls[0].Port != 9093 || ls[0].Protocol != "SSL" || ls[1].Host != "k" || ls[1].Protocol != "PLAINTEXT" {
		t.Fatalf("%+v", ls)
	}
}
