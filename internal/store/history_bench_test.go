package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

// benchTopo is the scale of the frame (criterion 7): 3 racks × 3
// machines × 4 brokers, 25,000 topics, 100,000 partitions, replication
// factor 3 by rack, 2,000 groups. Partition counts go from 1 to 7.
func benchTopo(at int64) *source.Topology {
	const topics, partitions, brokers, perRack = 25_000, 100_000, 36, 12
	t := &source.Topology{At: at, ClusterID: "bench", Quorum: &source.Quorum{LeaderID: 1, LeaderEpoch: 1, Voters: []int32{1, 13, 25}, Observers: []int32{}}}
	for id := int32(1); id <= brokers; id++ {
		rack := (id - 1) / perRack
		host := fmt.Sprintf("kafka-%c%d", 'a'+rack, (id-1)%perRack/4)
		t.Brokers = append(t.Brokers, source.Broker{ID: id, Host: host, Port: 9092 + (id-1)%4, Rack: fmt.Sprintf("dc-%c", 'a'+rack),
			Config: map[string]string{"log.dirs": "/data", "min.insync.replicas": "2", "num.partitions": "3"}})
		t.LogDirs = append(t.LogDirs, source.LogDir{Broker: id, Dir: "/data", Total: 2 << 40, Usable: 1 << 40})
	}
	left := partitions
	t.Topics = make([]source.Topic, 0, topics)
	t.ReplicaSizes = make([]source.ReplicaSize, 0, 3*partitions)
	for i := range topics {
		n := 1 + i%7
		if i == topics-1 {
			n = left
		}
		left -= n
		tp := source.Topic{Name: fmt.Sprintf("team-%02d.app-%03d.events-%05d", i%40, i%500, i), ID: fmt.Sprintf("%022d", i), MinISR: 2, Partitions: make([]source.Partition, n)}
		if i%10 == 0 {
			tp.Config = map[string]string{"retention.ms": "604800000"}
		}
		for p := range n {
			s := int32(i + p)
			rep := []int32{1 + s%perRack, perRack + 1 + (s+1)%perRack, 2*perRack + 1 + (s+2)%perRack}
			tp.Partitions[p] = source.Partition{ID: int32(p), Leader: rep[0], LeaderEpoch: 1, Replicas: rep, ISR: []int32{rep[0], rep[1], rep[2]}}
			for _, b := range rep {
				t.ReplicaSizes = append(t.ReplicaSizes, source.ReplicaSize{Topic: tp.Name, Partition: int32(p), Broker: b, Size: 1 << 30})
			}
		}
		t.Topics = append(t.Topics, tp)
	}
	for i := range 2000 {
		g := source.Group{Name: fmt.Sprintf("group-%04d", i), State: "Stable", Type: "classic", ProtocolType: "consumer", Protocol: "range", Coordinator: 1 + int32(i%brokers)}
		for m := range 3 {
			tp := &t.Topics[(i*7+m)%topics]
			g.Members = append(g.Members, source.Member{ID: fmt.Sprintf("consumer-%d-%d", i, m), ClientID: "consumer", ClientHost: "/10.0.0.1",
				Assigned: map[string][]int32{tp.Name: {0}}})
		}
		t.Groups = append(t.Groups, g)
	}
	t.Sort()
	return t
}

