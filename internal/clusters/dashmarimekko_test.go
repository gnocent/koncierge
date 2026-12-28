package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// mekkoMap holds n brokers 1..n, shared out in turn between the racks; a broker holds one replica unless it is in idle.
func mekkoMap(n int, racks []string, idle ...int32) diag.Map {
	var mp diag.Map
	for i, name := range racks {
		m := diag.MapMachine{Name: "m"}
		for id := i + 1; id <= n; id += len(racks) {
			br := diag.MapBroker{ID: int32(id), Replicas: 1}
			if slices.Contains(idle, br.ID) {
				br.Replicas = 0
			}
			m.Brokers = append(m.Brokers, br)
		}
		mp.Racks = append(mp.Racks, diag.MapRack{Name: name, Machines: []diag.MapMachine{m}})
	}
	return mp
}

// mekkoTopo makes the topology of the topics: per topic, per partition, the size of the replica on each broker. A negative
// size is a replica of the topology whose size is not read.
func mekkoTopo(topics map[string][]map[int32]int64) *source.Topology {
	topo := &source.Topology{}
	for name, parts := range topics {
		tp := source.Topic{Name: name}
		for p, sizes := range parts {
			part := source.Partition{ID: int32(p)}
			for b, size := range sizes {
				part.Replicas = append(part.Replicas, b)
				if size >= 0 {
					topo.ReplicaSizes = append(topo.ReplicaSizes, source.ReplicaSize{Topic: name, Partition: int32(p), Broker: b, Size: size})
				}
			}
			tp.Partitions = append(tp.Partitions, part)
		}
		topo.Topics = append(topo.Topics, tp)
	}
	slices.SortFunc(topo.Topics, func(a, b source.Topic) int { return cmp.Compare(a.Name, b.Name) })
	return topo
}

func TestMarimekkoPartsAndOrder(t *testing.T) {
	// brokers 1 and 4 have no rack, 2 and 5 are in "b", 3 and 6 in "a"; 6 is empty
	mp := mekkoMap(6, []string{"", "b", "a"}, 6)
	topo := mekkoTopo(map[string][]map[int32]int64{
		"small": {{1: 5, 2: 5}},
		"z":     {{1: 10, 2: 20}, {3: 30}},
		"y":     {{4: 60}},
	})
	d := marimekkoOf(mp, topo, []string{"small", "z", "y", "gone"}, "bytes")
	if d.By != "broker" || d.Unit != "bytes" {
		t.Errorf("by %q unit %q", d.By, d.Unit)
	}
	want := []marimekkoPart{{"3", "a", false}, {"6", "a", true}, {"2", "b", false}, {"5", "b", false}, {"1", "", false}, {"4", "", false}}
	if !slices.Equal(d.Parts, want) {
		t.Fatalf("parts %+v", d.Parts)
	}
	// equal sizes go by name; a topic that no longer exists has no column
	if len(d.Topics) != 3 || d.Topics[0].Name != "y" || d.Topics[1].Name != "z" || d.Topics[2].Name != "small" {
		t.Fatalf("topics %+v", d.Topics)
	}
	z := d.Topics[1]
	if z.Bytes != 60 || len(z.Cells) != 6 || z.Cells[0].Bytes != 30 || z.Cells[2].Bytes != 20 || z.Cells[4].Bytes != 10 || z.Cells[1].Bytes != 0 {
		t.Errorf("z %+v", z)
	}
}

func TestMarimekkoByRackOverTwentyFourBrokers(t *testing.T) {
	topo := mekkoTopo(map[string][]map[int32]int64{"t": {{1: 3, 3: 4, 2: 5}}})
	if d := marimekkoOf(mekkoMap(24, []string{"a", "b"}), topo, []string{"t"}, "bytes"); d.By != "broker" || len(d.Parts) != 24 {
		t.Errorf("24 brokers: by %q, %d parts", d.By, len(d.Parts))
	}
	var idle []int32
	for id := int32(2); id <= 25; id += 2 {
		idle = append(idle, id) // all of rack "b"
	}
	d := marimekkoOf(mekkoMap(25, []string{"a", "b"}, idle...), topo, []string{"t"}, "bytes")
	if d.By != "rack" || !slices.Equal(d.Parts, []marimekkoPart{{"a", "a", false}, {"b", "b", true}}) {
		t.Fatalf("by %q, parts %+v", d.By, d.Parts)
	}
	if c := d.Topics[0].Cells; c[0].Bytes != 7 || c[1].Bytes != 5 || c[0].Hot || c[1].Hot || d.Topics[0].Bytes != 12 {
		t.Errorf("cells %+v", c)
	}
	d = marimekkoOf(mekkoMap(25, []string{""}), topo, []string{"t"}, "bytes")
	if d.By != "broker" || len(d.Parts) != 25 || d.Parts[24].Name != strconv.Itoa(25) {
		t.Errorf("no rack: by %q, %d parts", d.By, len(d.Parts))
	}
}

func TestMarimekkoNoSizeReadHasNoTopic(t *testing.T) {
	d := marimekkoOf(mekkoMap(2, []string{"a"}), mekkoTopo(map[string][]map[int32]int64{"t": {{1: -1, 2: -1}}}), []string{"t"}, "bytes")
	if len(d.Topics) != 0 || len(d.Parts) != 2 {
		t.Errorf("%+v", d)
	}
}

