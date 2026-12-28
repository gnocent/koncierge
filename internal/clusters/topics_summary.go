package clusters

// topicsSummary adds up the topics that the filters keep, whatever the state asked and the page served. A figure that
// nothing measured is absent: the sizes and the partitioning at a past date, a rate that no topic has.
type topicsSummary struct {
	Total  int            `json:"total"`
	States map[string]int `json:"states"`
	// Late counts the topics read late, those in a replication state included.
	Late  int    `json:"late"`
	Bytes *int64 `json:"bytes,omitempty"`
	// BytesPartial says that a replica of some topic gave no size or a kept one, so Bytes is a floor.
	BytesPartial bool     `json:"bytes_partial,omitempty"`
	Rate         *float64 `json:"rate,omitempty"`
	BytesRate    *float64 `json:"bytes_rate,omitempty"`
	// BytesRatePartial says that a topic whose rate is not 0 or not known has no mean size (or is compacted), so BytesRate is a floor.
	BytesRatePartial bool `json:"bytes_rate_partial,omitempty"`
	// RatePartial says that what is produced into some topic is not measured: Rate, when there, is a floor.
	RatePartial bool `json:"rate_partial,omitempty"`
	// HiddenRate and HiddenBytes are what the technical topics that the nature left out add to Rate and Bytes: the whole
	// of the cluster is Rate + HiddenRate. Absent when none is hidden or nothing is measured.
	HiddenRate       *float64 `json:"hidden_rate,omitempty"`
	HiddenBytes      *int64   `json:"hidden_bytes,omitempty"`
	Read             *float64 `json:"read,omitempty"`
	ReadPartial      bool     `json:"read_partial,omitempty"`
	Partitions       int      `json:"partitions"`
	FaultyPartitions int      `json:"faulty_partitions"`
	AtRisk           int      `json:"at_risk"`
	// Groups is the number of distinct consumer groups that read them.
	Groups int `json:"groups"`
	// Cause is the consumer group at fault on the most topics read late, Stopped the one that nobody reads in on the most.
	Cause   *groupTopicsOut  `json:"cause,omitempty"`
	Stopped *groupTopicsOut  `json:"stopped,omitempty"`
	Split   *topicsSplitSums `json:"split,omitempty"`

	groups, bad, stopped map[string]int
}

type groupTopicsOut struct {
	Group  string `json:"group"`
	Topics int    `json:"topics"`
}

type topicsSplitSums struct {
	Under        int `json:"under"`
	Over         int `json:"over"`
	Concentrated int `json:"concentrated"`
	Rule         int `json:"rule"`
	Unknown      int `json:"unknown"`
}

// newTopicsSummary starts a summary; sizes and split say whether the view has them.
func newTopicsSummary(sizes, split bool) *topicsSummary {
	s := &topicsSummary{States: map[string]int{}, groups: map[string]int{}, bad: map[string]int{}, stopped: map[string]int{}}
	if sizes {
		s.Bytes = new(int64)
	}
	if split {
		s.Split = &topicsSplitSums{}
	}
	return s
}

// add counts one row; rated says that its rate was measured.
func (s *topicsSummary) add(o *topicOut, rated bool) {
	s.Total++
	s.States[o.State]++
	s.Partitions += o.Partitions
	s.FaultyPartitions += o.Offline + max(o.UnderReplicated, o.UnderMinISR)
	if s.Bytes != nil {
		*s.Bytes += orZero(o.Bytes)
		s.BytesPartial = s.BytesPartial || o.SizePartial
		addMeasured(&s.BytesRate, o.BytesRate)
		s.BytesRatePartial = s.BytesRatePartial || (o.BytesRate == nil && (!rated || o.Rate == nil || *o.Rate != 0))
	}
	if rated {
		addMeasured(&s.Rate, o.Rate)
	}
	s.RatePartial = s.RatePartial || !rated || o.RatePartial
	addMeasured(&s.Read, o.Read)
	s.ReadPartial = s.ReadPartial || o.ReadPartial
	if o.AtRisk {
		s.AtRisk++
	}
	for _, g := range o.status.Groups {
		s.groups[g]++
	}
	for _, g := range o.status.Stopped {
		s.stopped[g]++
	}
	if o.status.Late {
		s.Late++
		for _, g := range o.status.Bad {
			s.bad[g]++
		}
	}
	if s.Split != nil {
		switch o.Split {
		case "under":
			s.Split.Under++
		case "over":
			s.Split.Over++
		case "unknown":
			s.Split.Unknown++
		}
		if o.Concentrated {
			s.Split.Concentrated++
		}
		if o.RuleBroken > 0 {
			s.Split.Rule++
		}
	}
}

// hide counts a topic left out by the nature: it adds to the whole of the cluster, not to the figures of the list.
func (s *topicsSummary) hide(o *topicOut, rated bool) {
	if rated {
		addMeasured(&s.HiddenRate, o.Rate)
	}
	if s.Bytes != nil && o.Bytes != nil {
		if s.HiddenBytes == nil {
			s.HiddenBytes = new(int64)
		}
		*s.HiddenBytes += *o.Bytes
	}
}

func (s *topicsSummary) done() *topicsSummary {
	s.Groups = len(s.groups)
	s.Cause, s.Stopped = mostTopics(s.bad), mostTopics(s.stopped)
	return s
}

// addMeasured adds v to a sum that stays absent until something is measured.
func addMeasured(sum **float64, v *float64) {
	if v == nil {
		return
	}
	if *sum == nil {
		*sum = new(float64)
	}
	**sum += *v
}

// mostTopics is the group counted on the most topics, the first by name on a tie; nil for none.
func mostTopics(topics map[string]int) *groupTopicsOut {
	var out *groupTopicsOut
	for g, n := range topics {
		if out == nil || n > out.Topics || n == out.Topics && g < out.Group {
			out = &groupTopicsOut{g, n}
		}
	}
	return out
}
