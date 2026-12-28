package clusters

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

const (
	throughRows    = 5
	throughRowsMax = 100
	throughLeast   = 0.05
)

type throughHot struct {
	Partition int32   `json:"partition"`
	Rate      float64 `json:"rate"`
	Share     float64 `json:"share"`
}

// throughTopic is a line of the topics: one topic, or a family of them.
type throughTopic struct {
	Key        string     `json:"key"`
	Kind       string     `json:"kind"`
	Topics     int        `json:"topics,omitempty"`
	Led        int        `json:"led"`
	Partitions int        `json:"partitions"`
	Share      *float64   `json:"share,omitempty"`
	Partial    bool       `json:"partial,omitempty"`
	Written    []*float64 `json:"written"`
	Read       []*float64 `json:"read,omitempty"`
	Usual      []*float64 `json:"usual,omitempty"`
	// PartialCols are the columns where a silent broker leaves the values a minimum.
	PartialCols []int       `json:"partial_cols,omitempty"`
	Ratio       *float64    `json:"ratio,omitempty"`
	OddSince    int64       `json:"odd_since,omitempty"`
	Odd         *throughOdd `json:"odd,omitempty"`
	Hot         *throughHot `json:"hot,omitempty"`
	Unit        string      `json:"unit,omitempty"`

	members []*ledTopic
}

type throughOthers struct {
	N       int         `json:"n"`
	Odd     *throughOdd `json:"odd,omitempty"`
	Partial bool        `json:"partial,omitempty"`
	Written []*float64  `json:"written"`
	Read    []*float64  `json:"read,omitempty"`
	Usual   []*float64  `json:"usual,omitempty"`
	Ratio   *float64    `json:"ratio,omitempty"`
	// PartialCols are those of throughTopic.
	PartialCols []int `json:"partial_cols,omitempty"`

	members []*ledTopic
}

type throughTop struct {
	Topic string  `json:"topic"`
	Share float64 `json:"share"`
}

// throughFirst is the line that carries most, whether or not it is among the rows.
type throughFirst struct {
	Kind  string  `json:"kind"`
	Key   string  `json:"key"`
	Share float64 `json:"share"`
}

type throughTopics struct {
	Total    int    `json:"total"`
	Families int    `json:"families,omitempty"`
	Leaders  string `json:"leaders,omitempty"`
	Unsized  int    `json:"unsized,omitempty"`
	// OddPartial says that the ratios are only those of the lines kept by rate.
	OddPartial bool            `json:"odd_partial,omitempty"`
	First      *throughFirst   `json:"first,omitempty"`
	Rows       []*throughTopic `json:"rows"`
	Others     *throughOthers  `json:"others,omitempty"`
}

// ledTopic is a topic that the scope led over the window.
type ledTopic struct {
	name, family    string
	led, partitions int
	// part is, by column, the part of the topic that the scope led; size is the mean size of a message, 0 when unknown.
	part []float64
	size float64
	// written is what was written of it here, by column: bytes per second, messages per second without a size; nil
	// without a series. now is its mean over the last hour.
	written []*float64
	now     float64
	// whole is the messages per second of the whole topic over the last hour.
	whole float64
	// hot is the partition that takes most among those the scope leads now, two at least.
	hot *throughHot
	// usual is that of written; ratio and odd tell the whole topic against its usual.
	usual []*float64
	ratio *float64
	odd   bool
	// by is, for each broker of the scope that leads now, the part of the topic it leads.
	by map[int32]float64
	// lack says, by column, what silent brokers take from written; nil when none does. returned: one of them came back
	// within the last hour.
	lack     []uint8
	returned bool
}

// partitionWeights weighs the partitions of a topic by their mean rates over a day: one without a mean takes that of the
// others, and all weigh the same when nothing was written or read.
func partitionWeights(t *source.Topic, rates map[string]float64) []float64 {
	out := make([]float64, len(t.Partitions))
	sum, n := 0.0, 0
	for i, p := range t.Partitions {
		x, ok := rates[source.PartitionKey(t.Name, p.ID)]
		if !ok {
			out[i] = -1
			continue
		}
		out[i], sum, n = x, sum+x, n+1
	}
	for i := range out {
		switch {
		case sum <= 0:
			out[i] = 1
		case out[i] < 0:
			out[i] = sum / float64(n)
		}
	}
	return out
}

// lastHour is how many of the columns of [from, to] (ms) make the last hour, one at least.
func lastHour(from, to int64, cols int) int {
	return int(min(int64(cols), max(1, int64(cols)*time.Hour.Milliseconds()/(to-from))))
}

