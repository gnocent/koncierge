package clusters

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// What a broker carries (its page, "Description"). Read from what the collection kept, never from the cluster.

func registerBrokerFlow(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}/flow", api.Reader, h.brokerFlow)
}

// brokerFlowOut is the answer of the route. Racks are those of the map, in its order.
type brokerFlowOut struct {
	At             int64    `json:"at"`
	Live           bool     `json:"live"`
	Racks          []string `json:"racks"`
	SizesEstimated bool     `json:"sizes_estimated,omitempty"`
	// Produced and Read are the figures of the lot: absent when not measured.
	Produced   *brokerFlowRate       `json:"produced,omitempty"`
	Read       *brokerFlowRate       `json:"read,omitempty"`
	Disks      []diag.BrokerFlowDisk `json:"disks"`
	DiskLimits diag.DiskLimits       `json:"disk_limits"`
	// GroupsPartial says that a coordinator did not answer: the groups, their counts and their sums are floors.
	GroupsPartial bool `json:"groups_partial,omitempty"`
	// Coordinates is the number of groups that the broker coordinates; absent when the groups were not all read.
	Coordinates *int `json:"coordinates,omitempty"`
	// RatesAt is set for a mute broker: what depends on the partitions it leads is of that date, not of At.
	RatesAt int64 `json:"rates_at,omitempty"`
	// Rates is "not_kept" when the date is older than the series of the ends are kept, RatesKeptMs how long they are.
	Rates       string `json:"rates,omitempty"`
	RatesKeptMs int64  `json:"rates_kept_ms,omitempty"`
	diag.BrokerFlow
}

// flowNotKept is the value of Rates.
const flowNotKept = "not_kept"

// flowSlot is the slice of the estimate of the traffic: the rates of a mute broker are those of the last one before its silence.
const flowSlot = 5 * time.Minute

// brokerFlowRate is a byteRate as the route says it.
type brokerFlowRate struct {
	Bytes     float64 `json:"bytes"`
	Estimated bool    `json:"estimated,omitempty"`
	Partial   bool    `json:"partial,omitempty"`
}

func brokerRateOut(r *byteRate) *brokerFlowRate {
	if r == nil {
		return nil
	}
	return &brokerFlowRate{Bytes: r.Value, Estimated: r.Estimated, Partial: r.Partial}
}

