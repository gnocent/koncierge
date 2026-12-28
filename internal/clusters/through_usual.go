package clusters

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/series"
)

const (
	// oddRatio is how many times its usual a topic reads to be out of it, at oddFloor messages per second at least.
	oddRatio = 2
	oddFloor = 1
	// usualLineTopics is how many topics a line may add up and still have a usual.
	usualLineTopics = 100
)

type throughUsual struct {
	Written []*float64 `json:"written,omitempty"`
	Read    []*float64 `json:"read,omitempty"`
}

type throughOdd struct {
	N     int      `json:"n"`
	Topic string   `json:"topic"`
	Ratio *float64 `json:"ratio,omitempty"`
}

// usualAccs reads the week before and the window of the series of keys, one accumulator per key that has points.
func (c *Cluster) usualAccs(ctx context.Context, kind string, keys []string, from, to int64) (map[string]*usualAcc, error) {
	out := map[string]*usualAcc{}
	loc := c.usualLocation()
	start, end := time.UnixMilli(from), time.UnixMilli(to)
	err := c.coll.FoldSeries(ctx, kind, keys, collector.StepAgg, start.Unix()-(usualBack+1)*86400, end.Unix(), func(key string, b series.Block) {
		a := out[key]
		if a == nil {
			rate, _ := usualIsRate(kind, key)
			a = newUsualAcc(start, end, loc, rate)
			out[key] = a
		}
		a.AddBlock(b)
	})
	return out, err
}

// traitOf is the usual of each column of [from, to] (ms): the value of an hour stands at its middle, a straight line
// goes from one to the next. nil when no column has one.
func traitOf(a *usualAcc, from, to int64, cols int) []*float64 {
	if a == nil {
		return nil
	}
	out, known := make([]*float64, cols), false
	for i := range out {
		t := (from + (to-from)*int64(2*i+1)/int64(2*cols)) / 1000
		hour := hourStart(t, a.loc)
		u := a.At(time.Unix(hour, 0))
		if !u.Known {
			continue
		}
		away := t - hour - 1800
		next := hour + 3600
		if away < 0 {
			next = hour - 3600
		}
		x := u.Value
		if v := a.At(time.Unix(next, 0)); v.Known {
			x += (v.Value - x) * math.Abs(float64(away)) / 3600
		}
		out[i], known = &x, true
	}
	if !known {
		return nil
	}
	return out
}

// lastBoth are the means of values and of the usual over the columns among the last n that both know.
func lastBoth(values, usual []*float64, n int) (now, base float64, ok bool) {
	count := 0
	for i := max(0, len(values)-n); i < len(values) && i < len(usual); i++ {
		if values[i] != nil && usual[i] != nil {
			now, base, count = now+*values[i], base+*usual[i], count+1
		}
	}
	if count == 0 {
		return 0, 0, false
	}
	return now / float64(count), base / float64(count), true
}

// sumWhole adds usual values up: a column that one of them does not have is nil, and nil is given when none is left.
func sumWhole(cols int, all [][]*float64) []*float64 {
	out, known := make([]*float64, cols), false
	for i := range out {
		total, whole := 0.0, len(all) > 0
		for _, values := range all {
			if values == nil || values[i] == nil {
				whole = false
				break
			}
			total += *values[i]
		}
		if whole {
			shortRate(&total)
			out[i], known = &total, true
		}
	}
	if !known {
		return nil
	}
	return out
}

// ratioOf is the last hour of values over the last hour of the usual.
func ratioOf(values, usual []*float64, n int) *float64 {
	now, base, ok := lastBoth(values, usual, n)
	if !ok || base <= 0 {
		return nil
	}
	x := now / base
	shortRate(&x)
	return &x
}

