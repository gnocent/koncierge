package diag

import (
	"testing"

	"koncierge/internal/source"
)

func offsetsTopo(leader int32, brokers ...int32) *source.Topology {
	t := &source.Topology{Topics: []source.Topic{{Name: source.OffsetsTopic, Partitions: []source.Partition{{ID: 0, Leader: leader}}}}}
	for _, b := range brokers {
		t.Brokers = append(t.Brokers, source.Broker{ID: b})
	}
	return t
}

func TestCoordLostCause(t *testing.T) {
	for _, c := range []struct {
		name string
		topo *source.Topology
		want string
	}{
		{"leader below zero", offsetsTopo(-1, 1, 2), CoordNoLeader},
		{"leader not in the brokers", offsetsTopo(3, 1, 2), CoordNoLeader},
		{"leader reached", offsetsTopo(1, 1, 2), ""},
		{"no topic", &source.Topology{Brokers: []source.Broker{{ID: 1}}}, ""},
	} {
		if got := CoordLostCause(c.topo, "g"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	aside := offsetsTopo(2, 1, 2)
	aside.Stale = map[int32]source.Stale{2: {Since: 1}}
	if got := CoordLostCause(aside, "g"); got != CoordAside {
		t.Errorf("aside: %q", got)
	}
}
