package clusters

import (
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/source"
)

// Review 1: with no config_interval, the chronicle waits as long as the collection advises for the size of the cluster, not 30 s.
func TestChronicleIntervalFollowsTheAdviceOfTheConfigurations(t *testing.T) {
	topo := &source.Topology{Config: source.ConfigState{AdviceMs: 10 * 60 * 1000}}
	if got := chronicleInterval(config.Collect{}, topo); got != 10*time.Minute {
		t.Errorf("advice of 10 min unset: %v", got)
	}
	if got := chronicleInterval(config.Collect{ConfigInterval: time.Minute}, topo); got != time.Minute {
		t.Errorf("set by the cluster: %v", got)
	}
	if got := chronicleInterval(config.Collect{}, nil); got != 30*time.Second {
		t.Errorf("no topology: %v", got)
	}
}
