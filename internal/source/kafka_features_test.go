package source

import (
	"context"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

func featuresKafka(t *testing.T, v *kversion.Versions) (*kfake.Cluster, *Kafka) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(1, "events"), kfake.MaxVersions(v))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return fc, NewKafka(cl, KafkaOptions{})
}

// The features are read apart from the topology and kept: before the first reading the topology has
// none and allows nothing, after it every topology carries them.
func TestTheTopologyCarriesTheFeaturesLastRead(t *testing.T) {
	_, k := featuresKafka(t, kversion.V4_4_0())
	ctx := context.Background()
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if topo.Features != nil || topo.FeatureAtLeast("eligible.leader.replicas.version", 1) {
		t.Fatalf("features before any reading: %+v", topo.Features)
	}
	if _, err := k.Features(ctx); err != nil {
		t.Fatal(err)
	}
	if topo, err = k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if topo.Features == nil || topo.Features.MetadataVersion != "4.4-IV2" || topo.Features.At == 0 {
		t.Errorf("features of the topology: %+v", topo.Features)
	}
	if !topo.FeatureAtLeast("eligible.leader.replicas.version", 1) || topo.FeatureAtLeast("eligible.leader.replicas.version", 2) {
		t.Errorf("FeatureAtLeast on %+v", topo.Features.Levels)
	}
}

// On a 3.9 cluster the topology carries metadata.version alone and no feature is at a level.
func TestTheFeaturesOfAKafka39ClusterAllowNothing(t *testing.T) {
	_, k := featuresKafka(t, kversion.V3_9_0())
	ctx := context.Background()
	if _, err := k.Features(ctx); err != nil {
		t.Fatal(err)
	}
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if topo.Features == nil || topo.Features.MetadataVersion != "3.9-IV0" || topo.FeatureAtLeast("eligible.leader.replicas.version", 1) || topo.FeatureAtLeast("share.version", 1) {
		t.Errorf("features of a 3.9 cluster: %+v", topo.Features)
	}
}

// A cluster that no longer answers leaves the features last read, and the error comes with them.
func TestASilentClusterKeepsTheFeaturesLastRead(t *testing.T) {
	fc, k := featuresKafka(t, kversion.V4_4_0())
	if _, err := k.Features(context.Background()); err != nil {
		t.Fatal(err)
	}
	fc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	f, err := k.Features(ctx)
	if err == nil {
		t.Fatal("a stopped cluster answered")
	}
	if f == nil || f.MetadataVersion != "4.4-IV2" {
		t.Errorf("features kept: %+v", f)
	}
	if kept := k.keptFeatures(); kept != f {
		t.Errorf("the topology would carry %+v", kept)
	}
}

// Features never read, and a nil topology, allow nothing.
func TestFeatureAtLeastIsFalseWithoutReading(t *testing.T) {
	var nilTopo *Topology
	if nilTopo.FeatureAtLeast("group.version", 1) || (&Topology{}).FeatureAtLeast("group.version", 1) {
		t.Error("a feature allowed without a reading")
	}
}