// meanLast is the mean of the values measured among the last n.
func meanLast(values []*float64, n int) (float64, bool) {
	sum, count := 0.0, 0
	for _, x := range values[max(0, len(values)-n):] {
		if x != nil {
			sum, count = sum+*x, count+1
		}
	}
	if count == 0 {
		return 0, false
	}
	return sum / float64(count), true
}

// sumSeries adds series up, column by column; a column that none measured is nil.
func sumSeries(cols int, all [][]*float64) []*float64 {
	out := make([]*float64, cols)
	for i := range out {
		total, counted := 0.0, false
		for _, values := range all {
			if values != nil && values[i] != nil {
				total, counted = total+*values[i], true
			}
		}
		if counted {
			shortRate(&total)
			out[i] = &total
		}
	}
	return out
}

// hotOf is the partition that takes most among those of a topic that the brokers of in lead, two at least, from the
// measured rates only: nil when none of them has one over 0.
func hotOf(t *source.Topic, rates map[string]float64, in map[int32]bool) *throughHot {
	weights := partitionWeights(t, rates)
	led, held := 0, 0.0
	var hot *throughHot
	for i, p := range t.Partitions {
		if !in[p.Leader] {
			continue
		}
		led, held = led+1, held+weights[i]
		if x := rates[source.PartitionKey(t.Name, p.ID)]; x > 0 && (hot == nil || x > hot.Rate) {
			hot = &throughHot{Partition: p.ID, Rate: x}
		}
	}
	if led < 2 || hot == nil {
		return nil
	}
	hot.Share = hot.Rate / held
	shortRate(&hot.Rate)
	shortRate(&hot.Share)
	return hot
}

// shortCols are the columns of a sum that a silent broker leaves short of one of its topics.
func shortCols(sum []*float64, members []*ledTopic) []int {
	var out []int
	for i, x := range sum {
		if x != nil && slices.ContainsFunc(members, func(t *ledTopic) bool { return t.lack != nil && t.lack[i] != 0 }) {
			out = append(out, i)
		}
	}
	return out
}

// topicSum adds up the topics of a line; partial says that one lacks a series or a size, and is left out.
func topicSum(cols int, members []*ledTopic) (written []*float64, partial bool) {
	var all [][]*float64
	for _, t := range members {
		if t.size == 0 || t.written == nil {
			partial = true
			continue
		}
		all = append(all, t.written)
	}
	return sumSeries(cols, all), partial
}

// ledTopics gives the topics that the brokers of in led over [from, to] (ms), with what was written of each here: the
// messages of the topic times the part of it that they led, times the size of a message. known is false when the leaders
// of the view stand for the whole window.
func (h *handlers) ledTopics(ctx context.Context, c *Cluster, v *view, in map[int32]bool, from, to int64, cols int, past bool) (out []*ledTopic, known bool, err error) {
	led, err := c.ledOver(ctx, v, from, to, cols)
	if err != nil {
		return nil, false, err
	}
	// The weights are those of today, whatever the date of the view: one reading of the day for all.
	var rates map[string]float64
	if off := c.coll.Latest().Offsets; off != nil {
		if rates, err = c.writeRates(ctx, off.At/1000); err != nil {
			return nil, false, err
		}
	}
	silent, err := c.silentOver(ctx, v, from, to, cols)
	if err != nil {
		return nil, false, err
	}
	families := model.NewFamilies(c.Cfg.Families)
	var names []string
	byName := map[string]*ledTopic{}
	for i := range v.Topology.Topics {
		tp := &v.Topology.Topics[i]
		t := &ledTopic{name: tp.Name, partitions: len(tp.Partitions), by: map[int32]float64{}, part: make([]float64, cols)}
		weights := partitionWeights(tp, rates)
		total, any := 0.0, false
		for j, p := range tp.Partitions {
			total += weights[j]
			if in[p.Leader] {
				t.led++
				t.by[p.Leader] += weights[j]
			}
			led.add(t.part, source.PartitionKey(tp.Name, p.ID), p.Leader, weights[j], in, from, to)
		}
		for id := range t.by {
			t.by[id] /= total
		}
		t.hot = hotOf(tp, rates, in)
		for k := range t.part {
			if t.part[k] > 0 {
				any = true
				t.part[k] /= total
			}
		}
		if any {
			t.family = families.Topic(tp.Name)
			t.size, _ = c.coll.PerMsg(tp.Name)
			t.lack, t.returned = silent.over(tp, led, from, to, cols)
			names, byName[tp.Name] = append(names, tp.Name), t
			out = append(out, t)
		}
	}
	err = h.foldCells(ctx, c, collector.KindTopicEnd, names, from/1000, to/1000, cols, past, nil, func(name string, cells []*float64, _ *float64) {
		t := byName[name]
		for k := range cells {
			if t.lack != nil && t.lack[k] == lackAll {
				cells[k] = nil
			}
		}
		t.whole, _ = meanLast(cells, lastHour(from, to, cols))
		for k, x := range cells {
			if x != nil {
				*x *= t.part[k] * cmp.Or(t.size, 1)
				shortRate(x)
			}
		}
		t.written = cells
		t.now, _ = meanLast(cells, lastHour(from, to, cols))
	})
	return out, led.known, err
}

