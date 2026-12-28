package clusters

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
)

// KindBrokerRate is the virtual kind of a rate of a broker, keyed "<broker>|bytes_in", "bytes_out" or "messages_in" (and
// "bytes_replicated", "bytes_served", which no agent says): what the agent of the broker measures, the estimate from the
// offsets (broker_est) in the columns where it says nothing. It has no series of its own: brokerRates reads it, for every
// screen.
const KindBrokerRate = "broker_rate"

// rateAgentMetric is the metric of the agent that measures a rate of the estimate of the same name.
var rateAgentMetric = map[string]brokermetrics.Metric{
	"bytes_in": brokermetrics.BytesIn, "bytes_out": brokermetrics.BytesOut, "messages_in": brokermetrics.MessagesIn,
}

// rateRow is a rate of a broker cut into columns. Estimated lists the columns taken from the estimate, Partial those of
// them that leave messages of unknown size out; Measured says that the agent gave at least one column.
type rateRow struct {
	Cells     []*float64
	Estimated []int
	Partial   []int
	Measured  bool
}

// brokerRates reads the rates of keys ("<broker>|<name>") over [from, to] (seconds) in cols columns: the agent of the
// broker where it measured, the estimate otherwise, column by column. silent gives, by broker, the date (ms) from which its
// counters stand still: the 0 of the estimate after it is not a rate. The one function behind the activity of a broker, a
// machine and a rack, the neighbours, /grid and /curve of broker_rate, and the measures of the dashboard.
func (h *handlers) brokerRates(ctx context.Context, c *Cluster, away brokersAway, keys []string, from, to int64, cols int, past bool, silent map[string]int64) (map[string]*rateRow, error) {
	return h.brokerRatesMuting(ctx, c, away, keys, from, to, cols, past, silent, nil)
}

// brokerRatesMuting is brokerRates where the agent of the keys of mute is not read: its estimate stands in every column.
func (h *handlers) brokerRatesMuting(ctx context.Context, c *Cluster, away brokersAway, keys []string, from, to int64, cols int, past bool, silent map[string]int64, mute map[string]bool) (map[string]*rateRow, error) {
	var metricKeys []string
	for _, key := range keys {
		if mute[key] {
			continue
		}
		id, name, _ := strings.Cut(key, "|")
		if m, ok := rateAgentMetric[name]; ok {
			if n, err := strconv.ParseInt(id, 10, 32); err == nil {
				metricKeys = append(metricKeys, collector.BrokerSeriesKey(int32(n), m))
			}
		}
	}
	est, left, err := h.brokerCells(ctx, c, away, collector.KindBrokerEst, keys, from, to, cols, past)
	if err != nil {
		return nil, err
	}
	measured := map[string][]*float64{}
	if len(metricKeys) > 0 {
		if measured, _, err = h.brokerCells(ctx, c, away, collector.KindBrokerMetric, metricKeys, from, to, cols, past); err != nil {
			return nil, err
		}
	}
	out := make(map[string]*rateRow, len(keys))
	for _, key := range keys {
		id, name, _ := strings.Cut(key, "|")
		var agent []*float64
		if m, ok := rateAgentMetric[name]; ok && !mute[key] {
			if n, err := strconv.ParseInt(id, 10, 32); err == nil {
				agent = measured[collector.BrokerSeriesKey(int32(n), m)]
			}
		}
		guess := est[key]
		row := &rateRow{Cells: make([]*float64, cols)}
		var guessed []*float64
		if guess != nil {
			guessed = make([]*float64, cols)
		}
		for i := range row.Cells {
			end := from*1000 + (to-from)*1000*int64(i+1)/int64(cols)
			switch {
			case agent != nil && agent[i] != nil:
				row.Cells[i], row.Measured = agent[i], true
			case guess == nil || guess[i] == nil:
			// The counters of a silent broker stay flat: its 0 is not measured.
			case *guess[i] == 0 && silent[id] > 0 && end > silent[id]:
			default:
				row.Cells[i], guessed[i] = guess[i], guess[i]
				row.Estimated = append(row.Estimated, i)
			}
		}
		row.Partial = partialCols(left[key], guessed, from, to)
		out[key] = row
	}
	return out, nil
}

