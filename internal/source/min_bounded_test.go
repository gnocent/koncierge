package source

import (
	"testing"

	"koncierge/internal/kafkaclient"
)

func TestMinBoundedFollowsTheOldestBrokerWhenTheMetadataVersionIsNotRead(t *testing.T) {
	f := func(level int16) *kafkaclient.Features {
		return &kafkaclient.Features{Levels: map[string]int16{kafkaclient.MetadataVersionFeature: level}}
	}
	cases := []struct {
		name string
		t    *Topology
		want bool
	}{
		{"nothing known", &Topology{}, false},
		{"brokers 3.9, no features", &Topology{OldestLine: "3.9"}, true},
		{"brokers 3.6, no features", &Topology{OldestLine: "3.6"}, false},
		{"brokers 4.0", &Topology{OldestLine: "4.0"}, true},
		{"metadata.version read wins over the brokers", &Topology{Features: f(14), OldestLine: "3.9"}, false},
		{"metadata.version 3.7", &Topology{Features: f(15)}, true},
	}
	for _, c := range cases {
		if got := c.t.MinBounded(); got != c.want {
			t.Errorf("%s: MinBounded = %v, want %v", c.name, got, c.want)
		}
	}
	if got := OldestLine([]string{"3.9", "3.6", "4.0"}); got != "3.6" {
		t.Errorf("OldestLine = %q, want 3.6", got)
	}
	if got := OldestLine([]string{"3.9", ""}); got != "" {
		t.Errorf("OldestLine with an unknown broker = %q, want none", got)
	}
}

func TestAwayIsTheOneRuleOfALeaderThatIsNotThePreferredOne(t *testing.T) {
	cases := []struct {
		name string
		p    Partition
		want AwayState
	}{
		{"at home", Partition{Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}, AwayNone},
		{"preferred in the ISR", Partition{Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{1, 2}}, AwayFixable},
		{"preferred out of the ISR", Partition{Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{2}}, AwayWaiting},
		{"moving", Partition{Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{1, 2}, Adding: []int32{3}}, AwayNone},
		{"removing", Partition{Leader: 2, Replicas: []int32{1, 2}, ISR: []int32{1, 2}, Removing: []int32{3}}, AwayNone},
		{"no leader", Partition{Leader: -1, Replicas: []int32{1, 2}}, AwayNone},
		{"one copy", Partition{Leader: 2, Replicas: []int32{1}, ISR: []int32{1}}, AwayNone},
	}
	for _, c := range cases {
		if got := c.p.Away(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
