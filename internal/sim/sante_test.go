package sim

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
)

func brokerOf(topo *source.Topology, id int32) *source.Broker {
	for i := range topo.Brokers {
		if topo.Brokers[i].ID == id {
			return &topo.Brokers[i]
		}
	}
	return nil
}

func diskShare(topo *source.Topology, id int32) float64 {
	for _, d := range topo.LogDirs {
		if d.Broker == id {
			return 1 - float64(d.Usable)/float64(d.Total)
		}
	}
	return 0
}

// writtenBy is the messages per second that each broker takes in over a minute, as the leader of its partitions.
func writtenBy(t *testing.T, c *Cluster, advance func(time.Duration), topo *source.Topology) map[int32]float64 {
	t.Helper()
	var topics []string
	for _, tp := range topo.Topics {
		topics = append(topics, tp.Name)
	}
	before, err := c.Offsets(context.Background(), topics, nil)
	if err != nil {
		t.Fatal(err)
	}
	advance(time.Minute)
	after, err := c.Offsets(context.Background(), topics, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int32]float64{}
	for _, tp := range topo.Topics {
		if tp.Name == offsetsTopic {
			continue
		}
		for _, p := range tp.Partitions {
			out[p.Leader] += float64(after.End[tp.Name][p.ID]-before.End[tp.Name][p.ID]) / 60
		}
	}
	return out
}

func TestTheFactsOfTheSantePreset(t *testing.T) {
	c, clk := preset(t, "sante")
	topo := read(t, c)
	if len(topo.Brokers) != 12 || diskShare(topo, SanteFilling) >= 0.85 {
		t.Fatalf("%d brokers, disk %v", len(topo.Brokers), diskShare(topo, SanteFilling))
	}
	clk.Advance(santeStopAt + 5*time.Minute)
	topo = read(t, c)
	if brokerOf(topo, SanteStopped) != nil || brokerOf(topo, SanteGone) != nil {
		t.Error("5 and 11 are stopped")
	}
	if got := diskShare(topo, SanteFilling); got >= 0.85 {
		t.Errorf("disk of 9 already at %v", got)
	}
	clk.Advance(24*time.Hour - santeStopAt - 5*time.Minute)
	topo = read(t, c)
	b := brokerOf(topo, SanteStopped)
	if b == nil || b.Config[SanteSetting] != "72" || brokerOf(topo, SanteGone) != nil {
		t.Fatalf("5 back with its setting, 11 away: %+v", b)
	}
	if runs := runsOfBroker(c, SanteStopped, source.BrokerRunShutdown); len(runs) != 1 {
		t.Errorf("stops of 5: %+v", runs)
	}
	if got := diskShare(topo, SanteFilling); got <= 0.85 || got >= 0.95 {
		t.Errorf("disk of 9 at %v", got)
	}
	for _, br := range topo.Brokers {
		if br.ID != SanteFilling && diskShare(topo, br.ID) > 0.7 {
			t.Errorf("disk of %d at %v", br.ID, diskShare(topo, br.ID))
		}
	}
	if !slices.Contains(c.agents.spec.SilentBrokers, SanteMuted) {
		t.Error("the agent of 10 answers")
	}
	written := writtenBy(t, c, clk.Advance, topo)
	var all []float64
	for _, br := range topo.Brokers {
		all = append(all, written[br.ID])
	}
	slices.Sort(all)
	median := all[len(all)/2]
	if times := written[SanteBusy] / median; times < 7.5 || times > 10 {
		t.Errorf("3 writes %.1f times the median: %v", times, written)
	}
	for id, v := range written {
		if id != SanteBusy && v > 1.5*median {
			t.Errorf("%d writes %v, median %v", id, v, median)
		}
	}
}

// Forty replicas reach broker 6, and broker 7 leaves the ISR of partitions for three minutes without stopping.
func TestTheMoveAndTheSlowFollowerOfTheSantePreset(t *testing.T) {
	c, clk := preset(t, "sante")
	ledger := func() (held int) {
		for _, tp := range read(t, c).Topics {
			if tp.Name != SanteMoved {
				continue
			}
			for _, p := range tp.Partitions {
				if slices.Contains(p.ISR, SanteTaking) && len(p.Replicas) == 3 {
					held++
				}
			}
		}
		return held
	}
	behind := func() (n int) {
		for _, tp := range read(t, c).Topics {
			for _, p := range tp.Partitions {
				if slices.Contains(p.Replicas, SanteSlow) && !slices.Contains(p.ISR, SanteSlow) {
					n++
				}
			}
		}
		return n
	}
	if n := ledger(); n != 0 {
		t.Fatalf("6 holds %d partitions of the ledger before the move", n)
	}
	clk.Advance(santeSlowAt - time.Minute)
	if n, b := ledger(), behind(); n != santeMoves || b != 0 {
		t.Errorf("6 holds %d partitions, 7 behind on %d", n, b)
	}
	clk.Advance(2 * time.Minute)
	if b := behind(); b != 12 || brokerOf(read(t, c), SanteSlow) == nil {
		t.Errorf("7 behind on %d partitions", b)
	}
	clk.Advance(santeSlowFor)
	if b := behind(); b != 0 {
		t.Errorf("7 still behind on %d", b)
	}
}
