package diag

import (
	"math"
	"sort"
)

// BrokerReading is the figure of one broker for one measure (replicas, leaders, a share of disk, bytes per second...).
// Value is nil when the broker has none: an unknown figure is never 0.
type BrokerReading struct {
	ID     int32
	Online bool
	Value  *float64
}

// BrokerGap is a reading with its gap to the mean of the brokers online. Gap is a fraction (0.8 is +80 %); nil when there is none to say.
type BrokerGap struct {
	ID     int32    `json:"id"`
	Online bool     `json:"online"`
	Value  *float64 `json:"value,omitempty"`
	Gap    *float64 `json:"gap,omitempty"`
}

// Spread is what Deviation says of a measure: the mean, the lowest and the highest of the brokers online that have a figure.
// They are nil when none has.
type Spread struct {
	Online  int         `json:"online"`
	Mean    *float64    `json:"mean,omitempty"`
	Min     *float64    `json:"min,omitempty"`
	Max     *float64    `json:"max,omitempty"`
	Brokers []BrokerGap `json:"brokers"`
}

// Deviation gives, for each broker, how far its figure is from the mean of the brokers online that have one (the page of the
// spread of the overview and list_brokers say the same). A broker lost or without a figure is not in the mean and has no gap; with
// a single broker counted there is no gap (nothing to differ from); with a mean of zero there is no percentage either (the values
// stand alone). The brokers come back in the order they were given.
func Deviation(in []BrokerReading) Spread {
	out := Spread{Brokers: make([]BrokerGap, 0, len(in))}
	var sum float64
	for _, r := range in {
		if !r.Online || r.Value == nil {
			continue
		}
		v := *r.Value
		sum += v
		out.Online++
		if out.Min == nil || v < *out.Min {
			out.Min = ptr(v)
		}
		if out.Max == nil || v > *out.Max {
			out.Max = ptr(v)
		}
	}
	if out.Online > 0 {
		out.Mean = ptr(sum / float64(out.Online))
	}
	for _, r := range in {
		g := BrokerGap{ID: r.ID, Online: r.Online, Value: r.Value}
		if r.Online && r.Value != nil && out.Online >= 2 && *out.Mean > 0 {
			g.Gap = ptr(*r.Value / *out.Mean - 1)
		}
		out.Brokers = append(out.Brokers, g)
	}
	return out
}

// ByGap sorts brokers from the widest gap, up or down, to the narrowest; those with no gap come last, by id.
func ByGap(bs []BrokerGap) {
	sort.SliceStable(bs, func(i, j int) bool {
		a, b := bs[i], bs[j]
		if (a.Gap == nil) != (b.Gap == nil) {
			return a.Gap != nil
		}
		if a.Gap != nil && math.Abs(*a.Gap) != math.Abs(*b.Gap) {
			return math.Abs(*a.Gap) > math.Abs(*b.Gap)
		}
		return a.ID < b.ID
	})
}

func ptr(v float64) *float64 { return &v }