// brokerRateGrid answers /grid for broker_rate: a row by key, with the columns taken from the estimate and those of them
// that leave messages of unknown size out.
func (h *handlers) brokerRateGrid(w http.ResponseWriter, r *http.Request, c *Cluster, keys []string, from, to int64, cols int, past bool, present int64, silent map[string]int64) {
	for _, key := range keys {
		if id, _, ok := strings.Cut(key, "|"); !ok || strings.Trim(id, "0123456789") != "" || id == "" {
			h.s.Fail(w, r, api.BadRequest("a key of broker_rate is <broker>|bytes_in, bytes_out or messages_in"))
			return
		}
	}
	away, err := c.awayFrom(r.Context(), from*1000, to*1000)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	got, err := h.brokerRates(r.Context(), c, away, keys, from, to, cols, past, silent)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	type row struct {
		Key        string     `json:"key"`
		Cells      []*float64 `json:"cells"`
		Now        *float64   `json:"now"`
		Estimated  []int      `json:"estimated,omitempty"`
		Partial    []int      `json:"partial,omitempty"`
		NowPartial bool       `json:"now_partial,omitempty"`
	}
	rows := make([]row, len(keys))
	for i, key := range keys {
		g := got[key]
		rows[i] = row{Key: key, Cells: g.Cells, Estimated: g.Estimated, Partial: g.Partial}
		// "Now" is the value of the last column when it ends within the quarter of an hour of the date.
		if n := len(g.Cells); n > 0 && g.Cells[n-1] != nil && present > to-3*speedWindow {
			rows[i].Now = g.Cells[n-1]
			rows[i].NowPartial = len(g.Partial) > 0 && g.Partial[len(g.Partial)-1] == n-1
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Kind  string  `json:"kind"`
		From  int64   `json:"from"`
		Step  float64 `json:"step"`
		Cols  int     `json:"cols"`
		Speed bool    `json:"speed"`
		Rows  []row   `json:"rows"`
	}{KindBrokerRate, from, float64(to-from) / float64(cols), cols, false, rows})
}

// silentOf gives, by broker, the date (ms) from which it has been silent at the date of the view.
func silentOf(v *view) map[string]int64 {
	out := map[string]int64{}
	for id, s := range v.stale() {
		if s.Since > 0 {
			out[strconv.Itoa(int(id))] = s.Since
		}
	}
	return out
}

// rateCurveStep is the width of the points of a curve of broker_rate: the slice of the estimate.
const rateCurveStep = int64(collector.StepAgg)

// rateCurveOf is the curve of a key of broker_rate: its points and the dates of those taken from the estimate and of
// those that leave messages of unknown size out.
type rateCurveOf struct {
	points, estimated, partial []CurvePoint
}

// rateCurves is the curve of each key of broker_rate: its columns of 5 min (brokerRates, read once for all the keys), with
// the dates of those taken from the estimate and of those that leave messages of unknown size out.
func (h *handlers) rateCurves(ctx context.Context, c *Cluster, keys []string, from, to int64, past bool) (map[string]rateCurveOf, error) {
	cols := int(max(1, min((to-from)/rateCurveStep, gridMaxCols*4)))
	away, err := c.awayFrom(ctx, from*1000, to*1000)
	if err != nil {
		return nil, err
	}
	got, err := h.brokerRates(ctx, c, away, keys, from, to, cols, past, nil)
	if err != nil {
		return nil, err
	}
	at := func(i int) int64 { return from + (to-from)*int64(i)/int64(cols) }
	out := make(map[string]rateCurveOf, len(keys))
	for _, key := range keys {
		row := got[key]
		var cv rateCurveOf
		for i, v := range row.Cells {
			if v != nil {
				cv.points = append(cv.points, CurvePoint{at(i), *v})
			}
		}
		for _, i := range row.Estimated {
			cv.estimated = append(cv.estimated, CurvePoint{T: at(i)})
		}
		for _, i := range row.Partial {
			cv.partial = append(cv.partial, CurvePoint{T: at(i)})
		}
		out[key] = cv
	}
	return out, nil
}

// rateCurve is rateCurves for one key.
func (h *handlers) rateCurve(ctx context.Context, c *Cluster, key string, from, to int64, past bool) (points []CurvePoint, estimated, partial []int64, err error) {
	got, err := h.rateCurves(ctx, c, []string{key}, from, to, past)
	if err != nil {
		return nil, nil, nil, err
	}
	cv := got[key]
	for _, p := range cv.estimated {
		estimated = append(estimated, p.T)
	}
	for _, p := range cv.partial {
		partial = append(partial, p.T)
	}
	return cv.points, estimated, partial, nil
}

// markEstimated is markUnsized for broker_rate: an object is a floor when a key of it has, in the last quarter of an hour, a
// column taken from the estimate that leaves messages of unknown size out (brokerRates says it, as every screen does).
func (h *handlers) markEstimated(ctx context.Context, c *Cluster, keysOf map[string][]string, objects []dataObject) error {
	now := h.valueClock(c)
	from := now - 3*speedWindow
	floor := map[string]bool{}
	var all []string
	for _, keys := range keysOf {
		all = append(all, keys...)
	}
	curves, err := h.rateCurves(ctx, c, slices.Compact(slices.Sorted(slices.Values(all))), from, now, false)
	if err != nil {
		return err
	}
	for k, cv := range curves {
		floor[k] = len(cv.partial) > 0
	}
	for i := range objects {
		keys, ok := keysOf[objects[i].Name]
		if !ok {
			keys = all
		}
		if objects[i].Value != nil && slices.ContainsFunc(keys, func(k string) bool { return floor[k] }) {
			objects[i].AtLeast = true
		}
	}
	return nil
}

