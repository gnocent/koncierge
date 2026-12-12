package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Eighteen minutes of captures of the simulated cluster `meta` (preset meta), written in its
// history as a collection that reads the log of metadata of the controllers would have written
// them (section 3), without a reader: store.IngestWith gets an Exact
// with the dates that the log would have given. The captures are 30 s apart, the topology
// interval, and the last one is at the end of the script; the history ends in the state of the
// simulated cluster, so that its first capture adds nothing.
//
//	04:55.207  payments.orders.retry created          exact (seen by the capture of 05:00)
//	05:10-07:42  gap of the log, 2 min 32             written by the capture of 08:00
//	03:00-04:00  broker 3 set aside by the collection   Topology.Stale of the captures 6 and 7: it said nothing to
//	                                                    the topology cycle of 03:00, answers again at 04:00 (broker-mute-past.spec.ts)
//	10:30      reassignment of payments.orders-12 done  bounded ]08:00, 10:30] (the reading of the moves was lost)
//	15:30      the topic of the long name created       bounded ]15:00, 15:30] (the log has no date for it)
//	15:37.931  retention.ms of payments.orders changed  exact
//	16:52.108  broker 7 out of the ISR of payments.orders-3 for 4.1 s   exact, only the log sees it
//	17:15.482  broker 7 left                             exact
//	18:00      broker 7 joined again                     bounded (the last capture)
const (
	metaStep      = 30 * time.Second // topology_interval, 30 s by default
	metaCaptures  = 37               // 0 to 36
	metaSpan      = time.Duration(metaCaptures-1) * metaStep
	metaRetryAt   = 10 // the capture that sees payments.orders.retry
	metaGapAt     = 16 // the capture that writes the gap
	metaMovesDone = 21 // the first reading of the moves after the gap
	metaLongAt    = 31 // the capture that sees the topic of the long name
	metaConfigAt  = 32 // the capture that sees the retention of payments.orders changed
	metaFlapAt    = 34 // the capture that writes the flap of the ISR
	metaLeftAt    = 35 // the capture that sees broker 7 gone
	metaMuteFrom  = 6  // the first capture that has broker metaMuted set aside
	metaMuteTo    = 8  // the first capture that hears it again
	metaBroker    = int32(7)
	metaMuted     = int32(3)
	metaOrders    = "payments.orders"
	metaRetry     = "payments.orders.retry"
	// metaMovedPart is the partition of metaOrders whose reassignment ends, metaFlapPart the one whose ISR flaps.
	metaMovedPart, metaFlapPart = int32(12), int32(3)
	metaOldRetention            = "604800000"
)

// Offsets of the dates of the script from the first capture, in ms.
const (
	retryCreated = 4*60_000 + 55_000 + 207
	gapFrom      = 5*60_000 + 10_000
	gapTo        = 7*60_000 + 42_000
	configAt     = 15*60_000 + 37_000 + 931
	flapOut      = 16*60_000 + 52_000 + 108
	flapBack     = flapOut + 4_100
	brokerLeft   = 17*60_000 + 15_000 + 482
)

// metaDates is the Meta of the test: the dates that the log of metadata would give, by type and
// subject. It answers for a configuration only when the key that changed is the one it knows.
type metaDates struct {
	at   map[string]int64
	keys map[string]string
}

func (m *metaDates) At(typ, subject string, lo, hi int64, keys []string) (int64, bool) {
	k := typ + "|" + subject
	at, ok := m.at[k]
	if !ok {
		return 0, false
	}
	if want, cfg := m.keys[k]; cfg && !slices.Contains(keys, want) {
		return 0, false
	}
	return at, true
}

