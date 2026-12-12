package sim

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestSetGroupMembers(t *testing.T) {
	c, _ := preset(t, "small")
	before := groupOf(read(t, c), "billing")
	if err := c.SetGroupMembers("billing", 3); err != nil {
		t.Fatal(err)
	}
	after := groupOf(read(t, c), "billing")
	if len(after.Members) != 3 || len(before.Members) != 2 {
		t.Fatalf("members %d then %d", len(before.Members), len(after.Members))
	}
	if after.Members[0].ID == before.Members[0].ID {
		t.Error("a rebalance gives new ids")
	}
	dealt := 0
	for _, m := range after.Members {
		dealt += len(m.Assigned["orders"])
	}
	if dealt != 6 {
		t.Errorf("%d partitions dealt", dealt)
	}
	if c.SetGroupMembers("billing", 0) == nil || c.SetGroupMembers("nobody", 1) == nil {
		t.Error("accepted")
	}
}

func groupOf(topo *source.Topology, name string) source.Group {
	for _, g := range topo.Groups {
		if g.Name == name {
			return g
		}
	}
	return source.Group{}
}

// Each showcase plays its twelve hours to the end it means.
func TestShowcasesPlayTheirDay(t *testing.T) {
	for _, tc := range []struct {
		name    string
		brokers int
		check   func(t *testing.T, topo *source.Topology)
	}{
		{"showcase2", 12, func(t *testing.T, topo *source.Topology) {
			if topo.Topic("checkout.promotions") != nil {
				t.Error("checkout.promotions not deleted")
			}
			if got := topo.Topic("payments.ledger").Partitions[0].Replicas; !slices.Equal(got, []int32{2, 8, 3}) {
				t.Errorf("payments.ledger/0 on %v", got)
			}
			if n := len(groupOf(topo, "ledger-writer").Members); n != 3 {
				t.Errorf("ledger-writer: %d members", n)
			}
		}},
		{"showcase3", 24, func(t *testing.T, topo *source.Topology) {
			if topo.Topic("hr.payroll") != nil {
				t.Error("hr.payroll not deleted")
			}
			if n := len(topo.Topic("sales.orders").Partitions); n != 12 {
				t.Errorf("sales.orders: %d partitions", n)
			}
			if got := topo.Topic("hot-events").Partitions[0].Replicas; !slices.Equal(got, []int32{1, 9, 17}) {
				t.Errorf("hot-events/0 on %v", got)
			}
		}},
		{"showcase5", 60, func(t *testing.T, topo *source.Topology) {
			if topo.Topic("iot.ota-test") != nil || topo.Topic("iot.firmware") == nil || len(topo.Topic("iot.firmware").Partitions) != 24 {
				t.Error("iot topics")
			}
			if n := len(groupOf(topo, "telemetry-sink").Members); n != 5 {
				t.Errorf("telemetry-sink: %d members", n)
			}
			if slices.ContainsFunc(topo.Brokers, func(b source.Broker) bool { return b.ID == 47 }) {
				t.Error("broker 47 should be lost")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, clk := preset(t, tc.name)
			if n := len(read(t, c).Brokers); n != tc.brokers {
				t.Fatalf("%d brokers", n)
			}
			for range 12 * 12 {
				clk.Advance(5 * time.Minute)
				read(t, c)
				sample(t, c)
			}
			clk.Advance(time.Minute)
			topo := read(t, c)
			tc.check(t, topo)
			used := map[int32]int{}
			for _, d := range topo.LogDirs {
				if d.Total > 0 {
					used[d.Broker] = int(100 * (d.Total - d.Usable) / d.Total)
				}
			}
			lo, hi := 100, 0
			for _, u := range used {
				lo, hi = min(lo, u), max(hi, u)
			}
			t.Logf("%d topics, %d groups, disks from %d %% to %d %%", len(topo.Topics), len(topo.Groups), lo, hi)
		})
	}
}
