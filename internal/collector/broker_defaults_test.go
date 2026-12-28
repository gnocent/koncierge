package collector

import (
	"context"
	"slices"
	"testing"

	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type countingSim struct {
	*sim.Cluster
	asked []int32
}

func (c *countingSim) BrokerConfig(ctx context.Context, id int32) ([]source.ConfigEntry, error) {
	c.asked = append(c.asked, id)
	return c.Cluster.BrokerConfig(ctx, id)
}

// Types and defaults are asked of one broker per release, and again only when a release appears.
func TestDefaultsAreReadOncePerRelease(t *testing.T) {
	r := releasesRig(t)
	src := &countingSim{Cluster: r.sim}
	r.coll.src = src
	r.coll.defaults.by = nil
	r.coll.CollectReleases(r.ctx)
	r.run(6)
	if len(src.asked) != 1 {
		t.Fatalf("one release, asked %v", src.asked)
	}
	brokers := r.coll.Latest().Topology.Brokers
	for _, b := range brokers {
		d, ok := b.Defaults["num.io.threads"]
		if !ok || d.Type == "" || d.Value == nil {
			t.Fatalf("broker %d: %+v", b.ID, d)
		}
		if _, ok := b.Defaults["ssl.keystore.password"]; ok {
			t.Errorf("broker %d: a secret has no default", b.ID)
		}
	}
	id := brokers[1].ID
	if err := r.sim.SetBrokerRelease(id, "3.9"); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(ReleasesEvery)
	r.coll.CollectReleases(r.ctx)
	r.run(6)
	if len(src.asked) != 2 || src.asked[1] != id {
		t.Errorf("a release appeared on broker %d, asked %v", id, src.asked)
	}
}

// A broker whose release is not known takes the defaults of no other one.
func TestNoDefaultsWithoutARelease(t *testing.T) {
	r := releasesRig(t)
	src := &countingSim{Cluster: r.sim}
	r.coll.src = src
	r.run(2)
	topo := *r.coll.Latest().Topology
	topo.Brokers = slices.Clone(topo.Brokers)
	r.coll.defaults.by = nil
	r.coll.rel.last = nil
	for i := range topo.Brokers {
		topo.Brokers[i].Defaults = nil
	}
	src.asked = nil
	r.coll.readDefaults(r.ctx, &topo)
	if len(src.asked) != 0 {
		t.Errorf("asked %v", src.asked)
	}
	for _, b := range r.coll.FillDefaults(r.ctx, topo.Brokers, r.clk.Now().UnixMilli()) {
		if b.Defaults != nil {
			t.Errorf("broker %d has defaults", b.ID)
		}
	}
}
