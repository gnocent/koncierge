package clusters

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// neighbourRate is what a broker writes or gives to read in each column, for the bars that follow the pointer; Values is
// null for a broker that is gone.
type neighbourRate struct {
	ID     int32      `json:"id"`
	Rack   string     `json:"rack"`
	Values []*float64 `json:"values"`
}

// brokerNeighboursOut is a broker against the others over a window of Cols columns. Written and Read are what it takes in
// and gives out; WrittenBy is what each broker takes in. UnevenSince and UnevenBefore are told of what is written.
type brokerNeighboursOut struct {
	At        int64                  `json:"at"`
	Live      bool                   `json:"live"`
	From      int64                  `json:"from"`
	To        int64                  `json:"to"`
	Cols      int                    `json:"cols"`
	Scope     string                 `json:"scope"`
	Estimated bool                   `json:"estimated"`
	Written   []diag.NeighbourColumn `json:"written"`
	// Read is absent for a broker whose consumers may read elsewhere and that no agent measures.
	Read         []diag.NeighbourColumn `json:"read,omitempty"`
	WrittenBy    []neighbourRate        `json:"written_by"`
	UnevenSince  int64                  `json:"uneven_since,omitempty"`
	UnevenBefore bool                   `json:"uneven_before,omitempty"`
}

// shortRate keeps the four first digits of a rate: a column is a drawing, and 40 brokers by 96 columns travel.
func shortRate(v *float64) {
	if v != nil {
		*v, _ = strconv.ParseFloat(strconv.FormatFloat(*v, 'g', 4, 64), 64)
	}
}

