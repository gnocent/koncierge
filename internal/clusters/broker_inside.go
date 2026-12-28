package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The inside of a broker (the v31, lot A2): what it holds, by topic, and what changed since an hour, a day or a week. Read from what the
// collection kept, never from the cluster: the sizes of the replicas of the last reading when the date is the last one, the size of the
// partitions (part_bytes, an hour a point) shared between their replicas otherwise, always said "estimated".
const (
	insideTopics = 20  // topics listed, the others are counted
	insideRows   = 500 // partitions listed for one topic
	insideHeat   = 48  // lines of the view "in time"
)

// insideCompare is how far back each comparison goes.
var insideCompare = map[string]time.Duration{"hour": time.Hour, "day": 24 * time.Hour, "week": 7 * 24 * time.Hour}

func registerBrokerInside(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}/inside", api.Reader, h.brokerInside)
}

// InsideTopicOut is a topic of the inside of a broker with the retention it keeps its messages for.
type InsideTopicOut struct {
	diag.InsideTopic
	// RetentionMs is retention.ms in force on the topic, absent when it was not read, -1 for no limit.
	RetentionMs int64 `json:"retention_ms,omitempty"`
}

// InsideOthers sums the topics that the list does not name.
type InsideOthers struct {
	Count int     `json:"count"`
	Bytes int64   `json:"bytes"`
	Share float64 `json:"share"`
	// GrowthShare is the part of the growth of the broker that these topics took (measure growth).
	GrowthShare float64 `json:"growth_share,omitempty"`
	Growth      int64   `json:"growth,omitempty"`
}

// insideOut is the answer of the route.
type insideOut struct {
	At      int64  `json:"at"`
	Live    bool   `json:"live"`
	Measure string `json:"measure"`
	Cmp     string `json:"cmp,omitempty"`
	// Then is the date compared to; ThenMissing says that no capture holds that date, and OldestAt is then the oldest capture kept.
	Then        int64 `json:"then,omitempty"`
	ThenMissing bool  `json:"then_missing,omitempty"`
	OldestAt    int64 `json:"oldest_at,omitempty"`
	// Estimated: the sizes were deduced from the size of the partitions, not read in the directories of the broker.
	Estimated bool `json:"estimated,omitempty"`
	// SizesUnknown: the sizes of the replicas were not read (rights, no reading): none is told, none is 0.
	SizesUnknown bool `json:"sizes_unknown,omitempty"`
	// TrafficThen says what is known of the write at the other date: "not_kept" beyond what the series of the ends keep.
	TrafficThen string           `json:"traffic_then,omitempty"`
	Total       int64            `json:"total"`
	TotalBefore int64            `json:"total_before,omitempty"`
	Grown       int64            `json:"grown,omitempty"`
	Shrunk      int64            `json:"shrunk,omitempty"`
	Replicas    int              `json:"replicas"`
	Unknown     int              `json:"unknown,omitempty"`
	Topics      []InsideTopicOut `json:"topics"`
	Others      *InsideOthers    `json:"others,omitempty"`
	// Shrinking lists, apart, the topics that lost bytes (measure growth).
	Shrinking []InsideTopicOut `json:"shrinking,omitempty"`
	// Partitions is the detail of the topic asked for (topic=).
	Partitions []diag.InsideRow `json:"partitions,omitempty"`
	// OutOfISR is what the replicas of the broker outside the ISR lack, in bytes, and whether they gain on their leader: live only,
	// from the two last readings of the log directories.
	OutOfISR []diag.ReplicaGap `json:"out_of_isr,omitempty"`
	// DirsChange announces a return with other log directories (K-26): the event of less than 24 hours and what the replicas out of the
	// ISR still lack; absent when the broker did not change them or nothing is left to copy (live only).
	DirsChange *diag.DirsChange `json:"dirs_change,omitempty"`
	// Moves is what the reassignments in progress do to the broker (live only): absent when none touches it.
	Moves *insideMoves `json:"moves,omitempty"`
}