// brokerTraits are the usual of what each broker of agents takes in or gives out, in bytes per second, from the series of
// its agent (true) or from the estimate (false).
func (c *Cluster) brokerTraits(ctx context.Context, metric brokermetrics.Metric, agents map[int32]bool, from, to int64, cols int) (map[int32][]*float64, map[int32]*usualAcc, error) {
	traits, accs := map[int32][]*float64{}, map[int32]*usualAcc{}
	for _, kind := range []string{collector.KindBrokerMetric, collector.KindBrokerEst} {
		measured := kind == collector.KindBrokerMetric
		var keys []string
		ids := map[string]int32{}
		for id, agent := range agents {
			if agent != measured {
				continue
			}
			key := strconv.Itoa(int(id)) + "|" + string(metric)
			if measured {
				key = collector.BrokerSeriesKey(id, metric)
			}
			keys, ids[key] = append(keys, key), id
		}
		if len(keys) == 0 {
			continue
		}
		read, err := c.usualAccs(ctx, kind, keys, from, to)
		if err != nil {
			return nil, nil, err
		}
		for key, a := range read {
			id := ids[key]
			accs[id] = a
			trait := traitOf(a, from, to, cols)
			if trait == nil {
				continue
			}
			if measured {
				for _, x := range trait {
					if x != nil {
						*x /= collector.MetricScale
					}
				}
			}
			traits[id] = trait
		}
	}
	return traits, accs, nil
}

// flowUsual sets the usual of what goes through: that of the series of each broker that the flow takes, added up when
// every broker of the scope has one: a lost one counts too, unless the scope is lost whole. It gives the usual of what each broker takes in.
func (c *Cluster) flowUsual(ctx context.Context, members []*throughMember, flow *throughFlow, from, to int64, cols int) (map[int32][]*float64, error) {
	each := map[int32][]*float64{}
	directions := []struct {
		metric brokermetrics.Metric
		agent  func(*throughMember) bool
	}{
		{brokermetrics.BytesIn, func(m *throughMember) bool { return m.agentIn }},
		{brokermetrics.BytesOut, func(m *throughMember) bool { return m.agentOut }},
	}
	usual := throughUsual{}
	gone := !slices.ContainsFunc(members, func(m *throughMember) bool { return !m.Lost })
	for d, dir := range directions {
		if d == 1 && flow.ReadUnknown != "" {
			break
		}
		agents := make(map[int32]bool, len(members))
		for _, m := range members {
			agents[m.ID] = dir.agent(m)
		}
		traits, accs, err := c.brokerTraits(ctx, dir.metric, agents, from, to, cols)
		if err != nil {
			return nil, err
		}
		var all [][]*float64
		whole := true
		for _, m := range members {
			if gone {
				continue
			}
			trait := traits[m.ID]
			if trait == nil {
				// One lost before the week of the usual has none left to count.
				if m.Lost {
					continue
				}
				if d == 0 {
					flow.missUsual(accs[m.ID], to, c.clk.Now())
				}
				whole = false
				continue
			}
			if d == 0 {
				each[m.ID] = trait
			}
			all = append(all, trait)
		}
		if whole && len(all) > 0 {
			sum := sumWhole(cols, all)
			if d == 0 {
				usual.Written = sum
			} else {
				usual.Read = sum
			}
		}
	}
	if usual.Written != nil || usual.Read != nil {
		flow.Usual = &usual
		flow.Ratio = ratioOf(flow.Written, usual.Written, lastHour(from, to, cols))
	}
	return each, nil
}

// missUsual says why a broker has no usual: a series younger than the week, or too few days of it.
func (f *throughFlow) missUsual(a *usualAcc, to int64, now time.Time) {
	f.UsualMissing = "few_days"
	if a == nil || !a.any {
		age := 0
		f.UsualMissing, f.AgeDays = "short_history", &age
		return
	}
	day, _ := localDay(to/1000, a.loc)
	if !usualOldEnough(a.first, localMidnight(day-usualDays, a.loc)) {
		age := int((now.Unix() - a.first) / 86400)
		f.UsualMissing, f.AgeDays = "short_history", &age
	}
}

// liveOdd takes from the pass of the usual values, the one of every screen, the ratio of each topic and whether it is
// out of its usual.
func liveOdd(p *usualPass, led []*ledTopic) {
	for _, t := range led {
		u := p.topic(t.name)
		// The pass reads the ends as they are: a broker that just came back would make a peak of what it kept.
		if t.returned || u == nil || u.Rate == nil || u.Rate.Value == nil || u.Rate.Now == nil {
			continue
		}
		t.judge(*u.Rate.Now, *u.Rate.Value, *u.Rate.Now)
	}
}

// judge sets the ratio of a topic from what it reads and its usual, rate being the messages per second of the whole of
// it. A usual of 0 gives no ratio, and a topic that writes is out of it all the same.
func (t *ledTopic) judge(now, usual, rate float64) {
	if usual > 0 {
		x := now / usual
		shortRate(&x)
		t.ratio = &x
	}
	t.odd = rate >= oddFloor && now >= oddRatio*usual
}

