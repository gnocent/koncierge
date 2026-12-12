package diag

import (
	"slices"

	"koncierge/internal/source"
)

// PartitionLoad is the weight of one partition: what it holds, what passes through it, where it is led.
// A field that the caller could not measure is -1.
type PartitionLoad struct {
	Topic     string
	Partition int32
	Leader    int32   // -1 without a leader
	Replicas  []int32 // in the order of the assignment: Replicas[0] is the preferred leader
	Size      int64   // bytes of its largest replica
	MsgIn     float64 // messages written per second
	BytesIn   float64 // bytes written per second: MsgIn times the mean size of a message of its topic (an estimate)
	MsgOut    float64 // messages read per second, summed over the groups that read it
	Lag       int64   // lag summed over the groups that read it
}

// LoadInputs are what the caller measured, over the window it chose (C3: a mean over 24 hours; A2: between two readings).
type LoadInputs struct {
	Sizes map[source.PartitionRef]int64               // the largest replica of each partition
	In    func(topic string, p int32) (float64, bool) // messages written per second
	Out   func(topic string, p int32) (float64, bool) // messages read per second, groups summed
	Lag   func(topic string, p int32) (int64, bool)   // lag, groups summed
	Mean  func(topic string) (int64, bool)            // mean size of a message, bytes
}

// PartitionLoads gives the load of every partition of the topics that keep selects (nil: all), in one pass.
func PartitionLoads(t *source.Topology, in LoadInputs, keep func(topic string) bool) []PartitionLoad {
	if t == nil {
		return nil
	}
	var out []PartitionLoad
	for _, tp := range t.Topics {
		if keep != nil && !keep(tp.Name) {
			continue
		}
		mean := int64(-1)
		if in.Mean != nil {
			if m, ok := in.Mean(tp.Name); ok {
				mean = m
			}
		}
		for _, p := range tp.Partitions {
			l := PartitionLoad{Topic: tp.Name, Partition: p.ID, Leader: p.Leader, Replicas: p.Replicas, Size: -1, MsgIn: -1, BytesIn: -1, MsgOut: -1, Lag: -1}
			if p.Leader < 0 {
				l.Leader = -1
			}
			if s, ok := in.Sizes[source.PartitionRef{Topic: tp.Name, Partition: p.ID}]; ok {
				l.Size = s
			}
			if in.In != nil {
				if v, ok := in.In(tp.Name, p.ID); ok {
					l.MsgIn = v
					switch {
					case v == 0:
						l.BytesIn = 0 // nothing written: no bytes, whatever the size of a message
					case mean >= 0:
						l.BytesIn = v * float64(mean)
					}
				}
			}
			if in.Out != nil {
				if v, ok := in.Out(tp.Name, p.ID); ok {
					l.MsgOut = v
				}
			}
			if in.Lag != nil {
				if v, ok := in.Lag(tp.Name, p.ID); ok {
					l.Lag = v
				}
			}
			out = append(out, l)
		}
	}
	return out
}

// Skew is the highest of values over their median, with the index of the highest; ok is false with fewer than
// two values or a median of zero.
func Skew(values []float64) (ratio float64, top int, ok bool) {
	if len(values) < 2 {
		return 0, 0, false
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	n := len(sorted)
	median := sorted[n/2]
	if n%2 == 0 {
		median = (sorted[n/2-1] + sorted[n/2]) / 2
	}
	if median == 0 {
		return 0, 0, false
	}
	for i, v := range values {
		if v > values[top] {
			top = i
		}
	}
	return values[top] / median, top, true
}

// FairShare is the share of one broker when n things spread evenly over brokers: ⌈n ÷ brokers⌉, at least 1.
func FairShare(n, brokers int) int {
	if brokers < 1 {
		brokers = 1
	}
	return max((n+brokers-1)/brokers, 1)
}