// brokerNeighbours answers a broker against its neighbours, column by column, on what it writes and gives to read. The
// rates come from the same series as /brokers/lot and /grid: the agent of the broker where it measured, the estimate of
// broker_est otherwise. The brokers that weigh on the medians are those of the lot at the date of the view.
func (h *handlers) brokerNeighbours(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(r.PathValue("broker"), 10, 32)
	if err != nil {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}
	id := int32(n)
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	cols, err := api.IntParam(r, "cols", timeCols, 1, gridMaxCols)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	day := (24 * time.Hour).Milliseconds()
	fromMs, toMs, ok := h.window(w, r, day)
	if !ok {
		return
	}
	// The period of a past date ends at it.
	q := r.URL.Query()
	if !v.Live && q.Get("to") == "" {
		toMs = v.At
		if q.Get("from") == "" {
			fromMs = toMs - day
		}
	}
	from, to := fromMs/1000, toMs/1000
	if to <= from {
		h.s.Fail(w, r, api.BadRequest("the window must last a second at least"))
		return
	}

	known, err := c.hist.KnownBrokers(r.Context(), v.At)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var brokers []diag.LotBroker
	m := diag.BuildMap(diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts, Known: known, Stale: v.stale()})
	for _, rack := range m.Racks {
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				brokers = append(brokers, diag.LotBroker{ID: b.ID, Rack: rack.Name, State: diag.LotState(b.Fenced, b.Lost, b.StaleSince > 0, b.Replicas == 0)})
			}
		}
	}
	slices.SortFunc(brokers, func(x, y diag.LotBroker) int { return cmp.Compare(x.ID, y.ID) })
	if !slices.ContainsFunc(brokers, func(b diag.LotBroker) bool { return b.ID == id }) {
		h.s.Fail(w, r, api.NotFound("unknown broker"))
		return
	}

	away, err := c.awayFrom(r.Context(), fromMs, toMs)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}

	past := q.Get("at") != ""
	var rateKeys []string
	for _, b := range brokers {
		rateKeys = append(rateKeys, strconv.Itoa(int(b.ID))+"|bytes_in", strconv.Itoa(int(b.ID))+"|bytes_out")
	}
	rates, err := h.brokerRates(r.Context(), c, away, rateKeys, from, to, cols, past, silentOf(v))
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}

	times := make([]int64, cols)
	for i := range times {
		times[i] = fromMs + (toMs-fromMs)*int64(i)/int64(cols)
	}
	against := func(estimate string) (diag.Neighbours, []diag.NeighbourBroker) {
		list := make([]diag.NeighbourBroker, len(brokers))
		for i, b := range brokers {
			nb := diag.NeighbourBroker{ID: b.ID, Rack: b.Rack, Counted: b.State == diag.LotOK, Values: make([]*float64, cols), Away: make([]bool, cols)}
			rate := rates[strconv.Itoa(int(b.ID))+"|"+estimate]
			nb.Values, nb.Estimated = rate.Cells, len(rate.Estimated) > 0
			for j := range nb.Away {
				nb.Away[j] = away.during(strconv.Itoa(int(b.ID)), times[j], fromMs+(toMs-fromMs)*int64(j+1)/int64(cols))
			}
			list[i] = nb
		}
		res := diag.NeighboursOf(id, list, times, diag.LotFloor(estimate))
		for _, col := range res.Columns {
			shortRate(col.Own)
			shortRate(col.ClusterMedian)
			shortRate(col.ClusterSum)
			if col.Rack != nil {
				shortRate(&col.Rack.Min)
				shortRate(&col.Rack.Median)
				shortRate(&col.Rack.Max)
			}
		}
		return res, list
	}
	written, list := against("bytes_in")
	read, _ := against("bytes_out")
	out := brokerNeighboursOut{At: v.At, Live: v.Live, From: fromMs, To: toMs, Cols: cols, Scope: written.Scope,
		Estimated: written.Estimated || read.Estimated, Written: written.Columns, Read: read.Columns,
		WrittenBy: make([]neighbourRate, len(list)), UnevenSince: written.UnevenSince, UnevenBefore: written.UnevenBefore}
	for i, b := range list {
		out.WrittenBy[i] = neighbourRate{ID: b.ID, Rack: b.Rack}
		if s := brokers[i].State; s != diag.LotLost && s != diag.LotFenced {
			for _, value := range b.Values {
				shortRate(value)
			}
			out.WrittenBy[i].Values = b.Values
		}
	}
	// No value of its own, and a reason why none can be estimated: nothing is said of what it gives to read.
	if b := v.Topology.Broker(id); b != nil && (len(b.Config) == 0 || strings.TrimSpace(b.Config["replica.selector.class"]) == source.RackAwareSelector) &&
		!slices.ContainsFunc(read.Columns, func(col diag.NeighbourColumn) bool { return col.Own != nil }) {
		out.Read = nil
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// brokerCells reads the series of the keys of brokers ("id|name", of broker_est or broker_metric) at once and cuts each
// into the columns of [from, to] (seconds), as /grid does; left are, by key, the slices whose bytes leave messages of
// unknown size out. past says that the view is at a past date.
func (h *handlers) brokerCells(ctx context.Context, c *Cluster, away brokersAway, kind string, keys []string, from, to int64, cols int, past bool) (out map[string][]*float64, left map[string][]int64, err error) {
	step, counter := h.gridStep(c, kind, from), curveKinds[kind]
	read := from
	if counter {
		read -= int64(step) // a speed rests on the point before it
	}
	wanted := keys
	if kind == collector.KindBrokerEst {
		for _, key := range keys {
			wanted = append(slices.Clip(wanted), collector.UnsizedKey(key))
		}
	}
	blocks, err := c.coll.SeriesOf(ctx, kind, wanted, step, read, to)
	if err != nil {
		return nil, nil, err
	}
	end := frozenEnd(to, int64(step), past, h.reg.clk.Now())
	curve := h.curveCutter(ctx, c, kind, step, past)
	out, left = make(map[string][]*float64, len(keys)), map[string][]int64{}
	for _, key := range keys {
		blk, ok := blocks[key]
		if !ok {
			continue
		}
		points, covers, err := curve(key, blk.Points(read, end))
		if err != nil {
			return nil, nil, err
		}
		if kind == collector.KindBrokerEst {
			// A rate of 0 where messages of unknown size were counted is not measured, as /grid says it.
			if u, ok := blocks[collector.UnsizedKey(key)]; ok {
				points, left[key] = splitUnsized(points, slicesThatRose(u.Points(read, end)))
			}
			// The counters of a broker that is gone stay flat: no rate of those slices is its own.
			id, _, _ := strings.Cut(key, "|")
			points = slices.DeleteFunc(points, func(p CurvePoint) bool { return away.during(id, p.T*1000, (p.T+int64(step))*1000) })
		}
		out[key] = gridCellsOver(points, covers, from, to, cols, foldOf(kind, key))
	}
	return out, left, nil
}

// brokersAway are the stretches (ms) during which each broker, by its id, was out of the cluster.
type brokersAway map[string][][2]int64

func (a brokersAway) during(broker string, from, to int64) bool {
	return slices.ContainsFunc(a[broker], func(s [2]int64) bool { return s[0] < to && s[1] > from })
}

// awayFrom reads them in the journal for the window: a departure lasts until the next arrival, and an arrival alone says
// that the broker was not there before. A departure older than lostWindow before the window is not looked for.
func (c *Cluster) awayFrom(ctx context.Context, from, to int64) (brokersAway, error) {
	events, _, err := c.hist.Events(ctx, from-lostWindow, to, []string{store.EvBrokerLeft, store.EvBrokerJoined}, 5000, nil)
	if err != nil {
		return nil, err
	}
	out := brokersAway{}
	for _, e := range slices.Backward(events) { // oldest first
		s := out[e.Subject]
		open := len(s) > 0 && s[len(s)-1][1] == math.MaxInt64
		switch {
		case e.Type == store.EvBrokerLeft && !open:
			s = append(s, [2]int64{e.TsLo, math.MaxInt64})
		case e.Type == store.EvBrokerJoined && open:
			s[len(s)-1][1] = e.TsHi
		case e.Type == store.EvBrokerJoined && len(s) == 0:
			s = append(s, [2]int64{math.MinInt64, e.TsHi})
		}
		out[e.Subject] = s
	}
	return out, nil
}
