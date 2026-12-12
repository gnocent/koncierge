package clusters

import (
	"reflect"
	"testing"
)

// The reads at a past date are made once for that date: the second call gives the same answer without reading the series again.
func TestTopicReadsAtAPastDateAreKept(t *testing.T) {
	r := newRig(t)
	r.run(80)
	topo := r.c.coll.Latest().Topology
	to := r.c.coll.Latest().Offsets.At/1000 - 600
	a, err := r.c.topicReadsAt(t.Context(), topo, to, false)
	if err != nil || len(a) == 0 {
		t.Fatalf("reads: %v, %d", err, len(a))
	}
	b, _ := r.c.topicReadsAt(t.Context(), topo, to, false)
	if reflect.ValueOf(a).Pointer() != reflect.ValueOf(b).Pointer() {
		t.Error("the reads of the same date are made again")
	}
	if c, _ := r.c.topicReadsAt(t.Context(), topo, to-300, false); reflect.ValueOf(a).Pointer() == reflect.ValueOf(c).Pointer() {
		t.Error("another date takes the reads of the first")
	}
}