// insideMoves is diag.BrokerMoves with the throttle of the broker and the job of Koncierge that leads the move.
type insideMoves struct {
	diag.BrokerMoves
	// Throttle is the rate of the throttle of replication of the broker, bytes per second, absent without one.
	Throttle int64 `json:"throttle,omitempty"`
	// Job is the job of Koncierge that brings these replicas (its end is the estimate of the job); Outside says that none does: the
	// reassignment was started elsewhere.
	Job     *insideJob `json:"job,omitempty"`
	Outside bool       `json:"outside,omitempty"`
}

type insideJob struct {
	ID        int64  `json:"id"`
	State     string `json:"state"`
	ETAState  string `json:"eta_state,omitempty"`
	EndMs     int64  `json:"end_ms,omitempty"`
	EndLowMs  int64  `json:"end_low_ms,omitempty"`
	EndHighMs int64  `json:"end_high_ms,omitempty"`
	AtLeast   bool   `json:"at_least,omitempty"`
}

// movesOf says what the reassignments do to a broker, from the last two readings of the sizes.
func (c *Cluster) movesOf(ctx context.Context, v *view, id int32) (*insideMoves, error) {
	m := diag.BrokerMovesOf(v.Topology, v.Topology.ReplicaSizes, v.Snapshot.SteadySizesBefore(), v.Topology.LogDirsAt, v.Snapshot.SizesBeforeAt, id, insideTopics)
	if m.In+m.Out == 0 {
		return nil, nil
	}
	out := &insideMoves{BrokerMoves: m}
	if b := v.Topology.Broker(id); b != nil {
		for _, k := range []string{kafkaclient.FollowerThrottleRate, kafkaclient.LeaderThrottleRate} {
			if n, err := strconv.ParseInt(b.Config[k], 10, 64); err == nil && n > 0 {
				out.Throttle = n
				break
			}
		}
	}
	if c.moves == nil {
		out.Outside = true
		return out, nil
	}
	job, err := c.moves.Store().ActiveMoveJob(ctx, c.Cfg.ID)
	if err != nil {
		return nil, err
	}
	if job == nil || !slices.Contains(job.Brokers, id) {
		out.Outside = true
		return out, nil
	}
	out.Job = &insideJob{ID: job.ID, State: job.State}
	if p, _, _, err := c.moves.Progress(ctx, *job); err == nil && p.ETA != nil {
		out.Job.ETAState, out.Job.EndMs, out.Job.EndLowMs, out.Job.EndHighMs, out.Job.AtLeast = p.ETA.State, p.ETA.EndMs, p.ETA.EndLowMs, p.ETA.EndHighMs, p.ETA.AtLeast
	}
	return out, nil
}

