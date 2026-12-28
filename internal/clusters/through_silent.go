package clusters

import (
	"context"
	"math"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/source"
)

// What silent brokers take from a column of what is written of a topic.
const (
	lackSome uint8 = 1 // some of its partitions: a minimum
	lackAll  uint8 = 2 // all of them, or the return of one, whose column takes all that was kept: not known
)

// silentCols says, by column, when a broker was silent and when it came back.
type silentCols struct{ silent, back []bool }

type brokersSilent map[int32]*silentCols

// silentOver reads the silences of the brokers over the columns of [from, to] (ms), from the history and the view. The
// ends of the partitions that a silent broker leads are not read: their sum stays short, then takes it all at once in
// one of the two slices around the capture that hears the broker again.
func (c *Cluster) silentOver(ctx context.Context, v *view, from, to int64, cols int) (brokersSilent, error) {
	spans, err := c.hist.StaleSpans(ctx, from, min(to, v.At))
	if err != nil {
		return nil, err
	}
	// The offsets may say a silence before a capture of the topology does.
	for id, s := range v.stale() {
		if n := len(spans[id]); n == 0 || spans[id][n-1][1] != math.MaxInt64 {
			spans[id] = append(spans[id], [2]int64{s.Since, math.MaxInt64})
		}
	}
	slice := (time.Duration(collector.StepAgg) * time.Second).Milliseconds()
	out := brokersSilent{}
	for id, list := range spans {
		s := &silentCols{silent: make([]bool, cols), back: make([]bool, cols)}
		for i := range cols {
			a, b := from+(to-from)*int64(i)/int64(cols), from+(to-from)*int64(i+1)/int64(cols)
			for _, span := range list {
				s.silent[i] = s.silent[i] || a < span[1] && b > span[0]
				if span[1] != math.MaxInt64 {
					at := span[1] - span[1]%slice
					s.back[i] = s.back[i] || a < at+slice && b > at-slice
				}
			}
		}
		out[id] = s
	}
	return out, nil
}

// over says what the silences take from each column of a topic, nil when they take nothing, and whether a broker that
// leads it came back within the last hour.
func (s brokersSilent) over(tp *source.Topic, led ledPast, from, to int64, cols int) (lack []uint8, returned bool) {
	if len(s) == 0 {
		return nil, false
	}
	quiet := make([]int, cols) // partitions led by a silent broker
	back := make([]bool, cols)
	held := make([]float64, cols)
	for _, p := range tp.Partitions {
		key := source.PartitionKey(tp.Name, p.ID)
		lacked := make([]bool, cols)
		for id, b := range s {
			clear(held)
			led.add(held, key, p.Leader, 1, map[int32]bool{id: true}, from, to)
			for i := range held {
				if held[i] > 0 {
					lacked[i] = lacked[i] || b.silent[i]
					back[i] = back[i] || b.back[i]
				}
			}
		}
		for i := range lacked {
			if lacked[i] {
				quiet[i]++
			}
		}
	}
	for i := range cols {
		var x uint8
		switch {
		case back[i] || quiet[i] > 0 && quiet[i] == len(tp.Partitions):
			x = lackAll
		case quiet[i] > 0:
			x = lackSome
		default:
			continue
		}
		if lack == nil {
			lack = make([]uint8, cols)
		}
		lack[i] = x
		returned = returned || back[i] && i >= cols-lastHour(from, to, cols)
	}
	return lack, returned
}
