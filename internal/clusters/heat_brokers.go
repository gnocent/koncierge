package clusters

import (
	"cmp"
	"maps"
	"net/http"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// hourMeans is the mean of the points of each of the heatHours hours from first, in the unit of the series
// (scale divides the integers), null for an hour without a point.
func hourMeans(points []series.Point, first int64, scale float64) []*float64 {
	sum, n := make([]float64, heatHours), make([]int, heatHours)
	for _, p := range points {
		if p.T < first {
			continue
		}
		if i := int((p.T - first) / heatStep); i < heatHours {
			sum[i] += float64(p.V)
			n[i]++
		}
	}
	out := make([]*float64, heatHours)
	for i := range out {
		if n[i] > 0 {
			m := sum[i] / float64(n[i]) / scale
			out[i] = &m
		}
	}
	return out
}

// HeatBroker is a broker of the grid of the bytes in. Agent is false for a broker whose agent gave no
// measure over the 72 hours (none, or one that never answered): its cells are then absent. An agent that
// began in the window has null cells before it did.
type HeatBroker struct {
	ID    int32      `json:"id"`
	Agent bool       `json:"agent"`
	Cells []*float64 `json:"cells,omitempty"`
	// Now is the last measure of the agent (presentPoint), in bytes per second; null without agent or when it is older than 15 min.
	Now *float64 `json:"now"`
}

// HeatRack is the brokers of a rack, by id.
type HeatRack struct {
	Rack    string       `json:"rack"`
	Brokers []HeatBroker `json:"brokers"`
}

// bytesInGrid answers the bytes in of the brokers, in bytes per second, the mean of each hour over 72 hours,
// from the metrics of the agents: a broker without agent has no value, never an estimate.
func (h *handlers) bytesInGrid(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	to := v.At / 1000
	if v.Live {
		to = h.reg.clk.Now().Unix()
	}
	first := heatFirst(to)
	a := c.coll.Agents()
	end := frozenEnd(to, int64(collector.StepAgg), !v.Live, h.reg.clk.Now())
	byRack := map[string][]HeatBroker{}
	with := 0
	for _, b := range v.Topology.Brokers {
		hb := HeatBroker{ID: b.ID}
		if a.BrokersOn {
			blk, err := c.coll.Series(r.Context(), collector.KindBrokerMetric, collector.BrokerSeriesKey(b.ID, brokermetrics.BytesIn), collector.StepAgg, first, to)
			if err != nil {
				h.s.Fail(w, r, err)
				return
			}
			pts := blk.Points(first, end)
			hb.Agent = len(pts) > 0
			if hb.Agent {
				hb.Cells = hourMeans(pts, first, collector.MetricScale)
				// "Now" is judged on the points of the last minutes: the hourly cells are of a coarser step, whose last point is up to
				// that step old.
				nowFrom := to - 4*speedWindow
				nowStep := h.metricStep(c, nowFrom)
				recent, err := c.coll.Series(r.Context(), collector.KindBrokerMetric, collector.BrokerSeriesKey(b.ID, brokermetrics.BytesIn), nowStep, nowFrom, to)
				if err != nil {
					h.s.Fail(w, r, err)
					return
				}
				if n := presentAgentPoint(curveValues(recent.Points(nowFrom, frozenEnd(to, int64(nowStep), !v.Live, h.reg.clk.Now())), false), to, int64(nowStep)); n != nil {
					v := *n / collector.MetricScale
					hb.Now = &v
				}
				with++
			}
		}
		byRack[b.Rack] = append(byRack[b.Rack], hb)
	}
	racks := make([]HeatRack, 0, len(byRack))
	for _, name := range slices.Sorted(maps.Keys(byRack)) {
		bs := byRack[name]
		slices.SortFunc(bs, func(x, y HeatBroker) int { return cmp.Compare(x.ID, y.ID) })
		racks = append(racks, HeatRack{Rack: name, Brokers: bs})
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At    int64 `json:"at"`
		Live  bool  `json:"live"`
		From  int64 `json:"from"`
		Step  int   `json:"step"`
		Hours int   `json:"hours"`
		// On says that the cluster reads the agents of its brokers (its configuration has the section); With
		// counts the brokers with a measure, of Brokers. With at 0 is a cluster without any: nothing to draw.
		On      bool       `json:"on"`
		With    int        `json:"with"`
		Brokers int        `json:"brokers"`
		Racks   []HeatRack `json:"racks"`
	}{v.At, v.Live, first, heatStep, heatHours, a.BrokersOn, with, len(v.Topology.Brokers), racks})
}
