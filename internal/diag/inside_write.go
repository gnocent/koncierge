package diag

import (
	"cmp"
	"slices"
)

// WriteTopic is what a broker receives of a topic as a leader: the rate of the partitions it leads and its share of what the broker
// receives.
type WriteTopic struct {
	Topic       string  `json:"topic"`
	Led         int     `json:"led"`
	LedBefore   int     `json:"led_before"`
	Rate        float64 `json:"rate"`
	RateBefore  float64 `json:"rate_before"`
	Share       float64 `json:"share"`
	ShareBefore float64 `json:"share_before"`
	// Unknown counts the partitions led whose rate is not measured (a compacted topic in bytes, no reading): Rate counts the others.
	Unknown int `json:"unknown,omitempty"`
	// Change is one of the Inside* constants; LedArrived says that the broker became leader of partitions of a topic it already held.
	Change     string `json:"change,omitempty"`
	LedArrived bool   `json:"led_arrived,omitempty"`
}

// WriteRow is one partition led by the broker.
type WriteRow struct {
	Topic     string  `json:"topic"`
	Partition int32   `json:"partition"`
	Rate      float64 `json:"rate"`
	Known     bool    `json:"known"`
	Share     float64 `json:"share"`
}

// Write is the write that a broker receives, by topic.
type Write struct {
	Topics      []WriteTopic `json:"topics"`
	Rows        []WriteRow   `json:"-"`
	Total       float64      `json:"total"`
	TotalBefore float64      `json:"total_before"`
	// Unknown counts the partitions led, now or at the date compared to, whose rate at that date is not measured: the totals miss them.
	Unknown int `json:"unknown,omitempty"`
}

// BrokerWrite sums, topic by topic, the write of the partitions that broker id leads (msg/s, or bytes/s when bytes is true), and
// compares it with then (nil: no comparison). A partition without a measure is counted unknown, never 0.
func BrokerWrite(now, then []PartitionLoad, id int32, bytes bool, compare bool) Write {
	rate := func(l PartitionLoad) (float64, bool) {
		v := l.MsgIn
		if bytes {
			v = l.BytesIn
		}
		return v, v >= 0
	}
	by := map[string]*WriteTopic{}
	topic := func(name string) *WriteTopic {
		if by[name] == nil {
			by[name] = &WriteTopic{Topic: name}
		}
		return by[name]
	}
	var out Write
	unknown := map[string]map[int32]bool{}
	miss := func(l PartitionLoad) {
		if unknown[l.Topic] == nil {
			unknown[l.Topic] = map[int32]bool{}
		}
		if !unknown[l.Topic][l.Partition] {
			unknown[l.Topic][l.Partition] = true
			out.Unknown++
		}
	}
	held := map[string]bool{} // topics of which the broker held a replica before
	for _, l := range then {
		if slices.Contains(l.Replicas, id) {
			held[l.Topic] = true
		}
	}
	for _, l := range now {
		if l.Leader != id {
			continue
		}
		t := topic(l.Topic)
		t.Led++
		v, ok := rate(l)
		out.Rows = append(out.Rows, WriteRow{Topic: l.Topic, Partition: l.Partition, Rate: max(v, 0), Known: ok})
		if !ok {
			t.Unknown++
			miss(l)
			continue
		}
		t.Rate += v
		out.Total += v
	}
	for _, l := range then {
		if l.Leader != id {
			continue
		}
		t := topic(l.Topic)
		t.LedBefore++
		if v, ok := rate(l); ok {
			t.RateBefore += v
			out.TotalBefore += v
		} else {
			miss(l)
		}
	}
	for i := range out.Rows {
		if out.Total > 0 {
			out.Rows[i].Share = out.Rows[i].Rate / out.Total * 100
		}
	}
	slices.SortFunc(out.Rows, func(a, b WriteRow) int {
		return cmp.Or(cmp.Compare(b.Rate, a.Rate), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	for _, t := range by {
		if out.Total > 0 {
			t.Share = t.Rate / out.Total * 100
		}
		if out.TotalBefore > 0 {
			t.ShareBefore = t.RateBefore / out.TotalBefore * 100
		}
		if compare {
			switch {
			case t.Led > 0 && !held[t.Topic]:
				t.Change = InsideArrived
			case t.Led == 0 && t.LedBefore > 0:
				t.Change = InsideGone
			case t.Share-t.ShareBefore >= ShareMovePoints:
				t.Change = InsideGrew
			case t.ShareBefore-t.Share >= ShareMovePoints:
				t.Change = InsideShrank
			}
			t.LedArrived = t.Led > 0 && t.LedBefore == 0 && held[t.Topic]
		}
		out.Topics = append(out.Topics, *t)
	}
	slices.SortFunc(out.Topics, func(a, b WriteTopic) int {
		return cmp.Or(cmp.Compare(b.Rate, a.Rate), cmp.Compare(a.Topic, b.Topic))
	})
	return out
}
