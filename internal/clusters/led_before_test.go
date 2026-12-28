package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// A rack that goes dark keeps what each of its brokers led; a departure that is not found says nothing.
func TestLedBefore(t *testing.T) {
	r := newRig(t)
	r.run(8)
	brokers := func() map[int32]diag.MapBroker {
		var m diag.Map
		if st := r.get("/api/v1/clusters/demo/map", &m); st != 200 {
			t.Fatalf("map: status %d", st)
		}
		out := map[int32]diag.MapBroker{}
		for _, rack := range m.Racks {
			for _, mc := range rack.Machines {
				for _, b := range mc.Brokers {
					out[b.ID] = b
				}
			}
		}
		return out
	}
	var down []diag.MapBroker
	var rack diag.Map
	r.get("/api/v1/clusters/demo/map", &rack)
	for _, mc := range rack.Racks[0].Machines {
		down = append(down, mc.Brokers...)
	}
	for _, b := range down {
		if b.Leaders == 0 || b.LedBefore != nil {
			t.Fatalf("broker %d before: %d leaders, led_before %v", b.ID, b.Leaders, b.LedBefore)
		}
		if err := r.sim.BrokerDown(b.ID); err != nil {
			t.Fatal(err)
		}
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	after := brokers()
	for _, b := range down {
		if got := after[b.ID]; !got.Lost || got.LedBefore == nil || *got.LedBefore != b.Leaders {
			t.Errorf("broker %d: lost %v, led_before %v, want %d", b.ID, got.Lost, got.LedBefore, b.Leaders)
		}
	}
	r.clk.Advance(16 * 24 * time.Hour)
	r.run(2)
	for _, b := range down {
		if got := brokers()[b.ID]; got.LedBefore != nil {
			t.Errorf("broker %d, departure out of reach: led_before %d", b.ID, *got.LedBefore)
		}
	}
}
