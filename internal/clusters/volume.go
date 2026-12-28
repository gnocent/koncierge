package clusters

import (
	"context"
	"strconv"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/source"
)

// Where the bytes per second of a broker come from.
const (
	volumeAgent     = "agent"      // the agent answers: exact
	volumeAgentDown = "agent_down" // there is an agent and it does not answer: the bytes in are estimated
	volumeNone      = "none"       // no agent for this broker: the bytes in are estimated
)

// brokerVolume is the bytes per second of a broker. The bytes in are exact from its agent (BytesInPerSec) when
// it answers, else estimated: the sum, over the partitions it leads, of their messages per second times the mean
// size of a message. The bytes out are the agent's alone: what the followers read is not followed, so no estimate
// is made of them.
type brokerVolume struct {
	ID     int32  `json:"id"`
	Source string `json:"source"`
	// BytesIn is absent when it is not known: no agent, and no rate read.
	BytesIn          *float64 `json:"bytes_in,omitempty"`
	BytesInEstimated bool     `json:"bytes_in_estimated,omitempty"`
	// BytesInPartial says that a partition the broker leads is written to and left out of the estimate (a compacted topic, or
	// a size not known), so BytesIn is a floor.
	BytesInPartial bool     `json:"bytes_in_partial,omitempty"`
	BytesOut       *float64 `json:"bytes_out,omitempty"`
	// MsgsIn is the messages per second taken in: the agent's when it answers, else the sum of the rates of the
	// partitions the broker leads (estimated). Absent when neither is known.
	MsgsIn          *float64 `json:"msgs_in,omitempty"`
	MsgsInEstimated bool     `json:"msgs_in_estimated,omitempty"`
	// MsgsInPartial says that a partition the broker leads has no rate at all, so MsgsIn is a floor.
	MsgsInPartial bool `json:"msgs_in_partial,omitempty"`
	// Usual is the usual of the bytes in and out at this hour (usual_pass.go); absent for a broker without an agent
	// and until the first reading of the series is there.
	Usual *BrokerUsual `json:"usual,omitempty"`
	// Since is when the agent that does not answer went silent (ms).
	Since int64 `json:"since,omitempty"`
}

// partitionBytes is the bytes per second of a partition that takes in msgs messages per second: the size of its biggest
// replica over the messages its log holds. False when it has no rate, no size or no log read: a start not read, the request
// having failed, would count every message since the first as held. The one calculation of the brokers, where
// meanSizeOf weighs the topic.
func partitionBytes(msgs float64, off *source.OffsetsSample, topic string, id int32, size int64) (float64, bool) {
	start, ok := off.Start[topic][id]
	held := off.End[topic][id] - start
	if msgs <= 0 || !ok || held <= 0 || size <= 0 {
		return 0, false
	}
	return msgs * float64(size) / float64(held), true
}

// leaderBytes estimates the bytes per second written to the partitions each broker leads, from the messages per
// second of each partition, the size of its biggest replica and the messages its log holds, as estimate does for
// the placement. A compacted topic is left out: its offsets go on counting what compaction removed. A broker that
// leads nothing is there at 0.
func leaderBytes(topo *source.Topology, off *source.OffsetsSample, rates map[string]float64) (out map[int32]float64, partial map[int32]bool) {
	sizes := replicaSizes(topo, nil)
	out = make(map[int32]float64, len(topo.Brokers))
	partial = map[int32]bool{}
	for _, b := range topo.Brokers {
		out[b.ID] = 0
	}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		compacted := hasCompaction(tp) || tp.RemoteStorage // tiered storage: the offsets count what the remote tier holds, the sizes do not
		for _, p := range tp.Partitions {
			if p.Leader < 0 {
				continue
			}
			msgs := rates[source.PartitionKey(tp.Name, p.ID)]
			if compacted {
				if msgs > 0 {
					partial[p.Leader] = true
				}
				continue
			}
			bytes, ok := partitionBytes(msgs, off, tp.Name, p.ID, sizes[source.PartitionRef{Topic: tp.Name, Partition: p.ID}])
			if !ok {
				if msgs > 0 {
					partial[p.Leader] = true
				}
				continue
			}
			out[p.Leader] += bytes
		}
	}
	return out, partial
}

// leaderMessages sums the messages per second of the partitions each broker leads. A compacted topic counts: its
// offsets count the messages written, whatever compaction removes later. A broker that leads a partition with no rate
// is partial: its sum is a floor.
func leaderMessages(topo *source.Topology, rates map[string]float64) (out map[int32]float64, partial map[int32]bool) {
	out = make(map[int32]float64, len(topo.Brokers))
	partial = map[int32]bool{}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		for _, p := range tp.Partitions {
			if p.Leader < 0 {
				continue
			}
			r, ok := rates[source.PartitionKey(tp.Name, p.ID)]
			if !ok {
				partial[p.Leader] = true
			}
			out[p.Leader] += r
		}
	}
	return out, partial
}

