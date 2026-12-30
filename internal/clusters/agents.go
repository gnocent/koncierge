package clusters

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// registerAgents adds the routes of the metrics of the agents of the brokers and of the
// hosts.
func registerAgents(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/agents", api.Reader, h.agents)
	s.Handle("GET /api/v1/clusters/{id}/brokers/{broker}/metrics", api.Reader, h.brokerMetrics)
	s.Handle("GET /api/v1/clusters/{id}/hosts/{host}/metrics", api.Reader, h.hostMetrics)
}

// agentIssues says what is wrong with the agents of the cluster and with what they
// measure, as they were last read. Only the live view has them: the readings are not kept
// as such, only their series.
func (c *Cluster) agentIssues(ctx context.Context, keepObjects bool) []diag.Issue {
	a := c.coll.Agents()
	if !a.BrokersOn && !a.HostsOn {
		return nil
	}
	in := diag.AgentInput{Idle: map[int32]float64{}, NetIdle: map[int32]float64{}, KeepObjects: keepObjects}
	for _, b := range a.Brokers {
		id, _ := strconv.Atoi(b.Name)
		switch {
		case b.Tried && !b.OK:
			in.SilentBrokers = append(in.SilentBrokers, diag.SilentAgent{Name: b.Name, Brokers: []int32{int32(id)}, Since: b.Since, Detail: b.Address + ": " + b.Error})
		case b.OK:
			if b.IdleN >= collector.IdleSamples {
				in.Idle[int32(id)] = b.Idle
			}
			if b.NetIdleN >= collector.IdleSamples {
				in.NetIdle[int32(id)] = b.NetIdle
			}
		}
	}
	var topo *source.Topology
	if c.coll != nil {
		topo = c.coll.Latest().Topology
	}
	objective := float64(c.DiskTarget()) / 100
	for _, h := range a.Hosts {
		if h.Tried && !h.OK {
			in.SilentHosts = append(in.SilentHosts, diag.SilentAgent{Name: h.Name, Brokers: h.Brokers, Since: h.Since, Detail: h.Address + ": " + h.Error})
			continue
		}
		for k, v := range h.Values {
			if k.Metric == collector.HostFSUsed && !brokerHoldsFS(topo, h, k.Item) {
				in.Filesystems = append(in.Filesystems, diag.HostFS{Host: h.Name, Mount: k.Item, Used: v, Brokers: h.Brokers, Limit: logDirLimit(topo, h, k.Item, objective)})
			}
		}
	}
	if items, _ := c.saturation(ctx); items != nil {
		in.Fills, in.SaturationDays = hostFills(items, func(host, mount string) bool {
			for _, h := range a.Hosts {
				if h.Name == host {
					return brokerHoldsFS(topo, h, mount)
				}
			}
			return false
		}), int(c.satDays.Load())
	}
	return diag.AgentIssues(in)
}

// agentOut is the state of an agent, as the API says it.
type agentOut struct {
	collector.AgentState
	// Brokers are the brokers that run on a host.
	Brokers []int32 `json:"brokers,omitempty"`
	// Controller says that a broker is a controller too.
	Controller bool `json:"controller,omitempty"`
}

type agentsOut struct {
	Brokers agentSetOut `json:"brokers"`
	Hosts   agentSetOut `json:"hosts"`
}

type agentSetOut struct {
	// On says that the cluster reads them (its configuration has the section).
	On     bool       `json:"on"`
	Source string     `json:"source,omitempty"`
	Items  []agentOut `json:"items"`
}

func (c *Cluster) agentsOut() agentsOut {
	a := c.coll.Agents()
	out := agentsOut{
		Brokers: agentSetOut{On: a.BrokersOn, Source: a.Source, Items: []agentOut{}},
		Hosts:   agentSetOut{On: a.HostsOn, Items: []agentOut{}},
	}
	for _, b := range a.Brokers {
		out.Brokers.Items = append(out.Brokers.Items, agentOut{AgentState: b.AgentState, Controller: b.Controller})
	}
	for _, h := range a.Hosts {
		out.Hosts.Items = append(out.Hosts.Items, agentOut{AgentState: h.AgentState, Brokers: h.Brokers})
	}
	return out
}

// agents gives the state of the agents of the cluster: which are read, which answer,
// what they lack. Nothing here is a value of a metric.
func (h *handlers) agents(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	api.WriteJSON(w, http.StatusOK, c.agentsOut())
}

// Trends: what the last 15 minutes did against the 15 before.
const (
	trendSpan = 15 * time.Minute
	// A capture of the topology that is not within staleAfter of the date asked is not the cluster of that date (the values
	// of an agent are judged on presentFor).
	staleAfter = 5 * time.Minute
	// trendShare is how much of the greater mean a change must be to be a trend.
	trendShare = 0.10
)