func (h *handlers) brokerFlow(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	id := int32(n)
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	if v.Topology.Broker(id) == nil && !heldBy(v.Topology, id) {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	known, err := c.hist.KnownBrokers(r.Context(), v.At)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out := brokerFlowOut{At: v.At, Live: v.Live, Racks: []string{}}
	in := diag.BrokerFlowInput{Topology: v.Topology, Broker: id, Rack: map[int32]string{}, Mean: func(topic string) (int64, bool) {
		m, ok := c.coll.PerMsg(topic)
		return int64(m + 0.5), ok
	}, Family: model.NewFamilies(c.Cfg.Families).Topic}
	for _, rack := range diag.BuildMap(diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts, Known: known, Stale: v.stale()}).Racks {
		out.Racks = append(out.Racks, rack.Name)
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				in.Rack[b.ID] = rack.Name
			}
		}
	}
	in.Racks = out.Racks
	// The sizes are those of the directories at the last reading, deduced from the partitions otherwise.
	if v.Live && len(v.Topology.ReplicaSizes) > 0 {
		in.Size = exactSizes(v.Topology, id)
	} else {
		out.SizesEstimated = true
		if in.Size, err = c.estimatedSizes(r.Context(), v.Topology, id, v.At); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	rows, ok := h.wholeRows(w, r, c, v, offsetsAtOf(v))
	if !ok {
		return
	}
	in.Readers = flowReaders(v, id, rows.items)
	in.ReadUnknown = readUnknown(v.Topology.Broker(id))
	// The ends of the partitions that a mute broker leads are not read any more, and its counters stay flat.
	if st, mute := v.stale()[id]; mute && v.Topology.Broker(id) != nil {
		out.RatesAt = st.Since - st.Since%flowSlot.Milliseconds()
	}
	// A rate is the rise over the 5 minutes before its date: nothing is told, and nothing flows, once they are gone.
	kept := func(at int64) bool {
		return at == 0 || at-insideRateWindow.Milliseconds() >= h.reg.clk.Now().Add(-c.Cfg.Retention.Coarse).UnixMilli()
	}
	past := int64(0)
	if !v.Live {
		past = v.At
	}
	if !kept(past) || !kept(out.RatesAt) {
		out.Rates, out.RatesKeptMs = flowNotKept, c.Cfg.Retention.Coarse.Milliseconds()
		in.In = func(string, int32) (float64, bool) { return 0, false }
		in.Consume = func(string, string, int32) (float64, bool) { return 0, false }
	} else if err := h.flowRates(r.Context(), c, v, id, out.RatesAt, &in); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out.BrokerFlow = diag.BuildBrokerFlow(in)
	out.GroupsPartial = rows.in.GroupsMissing
	if !out.GroupsPartial {
		n := 0
		for _, g := range v.Topology.Groups {
			if g.Coordinator == id {
				n++
			}
		}
		out.Coordinates = &n
	}
	traffic, err := h.trafficOf(r.Context(), c, v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	produced, read := traffic[id].In, traffic[id].Out
	if out.RatesAt != 0 {
		then := *v
		then.Live, then.At = false, out.RatesAt-1
		before, err := h.trafficOf(r.Context(), c, &then)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		produced, read = rateOfMute(produced, before[id].In), rateOfMute(read, before[id].Out)
	}
	out.Produced, out.Read = brokerRateOut(produced), brokerRateOut(read)
	out.Disks, out.DiskLimits = diag.BrokerFlowDisks(v.Topology, id, c.DiskTarget()), diag.BrokerFlowLimits(c.DiskTarget())
	if v.Live {
		c.dateFull(r.Context(), id, out.Disks, h.reg.clk.Now().UnixMilli())
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// flowRates gives in the rates of the partitions and of the groups: those of the view (the series at a past date), and,
// for the partitions that a mute broker leads and what the groups read of them, those of ratesAt (0: the broker is not
// mute). A rate that is not kept is not told, never 0.
func (h *handlers) flowRates(ctx context.Context, c *Cluster, v *view, id int32, ratesAt int64, in *diag.BrokerFlowInput) error {
	in.In, in.Consume = v.Snapshot.Rate, v.Snapshot.ConsumeRate
	if v.Live && ratesAt == 0 {
		return nil
	}
	led := map[source.PartitionRef]bool{}
	var keys, commits []string
	for _, tp := range v.Topology.Topics {
		for _, p := range tp.Partitions {
			if p.Leader == id {
				led[source.PartitionRef{Topic: tp.Name, Partition: p.ID}] = true
				keys = append(keys, source.PartitionKey(tp.Name, p.ID))
			}
		}
	}
	for _, rd := range in.Readers {
		for _, p := range rd.Partitions {
			commits = append(commits, source.CommitKey(rd.Group, p.Topic, p.Partition))
		}
	}
	// ratesIn gives the messages per second of the series of a kind at a date.
	var failed error
	ratesIn := func(kind string, keys []string, at int64) map[string]float64 {
		rates, err := h.seriesRates(ctx, c, kind, keys, at)
		failed = errors.Join(failed, err)
		return rates
	}
	ofEnds := func(rates map[string]float64) func(string, int32) (float64, bool) {
		return func(topic string, p int32) (float64, bool) {
			x, ok := rates[source.PartitionKey(topic, p)]
			return x, ok
		}
	}
	base, at := in.In, v.At
	if !v.Live {
		base = ofEnds(ratesIn(collector.KindEnd, heldKeys(v.Topology, id), v.At))
	}
	in.In = base
	if ratesAt != 0 {
		// The point dated ratesAt is of the slice that the silence falls in: read just before it.
		at = ratesAt - 1
		before := ofEnds(ratesIn(collector.KindEnd, keys, at))
		in.In = func(topic string, p int32) (float64, bool) {
			if led[source.PartitionRef{Topic: topic, Partition: p}] {
				return before(topic, p)
			}
			return base(topic, p)
		}
	}
	read := ratesIn(collector.KindCommit, commits, at)
	in.Consume = func(group, topic string, p int32) (float64, bool) {
		x, ok := read[source.CommitKey(group, topic, p)]
		return x, ok
	}
	return failed
}

// readUnknown says why the consumers of the partitions of a broker may read another copy than its own.
func readUnknown(b *source.Broker) string {
	switch {
	case b == nil:
		return ""
	case strings.TrimSpace(b.Config["replica.selector.class"]) == source.RackAwareSelector:
		return whyRackAware
	case len(b.Config) == 0:
		return whyConfigUnread
	}
	return ""
}

// flowReaders are the groups that read a partition the broker leads, those of the board filtered on it
// (diag.BrokerGroups), with their line there and these partitions: those where they have a position, or, without a
// reading of the offsets, those assigned to their members.
func flowReaders(v *view, id int32, items []groupOut) []diag.BrokerFlowReader {
	var off *source.OffsetsSample
	if v.Live {
		off = v.Snapshot.Offsets
	}
	led := map[source.PartitionRef]bool{}
	for _, tp := range v.Topology.Topics {
		for _, p := range tp.Partitions {
			if p.Leader == id {
				led[source.PartitionRef{Topic: tp.Name, Partition: p.ID}] = true
			}
		}
	}
	parts := map[string][]source.PartitionRef{}
	add := func(group, topic string, p int32) {
		if ref := (source.PartitionRef{Topic: topic, Partition: p}); led[ref] && !slices.Contains(parts[group], ref) {
			parts[group] = append(parts[group], ref)
		}
	}
	if off != nil {
		for group, byTopic := range off.Commits {
			for topic, ps := range byTopic {
				for p := range ps {
					add(group, topic, p)
				}
			}
		}
	} else {
		for _, g := range v.Topology.Groups {
			for _, m := range g.Members {
				for topic, ps := range m.Assigned {
					for _, p := range ps {
						add(g.Name, topic, p)
					}
				}
			}
		}
	}
	touches := map[string]bool{}
	for _, g := range diag.BrokerGroups(v.Topology, off, v.partitionLag())[id] {
		touches[g.Group] = g.Partitions > 0
	}
	out := []diag.BrokerFlowReader{}
	for i := range items {
		if row := boardRowOf(&items[i]); touches[row.Name] {
			out = append(out, diag.BrokerFlowReader{Group: row.Name, Verdict: row.Verdict, Behind: row.Behind, Late: row.late(),
				Level: row.Level, LastAdvance: row.LastAdvance, Partitions: parts[row.Name]})
		}
	}
	return out
}

// dateFull dates the day the fullest directory of the broker is full, as Santé says it; the trend is that of now.
func (c *Cluster) dateFull(ctx context.Context, id int32, disks []diag.BrokerFlowDisk, now int64) {
	// The stable disks too: the last day may date what the trend of the week does not.
	items, _ := c.disks(ctx)
	for _, it := range items {
		if it.Scope != scopeBroker || it.Name != strconv.Itoa(int(id)) {
			continue
		}
		for i := range disks {
			if disks[i].Dir == it.Item {
				disks[i].FullAt = it.FullOn
			}
		}
	}
}

// rateOfMute is a total of a mute broker: that of its agent while it answers, else the one from before its silence.
func rateOfMute(now, before *byteRate) *byteRate {
	if now != nil && !now.Estimated {
		return now
	}
	return before
}
