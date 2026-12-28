package clusters

import (
	"context"
	"strconv"
)

// byteRate is a rate in bytes per second; Estimated says that it comes from the ends of the partitions and the
// positions of the groups (broker_est), not from the agent of the broker.
type byteRate struct {
	Value     float64
	Estimated bool
	Partial   bool // messages of unknown size are left out of the estimate
}

// brokerTraffic is what a broker takes in, gives out and copies as a follower; nil is not measured, never zero.
// CopiedIn is always estimated, and leaves the reassignments out. An estimate of messages of unknown size only is nil.
type brokerTraffic struct {
	In, Out, CopiedIn *byteRate
}

// trafficOf is the traffic of the listed brokers at the date of the view, from one source for every screen: the agent
// while it answers, the estimate otherwise. Out is absent without an agent on a broker whose consumers may read
// another copy than the leader's, or whose configuration was never read: broker_est writes nothing for it then.
func (h *handlers) trafficOf(ctx context.Context, c *Cluster, v *view) (map[int32]brokerTraffic, error) {
	to := v.At / 1000
	if v.Live {
		to = h.reg.clk.Now().Unix()
	}
	var keys []string
	for _, b := range v.Topology.Brokers {
		id := strconv.Itoa(int(b.ID))
		keys = append(keys, id+"|bytes_in", id+"|bytes_out", id+"|bytes_replicated")
	}
	rates, err := h.rateNow(ctx, c, keys, to, !v.Live)
	if err != nil {
		return nil, err
	}
	out := make(map[int32]brokerTraffic, len(v.Topology.Brokers))
	for _, b := range v.Topology.Brokers {
		id := strconv.Itoa(int(b.ID))
		out[b.ID] = brokerTraffic{In: rates[id+"|bytes_in"], Out: rates[id+"|bytes_out"], CopiedIn: rates[id+"|bytes_replicated"]}
	}
	return out, nil
}
