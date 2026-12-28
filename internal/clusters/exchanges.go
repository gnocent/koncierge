package clusters

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// The units of the exchanges.
const (
	unitBytes = "bytes"
	unitMsgs  = "msgs"
)

type exchangesOut struct {
	At   int64  `json:"at"`
	Live bool   `json:"live"`
	Unit string `json:"unit"`
	// Traffic says "not_kept" at a date whose series are gone: the names are given, no rate is.
	Traffic string `json:"traffic,omitempty"`
	diag.Exchange
}

// exchanges answers who writes to the cluster, through which brokers and racks, and who reads it.
func (h *handlers) exchanges(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	unit := cmp.Or(r.URL.Query().Get("unit"), unitBytes)
	if unit != unitBytes && unit != unitMsgs {
		h.s.Fail(w, r, api.BadRequest("unit must be bytes or msgs"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	only := diag.ExchangeOnly{Family: r.URL.Query().Get("family"), Topic: r.URL.Query().Get("topic"), Group: r.URL.Query().Get("group")}
	narrowed := only != diag.ExchangeOnly{}
	if narrowed {
		if err := knownExchange(v.Topology, model.NewFamilies(c.Cfg.Families), only); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	// A date of the past keeps nothing: it would take the place of the latest reading. A narrowed answer is not kept.
	var offAt int64
	if v.Live && v.Snapshot.Offsets != nil && !narrowed {
		offAt = v.Snapshot.Offsets.At
		if got, ok := c.exchangeMemo.get(unit, v.Topology, offAt); ok {
			api.WriteJSON(w, http.StatusOK, got)
			return
		}
	}
	out, err := h.exchangesOf(r.Context(), c, v, unit, only)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if offAt != 0 {
		c.exchangeMemo.put(unit, v.Topology, offAt, out)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// knownExchange is a 404 for a family, a topic or a consumer group that the topology does not have.
func knownExchange(t *source.Topology, families *model.Families, only diag.ExchangeOnly) error {
	if only.Topic != "" && t.Topic(only.Topic) == nil {
		return api.NotFound("unknown topic: " + only.Topic)
	}
	if only.Group != "" && t.Group(only.Group) == nil {
		return api.NotFound("unknown consumer group: " + only.Group)
	}
	if only.Family != "" && !slices.ContainsFunc(t.Topics, func(tp source.Topic) bool { return families.Topic(tp.Name) == only.Family }) {
		return api.NotFound("unknown family: " + only.Family)
	}
	return nil
}

// exchangesOf counts each partition at its leader of the date of the view: the rates of the last two readings live, those
// of the series over the 5 minutes that end at the date otherwise.
func (h *handlers) exchangesOf(ctx context.Context, c *Cluster, v *view, unit string, only diag.ExchangeOnly) (exchangesOut, error) {
	out := exchangesOut{At: v.At, Live: v.Live, Unit: unit}
	families := model.NewFamilies(c.Cfg.Families)
	in := diag.ExchangeInput{Topology: v.Topology, Family: families.Topic, Declared: c.declaredTopics(), Only: only}
	if unit == unitBytes {
		in.PerMsg = c.coll.PerMsg
	}
	var (
		diagnosis diag.Input
		manual    map[string]diag.Activity
		err       error
		produced  map[string]float64
	)
	if v.Live {
		manual = c.coll.ManualActivity()
		in.Produced = v.Snapshot.Rate
	} else if diagnosis, err = c.input(ctx, v); err != nil {
		return out, err
	}
	gone := diagnosis
	if v.Live {
		gone = diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts, Stale: v.stale()}
		if gone.Known, err = c.hist.KnownBrokers(ctx, v.At); err != nil {
			return out, err
		}
	}
	in.Gone = diag.GoneBrokers(gone)
	lv, err := c.levelsOf(ctx, v, diagnosis, nil)
	if err != nil {
		return out, err
	}
	// idle says that nobody reads with a group, unknown that how it reads cannot be told (see withoutIdleRates).
	activity := func(g *source.Group) (idle, unknown bool) {
		if diag.GroupReads(g, manual) {
			return false, false
		}
		unknown = membersUnknown(g, v.Live) || !v.Live && diag.CoordinationOf(*g) == diag.CoordManual
		return !unknown, unknown
	}
	judged := !unmeasured(lv)
	in.State = func(name string) string {
		if g := v.Topology.Group(name); g != nil {
			if idle, _ := activity(g); idle {
				return diag.ExchangeStopped
			}
		}
		switch l := lv.Groups[name].State; {
		case l == diag.LevelWarn || l == diag.LevelBad:
			return diag.ExchangeLate
		case !judged || l == diag.LevelMute:
			return ""
		}
		return diag.ExchangeOK
	}
	// reader gives what adds a partition that a group reads, nil for an unknown group: at 0 when nobody reads with it, whatever its
	// commits do. The group is judged once, not at each of its partitions.
	reader := func(group string) func(topic string, partition int32, rate func() (float64, bool)) {
		g := v.Topology.Group(group)
		if g == nil {
			return nil
		}
		idle, unknown := activity(g)
		return func(topic string, partition int32, rate func() (float64, bool)) {
			r := diag.ExchangeRead{Group: group, Topic: topic, Partition: partition}
			if out.Traffic == "" {
				if idle {
					r.Rate = new(float64)
				} else if x, ok := rate(); ok && !unknown {
					r.Rate = &x
				}
			}
			in.Reads = append(in.Reads, r)
		}
	}

	if v.Live {
		if off := v.Snapshot.Offsets; off != nil {
			n := 0
			for _, topics := range off.Commits {
				for _, partitions := range topics {
					n += len(partitions)
				}
			}
			in.Reads = make([]diag.ExchangeRead, 0, n)
			for group, topics := range off.Commits {
				read := reader(group)
				if read == nil {
					continue
				}
				for topic, partitions := range topics {
					for p := range partitions {
						read(topic, p, func() (float64, bool) { return v.Snapshot.ConsumeRate(group, topic, p) })
					}
				}
			}
		}
		in.Reads = append(in.Reads, diag.ShareReads(v.Topology)...)
		out.Exchange = diag.Exchanges(in)
		return out, nil
	}

	var ends, commits []string
	for i := range v.Topology.Topics {
		tp := &v.Topology.Topics[i]
		for _, p := range tp.Partitions {
			ends = append(ends, source.PartitionKey(tp.Name, p.ID))
		}
	}
	for _, l := range diagnosis.Lags {
		if tp := v.Topology.Topic(l.Topic); tp != nil {
			for _, p := range tp.Partitions {
				commits = append(commits, source.CommitKey(l.Group, l.Topic, p.ID))
			}
		}
	}
	var consumed map[string]float64
	if v.At-insideRateWindow.Milliseconds() < h.reg.clk.Now().Add(-c.Cfg.Retention.Coarse).UnixMilli() {
		out.Traffic = "not_kept"
	} else {
		if produced, err = h.seriesRates(ctx, c, collector.KindEnd, ends, v.At); err != nil {
			return out, err
		}
		if consumed, err = h.seriesRates(ctx, c, collector.KindCommit, commits, v.At); err != nil {
			return out, err
		}
		// Bytes of a date come from what was kept of it, never from the sizes of today.
		if unit == unitBytes {
			sizes, kept, err := h.sizesAt(ctx, c, v, produced)
			if err != nil {
				return out, err
			}
			if !kept {
				out.Traffic, produced, consumed = "not_kept", nil, nil
			}
			in.NoBytesInNone = true
			in.PerMsg = func(topic string) (float64, bool) {
				x, ok := sizes[topic]
				return x, ok
			}
		}
	}
	in.Produced = func(topic string, p int32) (float64, bool) {
		x, ok := produced[source.PartitionKey(topic, p)]
		return x, ok
	}
	for _, l := range diagnosis.Lags {
		read := reader(l.Group)
		if tp := v.Topology.Topic(l.Topic); tp != nil && read != nil {
			for _, p := range tp.Partitions {
				read(l.Topic, p.ID, func() (float64, bool) {
					x, ok := consumed[source.CommitKey(l.Group, l.Topic, p.ID)]
					return x, ok
				})
			}
		}
	}
	in.Reads = append(in.Reads, diag.ShareReads(v.Topology)...)
	out.Exchange = diag.Exchanges(in)
	return out, nil
}

// sizesAt is the mean size of a message of each topic over the 5 minutes that end at the date of the view: the bytes that
// the series of the topics kept, over the messages of its partitions. kept is false when none of those series is there.
// No topic has a size when the counters of bytes started again within the hour, nor one whose replicas lack sizes.
func (h *handlers) sizesAt(ctx context.Context, c *Cluster, v *view, msgs map[string]float64) (map[string]float64, bool, error) {
	names := make([]string, len(v.Topology.Topics))
	for i := range v.Topology.Topics {
		names[i] = v.Topology.Topics[i].Name
	}
	bytes, err := h.ratesByStep(ctx, c, collector.KindTopicEst, names, v.At, collector.StepAgg)
	if err != nil {
		return nil, false, err
	}
	sizes := make(map[string]float64, len(bytes))
	// A slice of the series before the window as well: the point that the rate starts from may be that old.
	from := v.At - (insideRateWindow + time.Duration(collector.StepAgg)*time.Second).Milliseconds()
	restarted, err := c.hist.RunStartedIn(ctx, from, v.At)
	if err != nil {
		return nil, false, err
	}
	if restarted || c.startedAt > from && c.startedAt <= v.At {
		return sizes, len(bytes) > 0, nil
	}
	for i := range v.Topology.Topics {
		tp := &v.Topology.Topics[i]
		var n float64
		for _, p := range tp.Partitions {
			n += msgs[source.PartitionKey(tp.Name, p.ID)]
		}
		// No byte counted for messages that came is a size that was not known.
		if b := bytes[tp.Name]; b > 0 && n > 0 && !slices.Contains(v.Topology.SizeGaps, tp.Name) {
			sizes[tp.Name] = b / n
		}
	}
	return sizes, len(bytes) > 0, nil
}
