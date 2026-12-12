package clusters

import (
	"net/http"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// usualBandMax bounds the window of a band: the 7 days before it are read as well.
const usualBandMax = 31 * 24 * time.Hour

// registerUsual adds the route of the band of the usual values of one series.
func registerUsual(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/usual-band", api.Reader, h.usualBand)
}

// usualBand gives the usual value of each hour of a window for one series, to be drawn behind its curve: the
// median, over the 7 days before each hour, of the mean of the same hour of the day (usual.go), the hours
// being those of the zone of the server. The series is read on demand, for the one object shown; a hour
// whose usual is not known has no point.
func (h *handlers) usualBand(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind, key := q.Get("kind"), q.Get("key")
	if key == "" {
		h.s.Fail(w, r, api.BadRequest("key is required"))
		return
	}
	rate, known := usualIsRate(kind, key)
	if !known {
		h.s.Fail(w, r, api.BadRequest("kind is topic_end, group_commit, group_lag or group_total, or broker_metric for bytes_in, bytes_out, messages_in or process_cpu"))
		return
	}
	fromMs, toMs, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	if time.Duration(toMs-fromMs)*time.Millisecond > usualBandMax {
		h.s.Fail(w, r, api.BadRequest("the window is at most 31 days"))
		return
	}
	if c.coll == nil {
		h.s.Fail(w, r, api.NotFound("cluster not open"))
		return
	}
	loc := c.usualLocation()
	from, to := time.UnixMilli(fromMs), time.UnixMilli(toMs)
	// The days before the first hour, and a slot more for the first rate of a counter.
	y, m, d := from.In(loc).Date()
	start := time.Date(y, m, d-usualDays, 0, 0, 0, 0, loc).Unix() - usualSlot
	b, err := c.coll.Series(r.Context(), kind, key, collector.StepAgg, start, to.Unix())
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// Only the slices that are over: the open one holds the last sample of a slice that moves.
	over := (h.reg.clk.Now().Unix()-int64(relGrace.Seconds()))/usualSlot*usualSlot - usualSlot
	if n := int((over-b.Start)/usualSlot) + 1; n >= 0 && n < len(b.Vals) {
		b.Vals = b.Vals[:n]
	}
	hours := usualBand([]series.Block{b}, rate, from, to, loc)
	scale := usualScale(kind)
	points := make([]CurvePoint, 0, len(hours))
	for _, u := range hours {
		if u.Known {
			points = append(points, CurvePoint{T: u.Start, V: u.Value / scale})
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Speed  bool         `json:"speed"`
		Points []CurvePoint `json:"points"`
	}{rate, points})
}