// presentRates gives the messages per second of each partition of the topology as the screens say them now: the pace of
// the last readings the snapshot holds (the same window as the lists), and for a partition without one the 95th
// percentile over 24 hours, a typical rate, never 0 for a rate that nobody measured. A partition with neither is absent.
func presentRates(topo *source.Topology, snap *collector.Snapshot, typical map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(typical))
	rate, _ := snap.SpeedsOfMany()
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		for _, p := range tp.Partitions {
			key := source.PartitionKey(tp.Name, p.ID)
			if r, ok := rate(tp.Name, p.ID); ok {
				out[key] = r
			} else if r, ok := typical[key]; ok {
				out[key] = r
			}
		}
	}
	return out
}

// volumeMemo is the estimate of the bytes and of the messages per second taken in by each broker, made for a topology.
type volumeMemo struct {
	topo            *source.Topology
	off             *source.OffsetsSample
	bytes, messages map[int32]float64
	bytesPartial    map[int32]bool
	messagesPartial map[int32]bool
}

// leaderEstimates gives the estimated bytes and messages per second taken in by each broker, from the present rates of
// the partitions (presentRates), and the brokers whose sum is a floor. They are made once per reading of the offsets, for
// the topology they were made with. The maps are shared: read only.
func (c *Cluster) leaderEstimates(ctx context.Context, topo *source.Topology, off *source.OffsetsSample, snap *collector.Snapshot) (v *volumeMemo, err error) {
	m := &c.rates
	m.mu.Lock()
	defer m.mu.Unlock()
	typical, err := c.messageRatesLocked(ctx, off.At/1000)
	if err != nil {
		return nil, err
	}
	if m.vol == nil || m.vol.topo != topo || m.vol.off != off {
		rates := presentRates(topo, snap, typical)
		v := &volumeMemo{topo: topo, off: off}
		v.bytes, v.bytesPartial = leaderBytes(topo, off, rates)
		v.messages, v.messagesPartial = leaderMessages(topo, rates)
		m.vol = v
	}
	return m.vol, nil
}

func (v *volumeMemo) bytesOf(id int32) (float64, bool) {
	if v == nil {
		return 0, false
	}
	x, ok := v.bytes[id]
	return x, ok
}

func (v *volumeMemo) messagesOf(id int32) (float64, bool) {
	if v == nil {
		return 0, false
	}
	x, ok := v.messages[id]
	return x, ok
}

// brokerVolumes gives the bytes per second of each broker of the latest reading; none when the reading has
// no offsets to estimate from and no agent answers.
func (c *Cluster) brokerVolumes(ctx context.Context, topo *source.Topology, off *source.OffsetsSample, snap *collector.Snapshot) []brokerVolume {
	var est *volumeMemo
	if off != nil {
		var err error
		if est, err = c.leaderEstimates(ctx, topo, off, snap); err != nil {
			c.log.Warn("brokers: the rates of the partitions could not be read", "cluster", c.Cfg.ID, "err", err)
		}
	}
	agents := map[int32]struct {
		ok, down bool
		in, out  *float64
		msgs     *float64
		since    int64
	}{}
	now := c.clk.Now().UnixMilli()
	for _, a := range c.coll.Agents().Brokers {
		n, err := strconv.Atoi(a.Name)
		if err != nil {
			continue
		}
		id := int32(n)
		e := agents[id]
		switch {
		case presentValue(a.OK, a.ValuesAt, now):
			e.ok = true
			if v, has := a.Values[brokermetrics.BytesIn]; has {
				e.in = &v
			}
			if v, has := a.Values[brokermetrics.BytesOut]; has {
				e.out = &v
			}
			if v, has := a.Values[brokermetrics.MessagesIn]; has {
				e.msgs = &v
			}
		case a.OK: // answered, with nothing of now: not measured since its last reading
			e.down, e.since = true, a.ValuesAt
		case a.Tried:
			e.down, e.since = true, a.Since
		}
		agents[id] = e
	}
	out := make([]brokerVolume, 0, len(topo.Brokers))
	for _, b := range topo.Brokers {
		a := agents[b.ID]
		v := brokerVolume{ID: b.ID, Source: volumeNone}
		switch {
		case a.ok:
			v.Source, v.BytesIn, v.BytesOut, v.MsgsIn = volumeAgent, a.in, a.out, a.msgs
		case a.down:
			v.Source, v.Since = volumeAgentDown, a.since
		}
		if v.BytesIn == nil {
			if e, ok := est.bytesOf(b.ID); ok {
				v.BytesIn, v.BytesInEstimated, v.BytesInPartial = &e, true, est.bytesPartial[b.ID]
			}
		}
		if v.MsgsIn == nil {
			if m, ok := est.messagesOf(b.ID); ok {
				v.MsgsIn, v.MsgsInEstimated, v.MsgsInPartial = &m, true, est.messagesPartial[b.ID]
			}
		}
		out = append(out, v)
	}
	return out
}
