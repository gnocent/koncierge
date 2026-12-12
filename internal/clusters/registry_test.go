package clusters

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/source"
)

func TestLayoutOf(t *testing.T) {
	topo := &source.Topology{ClusterID: "c"}
	for id := int32(1); id <= 12; id++ {
		letter := string(rune('a' + (id-1)/4))
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id, Host: "kafka-" + letter, Port: 9092 + (id-1)%4, Rack: "dc-" + letter})
	}
	l := LayoutOf(topo, config.Hosts{})
	if l.ClusterID != "c" || len(l.Brokers) != 12 || len(l.Racks) != 3 {
		t.Fatalf("layout: %+v", l)
	}
	if l.Racks[1].Machines[0].Name != "kafka-b" || len(l.Racks[1].Machines[0].Brokers) != 4 {
		t.Errorf("dc-b: %+v", l.Racks[1])
	}
}

func TestRegistry(t *testing.T) {
	r := New([]config.Cluster{{ID: "a", Bootstrap: []string{"localhost:1"}}, {ID: "s", Sim: "small"}})
	if len(r.List()) != 2 {
		t.Fatalf("list: %d", len(r.List()))
	}
	if _, ok := r.Get("zz"); ok {
		t.Error("unknown cluster found")
	}
	if s, ok := r.Get("s"); !ok || s.Cfg.Sim != "small" || s.Collector() != nil {
		t.Errorf("sim cluster before Open: %+v", s)
	}
	r.Close()
}

// A cluster that does not open leaves the others running.
func TestOpenIsolatesAFailedCluster(t *testing.T) {
	r := New([]config.Cluster{{ID: "bad", Sim: "no-such-preset"}, {ID: "ok", Sim: "small"}})
	defer r.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := r.Open(context.Background(), t.TempDir(), nil, log); err != nil {
		t.Fatalf("Open: %v", err)
	}
	bad, _ := r.Get("bad")
	ok, _ := r.Get("ok")
	if bad.err == nil || bad.Collector() != nil {
		t.Errorf("bad: %+v", bad)
	}
	if ok.err != nil || ok.Collector() == nil {
		t.Errorf("ok: %+v", ok)
	}
	r2 := New([]config.Cluster{{ID: "bad", Sim: "no-such-preset"}})
	if err := r2.Open(context.Background(), t.TempDir(), nil, log); err == nil {
		t.Error("an instance without any cluster started")
	}
}

func TestSplitKey(t *testing.T) {
	if topic, p, ok := splitKey("orders.eu/12"); !ok || topic != "orders.eu" || p != 12 {
		t.Errorf("splitKey: %q %d %v", topic, p, ok)
	}
	if _, _, ok := splitKey("nope"); ok {
		t.Error("splitKey accepted a key without partition")
	}
}
