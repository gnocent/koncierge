package diag

import (
	"testing"

	"koncierge/internal/source"
)

// The objective of filling replaces the 85 % of the problem; without it, 85 holds, and the severe level stays at 95.
func TestDiskFullFollowsTheObjective(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}}}
	topo.LogDirs = []source.LogDir{{Broker: 1, Dir: "/d", Total: 100, Usable: 18}, {Broker: 2, Dir: "/d", Total: 100, Usable: 40}}
	if iss := byKind(Issues(Input{Topology: topo}), KindDiskFull); iss != nil {
		t.Errorf("82 %% with no objective: %+v", iss)
	}
	iss := byKind(Issues(Input{Topology: topo, DiskWarn: 80}), KindDiskFull)
	if iss == nil || iss.Severity != Warn || iss.Total != 1 || iss.Items[0].Name != "1" {
		t.Errorf("82 %% over 80: %+v", iss)
	}
	topo.LogDirs[0].Usable = 4
	if iss := byKind(Issues(Input{Topology: topo, DiskWarn: 60}), KindDiskFull); iss == nil || iss.Severity != Severe {
		t.Errorf("96 %%: %+v", iss)
	}
}
