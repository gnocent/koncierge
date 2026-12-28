package clusters

import (
	"cmp"
	"net/http"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// timelineRanges are the spans an axis of time may cover, in seconds; a day when
// none is asked. The partitions are kept 72 h at their fine step: beyond, the axis
// is empty and DataFrom says where the data begin.
var timelineRanges = map[string]int64{"1h": 3600, "6h": 6 * 3600, "24h": 24 * 3600, "72h": 72 * 3600, "7d": 7 * 24 * 3600, "15d": 15 * 24 * 3600}

// timelineSteps is how many steps an axis of time holds at most, and holds when
// `steps` does not say otherwise: the storage step rounds the step up, so that a
// step is a whole number of readings.
const timelineSteps = 240

// noReading marks a step of the axis in which the partition was not read.
const noReading = -1

// timelineProduced follows the messages one partition produced, step by step.
type timelineProduced struct {
	steps []int64
	// lastT and lastV are the last reading used, a baseline to the first step
	// when it dates from before the axis.
	lastT, lastV int64
	seen         bool
	// first is the date of the first reading met, in seconds.
	first int64
}

// add counts a reading of the end of the partition, in time order. A reading
// already counted (the block in progress repeats the ones stored) is skipped. The
// messages produced since the last reading go to the step of this one, none of
// them when the end went back (that is another log, not a negative production) or when the
// last reading is more than a step older (a gap in the collection).
func (p *timelineProduced) add(t, v, from, step int64) {
	if p.seen && t <= p.lastT {
		return
	}
	if !p.seen {
		p.first = t
	}
	// A reading that follows the last by more than a step is a new baseline: what was
	// produced meanwhile cannot be told apart from a burst, and the steps in between stay unread.
	if p.seen && t > from && t-p.lastT <= step {
		i := (t - from - 1) / step
		if p.steps[i] == noReading {
			p.steps[i] = 0
		}
		p.steps[i] += max(v-p.lastV, 0)
	}
	p.lastT, p.lastV, p.seen = t, v, true
}

// timelineCommit dates the message a group is about to read on a partition, Unix
// ms: Since is null when nothing remembered is older than it.
type timelineCommit struct {
	Since *int64 `json:"since"`
	Until int64  `json:"until"`
}

// timelineItem is one partition of the axis of time.
type timelineItem struct {
	Partition int32 `json:"partition"`
	// Produced is the messages produced in each step, -1 where the partition was
	// not read.
	Produced []int64 `json:"produced"`
	// Commit is set when a group is asked for: null when the group does not
	// commit the partition.
	Commit any `json:"commit,omitempty"`
}

// topicTimeline draws the partitions of a topic on a common axis of time that ends
// at the date of the view: what each produced in each step, and, for a group, the
// date of the message at its commit, bracketed by the end marks of the delay
// (no interpolation). DataFrom says where the data begin when the axis reaches
// further back than they do. A group is dated live only: the marks are those of
// the present. `steps` (1 to 240) sets the number of columns, so that an axis falls on
// the columns of a heatmap (a step that is not a whole number of readings is rounded up).
func (h *handlers) topicTimeline(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	name := cmp.Or(q.Get("range"), "24h")
	span, known := timelineRanges[name]
	if !known {
		h.s.Fail(w, r, api.BadRequest("range must be 1h, 6h, 24h, 72h, 7d or 15d"))
		return
	}
	steps := timelineSteps
	if raw := q.Get("steps"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > timelineSteps {
			h.s.Fail(w, r, api.BadRequest("steps must be a number from 1 to 240"))
			return
		}
		steps = n
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	tp := v.Topology.Topic(r.PathValue("name"))
	if tp == nil {
		h.s.Fail(w, r, api.NotFound("unknown topic"))
		return
	}
	to := v.At / 1000
	storage := int64(h.partitionStep(c, to-span))
	step := (span/int64(steps) + storage - 1) / storage * storage
	n := (span + step - 1) / step
	from := to - n*step

	parts := make(map[int32]*timelineProduced, len(tp.Partitions))
	for _, p := range tp.Partitions {
		steps := make([]int64, n)
		for i := range steps {
			steps[i] = noReading
		}
		parts[p.ID] = &timelineProduced{steps: steps}
	}
	prefix := source.PartitionKey(tp.Name, 0)
	prefix = prefix[:len(prefix)-1]
	var cur *timelineProduced
	var last string
	err := c.coll.EachBlockUnder(r.Context(), collector.KindEnd, prefix, int32(storage), from, to, func(key string, b series.Block) {
		// The blocks of a key come one after the other.
		if key != last || cur == nil {
			last, cur = key, nil
			if id, err := strconv.ParseInt(strings.TrimPrefix(key, prefix), 10, 32); err == nil {
				cur = parts[int32(id)]
			}
		}
		if cur == nil {
			return
		}
		for i, val := range b.Vals {
			if t := b.Start + int64(i)*int64(b.Step); val != series.Missing && t <= to {
				cur.add(t, val, from, step)
			}
		}
	})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}

	var brackets map[int32]collector.Bracket
	group := q.Get("group")
	// A share group has no commit to date.
	g := v.Topology.Group(group)
	if group != "" && v.Live && (g == nil || g.Type != "share") {
		brackets = c.coll.CommitDates(group, tp.Name)
	} else {
		group = ""
	}
	var dataFrom int64
	items := make([]timelineItem, 0, len(tp.Partitions))
	for _, p := range tp.Partitions {
		pr := parts[p.ID]
		if pr.seen && (dataFrom == 0 || max(pr.first, from) < dataFrom) {
			dataFrom = max(pr.first, from)
		}
		it := timelineItem{Partition: p.ID, Produced: pr.steps}
		if group != "" {
			it.Commit = (*timelineCommit)(nil)
			if b, ok := brackets[p.ID]; ok {
				commit := &timelineCommit{Until: b.Until}
				if !b.Open {
					commit.Since = &b.Since
				}
				it.Commit = commit
			}
		}
		items = append(items, it)
	}
	out := struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		From int64 `json:"from"`
		To   int64 `json:"to"`
		Step int64 `json:"step"`
		// DataFrom is the date of the first reading the axis holds, Unix ms: later
		// than From when the data do not reach that far; absent without any.
		DataFrom int64          `json:"data_from,omitempty"`
		Group    string         `json:"group,omitempty"`
		Items    []timelineItem `json:"items"`
	}{v.At, v.Live, from * 1000, to * 1000, step, dataFrom * 1000, group, items}
	api.WriteJSON(w, http.StatusOK, out)
}