func dirSize(dir string) int64 {
	var total int64
	filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// BenchmarkHistory100k measures the history at the scale of the frame. Each
// sub-benchmark starts from the state the one before left:
//
//	go test -run '^$' -bench History100k -benchtime 1x ./internal/store/
func BenchmarkHistory100k(b *testing.B) {
	ctx := context.Background()
	dir := b.TempDir()
	base := time.Date(2026, 10, 26, 0, 10, 0, 0, time.UTC) // Monday of W44
	clk := clock.NewManual(base)
	topo := benchTopo(base.UnixMilli())
	var h *History
	open := func() {
		var err error
		if h, err = OpenHistory(ctx, dir, "bench", clk, testRetention); err != nil {
			b.Fatal(err)
		}
	}
	tick := func() {
		topo.At += 30_000
	}
	ingest := func(b *testing.B) []Event {
		_, evs, err := h.Ingest(ctx, topo, CaptureOK, time.Second)
		if err != nil {
			b.Fatal(err)
		}
		return evs
	}
	size := func(b *testing.B) { b.ReportMetric(float64(dirSize(dir))/(1<<20), "dir_MB") }

	b.Run("first", func(b *testing.B) {
		for b.Loop() {
			if h != nil {
				b.StopTimer()
				h.Close()
				os.RemoveAll(dir)
				tick()
				b.StartTimer()
			}
			open()
			ingest(b)
		}
		size(b)
	})
	b.Run("unchanged", func(b *testing.B) {
		for b.Loop() {
			tick()
			if evs := ingest(b); len(evs) != 0 {
				b.Fatalf("%d events", len(evs))
			}
		}
		size(b)
	})
	n := 0
	b.Run("leaders_1pct", func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			tick()
			count := 0
			for i := range topo.Topics {
				for j := range topo.Topics[i].Partitions {
					if (i+n)%100 == 0 {
						p := &topo.Topics[i].Partitions[j]
						p.Leader, p.LeaderEpoch = p.Replicas[(p.LeaderEpoch+1)%3], p.LeaderEpoch+1
						count++
					}
				}
			}
			n++
			b.StartTimer()
			if evs := ingest(b); len(evs) != count {
				b.Fatalf("%d events, want %d", len(evs), count)
			}
		}
		size(b)
	})
	b.Run("machine_loss", func(b *testing.B) { // 4 brokers of 36: a third of the partitions move
		for b.Loop() {
			b.StopTimer()
			tick()
			lost := func(id int32) bool { return id >= 1 && id <= 4 }
			var keep []source.Broker
			for _, br := range topo.Brokers {
				if !lost(br.ID) {
					keep = append(keep, br)
				}
			}
			saved := topo.Brokers
			topo.Brokers = keep
			parts := map[*source.Partition]source.Partition{}
			for i := range topo.Topics {
				for j := range topo.Topics[i].Partitions {
					p := &topo.Topics[i].Partitions[j]
					if !lost(p.Replicas[0]) && !lost(p.Replicas[1]) && !lost(p.Replicas[2]) {
						continue
					}
					parts[p] = *p
					var isr []int32
					for _, r := range p.ISR {
						if !lost(r) {
							isr = append(isr, r)
						}
					}
					p.ISR = isr
					if lost(p.Leader) {
						p.Leader, p.LeaderEpoch = isr[0], p.LeaderEpoch+1
					}
				}
			}
			b.StartTimer()
			evs := ingest(b)
			b.StopTimer()
			b.ReportMetric(float64(len(evs)), "events")
			tick()
			topo.Brokers = saved
			for p, v := range parts {
				*p = v
				p.LeaderEpoch += 2
			}
			ingest(b)
			b.StartTimer()
		}
	})
	b.Run("state_at_cold", func(b *testing.B) {
		for b.Loop() {
			h.states.clear()
			got, _, err := h.StateAt(ctx, topo.At)
			if err != nil || len(got.Topics) != 25_000 {
				b.Fatal(err)
			}
		}
	})
	b.Run("state_at_cached", func(b *testing.B) {
		for b.Loop() {
			if _, _, err := h.StateAt(ctx, topo.At); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("timeline_week", func(b *testing.B) {
		for b.Loop() {
			if _, err := h.Timeline(ctx, base.UnixMilli(), base.AddDate(0, 0, 7).UnixMilli(), 168); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("reload", func(b *testing.B) {
		for b.Loop() {
			h.Close()
			clk.Advance(time.Millisecond)
			open()
		}
	})
	b.Run("keyframe", func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			topo.At += 7 * 24 * 3600_000
			b.StartTimer()
			if evs := ingest(b); len(evs) != 0 {
				b.Fatalf("%d events", len(evs))
			}
		}
		size(b)
	})
	blocks := make([]SeriesBlock, 100_000)
	for i := range blocks {
		blocks[i] = SeriesBlock{Key: fmt.Sprintf("team-%02d.app-%03d.events-%05d/%d", i%40, i%500, i, i%7), Start: topo.At / 1000, Step: 15, Data: make([]byte, 300)}
	}
	b.Run("put_series_new", func(b *testing.B) { // the first flush of an hour
		for b.Loop() {
			if err := h.PutSeries(ctx, "end", blocks); err != nil {
				b.Fatal(err)
			}
			b.StopTimer()
			for i := range blocks {
				blocks[i].Start += 3600
			}
			b.StartTimer()
		}
		size(b)
	})
	b.Run("put_series_update", func(b *testing.B) { // the next flushes of that hour
		for i := range blocks {
			blocks[i].Start -= 3600
		}
		for b.Loop() {
			if err := h.PutSeries(ctx, "end", blocks); err != nil {
				b.Fatal(err)
			}
		}
		size(b)
	})
	b.Cleanup(func() { h.Close() })
}
