package sim

import "testing"

func TestScalePreset(t *testing.T) {
	c, err := New("scale-100", nil)
	if err != nil {
		t.Fatal(err)
	}
	topo, err := c.Topology(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	parts := 0
	for _, tp := range topo.Topics {
		parts += len(tp.Partitions)
	}
	if len(topo.Brokers) != 3 || len(topo.Topics) != 100 || parts != 400 {
		t.Errorf("%d brokers, %d topics, %d partitions", len(topo.Brokers), len(topo.Topics), parts)
	}
	if _, err := Preset("scale-x"); err == nil {
		t.Error("scale-x is no preset")
	}
}