// rateValues is latestOf for broker_rate: the value of now of each key (rateNow) at the date of the last collection.
func (h *handlers) rateValues(ctx context.Context, c *Cluster, keys []string) (map[string]float64, error) {
	got, err := h.rateNow(ctx, c, keys, h.valueClock(c), false)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(keys))
	for k, n := range got {
		out[k] = n.Value
	}
	return out, nil
}

// rateNow is the value of now of each key at the date to (seconds): the last reading of the agent
// while it speaks, else the last column of the quarter of an hour of the estimate, and whether it is an estimate and a floor. An agent whose last reading is older than presentFor
// does not speak of now: the estimate stands in its place. A key without a value is absent. The one reading behind the
// dashboard, the traffic of the map and the lot.
func (h *handlers) rateNow(ctx context.Context, c *Cluster, keys []string, to int64, past bool) (map[string]*byteRate, error) {
	from := to - 3*speedWindow
	mute := map[string]bool{}
	measured := map[string]float64{}
	step := h.metricStep(c, from)
	live := map[string]collector.BrokerAgent{}
	if !past {
		for _, a := range c.coll.Agents().Brokers {
			live[a.Name] = a
		}
	}
	for _, k := range keys {
		id, name, _ := strings.Cut(k, "|")
		m, ok := rateAgentMetric[name]
		n, err := strconv.ParseInt(id, 10, 32)
		if !ok || err != nil {
			continue
		}
		if !past {
			// The live reading of the agent, as it said it.
			if a := live[id]; presentValue(a.OK, a.ValuesAt, h.reg.clk.Now().UnixMilli()) {
				if v, ok := a.Values[m]; ok {
					measured[k] = v
					continue
				}
			}
			mute[k] = true
			continue
		}
		blk, err := c.coll.Series(ctx, collector.KindBrokerMetric, collector.BrokerSeriesKey(int32(n), m), step, from, to)
		if err != nil {
			return nil, err
		}
		if v := presentAgentPoint(curveValues(blk.Points(from, frozenEnd(to, int64(step), past, h.reg.clk.Now())), false), to, int64(step)); v != nil {
			measured[k] = *v / collector.MetricScale
		} else {
			mute[k] = true
		}
	}
	cols := int(max(1, (to-from)/rateCurveStep))
	away, err := c.awayFrom(ctx, from*1000, to*1000)
	if err != nil {
		return nil, err
	}
	got, err := h.brokerRatesMuting(ctx, c, away, keys, from, to, cols, past, nil, mute)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*byteRate, len(keys))
	for _, k := range keys {
		if v, ok := measured[k]; ok {
			out[k] = &byteRate{Value: v}
			continue
		}
		row := got[k]
		for i := len(row.Cells) - 1; i >= 0; i-- {
			if row.Cells[i] != nil {
				out[k] = &byteRate{Value: *row.Cells[i], Estimated: slices.Contains(row.Estimated, i), Partial: slices.Contains(row.Partial, i)}
				break
			}
		}
	}
	return out, nil
}

// rateFold is blockSeriesFold for broker_rate with a sum or a maximum: the points of each key (rateCurve) folded by date.
func (h *handlers) rateFold(ctx context.Context, c *Cluster, keys []string, reduce string, from, to int64, past bool, seen map[string]map[int64]bool) ([]CurvePoint, error) {
	perT := map[int64]float64{}
	curves, err := h.rateCurves(ctx, c, keys, from, to, past)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		for _, p := range curves[k].points {
			if seen != nil { // the dates each key has a measure at, for the members a total is missing
				if seen[k] == nil {
					seen[k] = map[int64]bool{}
				}
				seen[k][p.T] = true
			}
			switch v, ok := perT[p.T]; {
			case !ok || reduce == "sum":
				perT[p.T] = v + p.V
			case reduce == "min":
				perT[p.T] = min(v, p.V)
			default:
				perT[p.T] = max(v, p.V)
			}
		}
	}
	out := make([]CurvePoint, 0, len(perT))
	for t, v := range perT {
		out = append(out, CurvePoint{t, v})
	}
	slices.SortFunc(out, func(a, b CurvePoint) int { return int(a.T - b.T) })
	return out, nil
}
