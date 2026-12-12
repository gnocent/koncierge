package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The preset fenced reads broker 4 isolated: out of the brokers, in Fenced with its address and its
// rack, no leader and out of every ISR; broker 9 is stopped and is not isolated; and the preset
// kafka4 has none.
func TestAnIsolatedBrokerIsOutOfTheMetadataButFenced(t *testing.T) {
	spec, err := Preset("fenced")
	if err != nil {
		t.Fatal(err)
	}
	clk := clock.NewManual(time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC))
	c := NewSpec(spec, clk)
	clk.Advance(fencedAfter + time.Minute)
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range topo.Brokers {
		if b.ID == 4 || b.ID == 9 {
			t.Errorf("broker %d is listed", b.ID)
		}
	}
	if len(topo.Fenced) != 1 || topo.Fenced[0].ID != 4 {
		t.Fatalf("fenced %+v: want broker 4 only", topo.Fenced)
	}
	f := topo.Fenced[0]
	if f.Host == "" || f.Port == 0 || f.Rack == "" || f.Since == 0 || f.IsFenced == nil || !*f.IsFenced {
		t.Errorf("fenced %+v: want its address, rack, date and IsFenced", f)
	}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if p.Leader == 4 {
				t.Fatalf("%s/%d is led by the isolated broker", tp.Name, p.ID)
			}
			for _, r := range p.ISR {
				if r == 4 {
					t.Fatalf("%s/%d has the isolated broker in its ISR", tp.Name, p.ID)
				}
			}
		}
	}
	if err := c.BrokerUp(4); err != nil {
		t.Fatal(err)
	}
	if topo, _ = c.Topology(context.Background()); len(topo.Fenced) != 0 {
		t.Errorf("after its return: %+v", topo.Fenced)
	}

	k4, _ := Preset("kafka4")
	topo, err = NewSpec(k4, clock.NewManual(clk.Now())).Topology(context.Background())
	if err != nil || len(topo.Fenced) != 0 {
		t.Errorf("kafka4: %v, fenced %+v", err, topo.Fenced)
	}
}
