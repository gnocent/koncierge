package sim

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

func TestRestartsPreset(t *testing.T) {
	c, clk := preset(t, "restarts")
	read := func(after time.Duration) *source.Topology {
		clk.Advance(after)
		topo, err := c.Topology(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return topo
	}
	// behind lists the brokers of the replicas out of the ISR.
	behind := func(topo *source.Topology) (out []int32) {
		for i := range topo.Topics {
			for _, p := range topo.Topics[i].Partitions {
				for _, r := range p.Replicas {
					if !slices.Contains(p.ISR, r) {
						out = append(out, r)
					}
				}
			}
		}
		return out
	}

	if late := behind(read(restartsLateAt - 30*time.Second)); len(late) != 0 {
		t.Errorf("before the copies fall behind, out of the ISR: %v", late)
	}
	topo := read(time.Minute)
	if late := behind(topo); len(late) == 0 || slices.ContainsFunc(late, func(id int32) bool { return id != RestartsLate }) {
		t.Errorf("out of the ISR: %v", late)
	}

	registered, asked, fenced := map[int32]int{}, map[int32]int{}, map[int32]int{}
	for _, r := range c.BrokerRuns(0, topo.At) {
		switch r.Kind {
		case source.BrokerRunRegistered:
			registered[r.Broker]++
		case source.BrokerRunShutdown:
			asked[r.Broker]++
		case source.BrokerRunFenced:
			fenced[r.Broker]++
		}
	}
	if len(topo.Brokers) != 6 {
		t.Fatalf("%d brokers", len(topo.Brokers))
	}
	for _, b := range topo.Brokers {
		runs, stops, hours, threads := 2, 1, "72", ""
		switch b.ID {
		case RestartsWaiting:
			hours = "168"
		case RestartsKilled:
			stops = 0
		case 4:
			threads = "16"
		}
		if registered[b.ID] != runs || asked[b.ID] != stops {
			t.Errorf("broker %d: %d registrations, %d stops asked", b.ID, registered[b.ID], asked[b.ID])
		}
		if b.ID == RestartsKilled && fenced[b.ID] == 0 {
			t.Errorf("broker %d was not isolated", b.ID)
		}
		if b.Config[RestartsSetting] != hours || b.Config["num.io.threads"] != threads {
			t.Errorf("broker %d: %v", b.ID, b.Config)
		}
	}
}
