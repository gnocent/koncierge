package clusters

import (
	"context"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/rules"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The writes of a cluster: whether Kafka slows the producers, where the time goes and what to do (diag.Writes). The rules are
// written once there; this file gathers what is measured, live or at a date.
const (
	// writeWindow is the span over which the smallest of the means is taken, so that "for 5 minutes" is true.
	writeWindow = 300
	// writeMinPoints is the fewest minutes of the window that make a mean of 5 minutes.
	writeMinPoints = 3
	// writeSinceBack is how far back the start of a slow period is looked for, the span of the series of a minute.
	writeSinceBack = 72 * 3600
	// writeSinceGap is the longest hole, in seconds, a slow period may have.
	writeSinceGap = 5 * 60
)

// writeMetrics are the metrics of a broker the route reads at a date of the past.
var writeMetrics = []brokermetrics.Metric{brokermetrics.ProduceMean, brokermetrics.ProduceP99, brokermetrics.ProduceQueueMean,
	brokermetrics.ProduceLocalMean, brokermetrics.ProduceRemoteMean, brokermetrics.ProduceResponseQueueMean, brokermetrics.ProduceSendMean,
	brokermetrics.ProduceThrottleMean, brokermetrics.ProduceRequests, brokermetrics.MessagesIn, brokermetrics.BytesIn, brokermetrics.FetchRequests,
	brokermetrics.RequestQueueSize, brokermetrics.RequestHandlerIdle, brokermetrics.NetworkIdle, brokermetrics.ProcessCPU}

// writeBrokerOut is a broker of the answer: Since is the start of its slow period (ms), for a slow broker.
type writeBrokerOut struct {
	diag.WriteBrokerOut
	Since *int64 `json:"since,omitempty"`
}

// writesOut is the answer of the route writes. Since is that of the oldest broker of the cause.
type writesOut struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	// Since is when the cause began, in ms.
	Since *int64 `json:"since,omitempty"`
	diag.WriteResult
	Brokers []writeBrokerOut `json:"brokers"`
	// reads is how many times the series were read, for the tests.
	reads int
}

// writeRead is what is measured of a broker.
type writeRead struct {
	// agent says that the broker has an agent; seen that it speaks of the date.
	agent, seen bool
	vals        map[brokermetrics.Metric]float64
	// mean5 is the smallest of the last 5 minutes.
	mean5 *float64
	// free is the idle part of the request handlers over 5 minutes, when it is known.
	free *float64
	cpu  *float64
	// calls are the Produce requests a second (live only); machine the processor of its machine, ownCPU that cpu is the broker's own process.
	calls, machine *float64
	ownCPU         bool
	// cpuOfMachine says that cpu is the processor of the machine, for want of a measure of the process of the broker.
	cpuOfMachine bool
	// step is the step of the series read; 300 means the minute is not kept: the last slice stands for the means.
	step int64
}

