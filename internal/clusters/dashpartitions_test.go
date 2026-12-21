package clusters

import (
	"context"
	"encoding/json"
	"testing"

	"koncierge/internal/source"
)

// partsBlock reads the answer of a block partitions on a topic.
func (r *rig) partsBlock(id, topic string) *partitionsData {
	r.t.Helper()
	raw := r.rawDataNull(id, map[string]any{"form": "partitions", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{topic}}, "window": "now"})
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Partitions == nil {
		r.t.Fatalf("answer %s: %v", raw, err)
	}
	return d.Partitions
}

// setParts gives the first topic of the snapshot n partitions of replicas 1 and 2, each replica weighing size(p) bytes;
// the partitions in `lame` have the replica 2 out of the ISR. It returns the topic name.
func (r *rig) setParts(n int, size func(p int) int64, lame map[int]bool) string {
	r.t.Helper()
	topo := r.c.coll.Latest().Topology
	tp := &topo.Topics[0]
	tp.Partitions = nil
	topo.ReplicaSizes = nil
	for p := 0; p < n; p++ {
		isr := []int32{1, 2}
		if lame[p] {
			isr = []int32{1}
		}
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(p), Leader: 1, Replicas: []int32{1, 2}, ISR: isr})
		for _, b := range []int32{1, 2} {
			topo.ReplicaSizes = append(topo.ReplicaSizes, source.ReplicaSize{Topic: tp.Name, Partition: int32(p), Broker: b, Size: size(p)})
		}
	}
	return tp.Name
}

func TestPartitionsSumsReplicasAndFlagsTheOutOfIsr(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(4, func(p int) int64 { return int64(100 * (p + 1)) }, map[int]bool{2: true})
	d := r.partsBlock("p1", name)
	if len(d.Parts) != 4 || d.Packed != 0 {
		t.Fatalf("%+v", d)
	}
	for i, p := range d.Parts {
		if p.ID != i || p.Bytes != int64(200*(i+1)) || p.Under != (i == 2) {
			t.Errorf("part %d: %+v", i, p)
		}
	}
	if d.Mean != 500 {
		t.Errorf("mean %v", d.Mean)
	}
}

func TestPartitionsOnePartition(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(1, func(int) int64 { return 7 }, nil)
	d := r.partsBlock("p1", name)
	if len(d.Parts) != 1 || d.Parts[0].Bytes != 14 || d.Mean != 14 || d.Packed != 0 {
		t.Errorf("%+v", d)
	}
}

func TestPartitionsPackOverTwoHundred(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(200, func(p int) int64 { return int64(p) }, nil)
	if d := r.partsBlock("p1", name); len(d.Parts) != 200 || d.Packed != 0 {
		t.Errorf("200 are not packed: %d %d", len(d.Parts), d.Packed)
	}
	name = r.setParts(201, func(p int) int64 { return int64(p) }, map[int]bool{3: true})
	d := r.partsBlock("p2", name)
	if d.Packed != 2 || len(d.Parts) != 101 {
		t.Fatalf("packed %d, %d parts", d.Packed, len(d.Parts))
	}
	if p := d.Parts[0]; p.ID != 0 || p.Bytes != 2 || p.Under {
		t.Errorf("first run: %+v", p)
	}
	if p := d.Parts[1]; p.ID != 2 || p.Bytes != 6 || !p.Under {
		t.Errorf("second run: %+v", p)
	}
	if p := d.Parts[100]; p.ID != 200 || p.Bytes != 400 {
		t.Errorf("last, shorter run: %+v", p)
	}
}

func TestPartitionsUnknownTopicIsEmpty(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(3, func(int) int64 { return 5 }, nil)
	body := map[string]any{"form": "partitions", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{name}}, "window": "now"}
	if code := r.putBlock(dashAlice, "p1", body); code != 200 {
		t.Fatalf("put: %d", code)
	}
	topo := r.c.coll.Latest().Topology
	topo.Topics = topo.Topics[1:] // the topic left the snapshot after the block was written
	code, raw, err := r.server.Call(context.Background(), dashAlice, "GET", dashPath+"/blocks/p1/data", nil)
	if err != nil || code != 200 {
		t.Fatalf("data: %d %v %s", code, err, raw)
	}
	var d blockData
	if err := json.Unmarshal(raw, &d); err != nil || d.Partitions == nil || len(d.Partitions.Parts) != 0 || d.Partitions.Mean != 0 {
		t.Errorf("%s: %v", raw, err)
	}
}
