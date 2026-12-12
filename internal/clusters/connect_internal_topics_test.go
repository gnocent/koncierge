package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

func itTopic(name string, parts, rf int, cfg map[string]string, minISR int32) source.Topic {
	tp := source.Topic{Name: name, Config: cfg, MinISR: minISR}
	for i := 0; i < parts; i++ {
		p := source.Partition{ID: int32(i), Leader: 1}
		for r := 1; r <= rf; r++ {
			p.Replicas = append(p.Replicas, int32(r))
			p.ISR = append(p.ISR, int32(r))
		}
		tp.Partitions = append(tp.Partitions, p)
	}
	return tp
}

func itTopo(brokers int, topics ...source.Topic) *source.Topology {
	t := &source.Topology{Topics: topics}
	for i := 1; i <= brokers; i++ {
		t.Brokers = append(t.Brokers, source.Broker{ID: int32(i)})
	}
	slices.SortFunc(t.Topics, func(a, b source.Topic) int {
		if a.Name < b.Name {
			return -1
		}
		return 1
	})
	return t
}

var compact = map[string]string{"cleanup.policy": "compact"}

func triplet(prefix string, cfgParts, rf int, cfg map[string]string, minISR int32) []source.Topic {
	return []source.Topic{itTopic(prefix+"-configs", cfgParts, rf, cfg, minISR), itTopic(prefix+"-offsets", 25, rf, cfg, minISR), itTopic(prefix+"-status", 5, rf, cfg, minISR)}
}

func codes(it internalTopic) []string {
	var c []string
	for _, d := range it.Defects {
		c = append(c, d.Code)
	}
	return c
}

func TestConnectInternalTopicsOneTripletIsFoundAndHealthy(t *testing.T) {
	out := internalTopicsOf(itTopo(3, append(triplet("connect", 1, 3, compact, 2), itTopic("orders", 6, 3, nil, 2))...), 1)
	if !out.Found || len(out.Items) != 3 || out.Items[0].Role != "config" || out.Items[1].Role != "offsets" || out.Items[2].Role != "status" {
		t.Fatalf("%+v", out)
	}
	for _, it := range out.Items {
		if len(it.Defects) != 0 {
			t.Errorf("%s: %v", it.Topic, it.Defects)
		}
	}
}

func TestConnectInternalTopicsTwoTripletsOrTwoConnectsOrNoneAreNotGuessed(t *testing.T) {
	two := append(triplet("a", 1, 3, compact, 2), triplet("b_x", 1, 3, compact, 2)...)
	if out := internalTopicsOf(itTopo(3, two...), 1); out.Found || out.Reason != "ambiguous" || len(out.Items) != 0 {
		t.Errorf("two triplets: %+v", out)
	}
	if out := internalTopicsOf(itTopo(3, triplet("a", 1, 3, compact, 2)...), 2); out.Found || out.Reason != "ambiguous" {
		t.Errorf("two connects: %+v", out)
	}
	// Two of three roles is no triplet; __consumer_offsets is not one either.
	if out := internalTopicsOf(itTopo(3, itTopic("a-configs", 1, 3, compact, 2), itTopic("a-offsets", 1, 3, compact, 2), itTopic("orders", 1, 3, nil, 2)), 1); out.Found || out.Reason != "none" {
		t.Errorf("incomplete: %+v", out)
	}
	// The other spellings.
	for _, n := range [][3]string{{"x.config", "x.offset", "x.status"}, {"x_configs", "x_offsets", "x_statuses"}} {
		ts := []source.Topic{itTopic(n[0], 1, 3, compact, 2), itTopic(n[1], 1, 3, compact, 2), itTopic(n[2], 1, 3, compact, 2)}
		if out := internalTopicsOf(itTopo(3, ts...), 1); !out.Found {
			t.Errorf("%v: %+v", n, out)
		}
	}
}

func TestConnectInternalTopicsControls(t *testing.T) {
	// Not compacted, config on 25 partitions.
	out := internalTopicsOf(itTopo(3, triplet("c", 25, 3, nil, 2)...), 1)
	if got := codes(out.Items[0]); !slices.Equal(got, []string{"not_compacted", "config_partitions"}) || out.Items[0].Defects[1].Value != 25 {
		t.Errorf("config: %v", out.Items[0].Defects)
	}
	if got := codes(out.Items[1]); !slices.Equal(got, []string{"not_compacted"}) {
		t.Errorf("offsets: %v", got)
	}
	// Replication 1 on three brokers, with min ISR 1 equal to it.
	out = internalTopicsOf(itTopo(3, triplet("c", 1, 1, compact, 1)...), 1)
	if got := codes(out.Items[2]); !slices.Equal(got, []string{"replication", "min_isr"}) {
		t.Errorf("replication 1: %v", got)
	}
	// A cluster of 2 brokers: replication 2 is what it can do, and min ISR 2 equal to it is a defect.
	out = internalTopicsOf(itTopo(2, triplet("c", 1, 2, compact, 1)...), 1)
	if got := codes(out.Items[0]); len(got) != 0 {
		t.Errorf("2 brokers, replication 2: %v", got)
	}
	// Under-replicated and without a leader.
	ts := triplet("c", 1, 3, compact, 2)
	ts[1].Partitions[0].ISR = ts[1].Partitions[0].ISR[:1]
	ts[1].Partitions[1].Leader = -1
	out = internalTopicsOf(itTopo(3, ts...), 1)
	var offsets internalTopic
	for _, it := range out.Items {
		if it.Role == "offsets" {
			offsets = it
		}
	}
	if got := codes(offsets); !slices.Equal(got, []string{"under_replicated", "no_leader"}) || offsets.Defects[0].Value != 1 {
		t.Errorf("health: %v", offsets.Defects)
	}
}

func TestConnectInternalTopicsConfigNotReadIsNotChecked(t *testing.T) {
	ts := triplet("c", 1, 3, nil, 0)
	for i := range ts {
		ts[i].ConfigUnread = true
	}
	out := internalTopicsOf(itTopo(3, ts...), 1)
	for _, it := range out.Items {
		if got := codes(it); !slices.Equal(got, []string{"config_unread"}) {
			t.Errorf("%s: %v", it.Role, got)
		}
	}
}