// seedMeta writes the script in the history of the cluster, the last capture being at end.
func seedMeta(ctx context.Context, data, cluster string, end time.Time) error {
	sc, err := sim.New("meta", clock.Real{})
	if err != nil {
		return err
	}
	final, err := sc.Topology(ctx)
	if err != nil {
		return err
	}
	if final.Topic(sim.MetaLongTopic) == nil || final.Topic(metaOrders) == nil || final.Topic(metaRetry) == nil {
		return fmt.Errorf("the preset meta lacks one of its topics")
	}
	start := end.Add(-metaSpan)
	// The dates of the script stand in the week of the last capture: an event dated before the
	// start of the week is not written by the file of the week.
	if week := store.WeekOf(end.UnixMilli()); start.UnixMilli() < week.FromMs {
		return fmt.Errorf("the script of the cluster meta needs %s and the week of %s began %s ago: retry after the first minutes of the week (UTC)",
			metaSpan, end.UTC().Format(time.RFC3339), end.Sub(time.UnixMilli(week.FromMs)).Round(time.Second))
	}
	t0 := start.UnixMilli()
	ret := config.Retention{Fine: 3 * time.Hour, Coarse: 72 * time.Hour, Aggregates: 15 * 24 * time.Hour, Topology: 15 * 24 * time.Hour}
	hist, err := store.OpenHistory(ctx, data, cluster, clock.NewManual(end), ret)
	if err != nil {
		return err
	}
	defer hist.Close()
	meta := &metaDates{
		at: map[string]int64{
			store.EvTopicCreated + "|" + metaRetry:                   t0 + retryCreated,
			store.EvTopicConfigChanged + "|" + metaOrders:            t0 + configAt,
			store.EvBrokerLeft + "|" + strconv.Itoa(int(metaBroker)): t0 + brokerLeft,
		},
		keys: map[string]string{store.EvTopicConfigChanged + "|" + metaOrders: "retention.ms"},
	}
	movesAt := int64(0)
	for i := 0; i < metaCaptures; i++ {
		topo := metaTopology(final, i)
		topo.At = t0 + int64(i)*metaStep.Milliseconds()
		topo.Config.At = topo.At
		// The reading of the moves fails from the capture after the gap to the one that ends the reassignment.
		if i <= metaGapAt || i >= metaMovesDone {
			movesAt = topo.At
		}
		topo.MovesAt = movesAt
		if i >= metaMuteFrom && i < metaMuteTo {
			// Silent from the cycle of the capture metaMuteFrom, whose values are those of the capture before.
			topo.Stale = map[int32]source.Stale{metaMuted: {Since: t0 + metaMuteFrom*metaStep.Milliseconds(), ValuesAt: t0 + (metaMuteFrom-1)*metaStep.Milliseconds()}}
		}
		ex := &store.Exact{Meta: meta}
		switch i {
		case metaGapAt:
			ex.MetaGaps = []store.MetaGap{{FromMs: t0 + gapFrom, ToMs: t0 + gapTo, FromOffset: 41_870, ToOffset: 42_615}}
		case metaFlapAt:
			p := metaPartition(topo, metaOrders, metaFlapPart)
			isr := slices.DeleteFunc(slices.Clone(p.ISR), func(b int32) bool { return b == metaBroker })
			ex.ISRFlaps = []store.ISRFlap{{Topic: metaOrders, Partition: metaFlapPart, Broker: metaBroker, ISR: isr, OutMs: t0 + flapOut, BackMs: t0 + flapBack}}
		}
		if _, _, err := hist.IngestWith(ctx, topo, store.CaptureOK, 180*time.Millisecond, ex); err != nil {
			return fmt.Errorf("capture %d of the cluster meta: %w", i, err)
		}
	}
	return nil
}

// metaTopology is the topology of the capture i of the script: the final one, with what had not
// happened yet.
func metaTopology(final *source.Topology, i int) *source.Topology {
	t := *final
	t.Topics = make([]source.Topic, 0, len(final.Topics))
	for _, tp := range final.Topics {
		switch {
		case tp.Name == metaRetry && i < metaRetryAt, tp.Name == sim.MetaLongTopic && i < metaLongAt:
			continue
		}
		tp.Partitions = slices.Clone(tp.Partitions)
		if tp.Name == metaOrders {
			if i < metaConfigAt {
				tp.Config = maps.Clone(tp.Config)
				tp.Config["retention.ms"] = metaOldRetention
				tp.RetentionMs = 604800000
			}
			if i < metaMovesDone {
				// As Kafka shows a reassignment in progress: the replicas are the target and the
				// one that leaves, the last of the target is added, the one that leaves is removed.
				// Its end changes the replicas, which the comparison of its two bounds shows.
				p := &tp.Partitions[metaMovedPart]
				leaving := metaLeaving(final, p.Replicas)
				p.Replicas = append(slices.Clone(p.Replicas), leaving)
				p.Adding = []int32{p.Replicas[len(p.Replicas)-2]}
				p.Removing = []int32{leaving}
			}
		}
		t.Topics = append(t.Topics, tp)
	}
	if i == metaLeftAt {
		t.Brokers = slices.DeleteFunc(slices.Clone(final.Brokers), func(b source.Broker) bool { return b.ID == metaBroker })
		t.LogDirs = slices.DeleteFunc(slices.Clone(final.LogDirs), func(d source.LogDir) bool { return d.Broker == metaBroker })
		t.ReplicaSizes = slices.DeleteFunc(slices.Clone(final.ReplicaSizes), func(r source.ReplicaSize) bool { return r.Broker == metaBroker })
	}
	return &t
}

// metaLeaving is the broker that the reassignment of metaMovedPart takes the partition from: the
// first that is not among the target replicas and is not the broker that leaves the cluster.
func metaLeaving(final *source.Topology, target []int32) int32 {
	for _, b := range final.Brokers {
		if b.ID != metaBroker && !slices.Contains(target, b.ID) {
			return b.ID
		}
	}
	panic("the preset meta has no broker outside the target replicas")
}

// metaPartition is a partition of a topic of the topology.
func metaPartition(t *source.Topology, topic string, id int32) *source.Partition {
	return &t.Topic(topic).Partitions[id]
}