// metricOut is one metric of an agent, at a date: its latest value, its mean over the last
// 15 minutes, and how it moves.
type metricOut struct {
	Metric string `json:"metric"`
	// Item is the mount point, the disk or the interface of a metric of a host.
	Item string `json:"item,omitempty"`
	Unit string `json:"unit"`
	// Value is the latest value within a few minutes of the date, null when there is none.
	Value *float64 `json:"value"`
	// At is its date, in ms.
	At  int64    `json:"at,omitempty"`
	Avg *float64 `json:"avg_15m"`
	// Trend is rising, falling or steady: the mean of the last 15 minutes against the 15
	// before, when both exist.
	Trend string `json:"trend,omitempty"`
	// Missing says that the agent did not give it at its last reading.
	Missing bool `json:"missing,omitempty"`
}

// metricsDate reads the date asked: absent is now, and live.
func (h *handlers) metricsDate(w http.ResponseWriter, r *http.Request, c *Cluster) (to int64, live, ok bool) {
	if r.URL.Query().Get("at") == "" {
		return c.clk.Now().UnixMilli(), true, true
	}
	at, err := h.s.TimeParam(r, "at")
	if err != nil {
		h.s.Fail(w, r, err)
		return 0, false, false
	}
	return at.UnixMilli(), false, true
}

// metricWindow gives the step of the series to read at a date (ms) and the start (seconds) of the window that
// holds the last 15 minutes and the 15 before: the minute series within their retention, the five minutes
// ones beyond it, over a window twice as long.
func (c *Cluster) metricWindow(to int64) (step int32, from int64) {
	step, back := collector.StepCoarse, 2*trendSpan
	if to/1000 < c.clk.Now().Add(-c.Cfg.Retention.Coarse).Unix() {
		step, back = collector.StepAgg, 4*trendSpan
	}
	return step, to/1000 - int64(back/time.Second)
}

// metricAt reads a series around a date and says its latest value, its mean over the last
// 15 minutes and its trend. The minute series answer within their retention, the five minutes
// ones beyond it. A past date reads the finished slices only (see frozenEnd).
func (c *Cluster) metricAt(ctx context.Context, kind, key string, to int64, live bool, out *metricOut) error {
	step, from := c.metricWindow(to)
	b, err := c.coll.Series(ctx, kind, key, step, from, to/1000)
	if err != nil {
		return err
	}
	pts := b.Points(from, frozenEnd(to/1000, int64(step), !live, c.clk.Now()))
	if len(pts) == 0 {
		return nil
	}
	last := pts[len(pts)-1]
	if to/1000-last.T <= presentSecs {
		v := float64(last.V) / collector.MetricScale
		out.Value, out.At = &v, last.T*1000
	}
	recent, before := meanOf(pts, to/1000-int64(trendSpan/time.Second), to/1000+1), meanOf(pts, to/1000-int64(2*trendSpan/time.Second), to/1000-int64(trendSpan/time.Second))
	// A mean of percentiles is no percentile: a p99 has no mean over 15 minutes.
	if recent != nil && !brokermetrics.IsPercentile(brokermetrics.Metric(out.Metric)) {
		out.Avg = recent
	}
	if recent != nil && before != nil {
		switch d := *recent - *before; {
		case math.Abs(d) <= trendShare*math.Max(math.Abs(*recent), math.Abs(*before)):
			out.Trend = "steady"
		case d > 0:
			out.Trend = "rising"
		default:
			out.Trend = "falling"
		}
	}
	return nil
}

// meanOf is the mean of the points in [from, to) seconds, in the unit of the metric.
func meanOf(pts []series.Point, from, to int64) *float64 {
	sum, n := 0.0, 0
	for _, p := range pts {
		if p.T >= from && p.T < to {
			sum += float64(p.V)
			n++
		}
	}
	if n == 0 {
		return nil
	}
	m := sum / float64(n) / collector.MetricScale
	return &m
}

