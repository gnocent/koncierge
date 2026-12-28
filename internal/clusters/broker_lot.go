package clusters

import (
	"cmp"
	"context"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Why cells of a measure are missing, a silent agent apart.
const (
	whyRackAware    = "rack_aware"
	whyConfigUnread = "config_unread"
	whyNoAgent      = "no_agent"
	whyNotKept      = "not_kept"
)

// The state of the agent of a broker or of its machine.
const (
	lotAgentOK   = "ok"
	lotAgentDown = "down"
	lotAgentNone = "none"
)

// lotAgent is where an agent stands; Since (ms) is the start of its silence.
type lotAgent struct {
	State string `json:"state"`
	Since int64  `json:"since,omitempty"`
}

func lotAgentOf(s collector.AgentState) *lotAgent {
	switch {
	case s.OK:
		return &lotAgent{State: lotAgentOK}
	case s.Tried:
		return &lotAgent{State: lotAgentDown, Since: s.Since}
	}
	return &lotAgent{State: lotAgentNone}
}

// lotBrokerOut is a broker of the lot with its agents, live only: HostAgent is that of its machine, where the memory comes from.
type lotBrokerOut struct {
	diag.LotBroker
	Agent     *lotAgent `json:"agent,omitempty"`
	HostAgent *lotAgent `json:"host_agent,omitempty"`
}

// brokerLotOut has the brokers with by=broker, the groups with by=rack and by=machine; Worst and Odd then name groups.
type brokerLotOut struct {
	At       int64             `json:"at"`
	Live     bool              `json:"live"`
	By       string            `json:"by"`
	Measures []diag.LotMeasure `json:"measures"`
	Brokers  []lotBrokerOut    `json:"brokers,omitempty"`
	Groups   []diag.LotGroup   `json:"groups,omitempty"`
	// Worst is a *diag.LotWorst or a *diag.GroupWorst; Odd the ids of the brokers or the names of the groups.
	Worst any `json:"worst,omitempty"`
	Odd   any `json:"odd"`
}

// What the lot is made of.
const (
	lotByBroker  = "broker"
	lotByRack    = "rack"
	lotByMachine = "machine"
)

// brokerLot answers the brokers, the racks or the machines of a cluster against one another.
func (h *handlers) brokerLot(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	by := cmp.Or(r.URL.Query().Get("by"), lotByBroker)
	if by != lotByBroker && by != lotByRack && by != lotByMachine {
		h.s.Fail(w, r, api.BadRequest("by must be broker, rack or machine"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	out, err := h.lotOf(r.Context(), c, v, by)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// lotOf reads what each broker holds, takes in and uses at the date of the view, and judges them (diag.BrokerLots).
// The processor and the memory are those of the agents: the latest reading, or the series kept at a date. The processor of a broker is that of its process, the one of its machine only when its own agent says none; the processor of a machine is the one its agent says, not that of the JVMs.
func (h *handlers) lotOf(ctx context.Context, c *Cluster, v *view, by string) (brokerLotOut, error) {
	out := brokerLotOut{At: v.At, Live: v.Live, By: by}
	known, err := c.hist.KnownBrokers(ctx, v.At)
	if err != nil {
		return out, err
	}
	m := diag.BuildMap(diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts, Known: known, Stale: v.stale()})
	brokers, traffic, err := h.lotBrokers(ctx, c, v, m)
	if err != nil {
		return out, err
	}
	agents := c.coll.Agents()
	kept, err := h.agentsAt(ctx, c, v, agents)
	if err != nil {
		return out, err
	}
	now := c.clk.Now().UnixMilli()
	brokerAgents := map[string]collector.BrokerAgent{}
	hostAgents := map[int32]collector.HostAgent{}
	var cpus map[int32]cpuReading
	if v.Live {
		for _, a := range agents.Brokers {
			brokerAgents[a.Name] = a
		}
		for _, a := range agents.Hosts {
			for _, id := range a.Brokers {
				hostAgents[id] = a
			}
		}
		cpus = cpuOf(agents, presentAt(now))
	}

	lost := false
	for _, lb := range brokers {
		lost = lost || lb.State == diag.LotLost || lb.State == diag.LotFenced
		set := func(measure string, value float64) { lb.Cells[measure] = diag.LotCell{Value: value} }
		if v.Live {
			// A silent agent keeps the values of its last reading: they are not of now.
			if r, ok := cpus[lb.ID]; ok {
				if cell, ok := cpuCell(r); ok {
					lb.Cells["cpu"] = cell
				}
			}
			if a := hostAgents[lb.ID]; presentValue(a.OK, a.ValuesAt, now) {
				if n, ok := a.Values[hostmetrics.Key{Metric: collector.HostMemoryUsed}]; ok {
					set("ram", n)
				}
			}
		} else {
			if p := kept[lb.ID]; p.hasCPU {
				if cell, ok := cpuCell(p.cpu); ok {
					lb.Cells["cpu"] = cell
				}
			}
			if p := kept[lb.ID]; p.hasRAM {
				set("ram", p.ram)
			}
		}
	}
	slices.SortFunc(brokers, func(x, y diag.LotBroker) int { return cmp.Compare(x.ID, y.ID) })
	if lost {
		if err := c.dateLost(ctx, v, brokers); err != nil {
			return out, err
		}
	}

	if by == lotByBroker {
		if err := c.dateDrained(ctx, v, brokers); err != nil {
			return out, err
		}
	}

	why := map[string]string{"bytes_out": whyNoBytesOut(v.Topology, traffic)}
	// notKept says whether a broker that was read at the date has no kept value of a measure.
	notKept := func(measure string) bool {
		return slices.ContainsFunc(brokers, func(b diag.LotBroker) bool {
			_, ok := b.Cells[measure]
			return !ok && b.State != diag.LotLost && b.State != diag.LotFenced
		})
	}
	cpuOn := agents.BrokersOn
	if by == lotByMachine {
		cpuOn = agents.HostsOn
	}
	for measure, on := range map[string]bool{"cpu": cpuOn, "ram": agents.HostsOn} {
		switch {
		case !on:
			why[measure] = whyNoAgent
		case !v.Live && notKept(measure):
			why[measure] = whyNotKept
		}
	}
	explain := func(measures []diag.LotMeasure) []diag.LotMeasure {
		for i := range measures {
			measures[i].Why = why[measures[i].ID]
		}
		return measures
	}
	// Live, how far an object stands from its peers is what its level was judged on, not a second reading.
	var compared unevenObjects
	if v.Live {
		compared = h.unevenOf(ctx, c, v, func() diag.Map { return m })
	}
	if by != lotByBroker {
		groups := compared.machineCells
		if by == lotByRack {
			groups = compared.rackCells
		}
		res := diag.GroupLots(brokers, func(b diag.LotBroker) string {
			if by == lotByRack {
				return b.Rack
			}
			return b.Machine
		}, groups)
		for _, g := range res.Groups {
			wholeTimes(g.Cells)
		}
		out.Measures, out.Groups, out.Odd = explain(res.Measures), res.Groups, res.Odd
		if res.Worst != nil {
			out.Worst = res.Worst
		}
		return out, nil
	}
	res := diag.BrokerLots(brokers, c.DiskTarget(), compared.brokerCells)
	out.Measures, out.Odd = explain(res.Measures), res.Odd
	if res.Worst != nil {
		out.Worst = res.Worst
	}
	habits := c.usualFor(v)
	out.Brokers = make([]lotBrokerOut, len(res.Brokers))
	for i, b := range res.Brokers {
		wholeTimes(b.Cells)
		out.Brokers[i] = lotBrokerOut{LotBroker: b}
		setHabit(b.Cells, habits.broker(b.ID))
		if v.Live {
			out.Brokers[i].Agent = lotAgentOf(brokerAgents[strconv.Itoa(int(b.ID))].AgentState)
			out.Brokers[i].HostAgent = lotAgentOf(hostAgents[b.ID].AgentState)
		}
	}
	return out, nil
}

// lotBrokers are the brokers of the map with what each holds and takes in at the date of the view, by id; what the
// agents say of the processor and the memory is added by lotOf.
func (h *handlers) lotBrokers(ctx context.Context, c *Cluster, v *view, m diag.Map) ([]diag.LotBroker, map[int32]brokerTraffic, error) {
	traffic, err := h.trafficOf(ctx, c, v)
	if err != nil {
		return nil, nil, err
	}
	var brokers []diag.LotBroker
	for _, rack := range m.Racks {
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				lb := diag.LotBroker{ID: b.ID, Rack: rack.Name, Machine: machine.Name,
					State: diag.LotState(b.Fenced, b.Lost, b.StaleSince > 0, b.Replicas == 0), ValuesAt: b.ValuesAt, Cells: map[string]diag.LotCell{}}
				set := func(measure string, value float64) { lb.Cells[measure] = diag.LotCell{Value: value} }
				set("replicas", float64(b.Replicas))
				set("leaders", float64(b.Leaders))
				if b.DiskTotal > 0 && b.DiskUsable >= 0 {
					set("disk", 1-float64(b.DiskUsable)/float64(b.DiskTotal))
				}
				t := traffic[b.ID]
				for measure, rate := range map[string]*byteRate{"bytes_in": t.In, "bytes_out": t.Out, "copied_in": t.CopiedIn} {
					if rate != nil {
						lb.Cells[measure] = diag.LotCell{Value: rate.Value, Estimated: rate.Estimated, Partial: rate.Partial}
					}
				}
				brokers = append(brokers, lb)
			}
		}
	}
	slices.SortFunc(brokers, func(x, y diag.LotBroker) int { return cmp.Compare(x.ID, y.ID) })
	return brokers, traffic, nil
}

// unevenMeasures are the measures of the lot by which a broker, a machine or a rack is one to watch: not the replicas,
// not a part over a threshold, not a value under the others.
var unevenMeasures = []string{"bytes_in", "bytes_out", "disk", "leaders"}

func unevenCells(cells map[string]diag.LotCell) bool {
	return slices.ContainsFunc(unevenMeasures, func(id string) bool { return cells[id].Uneven })
}

// wholeTimes cuts to its lower integer how many times the median a value stands at, from diag.UnevenFrom on: the
// number that is written, and every screen writes the same.
func wholeTimes(cells map[string]diag.LotCell) {
	for _, id := range unevenMeasures {
		if cell, ok := cells[id]; ok && cell.Times != nil && *cell.Times >= diag.UnevenFrom {
			whole := math.Floor(*cell.Times)
			cell.Times = &whole
			cells[id] = cell
		}
	}
}

// unevenOf says which brokers, machines and racks of the map stand out over their peers. A lot that cannot be read
// changes no level. Live, the answer is kept for the topology and the slice: a page of a broker asks for one boolean.
func (h *handlers) unevenOf(ctx context.Context, c *Cluster, v *view, build func() diag.Map) (out unevenObjects) {
	var slot int64
	if v.Live {
		slot = h.reg.clk.Now().Unix() / int64(collector.StepAgg)
		if kept, ok := c.unevenMemo.get("", v.Topology, slot); ok {
			return kept.(unevenObjects)
		}
	}
	brokers, _, err := h.lotBrokers(ctx, c, v, build())
	if err != nil {
		c.log.Warn("levels: the brokers could not be compared", "cluster", c.Cfg.ID, "err", err)
		return out
	}
	out = unevenObjects{brokers: map[int32]bool{}, machines: map[string]bool{}, racks: map[string]bool{},
		brokerCells: diag.LotKept{}, machineCells: diag.LotKept{}, rackCells: diag.LotKept{}}
	// Only the measures that make an object one to watch are kept: the others follow the reading.
	keep := func(to diag.LotKept, name string, cells map[string]diag.LotCell) {
		to[name] = map[string]diag.LotCell{}
		for _, id := range unevenMeasures {
			if cell, ok := cells[id]; ok {
				to[name][id] = cell
			}
		}
	}
	for _, b := range diag.BrokerLots(brokers, c.DiskTarget()).Brokers {
		out.brokers[b.ID] = unevenCells(b.Cells)
		keep(out.brokerCells, strconv.Itoa(int(b.ID)), b.Cells)
	}
	for _, g := range diag.GroupLots(brokers, func(b diag.LotBroker) string { return b.Machine }).Groups {
		out.machines[g.Name] = unevenCells(g.Cells)
		keep(out.machineCells, g.Name, g.Cells)
	}
	for _, g := range diag.GroupLots(brokers, func(b diag.LotBroker) string { return b.Rack }).Groups {
		out.racks[g.Name] = unevenCells(g.Cells)
		keep(out.rackCells, g.Name, g.Cells)
	}
	if v.Live {
		c.unevenMemo.put("", v.Topology, slot, out)
	}
	return out
}

// setHabit puts the usual of the hour beside the rates that an agent measured; nothing while too few days are kept.
func setHabit(cells map[string]diag.LotCell, usual *BrokerUsual) {
	if usual == nil {
		return
	}
	for measure, u := range map[string]*UsualOut{"bytes_in": usual.BytesIn, "bytes_out": usual.BytesOut} {
		if c, ok := cells[measure]; ok && !c.Estimated && u != nil && u.Value != nil {
			c.Habit = &diag.LotHabit{Value: *u.Value, Days: u.Days}
			cells[measure] = c
		}
	}
}

// cpuCell is the cell of the processor of a broker: its own (else that of its machine, OfMachine), and the machine
// beside when its agent is read. No cell when nothing is read for the broker.
func cpuCell(r cpuReading) (diag.LotCell, bool) {
	v, _, ofMachine, ok := r.Broker()
	if !ok {
		return diag.LotCell{}, false
	}
	cell := diag.LotCell{Value: v, OfMachine: ofMachine}
	if r.HasMachine {
		cell.Machine = &r.Machine
	}
	return cell, true
}

// pastAgents is what the series kept say of a broker at a date of the past: its processor as cpuOf says it live and its
// memory.
type pastAgents struct {
	cpu    cpuReading
	hasCPU bool
	ram    float64
	hasRAM bool
}

// agentsAt reads, at a date of the past, the processor and the memory that the series kept have for each broker; nothing
// live. The processor follows the rule of live: the process of the broker, the machine beside it as the busy share of
// the host.
func (h *handlers) agentsAt(ctx context.Context, c *Cluster, v *view, agents collector.Agents) (map[int32]pastAgents, error) {
	out := map[int32]pastAgents{}
	if v.Live {
		return out, nil
	}
	to := v.At / 1000
	from := to - 4*speedWindow
	step := h.metricStep(c, from)
	end := frozenEnd(to, int64(step), true, h.reg.clk.Now())
	read := func(kind string, ids map[string][]int32, set func(id int32, n float64)) error {
		if len(ids) == 0 {
			return nil
		}
		blocks, err := c.coll.SeriesOf(ctx, kind, slices.Collect(maps.Keys(ids)), step, from, to)
		if err != nil {
			return err
		}
		for key, blk := range blocks {
			n := presentAgentPoint(curveValues(blk.Points(from, end), false), to, int64(step))
			if n == nil {
				continue
			}
			for _, id := range ids[key] {
				set(id, *n/collector.MetricScale)
			}
		}
		return nil
	}
	process, busy, memory := map[string][]int32{}, map[string][]int32{}, map[string][]int32{}
	for _, b := range v.Topology.Brokers {
		process[collector.BrokerSeriesKey(b.ID, brokermetrics.ProcessCPU)] = []int32{b.ID}
	}
	for _, a := range agents.Hosts {
		busyKey := collector.HostSeriesKey(a.Name, hostmetrics.Key{Metric: hostmetrics.CPUBusy})
		memoryKey := collector.HostSeriesKey(a.Name, hostmetrics.Key{Metric: collector.HostMemoryUsed})
		busy[busyKey], memory[memoryKey] = a.Brokers, a.Brokers
	}
	own, host := map[int32]float64{}, map[int32]float64{}
	if err := read(collector.KindBrokerMetric, process, func(id int32, n float64) { own[id] = n }); err != nil {
		return nil, err
	}
	if err := read(collector.KindHostMetric, busy, func(id int32, n float64) { host[id] = n }); err != nil {
		return nil, err
	}
	err := read(collector.KindHostMetric, memory, func(id int32, n float64) {
		p := out[id]
		p.ram, p.hasRAM = n, true
		out[id] = p
	})
	if err != nil {
		return nil, err
	}
	for _, b := range v.Topology.Brokers {
		r := cpuReading{}
		r.Process, r.HasProcess = own[b.ID]
		if n, ok := host[b.ID]; ok {
			r.Machine, r.HasMachine = n, true
		}
		if _, _, _, ok := r.Broker(); !ok {
			continue
		}
		p := out[b.ID]
		p.cpu, p.hasCPU = r, true
		out[b.ID] = p
	}
	return out, nil
}

// whyNoBytesOut says why a listed broker says nothing of what it gives out: its consumers may read another copy than the
// leader's, or else its configuration was never read; "" when neither holds.
func whyNoBytesOut(t *source.Topology, traffic map[int32]brokerTraffic) string {
	why := ""
	for _, b := range t.Brokers {
		if traffic[b.ID].Out != nil {
			continue
		}
		switch {
		case strings.TrimSpace(b.Config["replica.selector.class"]) == source.RackAwareSelector:
			return whyRackAware
		case len(b.Config) == 0:
			why = whyConfigUnread
		}
	}
	return why
}

// dateLost sets when each lost or isolated broker left: its latest departure the journal has.
func (c *Cluster) dateLost(ctx context.Context, v *view, brokers []diag.LotBroker) error {
	events, _, err := c.hist.Events(ctx, v.At-lostWindow, v.At, []string{store.EvBrokerLeft}, 5000, nil)
	if err != nil {
		return err
	}
	left := map[string]int64{}
	for _, e := range events {
		if _, seen := left[e.Subject]; !seen && e.TsHi <= v.At { // newest first
			left[e.Subject] = e.TsHi
		}
	}
	for i := range brokers {
		if brokers[i].State == diag.LotLost || brokers[i].State == diag.LotFenced {
			brokers[i].LostSince = left[strconv.Itoa(int(brokers[i].ID))]
		}
	}
	return nil
}