func (h *handlers) writes(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	out, err := h.writesOf(r.Context(), c, v, c.coll.Agents())
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// seriesReader counts the reads of the series of a request.
type seriesReader struct {
	c *Cluster
	n int
}

func (s *seriesReader) of(ctx context.Context, keys []string, step int32, from, to int64) (map[string]series.Block, error) {
	s.n++
	return s.c.coll.SeriesOf(ctx, collector.KindBrokerMetric, keys, step, from, to)
}

// writesOf gathers the measures of the brokers at the date of the view and judges them (diag.Writes). Live, the latest values of the
// agents are those of the memory and the series are read for the last 5 minutes only; at a date, the series of that date. The series
// are read together for every broker.
func (h *handlers) writesOf(ctx context.Context, c *Cluster, v *view, agents collector.Agents) (writesOut, error) {
	out := writesOut{At: v.At, Live: v.Live}
	rd := &seriesReader{c: c}
	topo := v.Topology
	to := v.At / 1000
	now := c.clk.Now()
	var reads map[int32]*writeRead
	var usual map[int32]*float64
	var err error
	if v.Live {
		to = now.Unix()
		reads, err = h.writeReadsLive(ctx, c, rd, topo, agents, to, now)
		if p := c.usualFor(v); p != nil {
			usual = map[int32]*float64{}
			for id, w := range p.writeMeans() {
				if w.Usual != nil {
					usual[id] = w.Usual.Value
				}
			}
		}
	} else {
		reads, err = h.writeReadsPast(ctx, c, rd, v, agents, to, now)
		if err == nil {
			usual, err = h.writeUsualAt(ctx, c, rd, topo, v.At)
		}
	}
	if err != nil {
		return out, err
	}
	in := writeInputOf(topo, reads, usual, v.Live, c.Cfg.Hosts)
	in.LimitMs, in.ThrottleMs = h.writeLimits()
	if v.Live {
		in.Named = c.named.get(in.LimitMs, now.UnixMilli()) // read here, written by the pass of the rules only
	}
	res := diag.Writes(in)
	out.WriteResult = res
	out.Brokers = make([]writeBrokerOut, len(res.Brokers))
	var slow []int32
	for i, b := range res.Brokers {
		out.Brokers[i] = writeBrokerOut{WriteBrokerOut: b}
		if b.State == diag.WriteSlow {
			slow = append(slow, b.ID)
		}
	}
	if len(slow) > 0 {
		since, err := h.writeSince(ctx, c, rd, v, slow, in, now)
		if err != nil {
			return out, err
		}
		var oldest *int64
		for i, b := range out.Brokers {
			if s, ok := since[b.ID]; ok {
				out.Brokers[i].Since = ptrOf(s)
			}
		}
		if res.Cause != nil {
			for _, id := range res.Cause.Waiting {
				if s, ok := since[id]; ok && (oldest == nil || s < *oldest) {
					oldest = ptrOf(s)
				}
			}
		}
		out.Since = oldest
	}
	out.reads = rd.n
	return out, nil
}

// writeLimits are the values of the thresholds slow_writes and writes_throttled in force, in ms: those of the settings, a threshold that is cut
// keeping its value, else the defaults.
func (h *handlers) writeLimits() (slow, throttle float64) {
	slow, throttle = rules.DefaultSlowWriteMs, rules.DefaultThrottleMs
	if all := h.shippedRulesLoaded(); all != nil {
		for _, r := range *all {
			switch r.Name {
			case rules.SlowWrites:
				slow = r.Value
			case rules.WritesThrottled:
				throttle = r.Value
			}
		}
	}
	return slow, throttle
}

func ptrOf[T any](v T) *T { return &v }

// lastPresent is the latest point of a series within the age a value of that step may have at the date to, in the unit of the metric.
func lastPresent(pts []series.Point, to, step int64) *float64 {
	if len(pts) == 0 {
		return nil
	}
	last := pts[len(pts)-1]
	if to-last.T > presentAgentWithin(step) {
		return nil
	}
	return ptrOf(float64(last.V) / collector.MetricScale)
}

// smallest is the smallest value of the points of the last 5 minutes before to (seconds), nil under minPoints of them.
func smallest(pts []series.Point, to int64, minPoints int) *float64 {
	var low *float64
	n := 0
	for _, p := range pts {
		if p.T > to-writeWindow && p.T <= to {
			v := float64(p.V) / collector.MetricScale
			if low == nil || v < *low {
				low = &v
			}
			n++
		}
	}
	if n < minPoints {
		return nil
	}
	return low
}

// writeAgentReads takes the latest values of the agents, the processor and the idle share of the handlers: what the memory holds, no
// series. now is in ms.
func writeAgentReads(agents collector.Agents, ms int64) map[int32]*writeRead {
	reads := map[int32]*writeRead{}
	for _, a := range agents.Brokers {
		id, ok := brokerID(a.Name)
		if !ok {
			continue
		}
		r := &writeRead{agent: true, step: int64(collector.StepCoarse)}
		if presentValue(a.OK, a.ValuesAt, ms) {
			r.seen, r.vals, r.calls = true, a.Values, a.ProduceCalls
			if a.IdleN >= collector.IdleSamples {
				r.free = ptrOf(a.Idle)
			}
		}
		reads[id] = r
	}
	for id, cpu := range cpuOf(agents, presentAt(ms)) {
		if v, _, ofMachine, ok := cpu.Broker(); ok && reads[id] != nil {
			reads[id].cpu, reads[id].ownCPU, reads[id].cpuOfMachine = ptrOf(v), !ofMachine, ofMachine
		}
		if cpu.HasMachine && reads[id] != nil {
			reads[id].machine = ptrOf(cpu.Machine)
		}
	}
	return reads
}

// writeReadsLive takes the latest values of the agents, and reads the series of the means of the last 5 minutes.
func (h *handlers) writeReadsLive(ctx context.Context, c *Cluster, rd *seriesReader, topo *source.Topology, agents collector.Agents, to int64, now time.Time) (map[int32]*writeRead, error) {
	reads := writeAgentReads(agents, now.UnixMilli())
	var keys []string
	owners := map[string]int32{}
	for id, r := range reads {
		if !r.seen {
			continue
		}
		k := collector.BrokerSeriesKey(id, brokermetrics.ProduceMean)
		keys, owners[k] = append(keys, k), id
	}
	if len(keys) == 0 {
		return reads, nil
	}
	blocks, err := rd.of(ctx, keys, collector.StepCoarse, to-writeWindow-int64(collector.StepCoarse), to)
	if err != nil {
		return nil, err
	}
	for k, blk := range blocks {
		pts := blk.Points(to-writeWindow-int64(collector.StepCoarse), frozenEnd(to, int64(collector.StepCoarse), false, now))
		r := reads[owners[k]]
		r.mean5 = smallest(pts, to, writeMinPoints)
	}
	return reads, nil
}

// writeReadsPast reads the series of every metric of every broker at the date to (seconds), the series of a minute within their
// retention, the ones of 5 minutes beyond (the last slice finished then stands for the means).
func (h *handlers) writeReadsPast(ctx context.Context, c *Cluster, rd *seriesReader, v *view, agents collector.Agents, to int64, now time.Time) (map[int32]*writeRead, error) {
	reads := map[int32]*writeRead{}
	topo := v.Topology
	if !agents.BrokersOn {
		return reads, nil
	}
	from := to - 3*writeWindow
	step := h.metricStep(c, from)
	var keys []string
	for _, b := range topo.Brokers {
		for _, m := range writeMetrics {
			keys = append(keys, collector.BrokerSeriesKey(b.ID, m))
		}
	}
	blocks, err := rd.of(ctx, keys, step, from, to)
	if err != nil {
		return nil, err
	}
	kept, err := h.agentsAt(ctx, c, v, agents) // for the processor of the machines
	if err != nil {
		return nil, err
	}
	end := frozenEnd(to, int64(step), true, now)
	spoken := false
	for _, b := range topo.Brokers {
		r := &writeRead{agent: true, step: int64(step), vals: map[brokermetrics.Metric]float64{}}
		need := writeMinPoints
		if step > collector.StepCoarse {
			need = 1
		}
		for _, m := range writeMetrics {
			pts := blocks[collector.BrokerSeriesKey(b.ID, m)].Points(from, end)
			n := lastPresent(pts, to, int64(step))
			if n == nil {
				continue
			}
			r.seen = true
			r.vals[m] = *n
			switch m {
			case brokermetrics.ProduceMean:
				r.mean5 = smallest(pts, to, need)
				if step > collector.StepCoarse {
					r.mean5 = n
				}
			case brokermetrics.ProcessCPU:
				r.cpu = n
			}
		}
		if cpu := kept[b.ID].cpu; cpu.HasMachine && r.cpu != nil {
			r.machine, r.ownCPU = ptrOf(cpu.Machine), true
		} else if cpu.HasMachine && r.seen {
			r.cpu, r.cpuOfMachine = ptrOf(cpu.Machine), true
		}
		spoken = spoken || r.seen
		reads[b.ID] = r
	}
	if !spoken { // nobody speaks at that date: nothing was measured, no agent is mute
		return map[int32]*writeRead{}, nil
	}
	return reads, nil
}

// writeUsualAt is the usual of the time of a write of each broker at the date at (ms): what a pass makes of its series, for that
// metric only.
func (h *handlers) writeUsualAt(ctx context.Context, c *Cluster, rd *seriesReader, topo *source.Topology, at int64) (map[int32]*float64, error) {
	atSec := at / 1000
	slot := (atSec-int64(relGrace.Seconds()))/usualSlot*usualSlot - usualSlot
	w := newUsualWindows(atSec, slot, c.usualLocation())
	var keys []string
	for _, b := range topo.Brokers {
		keys = append(keys, strconv.Itoa(int(b.ID))+"|"+usualProduceMean)
	}
	blocks, err := rd.of(ctx, keys, collector.StepAgg, w.readFrom, slot)
	if err != nil {
		return nil, err
	}
	out := map[int32]*float64{}
	for _, b := range topo.Brokers {
		key := strconv.Itoa(int(b.ID)) + "|" + usualProduceMean
		if ref, _, _ := usualOfBlock(blocks[key], w, usualIsDelay(collector.KindBrokerMetric, key), w.readFrom, slot); ref != nil {
			out[b.ID] = ref.out().Value
		}
	}
	return out, nil
}

// settingInt reads an integer setting of a broker; nil when it is not read.
func settingInt(b source.Broker, key string) *int {
	for _, e := range b.Settings {
		if e.Key == key {
			if n, err := strconv.Atoi(e.Value); err == nil {
				return &n
			}
		}
	}
	return nil
}

// writeInputOf builds what diag.Writes judges: the measures of each broker, and the partitions it leads, the copies out of the ISR and the
// followers of the ISR that the topology says, and which brokers share a machine (the definition of the map of the racks: the hosts of the
// configuration). The settings are read live only.
func writeInputOf(topo *source.Topology, reads map[int32]*writeRead, usual map[int32]*float64, live bool, hosts config.Hosts) diag.WriteInput {
	in := diag.WriteInput{LimitMs: diag.WriteLimitMs, ThrottleMs: rules.DefaultThrottleMs}
	led, copies := map[int32]int{}, map[int32]int{}
	unsynced := map[int32]bool{}
	links := map[[2]int32]int{}
	for _, t := range topo.Topics {
		for _, p := range t.Partitions {
			if p.Leader >= 0 {
				led[p.Leader]++
			}
			for _, r := range p.Replicas {
				copies[r]++
				if !slices.Contains(p.ISR, r) {
					unsynced[r] = true
				}
			}
			for _, r := range slices.Concat(p.Adding, p.Removing) {
				unsynced[r] = true
			}
			if p.Leader < 0 {
				continue
			}
			for _, f := range p.ISR {
				if f != p.Leader {
					links[[2]int32{p.Leader, f}]++
				}
			}
		}
	}
	for k, n := range links {
		in.Links = append(in.Links, diag.WriteLink{Leader: k[0], Follower: k[1], Partitions: n})
	}
	slices.SortFunc(in.Links, func(a, b diag.WriteLink) int {
		if a.Leader != b.Leader {
			return int(a.Leader - b.Leader)
		}
		return int(a.Follower - b.Follower)
	})
	var pattern *regexp.Regexp
	if hosts.Pattern != "" {
		pattern, _ = regexp.Compile(hosts.Pattern)
	}
	machineOf := map[int32]string{}
	onMachine := map[string]int{}
	for _, tb := range topo.Brokers {
		m := model.MachineOf(model.Broker{ID: tb.ID, Host: tb.Host, Port: tb.Port, Rack: tb.Rack}, hosts, pattern)
		machineOf[tb.ID] = m
		onMachine[m]++
	}
	for _, tb := range topo.Brokers {
		b := diag.WriteBroker{ID: tb.ID, SharesMachine: onMachine[machineOf[tb.ID]] > 1, Rack: tb.Rack, Empty: copies[tb.ID] == 0, Unsynced: unsynced[tb.ID], Led: led[tb.ID], Replicas: copies[tb.ID]}
		if live {
			b.Handlers, b.Networks, b.Fetchers = settingInt(tb, "num.io.threads"), settingInt(tb, "num.network.threads"), settingInt(tb, "num.replica.fetchers")
			if n := settingInt(tb, "queued.max.requests"); n != nil {
				b.QueueMax = ptrOf(float64(*n))
			}
		}
		if r := reads[tb.ID]; r != nil {
			b.Silent = r.agent && !r.seen
			if r.seen {
				fillWrite(&b, r, usual[tb.ID])
			}
		}
		in.Brokers = append(in.Brokers, b)
	}
	return in
}

// fillWrite puts the measures of a broker whose agent speaks into its input.
func fillWrite(b *diag.WriteBroker, r *writeRead, usual *float64) {
	val := func(m brokermetrics.Metric) *float64 {
		if n, ok := r.vals[m]; ok {
			return ptrOf(n)
		}
		return nil
	}
	b.Mean, b.Mean5, b.Usual, b.P99 = val(brokermetrics.ProduceMean), r.mean5, usual, val(brokermetrics.ProduceP99)
	if r.step > int64(collector.StepCoarse) {
		b.Mean = r.mean5 // the minute is not kept: the last slice is what is shown
	}
	b.Steps = diag.WriteSteps{Queue: val(brokermetrics.ProduceQueueMean), Leader: val(brokermetrics.ProduceLocalMean), Copies: val(brokermetrics.ProduceRemoteMean),
		ResponseQueue: val(brokermetrics.ProduceResponseQueueMean), ResponseSend: val(brokermetrics.ProduceSendMean)}
	if r.step > int64(collector.StepCoarse) {
		b.Steps = foldedToTotal(b.Steps, b.Mean5)
	}
	b.ThrottleMs = val(brokermetrics.ProduceThrottleMean)
	b.Lots, b.Messages, b.Bytes, b.PartitionsRead = val(brokermetrics.ProduceRequests), val(brokermetrics.MessagesIn), val(brokermetrics.BytesIn), val(brokermetrics.FetchRequests)
	b.QueueSize = val(brokermetrics.RequestQueueSize)
	b.HandlersFree, b.NetworksFree, b.CPU = r.free, val(brokermetrics.NetworkIdle), r.cpu
	b.CPUOfMachine = r.cpu != nil && r.cpuOfMachine
	b.Calls = r.calls
	if r.ownCPU { // the machine is said only beside the broker's own process
		b.Machine = r.machine
	}
	if b.HandlersFree == nil {
		b.HandlersFree = val(brokermetrics.RequestHandlerIdle)
	}
}

// foldedToTotal brings the steps of a slice of 5 minutes, each at its worst minute, back to the total of the slice: their sum cannot
// exceed it.
func foldedToTotal(s diag.WriteSteps, total *float64) diag.WriteSteps {
	if total == nil || *total <= 0 {
		return s
	}
	parts := []**float64{&s.Queue, &s.Leader, &s.Copies, &s.ResponseQueue, &s.ResponseSend}
	var sum float64
	for _, p := range parts {
		if *p != nil {
			sum += **p
		}
	}
	if sum <= *total {
		return s
	}
	k := *total / sum
	for _, p := range parts {
		if *p != nil {
			*p = ptrOf(**p * k)
		}
	}
	return s
}

// writeSince gives, for each slow broker, the start (ms) of the period where its time over the limit and three times its habit,
// read in the series of a minute, a hole of 5 minutes at most being allowed, up to 72 hours back. One read for all the slow brokers.
func (h *handlers) writeSince(ctx context.Context, c *Cluster, rd *seriesReader, v *view, slow []int32, in diag.WriteInput, now time.Time) (map[int32]int64, error) {
	to := v.At / 1000
	if v.Live {
		to = now.Unix()
	}
	from := max(to-writeSinceBack, now.Add(-c.Cfg.Retention.Coarse).Unix())
	out := map[int32]int64{}
	if h.metricStep(c, to-writeWindow) != collector.StepCoarse {
		return out, nil // the minutes are no longer kept
	}
	var keys []string
	for _, id := range slow {
		keys = append(keys, collector.BrokerSeriesKey(id, brokermetrics.ProduceMean))
	}
	blocks, err := rd.of(ctx, keys, collector.StepCoarse, from, to)
	if err != nil {
		return nil, err
	}
	end := frozenEnd(to, int64(collector.StepCoarse), !v.Live, now)
	for _, id := range slow {
		var usual float64
		if i := slices.IndexFunc(in.Brokers, func(b diag.WriteBroker) bool { return b.ID == id }); i >= 0 && in.Brokers[i].Usual != nil {
			usual = *in.Brokers[i].Usual
		}
		pts := blocks[collector.BrokerSeriesKey(id, brokermetrics.ProduceMean)].Points(from, end)
		over := func(p series.Point) bool {
			ms := float64(p.V) / collector.MetricScale
			return ms > in.LimitMs && usual > 0 && ms >= 3*usual
		}
		start := int64(math.MinInt64)
		for i := len(pts) - 1; i >= 0; i-- {
			if !over(pts[i]) {
				break
			}
			if start != math.MinInt64 && start-pts[i].T > writeSinceGap {
				break
			}
			if start == math.MinInt64 && to-pts[i].T > writeSinceGap {
				break
			}
			start = pts[i].T
		}
		if start != math.MinInt64 {
			out[id] = start * 1000
		}
	}
	return out, nil
}

func (h *handlers) shippedRulesLoaded() *[]*rules.Rule {
	if h.reg == nil {
		return nil
	}
	return h.reg.shippedRules.Load()
}
