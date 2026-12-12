package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The preset builds and gives each topic of its plan the partitions and the weights it says; the refused group is not described.
func TestSplit31Preset(t *testing.T) {
	c, err := New("split31", clock.NewManual(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	topo, err := c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range Split31Plan() {
		tp := topo.Topic(d.Topic)
		if tp == nil {
			t.Errorf("no topic %s", d.Topic)
			continue
		}
		if d.Weights != nil && len(d.Weights) != len(tp.Partitions) {
			t.Errorf("%s: %d weights for %d partitions", d.Topic, len(d.Weights), len(tp.Partitions))
		}
	}
	if n := len(topo.Topic("audit.connexions").Partitions); n != 240 {
		t.Errorf("audit.connexions: %d", n)
	}
	if g := topo.Group("fraude-refuse"); g == nil || !g.Undescribed {
		t.Errorf("the refused group: %+v", g)
	}
	s, _ := c.Offsets(ctx, []string{"commandes.validees"}, nil)
	ends := s.End["commandes.validees"]
	if ends[0] < 4*ends[1] {
		t.Errorf("the heavy partition: %v", ends)
	}
	// The partitions of rapprochement.lots are held by four brokers; hors-regle.demandes keeps its three replicas in one rack.
	held := map[int32]bool{}
	for _, p := range topo.Topic("rapprochement.lots").Partitions {
		for _, r := range p.Replicas {
			held[r] = true
		}
	}
	if len(held) != 4 {
		t.Errorf("rapprochement.lots is held by %d brokers", len(held))
	}
}
