package diag

import (
	"fmt"
	"testing"

	"koncierge/internal/moves"
	"koncierge/internal/source"
)

// movingTopology is one topic whose partitions all go from broker 1 to broker 3, led by 1; each replica of 1 and 2 holds 1000
// bytes and the arriving one got.
func movingTopology(partitions int, got int64) *source.Topology {
	t := &source.Topology{At: 20_000, LogDirsAt: 20_000, Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3, Host: "h3"}}}
	tp := source.Topic{Name: "t"}
	for i := range partitions {
		p := int32(i)
		tp.Partitions = append(tp.Partitions, source.Partition{ID: p, Leader: 1, Replicas: []int32{3, 2, 1}, Adding: []int32{3}, Removing: []int32{1}})
		for b, n := range []int64{1000, 1000, got} {
			t.ReplicaSizes = append(t.ReplicaSizes, source.ReplicaSize{Topic: "t", Partition: p, Broker: int32(b + 1), Size: n})
		}
	}
	t.Topics = []source.Topic{tp}
	for _, b := range t.Brokers {
		t.LogDirs = append(t.LogDirs, source.LogDir{Broker: b.ID, Total: 1 << 30, Usable: 1 << 29})
	}
	return t
}

// readThrice is a track that has read the moves of movingTopology at 2 s (150 bytes), 11 s (375) and, with the call that follows, 20 s (600).
func readThrice(t *testing.T, parts int, jobs []OutsideJob) *moves.OutsideTrack {
	track := &moves.OutsideTrack{}
	for _, r := range []struct{ at, got int64 }{{2_000, 150}, {11_000, 375}} {
		topo := movingTopology(parts, r.got)
		topo.LogDirsAt = r.at
		out := OutsideOf(topo, jobs, false)
		OutsideProgressOf(&out, topo, jobs, track, nil, 0, r.at, []int32{1, 2, 3})
	}
	return track
}

func TestOutsideProgressLeavesTheJobOut(t *testing.T) {
	topo, before := movingTopology(2, 600), movingTopology(2, 100).ReplicaSizes
	jobs := []OutsideJob{{Active: true, Parts: map[string]bool{source.PartitionKey("t", 1): true}}}
	out := OutsideOf(topo, jobs, false)
	OutsideProgressOf(&out, topo, jobs, readThrice(t, 2, jobs), before, 10_000, 20_000, []int32{1, 2, 3})
	p := out.Moves[0].Parts[0]
	if len(out.Moves[0].Parts) != 1 || p.Size == nil || *p.Size != 1000 || p.Copied == nil || *p.Copied != 600 {
		t.Fatalf("parts: %+v", out.Moves[0].Parts)
	}
	if len(out.Receivers) != 1 || len(out.Givers) != 1 {
		t.Fatalf("%+v %+v", out.Receivers, out.Givers)
	}
	r, g := out.Receivers[0], out.Givers[0]
	// 225 bytes in 9 s over three readings, 400 left (the old figure, 50 over two readings, was one interval).
	if r.Broker != 3 || r.Partitions != 1 || r.TotalBytes != 1000 || r.CopiedBytes != 600 || r.Rate != 25 || r.EndMs != 36_000 || r.Disk == nil {
		t.Errorf("receiver: %+v", r)
	}
	if g.Broker != 1 || g.Bytes != 1000 || g.ServeBytes != 400 || g.Disk == nil {
		t.Errorf("giver: %+v", g)
	}

	// Without a reading before, no speed and no end.
	out = OutsideOf(topo, jobs, false)
	OutsideProgressOf(&out, topo, jobs, &moves.OutsideTrack{}, nil, 0, 20_000, []int32{1, 2, 3})
	if r := out.Receivers[0]; r.Rate != 0 || r.EndMs != 0 || r.State != "measuring" {
		t.Errorf("one reading: %+v", r)
	}
	// A broker whose directories were not read says no figure.
	topo.LogDirs = topo.LogDirs[:2]
	out = OutsideOf(topo, jobs, false)
	OutsideProgressOf(&out, topo, jobs, &moves.OutsideTrack{}, before, 10_000, 20_000, []int32{1, 2, 3})
	if len(out.Receivers) != 0 || out.Moves[0].Parts[0].Copied != nil {
		t.Errorf("unread: %+v %+v", out.Receivers, out.Moves[0].Parts[0])
	}
}

// Two readings are too few to call a speed (a job needs three): the receiver is measuring, with no end.
func TestOutsideProgressNeedsThreeReadings(t *testing.T) {
	topo, before := movingTopology(1, 600), movingTopology(1, 100).ReplicaSizes
	out := OutsideOf(topo, nil, false)
	OutsideProgressOf(&out, topo, nil, &moves.OutsideTrack{}, before, 10_000, 20_000, []int32{1, 2, 3})
	if r := out.Receivers[0]; r.Rate != 0 || r.EndMs != 0 || r.State != "measuring" || out.ETA == nil || out.ETA.EndMs != 0 {
		t.Errorf("receiver: %+v %+v", r, out.ETA)
	}
	// A broker silent at one of the readings: its stretch says nothing of the speed.
	track := readThrice(t, 1, nil)
	out = OutsideOf(topo, nil, false)
	OutsideProgressOf(&out, topo, nil, track, before, 10_000, 20_000, []int32{1, 2})
	if out.ETA == nil || out.ETA.State != "running" || out.ETA.EndMs != 36_000 || out.Receivers[0].EndMs != 36_000 {
		t.Errorf("eta: %+v %+v", out.ETA, out.Receivers[0])
	}
}

// Every broker comes out of the same pass: a large reassignment is worked out whole, whatever the list shows.
func TestOutsideProgressIsOnePass(t *testing.T) {
	const n = 50_000
	topo, before := movingTopology(n, 600), movingTopology(n, 100).ReplicaSizes
	out := OutsideOf(topo, nil, false)
	OutsideProgressOf(&out, topo, nil, nil, before, 10_000, 20_000, []int32{1, 2, 3})
	if len(out.Receivers) != 1 || out.Receivers[0].Partitions != n || out.Receivers[0].CopiedBytes != 600*n || len(out.Givers) != 1 {
		t.Fatal(fmt.Sprintf("%+v %+v", out.Receivers, out.Givers))
	}
}

// A partition whose copies were not read at a reading is still moving: it is not copied entirely at that reading and again at the
// next one.
func TestOutsideProgressUnreadSourceIsNotCopied(t *testing.T) {
	track := &moves.OutsideTrack{}
	for _, r := range []struct {
		at, got int64
		unread  bool
	}{{2_000, 150, false}, {11_000, 375, true}, {20_000, 600, false}, {29_000, 825, false}} {
		topo := movingTopology(1, r.got)
		topo.LogDirsAt = r.at
		if r.unread {
			topo.ReplicaSizes = topo.ReplicaSizes[2:] // the copies of 1 and 2 are not read
		}
		out := OutsideOf(topo, nil, false)
		OutsideProgressOf(&out, topo, nil, track, nil, 0, r.at, []int32{1, 2, 3})
		if r.at == 29_000 {
			if len(out.Receivers) != 1 || out.Receivers[0].Rate != 25 {
				t.Errorf("receivers: %+v, want a speed of 25 B/s", out.Receivers)
			}
		}
	}
}