// topicRows makes the lines of the answer: the topics, or a family per line past timeCrowd of them, the family asked,
// those whose name holds the search; rows lines at most and the others added up.
func topicRows(led []*ledTopic, family, search string, rows, cols int, from, to int64) *throughTopics {
	out := &throughTopics{Total: len(led), Rows: []*throughTopic{}}
	n := lastHour(from, to, cols)
	total := 0.0
	for _, t := range led {
		if t.size == 0 {
			out.Unsized++
		} else {
			total += t.now
		}
	}
	byFamily := family == "" && len(led) > timeCrowd
	search = strings.ToLower(strings.TrimSpace(search))
	var lines []*throughTopic
	at := map[string]*throughTopic{}
	for _, t := range led {
		key, kind := t.name, "topic"
		if byFamily {
			key, kind = t.family, "family"
		}
		if family != "" && t.family != family {
			continue
		}
		line := at[key]
		if line == nil {
			line = &throughTopic{Key: key, Kind: kind}
			at[key] = line
			lines = append(lines, line)
		}
		line.members = append(line.members, t)
	}
	if byFamily {
		out.Families = len(lines)
	}
	lines = slices.DeleteFunc(lines, func(l *throughTopic) bool { return !strings.Contains(strings.ToLower(l.Key), search) })
	for _, l := range lines {
		l.Written, l.Partial = topicSum(cols, l.members)
		l.PartialCols = shortCols(l.Written, l.members)
		l.Partial = l.Partial || l.PartialCols != nil
		for _, t := range l.members {
			l.Led, l.Partitions = l.Led+t.led, l.Partitions+t.partitions
		}
		if l.Kind == "family" {
			l.Topics = len(l.members)
		}
		if now, ok := meanLast(l.Written, n); ok && total > 0 {
			share := now / total
			shortRate(&share)
			l.Share = &share
			if share > 0 && (out.First == nil || share > out.First.Share || share == out.First.Share && l.Key < out.First.Key) {
				out.First = &throughFirst{Kind: l.Kind, Key: l.Key, Share: share}
			}
		}
	}
	rate := func(l *throughTopic) float64 {
		if l.Share == nil {
			return -1
		}
		return *l.Share
	}
	odd := func(l *throughTopic) int {
		if _, worst := oddAmong(l.members); worst != nil {
			return 1
		}
		return 0
	}
	// Those out of their usual first, then by rate; an ordinary line carries 5 % of what is listed at least.
	slices.SortFunc(lines, func(a, b *throughTopic) int {
		return cmp.Or(cmp.Compare(odd(b), odd(a)), cmp.Compare(rate(b), rate(a)), strings.Compare(a.Key, b.Key))
	})
	listed := 0.0
	for _, l := range lines {
		listed += max(0, rate(l))
	}
	var rest []*ledTopic
	left := 0
	for _, l := range lines {
		if len(out.Rows) < rows && (odd(l) == 1 || (l.Share != nil && *l.Share >= throughLeast*listed)) {
			switch {
			case l.Kind != "topic":
				// A family without any size has nothing in bytes to draw.
				if l.Share == nil {
					break
				}
				out.Rows = append(out.Rows, l)
				continue
			case l.members[0].size == 0:
				l.Unit, l.Written = "msgs", l.members[0].written
				l.PartialCols = shortCols(l.Written, l.members)
				l.Partial = l.PartialCols != nil
				out.Rows = append(out.Rows, l)
				continue
			default:
				l.Hot = l.members[0].hot
				out.Rows = append(out.Rows, l)
				continue
			}
		}
		left++
		rest = append(rest, l.members...)
	}
	if left > 0 {
		out.Others = &throughOthers{N: left, members: rest}
		out.Others.Written, out.Others.Partial = topicSum(cols, rest)
		out.Others.PartialCols = shortCols(out.Others.Written, rest)
		out.Others.Partial = out.Others.Partial || out.Others.PartialCols != nil
	}
	return out
}

// topOf is the topic that a broker carries most of now, with its part of what the broker carries.
func topOf(led []*ledTopic, broker int32) *throughTop {
	var top *throughTop
	best, total := 0.0, 0.0
	for _, t := range led {
		x := t.whole * t.by[broker] * t.size
		total += x
		if x > best {
			best, top = x, &throughTop{Topic: t.name}
		}
	}
	if top != nil {
		top.Share = best / total
		shortRate(&top.Share)
	}
	return top
}