func (h *handlers) brokerMetrics(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("the broker is a number"))
		return
	}
	to, live, ok := h.metricsDate(w, r, c)
	if !ok {
		return
	}
	a := c.coll.Agents()
	if !a.BrokersOn {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_metrics", "this cluster does not read the metrics of its brokers (no metrics section in its configuration)"))
		return
	}
	var state *agentOut
	missing := map[string]bool{}
	for _, b := range a.Brokers {
		if b.Name == strconv.Itoa(int(id)) {
			state = &agentOut{AgentState: b.AgentState, Controller: b.Controller}
			for _, m := range b.Missing {
				missing[m] = true
			}
		}
	}
	if live && state == nil {
		h.s.Fail(w, r, api.NotFound("unknown broker, or not read yet"))
		return
	}
	items := make([]metricOut, 0, 21)
	for _, d := range brokermetrics.Catalog() {
		m := metricOut{Metric: string(d.Metric), Unit: d.Unit, Missing: live && state != nil && state.OK && missing[string(d.Metric)]}
		if err := c.metricAt(r.Context(), collector.KindBrokerMetric, collector.BrokerSeriesKey(int32(id), d.Metric), to, live, &m); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		items = append(items, m)
	}
	if !live && !anyValue(items) {
		h.s.Fail(w, r, api.NotFound("no metrics for this broker at that date"))
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At     int64       `json:"at"`
		Live   bool        `json:"live"`
		Broker int32       `json:"broker"`
		Source string      `json:"source"`
		State  *agentOut   `json:"state,omitempty"`
		Items  []metricOut `json:"items"`
	}{to, live, int32(id), a.Source, liveState(state, live), items})
}

// liveState gives the state of an agent for the live view only: a date in the past has
// the series, not the state of the moment.
func liveState(s *agentOut, live bool) *agentOut {
	if !live {
		return nil
	}
	return s
}

func anyValue(items []metricOut) bool {
	return slices.ContainsFunc(items, func(m metricOut) bool { return m.Value != nil || m.Avg != nil })
}

// hostUnits gives the unit of each metric of a host.
var hostUnits = func() map[hostmetrics.Metric]string {
	m := map[hostmetrics.Metric]string{hostmetrics.CPUBusy: "ratio", collector.HostMemoryUsed: "ratio", collector.HostFSUsed: "ratio"}
	for _, d := range hostmetrics.Catalog() {
		m[d.Metric] = d.Unit
	}
	// CPU busy seconds are read as the ratio CPUBusy, and the raw seconds are not kept.
	delete(m, hostmetrics.CPUBusySeconds)
	delete(m, hostmetrics.CPUTotalSeconds)
	return m
}()

// hostOrder is the order in which the metrics of a host are listed.
var hostOrder = []hostmetrics.Metric{
	hostmetrics.CPUBusy, hostmetrics.CPUCores, collector.HostMemoryUsed, hostmetrics.MemoryTotal, hostmetrics.MemoryAvailable,
	collector.HostFSUsed, hostmetrics.FSSize, hostmetrics.FSFree, hostmetrics.FSAvail,
	hostmetrics.DiskRead, hostmetrics.DiskWritten, hostmetrics.DiskIOTime, hostmetrics.NetReceived, hostmetrics.NetTransmitted,
}

func (h *handlers) hostMetrics(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	name := r.PathValue("host")
	to, live, ok := h.metricsDate(w, r, c)
	if !ok {
		return
	}
	a := c.coll.Agents()
	if !a.HostsOn {
		h.s.Fail(w, r, api.Error(http.StatusNotFound, "no_metrics", "this cluster does not read the metrics of its hosts (no node_exporter settings in its hosts section)"))
		return
	}
	var host *collector.HostAgent
	for i := range a.Hosts {
		if a.Hosts[i].Name == name {
			host = &a.Hosts[i]
		}
	}
	// The items of the host (its mount points, disks and interfaces) come from its last reading when the view
	// is the live one and it has answered since the start. Otherwise they come from the series kept: at a date
	// in the past they are those it had then, and a host that has not answered yet, or is no longer read, is
	// known by its series. Nothing is unknown while series exist.
	var keys []hostmetrics.Key
	if live && host != nil && len(host.Values) > 0 {
		keys = make([]hostmetrics.Key, 0, len(host.Values))
		for k := range host.Values {
			keys = append(keys, k)
		}
	} else {
		step, from := c.metricWindow(to)
		var err error
		if keys, err = c.coll.HostMetricKeys(r.Context(), name, step, from, to/1000); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	if len(keys) == 0 && (host == nil || !live) {
		if host == nil && live {
			h.s.Fail(w, r, api.NotFound("unknown host, or not read yet"))
		} else {
			h.s.Fail(w, r, api.NotFound("no metrics for this host at that date"))
		}
		return
	}
	if host == nil { // the series of a host that is no longer read
		host = &collector.HostAgent{AgentState: collector.AgentState{Name: name}}
	}
	rank := func(m hostmetrics.Metric) int { return slices.Index(hostOrder, m) }
	slices.SortFunc(keys, func(a, b hostmetrics.Key) int {
		if x, y := rank(a.Metric), rank(b.Metric); x != y {
			return x - y
		}
		switch {
		case a.Item < b.Item:
			return -1
		case a.Item > b.Item:
			return 1
		}
		return 0
	})
	missing := map[string]bool{}
	for _, m := range host.Missing {
		missing[m] = true
	}
	items := make([]metricOut, 0, len(keys))
	for _, k := range keys {
		unit, known := hostUnits[k.Metric]
		if !known {
			continue
		}
		m := metricOut{Metric: string(k.Metric), Item: k.Item, Unit: unit}
		if err := c.metricAt(r.Context(), collector.KindHostMetric, collector.HostSeriesKey(host.Name, k), to, live, &m); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		items = append(items, m)
	}
	// A metric the agent lacks has no key: it is listed apart, by name.
	lacking := []metricOut{}
	for _, d := range hostmetrics.Catalog() {
		if live && host.OK && missing[string(d.Metric)] {
			if unit, ok := hostUnits[d.Metric]; ok {
				lacking = append(lacking, metricOut{Metric: string(d.Metric), Unit: unit, Missing: true})
			}
		}
	}
	var state *agentOut // only an agent that is still read has one
	if read := slices.ContainsFunc(a.Hosts, func(x collector.HostAgent) bool { return x.Name == name }); read {
		state = &agentOut{AgentState: host.AgentState, Brokers: host.Brokers}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At     int64       `json:"at"`
		Live   bool        `json:"live"`
		Host   string      `json:"host"`
		State  *agentOut   `json:"state,omitempty"`
		Items  []metricOut `json:"items"`
		Lacked []metricOut `json:"lacking"`
	}{to, live, name, liveState(state, live), items, lacking})
}