// oddAmong tells of the topics of a line that are out of their usual, and gives the one furthest from it.
func oddAmong(members []*ledTopic) (*throughOdd, *ledTopic) {
	far := func(t *ledTopic) float64 {
		if t.ratio == nil {
			return math.Inf(1)
		}
		return *t.ratio
	}
	var worst *ledTopic
	n := 0
	for _, t := range members {
		if !t.odd {
			continue
		}
		n++
		if worst == nil || far(t) > far(worst) {
			worst = t
		}
	}
	if worst == nil {
		return nil, nil
	}
	return &throughOdd{N: n, Topic: worst.name, Ratio: worst.ratio}, worst
}

// oddSince is the start of the last columns, up to the last one measured, at twice the usual or more.
func oddSince(t *ledTopic, from, to int64) int64 {
	var since int64
	for i := len(t.written) - 1; i >= 0 && i < len(t.usual); i-- {
		x, base := t.written[i], t.usual[i]
		if x == nil || base == nil {
			if since == 0 {
				continue
			}
			break
		}
		if *x <= 0 || *x < oddRatio**base {
			break
		}
		since = from + (to-from)*int64(i)/int64(len(t.written))
	}
	return since
}

// topicUsual gives the lines their usual, ratio and date: the usual of a topic here is that of its messages times the
// part of it led here, so a leader that moves takes the area and the line together. At a past date (past) the ratio is
// found here, in the lines kept by rate, which then put those out of their usual first.
func (c *Cluster) topicUsual(ctx context.Context, out *throughTopics, past bool, from, to int64, cols int) error {
	lines := map[*throughTopic][]*ledTopic{}
	for _, l := range out.Rows {
		lines[l] = l.members
	}
	var names []string
	byName := map[string]*ledTopic{}
	take := func(members []*ledTopic) {
		if len(members) <= usualLineTopics {
			for _, t := range members {
				names, byName[t.name] = append(names, t.name), t
			}
		}
	}
	for _, members := range lines {
		take(members)
	}
	if out.Others != nil {
		take(out.Others.members)
	}
	if len(names) > 0 {
		accs, err := c.usualAccs(ctx, collector.KindTopicEnd, names, from, to)
		if err != nil {
			return err
		}
		for name, a := range accs {
			t := byName[name]
			t.usual = traitOf(a, from, to, cols)
			for k, x := range t.usual {
				if x != nil {
					*x *= t.part[k]
					if t.size > 0 {
						*x *= t.size
					}
					shortRate(x)
				}
			}
		}
	}
	n := lastHour(from, to, cols)
	if past {
		out.OddPartial = true
		for _, t := range byName {
			if now, base, ok := lastBoth(t.written, t.usual, n); ok {
				t.judge(now, base, t.whole)
			}
		}
	}
	// usualSum is the usual of a line: none unless every topic of it has one.
	usualSum := func(members []*ledTopic) []*float64 {
		var all [][]*float64
		for _, t := range members {
			if t.size == 0 {
				continue
			}
			if t.usual == nil {
				return nil
			}
			all = append(all, t.usual)
		}
		return sumWhole(cols, all)
	}
	for l, members := range lines {
		odd, worst := oddAmong(members)
		if l.Kind == "topic" {
			t := members[0]
			l.Odd, l.Usual, l.Ratio = odd, t.usual, t.ratio
		} else {
			l.Odd, l.Usual = odd, usualSum(members)
			l.Ratio = ratioOf(l.Written, l.Usual, n)
		}
		if worst != nil {
			l.OddSince = oddSince(worst, from, to)
		}
	}
	if o := out.Others; o != nil {
		o.Odd, _ = oddAmong(o.members)
		if len(o.members) <= usualLineTopics {
			o.Usual = usualSum(o.members)
			o.Ratio = ratioOf(o.Written, o.Usual, n)
		}
	}
	if past {
		slices.SortStableFunc(out.Rows, func(a, b *throughTopic) int {
			_, x := oddAmong(a.members)
			_, y := oddAmong(b.members)
			switch {
			case x != nil && y == nil:
				return -1
			case x == nil && y != nil:
				return 1
			}
			return 0
		})
	}
	return nil
}