func TestMarimekkoBlockLeavesOutATopicThatIsGone(t *testing.T) {
	r := newRig(t)
	r.run(2)
	topo := r.c.coll.Latest().Topology
	first, second := topo.Topics[0].Name, "orders"
	body := map[string]any{"form": "marimekko", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{first, second}}, "measure": "topic_size", "window": "now"}
	if code := r.putBlock(dashAlice, "m1", body); code != 200 {
		t.Fatalf("put: %d", code)
	}
	topo.Topics = topo.Topics[1:]
	code, raw, err := r.server.Call(context.Background(), dashAlice, "GET", dashPath+"/blocks/m1/data", nil)
	if err != nil || code != 200 {
		t.Fatalf("data: %d %v %s", code, err, raw)
	}
	var d blockData
	if err := json.Unmarshal(raw, &d); err != nil || d.Marimekko == nil {
		t.Fatalf("%s: %v", raw, err)
	}
	m := d.Marimekko
	if len(m.Parts) == 0 || len(m.Topics) != 1 || m.Topics[0].Name != second || m.Topics[0].Bytes <= 0 {
		t.Errorf("%s", raw)
	}
}

// hotParts are the names of the parts whose cell is hot.
func hotParts(d *marimekkoData, t marimekkoTopic) []string {
	out := []string{}
	for i, c := range t.Cells {
		if c.Hot {
			out = append(out, d.Parts[i].Name)
		}
	}
	return out
}

func TestMarimekkoHotFromOneAndAHalfTimesTheEqualShare(t *testing.T) {
	// one rack of 4 brokers
	mp := mekkoMap(4, []string{"a"})
	topo := mekkoTopo(map[string][]map[int32]int64{
		"double": {{1: 40}, {2: 20}, {3: 20}, {4: 20}}, // share 25: 40 is over 37.5
		"edge":   {{1: 30}, {2: 10}},                   // two replicas: share 20, 30 is 1.5 times
		"under":  {{1: 29}, {2: 11}},
		"one":    {{1: 100}},       // one partition
		"skewed": {{1: 100, 2: 1}}, // one partition, a late follower
	})
	d := marimekkoOf(mp, topo, []string{"double", "edge", "under", "one", "skewed"}, "bytes")
	want := map[string][]string{"double": {"1"}, "edge": {"1"}, "under": {}, "one": {}, "skewed": {}}
	for _, c := range d.Topics {
		if got := hotParts(d, c); !slices.Equal(got, want[c.Name]) || c.Gap != "" {
			t.Errorf("%s: hot %v, gap %q", c.Name, got, c.Gap)
		}
	}
}

func TestMarimekkoShareIsThatOfTheRack(t *testing.T) {
	// rack "a" (1, 3) holds far more than "b" (2, 4), each evenly: nothing is hot
	topo := mekkoTopo(map[string][]map[int32]int64{"t": {{1: 100, 2: 1}, {3: 100, 4: 1}}})
	d := marimekkoOf(mekkoMap(4, []string{"a", "b"}), topo, []string{"t"}, "bytes")
	if got := hotParts(d, d.Topics[0]); len(got) != 0 {
		t.Errorf("hot %v", got)
	}
}

func TestMarimekkoGaps(t *testing.T) {
	mp := mekkoMap(3, []string{""})
	topo := mekkoTopo(map[string][]map[int32]int64{
		"stopped": {{1: 90}, {2: 10}, {3: -1}}, // broker 3 gives no size
		"failed":  {{1: 90}, {2: 10}},          // named in SizeGaps
		"both":    {{1: 5, 2: -1}},             // missing wins over kept
		"old":     {{1: 90}, {2: 10}},          // a replica on the silent broker 2
		"fresh":   {{1: 5}, {3: 5}},
		"disk":    {{1: 7}, {3: 7}}, // a failed directory on a live broker
		"lost":    {{1: -1, 3: 6}},  // missing wins over an offline replica
	})
	for i, tp := range topo.Topics {
		if tp.Name == "disk" || tp.Name == "lost" {
			topo.Topics[i].Partitions[0].Offline = []int32{1}
		}
	}
	topo.SizeGaps = []string{"failed"}
	topo.LogDirsKept = []int32{2}
	d := marimekkoOf(mp, topo, []string{"stopped", "failed", "both", "old", "fresh", "disk", "lost"}, "bytes")
	want := map[string]struct {
		gap   string
		bytes int64
		hot   []string
	}{
		"stopped": {"missing", 100, []string{}},
		"failed":  {"missing", 100, []string{}},
		"both":    {"missing", 5, []string{}},
		"old":     {"kept", 100, []string{"1"}},
		"fresh":   {"", 10, []string{}},
		"disk":    {"kept", 14, []string{}},
		"lost":    {"missing", 6, []string{}},
	}
	for _, c := range d.Topics {
		w := want[c.Name]
		if got := hotParts(d, c); c.Gap != w.gap || c.Bytes != w.bytes || !slices.Equal(got, w.hot) {
			t.Errorf("%s: gap %q bytes %d hot %v, want %+v", c.Name, c.Gap, c.Bytes, got, w)
		}
	}
	if len(d.Topics) != len(want) {
		t.Errorf("%+v", d.Topics)
	}
}
