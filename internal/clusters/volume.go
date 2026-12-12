package clusters

import (
	"context"
	"strconv"

	"koncierge/internal/brokermetrics"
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
	BytesOut         *float64 `json:"bytes_out,omitempty"`
	// MsgsIn is the messages per second taken in: the agent's when it answers, else the sum of the rates of the
	// partitions the broker leads (estimated). Absent when neither is known.
	MsgsIn          *float64 `json:"msgs_in,omitempty"`
	MsgsInEstimated bool     `json:"msgs_in_estimated,omitempty"`
	// Usual is the usual of the bytes in and out at this hour (usual_pass.go); absent for a broker without an agent
	// and until the first reading of the series is there.
	Usual *BrokerUsual `json:"usual,omitempty"`
	// Since is when the agent that does not answer went silent (ms).
	Since int64 `json:"since,omitempty"`
}

// leaderBytes estimates the bytes per second written to the partitions each broker leads, from the messages per
// second of each partition, the size of its biggest replica and the messages its log holds, as estimate does for
// the placement. A compacted topic is left out: its offsets go on counting what compaction removed. A broker that
// leads nothing is there at 0.
func leaderBytes(topo *source.Topology, off *source.OffsetsSample, rates map[string]float64) map[int32]float64 {
	sizes := replicaSizes(topo, nil)
	out := make(map[int32]float64, len(topo.Brokers))
	for _, b := range topo.Brokers {
		out[b.ID] = 0
	}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if hasCompaction(tp) {
			continue
		}
		for _, p := range tp.Partitions {
			if p.Leader < 0 {
				continue
			}
			msgs := rates[source.PartitionKey(tp.Name, p.ID)]
			start, ok := off.Start[tp.Name][p.ID]
			held := off.End[tp.Name][p.ID] - start
			size := sizes[source.PartitionRef{Topic: tp.Name, Partition: p.ID}]
			if msgs <= 0 || !ok || held <= 0 || size <= 0 {
				continue
			}
			out[p.Leader] += msgs * float64(size) / float64(held)
		}
	}
	return out
}

// leaderMessages sums the messages per second of the partitions each broker leads. A compacted topic counts: its
// offsets count the messages written, whatever compaction removes later.
func leaderMessages(topo *source.Topology, rates map[string]float64) map[int32]float64 {
	out := make(map[int32]float64, len(topo.Brokers))
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		for _, p := range tp.Partitions {
			if p.Leader >= 0 {
				out[p.Leader] += rates[source.PartitionKey(tp.Name, p.ID)]
			}
		}
	}
	return out
}

// volumeMemo is the estimate of the bytes and of the messages per second taken in by each broker, made for a topology.
type volumeMemo struct {
	topo            *source.Topology
	bytes, messages map[int32]float64
}

// leaderEstimates gives the estimated bytes and messages per second taken in by each broker, from the rates of the
// partitions. They are made once for as long as those rates are kept (rateKept) and for the topology they were made
// with: the sizes and the ends of the latest reading move little in that time. The maps are shared: read only.
func (c *Cluster) leaderEstimates(ctx context.Context, topo *source.Topology, off *source.OffsetsSample) (bytes, messages map[int32]float64, err error) {
	m := &c.rates
	m.mu.Lock()
	defer m.mu.Unlock()
	rates, err := c.messageRatesLocked(ctx, off.At/1000)
	if err != nil {
		return nil, nil, err
	}
	if m.vol == nil || m.vol.topo != topo {
		m.vol = &volumeMemo{topo: topo, bytes: leaderBytes(topo, off, rates), messages: leaderMessages(topo, rates)}
	}
	return m.vol.bytes, m.vol.messages, nil
}

// brokerVolumes gives the bytes per second of each broker of the latest reading; none when the reading has
// no offsets to estimate from and no agent answers.
func (c *Cluster) brokerVolumes(ctx context.Context, topo *source.Topology, off *source.OffsetsSample) []brokerVolume {
	var estimate, messages map[int32]float64
	if off != nil {
		var err error
		if estimate, messages, err = c.leaderEstimates(ctx, topo, off); err != nil {
			c.log.Warn("brokers: the rates of the partitions could not be read", "cluster", c.Cfg.ID, "err", err)
		}
	}
	agents := map[int32]struct {
		ok, down bool
		in, out  *float64
		msgs     *float64
		since    int64
	}{}
	for _, a := range c.coll.Agents().Brokers {
		n, err := strconv.Atoi(a.Name)
		if err != nil {
			continue
		}
		id := int32(n)
		e := agents[id]
		switch {
		case a.OK:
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
			if e, ok := estimate[b.ID]; ok {
				v.BytesIn, v.BytesInEstimated = &e, true
			}
		}
		if v.MsgsIn == nil {
			if m, ok := messages[b.ID]; ok {
				v.MsgsIn, v.MsgsInEstimated = &m, true
			}
		}
		out = append(out, v)
	}
	return out
}