// logDirLimit is the objective of filling of the cluster for a file system of a host that holds a log directory of a broker of
// the host: the longest mount that starts the path of the directory, unless the two sizes are known and differ (the path of a
// broker in a container is not one of the machine); 0, the default of a machine, for the others.
func logDirLimit(topo *source.Topology, h collector.HostAgent, mount string, objective float64) float64 {
	if topo == nil || objective <= 0 {
		return 0
	}
	mounts := map[string]bool{}
	for k := range h.Values {
		if k.Metric == collector.HostFSUsed {
			mounts[k.Item] = true
		}
	}
	for _, d := range topo.LogDirs {
		if !slices.Contains(h.Brokers, d.Broker) {
			continue
		}
		best := ""
		for m := range mounts {
			if (d.Dir == m || strings.HasPrefix(d.Dir, strings.TrimSuffix(m, "/")+"/")) && len(m) > len(best) {
				best = m
			}
		}
		size := h.Values[hostmetrics.Key{Metric: hostmetrics.FSSize, Item: mount}]
		if best == mount && (d.Total <= 0 || size <= 0 || size == float64(d.Total)) {
			return objective
		}
	}
	return 0
}

// fsSizeTolerance is how far the free share of a file system may be from the one that a broker reports for the same disk
// (the two readings are a few seconds apart).
const fsSizeTolerance = 0.01

// brokerHoldsFS says that a file system of a host is the disk of a log directory of a broker of the host that says its size:
// the problem of the broker (disk_full, disk_saturation) tells it, the machine does not tell it a second time. The disk is the one
// that has the same total and the same free share, to a hundredth; a file system whose size is not read is the one that is the
// longest start of the path of the directory. The path alone is not enough when the sizes are known: "/" starts every path of a
// container.
func brokerHoldsFS(topo *source.Topology, h collector.HostAgent, mount string) bool {
	if topo == nil {
		return false
	}
	size, hasSize := h.Values[hostmetrics.Key{Metric: hostmetrics.FSSize, Item: mount}]
	avail, hasAvail := h.Values[hostmetrics.Key{Metric: hostmetrics.FSAvail, Item: mount}]
	// The values of a machine that is mute are old: its free space is not compared to the one the broker reads now.
	mute := h.Tried && !h.OK
	for _, d := range topo.LogDirs {
		if !slices.Contains(h.Brokers, d.Broker) || d.Total <= 0 || d.Usable < 0 || d.Err != "" {
			continue
		}
		if hasSize && hasAvail && size > 0 {
			if size == float64(d.Total) && (mute || math.Abs(avail/size-float64(d.Usable)/float64(d.Total)) <= fsSizeTolerance) {
				return true
			}
			continue
		}
		best := ""
		for k := range h.Values {
			if k.Metric == collector.HostFSUsed && (d.Dir == k.Item || strings.HasPrefix(d.Dir, strings.TrimSuffix(k.Item, "/")+"/")) && len(k.Item) > len(best) {
				best = k.Item
			}
		}
		if best == mount {
			return true
		}
	}
	return false
}