func (h *handlers) brokerInside(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	q := r.URL.Query()
	measure, cmpName := cmp.Or(q.Get("measure"), "disk"), q.Get("cmp")
	switch measure {
	case "disk", "growth", "msgs", "bytes":
	default:
		h.s.Fail(w, r, api.BadRequest("measure must be disk, growth, msgs or bytes"))
		return
	}
	if measure == "growth" {
		cmpName = "day"
	}
	if cmpName != "" && insideCompare[cmpName] == 0 {
		h.s.Fail(w, r, api.BadRequest("cmp must be hour, day or week"))
		return
	}
	dir := q.Get("dir")
	if dir != "" && (measure != "disk" || cmpName != "" || q.Get("then") != "") {
		h.s.Fail(w, r, api.BadRequest("dir goes with measure disk and no comparison"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	if dir != "" && !v.Live {
		h.s.Fail(w, r, api.BadRequest("dir is read in the last reading only: the history keeps no directory of a replica"))
		return
	}
	if v.Topology.Broker(int32(id)) == nil && !heldBy(v.Topology, int32(id)) {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	out := insideOut{At: v.At, Live: v.Live, Measure: measure, Cmp: cmpName, Topics: []InsideTopicOut{}}
	var then *source.Topology
	if cmpName != "" {
		out.Then = v.At - insideCompare[cmpName].Milliseconds()
		// A date of its own (then=, ms) replaces the one the comparison names: the oldest capture, offered when none holds the date.
		if raw := q.Get("then"); raw != "" {
			ms, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || ms <= 0 || ms >= v.At {
				h.s.Fail(w, r, api.BadRequest("then must be a date in milliseconds before the view"))
				return
			}
			out.Then = ms
		}
		if then, _, err = c.hist.StateAt(r.Context(), out.Then); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if then == nil {
			out.ThenMissing = true
			if out.OldestAt, err = c.hist.FirstCapture(r.Context()); err != nil {
				h.s.Fail(w, r, err)
				return
			}
		}
	}
	if measure == "msgs" || measure == "bytes" {
		h.brokerInsideWrite(w, r, c, v, int32(id), measure, out, then)
		return
	}
	// With a comparison both ends come from the same source; without, the last reading when the view holds it.
	var sizeNow, sizeThen diag.SizeFunc
	if cmpName == "" && len(v.Topology.ReplicaSizes) > 0 {
		sizeNow = exactSizes(v.Topology, int32(id))
	} else {
		out.Estimated = true
		if sizeNow, err = c.estimatedSizes(r.Context(), v.Topology, int32(id), v.At); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if then != nil {
			if sizeThen, err = c.estimatedSizes(r.Context(), then, int32(id), out.Then); err != nil {
				h.s.Fail(w, r, err)
				return
			}
		}
	}
	if v.Live && cmpName == "" {
		out.OutOfISR = diag.ReplicaGaps(v.Topology, v.Topology.ReplicaSizes, v.Snapshot.SteadySizesBefore(), v.Topology.LogDirsAt, v.Snapshot.SizesBeforeAt, int32(id))
	}
	if v.Live && cmpName == "" && len(out.OutOfISR) > 0 {
		if out.DirsChange, err = c.dirsChangeOf(r.Context(), v, int32(id), out.OutOfISR); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	if v.Live && cmpName == "" {
		if out.Moves, err = c.movesOf(r.Context(), v, int32(id)); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	var only map[string]bool
	if dir != "" {
		var known bool
		if only, known = diag.ReplicasInDir(v.Topology, int32(id), dir); !known {
			h.s.Fail(w, r, api.BadRequest("dir is not a log directory of the broker"))
			return
		}
	}
	in := diag.BrokerInsideIn(v.Topology, then, sizeNow, sizeThen, int32(id), only)
	out.Total, out.TotalBefore, out.Grown, out.Shrunk, out.Unknown = in.Total, in.TotalBefore, in.Grown, in.Shrunk, in.Unknown
	out.SizesUnknown = in.Unknown > 0 && in.Total == 0
	for _, t := range in.Topics {
		out.Replicas += t.Replicas
	}
	retention := map[string]int64{}
	for i := range v.Topology.Topics {
		if tp := &v.Topology.Topics[i]; tp.RetentionMs != 0 {
			retention[tp.Name] = tp.RetentionMs
		}
	}
	wrap := func(t diag.InsideTopic) InsideTopicOut {
		return InsideTopicOut{InsideTopic: t, RetentionMs: retention[t.Topic]}
	}
	topics := in.Topics
	if measure == "growth" {
		var rising, falling []diag.InsideTopic
		for _, t := range topics {
			switch {
			case t.Growth != nil && *t.Growth > 0:
				rising = append(rising, t)
			case t.Growth != nil && *t.Growth < 0:
				falling = append(falling, t)
			}
		}
		slices.SortFunc(rising, func(a, b diag.InsideTopic) int {
			return cmp.Or(cmp.Compare(*b.Growth, *a.Growth), cmp.Compare(a.Topic, b.Topic))
		})
		slices.SortFunc(falling, func(a, b diag.InsideTopic) int {
			return cmp.Or(cmp.Compare(*a.Growth, *b.Growth), cmp.Compare(a.Topic, b.Topic))
		})
		for _, t := range falling[:min(len(falling), insideTopics)] {
			out.Shrinking = append(out.Shrinking, wrap(t))
		}
		topics = rising
	}
	for i, t := range topics {
		if i < insideTopics {
			out.Topics = append(out.Topics, wrap(t))
			continue
		}
		if out.Others == nil {
			out.Others = &InsideOthers{}
		}
		out.Others.Count++
		out.Others.Bytes += t.Bytes
		out.Others.Share += t.Share
		out.Others.GrowthShare += t.GrowthShare
		if t.Growth != nil {
			out.Others.Growth += *t.Growth
		}
	}
	if topic := q.Get("topic"); topic != "" {
		for _, row := range in.Rows {
			if row.Topic == topic {
				out.Partitions = append(out.Partitions, row)
			}
		}
		slices.SortStableFunc(out.Partitions, func(a, b diag.InsideRow) int { return cmp.Compare(b.Bytes, a.Bytes) })
		if len(out.Partitions) > insideRows {
			out.Partitions = out.Partitions[:insideRows]
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// dirsChangeWindow is how long the announcement of a change of directories stays.
const dirsChangeWindow = 24 * time.Hour

// dirsChangeOf reads the last change of directories of a broker in the 24 hours (the event broker_log_dirs_changed) and sets what the
// replicas out of the ISR lack against it. nil without an event or without a replica left.
func (c *Cluster) dirsChangeOf(ctx context.Context, v *view, id int32, gaps []diag.ReplicaGap) (*diag.DirsChange, error) {
	if c.hist == nil {
		return nil, nil
	}
	events, _, err := c.hist.Events(ctx, v.At-dirsChangeWindow.Milliseconds(), v.At, []string{store.EvBrokerLogDirsChanged}, 200, nil)
	if err != nil {
		return nil, err
	}
	subject := strconv.Itoa(int(id))
	for _, e := range events { // newest first
		if e.Subject != subject || e.TsHi > v.At {
			continue
		}
		var d struct {
			Before  int      `json:"before"`
			Now     int      `json:"now"`
			Added   []string `json:"added"`
			Removed []string `json:"removed"`
		}
		if json.Unmarshal(e.Details, &d) != nil {
			return nil, nil
		}
		ch := diag.DirsChange{At: e.TsHi, Before: d.Before, Now: d.Now, Added: len(d.Added), Removed: len(d.Removed)}
		for _, l := range v.Topology.LogDirs {
			if l.Broker == id && l.Offline && l.Err == "" {
				ch.Offline = true
			}
		}
		return diag.DirsChangeOf(ch, gaps), nil
	}
	return nil, nil
}

// heldBy says that a broker that left the metadata still holds a replica in the topology (a past date).
func heldBy(t *source.Topology, id int32) bool {
	for i := range t.Topics {
		for j := range t.Topics[i].Partitions {
			if slices.Contains(t.Topics[i].Partitions[j].Replicas, id) {
				return true
			}
		}
	}
	return false
}

// exactSizes reads the size of the replicas of a broker in the last reading of its directories.
func exactSizes(t *source.Topology, broker int32) diag.SizeFunc {
	sizes := map[string]int64{}
	for _, s := range t.ReplicaSizes {
		if s.Broker == broker {
			sizes[source.PartitionKey(s.Topic, s.Partition)] = s.Size
		}
	}
	return func(topic string, p int32) (int64, bool, bool) {
		b, ok := sizes[source.PartitionKey(topic, p)]
		return b, ok, false
	}
}

// estimatedSizes gives the size of the replicas of a broker at a date (ms), as sizesAt.
func (c *Cluster) estimatedSizes(ctx context.Context, t *source.Topology, broker int32, at int64) (diag.SizeFunc, error) {
	return c.sizesAt(ctx, t, at, func(_ source.PartitionRef, p *source.Partition) bool { return slices.Contains(p.Replicas, broker) })
}

// sizesAt gives the size of a replica of the partitions of t that of keeps, at a date (ms), as the size of the partition (part_bytes,
// the last point of the hour before the date) divided by its number of replicas in t, the topology of that date. A partition with no
// point, or with a replica on a broker that t does not list (its bytes are in no sum), is not known.
func (c *Cluster) sizesAt(ctx context.Context, t *source.Topology, at int64, of func(source.PartitionRef, *source.Partition) bool) (diag.SizeFunc, error) {
	listed := map[int32]bool{}
	for _, b := range t.Brokers {
		listed[b.ID] = true
	}
	factor := map[string]int64{}
	var keys []string
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if len(p.Replicas) == 0 || !of(source.PartitionRef{Topic: tp.Name, Partition: p.ID}, p) ||
				slices.ContainsFunc(p.Replicas, func(b int32) bool { return !listed[b] }) {
				continue
			}
			k := source.PartitionKey(tp.Name, p.ID)
			factor[k] = int64(len(p.Replicas))
			keys = append(keys, k)
		}
	}
	sec := at / 1000
	blocks, err := c.coll.SeriesOf(ctx, collector.KindPartBytes, keys, collector.StepHour, sec-heldFor-int64(collector.StepHour), sec+1)
	if err != nil {
		return nil, err
	}
	return func(topic string, p int32) (int64, bool, bool) {
		k := source.PartitionKey(topic, p)
		b, ok := blocks[k]
		if !ok || factor[k] == 0 {
			return 0, false, false
		}
		ts, v, ok := b.LastAtOrBefore(sec)
		if !ok || sec-ts > heldFor {
			return 0, false, false
		}
		return v / factor[k], true, true
	}, nil
}

// insideRateWindow is the time over which a rate is measured at a date in the past: the rate between the points of the series
// five minutes apart, the window of the aggregates that the topics, the flow and the families read at a date (the points of a minute,
// kept for 72 hours, allow it; the series of 5 minutes after them).
const insideRateWindow = 5 * time.Minute

// insideWriteOut is the write that a broker receives, by topic (measure msgs or bytes).
type insideWriteOut struct {
	At          int64  `json:"at"`
	Live        bool   `json:"live"`
	Measure     string `json:"measure"`
	Cmp         string `json:"cmp,omitempty"`
	Then        int64  `json:"then,omitempty"`
	ThenMissing bool   `json:"then_missing,omitempty"`
	OldestAt    int64  `json:"oldest_at,omitempty"`
	// Estimated: the bytes are the messages per second times the mean size of a message, about.
	Estimated bool `json:"estimated,omitempty"`
	// Traffic and TrafficThen say "not_kept" when the series of the ends no longer hold that date (72 h): the disk alone can be told.
	Traffic     string  `json:"traffic,omitempty"`
	TrafficThen string  `json:"traffic_then,omitempty"`
	Total       float64 `json:"total"`
	TotalBefore float64 `json:"total_before,omitempty"`
	// Unknown: the partitions led at either date whose rate is not measured, over all topics.
	Unknown    int                `json:"unknown,omitempty"`
	Led        int                `json:"led"`
	Topics     []insideWriteTopic `json:"topics"`
	Others     *InsideOthers      `json:"others,omitempty"`
	Partitions []diag.WriteRow    `json:"partitions,omitempty"`
	// HeatKeys are the keys ("topic/partition") of the partitions that the broker leads now and that receive the most, at most
	// insideHeatRows: the lines of the view "in time" (the series of the ends of these partitions, whoever led them then).
	HeatKeys []string `json:"heat_keys,omitempty"`
}

type insideWriteTopic struct {
	diag.WriteTopic
	RetentionMs int64 `json:"retention_ms,omitempty"`
}

func (h *handlers) brokerInsideWrite(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, id int32, measure string, head insideOut, then *source.Topology) {
	bytes := measure == "bytes"
	out := insideWriteOut{At: head.At, Live: head.Live, Measure: measure, Cmp: head.Cmp, Then: head.Then, ThenMissing: head.ThenMissing, OldestAt: head.OldestAt,
		Estimated: bytes, Topics: []insideWriteTopic{}}
	now := h.reg.clk.Now()
	kept := func(at int64) bool {
		return at-insideRateWindow.Milliseconds() >= now.Add(-c.Cfg.Retention.Coarse).UnixMilli()
	}
	mean := func(topic string) (int64, bool) {
		m, ok := c.coll.PerMsg(topic)
		return int64(m + 0.5), ok
	}
	loadsAt := func(topo *source.Topology, at int64, live bool) ([]diag.PartitionLoad, error) {
		in := diag.LoadInputs{Mean: mean}
		if live {
			snap := v.Snapshot
			in.In = snap.Rate
		} else {
			rates, err := h.endRates(r.Context(), c, topo, id, at)
			if err != nil {
				return nil, err
			}
			in.In = func(topic string, p int32) (float64, bool) {
				x, ok := rates[source.PartitionKey(topic, p)]
				return x, ok
			}
		}
		return diag.PartitionLoads(topo, in, nil), nil
	}
	var nowLoads, thenLoads []diag.PartitionLoad
	var err error
	// The last reading of the offsets stands for the live view without a comparison; every other case reads the series, at both ends.
	direct := v.Live && head.Cmp == ""
	if direct || kept(v.At) {
		if nowLoads, err = loadsAt(v.Topology, v.At, direct); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	} else {
		out.Traffic = "not_kept"
	}
	if head.Cmp != "" && (!kept(head.Then) || out.Traffic != "") {
		out.TrafficThen = "not_kept"
	} else if then != nil {
		if thenLoads, err = loadsAt(then, head.Then, false); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	res := diag.BrokerWrite(nowLoads, thenLoads, id, bytes, thenLoads != nil)
	out.Total, out.TotalBefore, out.Led, out.Unknown = res.Total, res.TotalBefore, len(res.Rows), res.Unknown
	retention := map[string]int64{}
	for i := range v.Topology.Topics {
		if tp := &v.Topology.Topics[i]; tp.RetentionMs != 0 {
			retention[tp.Name] = tp.RetentionMs
		}
	}
	for i, t := range res.Topics {
		if i < insideTopics {
			out.Topics = append(out.Topics, insideWriteTopic{WriteTopic: t, RetentionMs: retention[t.Topic]})
			continue
		}
		if out.Others == nil {
			out.Others = &InsideOthers{}
		}
		out.Others.Count++
		out.Others.Share += t.Share
	}
	for _, row := range res.Rows[:min(len(res.Rows), insideHeat)] {
		if row.Known {
			out.HeatKeys = append(out.HeatKeys, source.PartitionKey(row.Topic, row.Partition))
		}
	}
	if topic := r.URL.Query().Get("topic"); topic != "" {
		for _, row := range res.Rows {
			if row.Topic == topic && len(out.Partitions) < insideRows {
				out.Partitions = append(out.Partitions, row)
			}
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// endRates gives the messages per second written to each partition that broker id leads in topo, over the 5 minutes that end at the date at
// (ms): the rise of the end offset between the last two points of the series, 5 minutes apart. A partition with no two points is left out.
func (h *handlers) endRates(ctx context.Context, c *Cluster, topo *source.Topology, id int32, at int64) (map[string]float64, error) {
	var keys []string
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		for j := range tp.Partitions {
			if tp.Partitions[j].Leader == id {
				keys = append(keys, source.PartitionKey(tp.Name, tp.Partitions[j].ID))
			}
		}
	}
	return h.ratesOf(ctx, c, keys, at)
}

// ratesOf is endRates for the partitions named.
func (h *handlers) ratesOf(ctx context.Context, c *Cluster, keys []string, at int64) (map[string]float64, error) {
	return h.seriesRates(ctx, c, collector.KindEnd, keys, at)
}

// seriesRates is ratesOf for the series of one kind: the ends of the partitions or the commits of the groups.
func (h *handlers) seriesRates(ctx context.Context, c *Cluster, kind string, keys []string, at int64) (map[string]float64, error) {
	return h.ratesByStep(ctx, c, kind, keys, at, h.partitionStep(c, at/1000-int64(insideRateWindow.Seconds())))
}

// ratesByStep is seriesRates for series of a given step.
func (h *handlers) ratesByStep(ctx context.Context, c *Cluster, kind string, keys []string, at int64, step int32) (map[string]float64, error) {
	sec := at / 1000
	from := sec - int64(insideRateWindow.Seconds())
	blocks, err := c.coll.SeriesOf(ctx, kind, keys, step, from-2*int64(step), sec+1)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(blocks))
	for k, b := range blocks {
		t1, v1, ok1 := b.LastAtOrBefore(sec)
		t0, v0, ok0 := b.LastAtOrBefore(from)
		if ok1 && ok0 && t1 > t0 && v1 >= v0 {
			out[k] = float64(v1-v0) / float64(t1-t0)
		}
	}
	return out, nil
}
