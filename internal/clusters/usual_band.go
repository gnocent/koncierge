package clusters

import (
	"context"
	"math"
	"net/http"
	"strings"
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
// median, over the 7 days before each hour, of the mean of the same hour of the day, or a quiet day of the 7
// for a delay (usual.go), the hours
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
		h.s.Fail(w, r, api.BadRequest("kind is topic_end, topic_read, group_commit, group_lag or group_total, or broker_metric for bytes_in, bytes_out, messages_in, process_cpu or produce_mean_ms"))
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
	start := time.Date(y, m, d-usualBack, 0, 0, 0, 0, loc).Unix() - usualSlot
	// Only the slices that are over: the open one holds the last sample of a slice that moves.
	over := (h.reg.clk.Now().Unix()-int64(relGrace.Seconds()))/usualSlot*usualSlot - usualSlot
	var hours []UsualHour
	if kind == usualTopicRead {
		var err error
		if hours, err = c.topicReadBand(r.Context(), key, start, min(over, to.Unix()), from, to, loc); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	} else {
		b, err := c.coll.Series(r.Context(), kind, key, collector.StepAgg, start, to.Unix())
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		if n := int((over-b.Start)/usualSlot) + 1; n >= 0 && n < len(b.Vals) {
			b.Vals = b.Vals[:n]
		}
		hours = usualBand(kind, key, []series.Block{b}, rate, from, to, loc)
	}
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

// topicReadBand is the band of what the readers of a topic read together, from the points of from to to (Unix seconds):
// the rate of each group|topic pair of group_commit, the rates added up slot by slot and never the counters (a group
// that rewinds would take away what the others read), as usualOfReads does for a group. A share group has no commit to
// count: with one among the readers, the sum would say less than what is read, and there is no band.
func (c *Cluster) topicReadBand(ctx context.Context, topic string, from, to int64, bandFrom, bandTo time.Time, loc *time.Location) ([]UsualHour, error) {
	if to < from || c.readByShareGroup(topic) {
		return nil, nil
	}
	sums := make([]float64, int((to-from)/usualSlot)+1)
	for i := range sums {
		sums[i] = math.NaN()
	}
	streams := map[string]*rateStream{}
	err := c.coll.EachBlock(ctx, collector.KindGroupCommit, collector.StepAgg, from, to, func(key string, b series.Block) {
		// A group ID may hold "|", a topic name cannot: the last one splits.
		if i := strings.LastIndexByte(key, '|'); i < 0 || key[i+1:] != topic {
			return
		}
		s := streams[key]
		if s == nil {
			s = &rateStream{}
			streams[key] = s
		}
		for i, v := range b.Vals {
			t := b.Start + int64(i)*int64(b.Step)
			if v == series.Missing || t < from || t > to {
				continue
			}
			rate, ok, _ := s.next(t, v)
			if !ok {
				continue
			}
			if j := (t - from) / usualSlot; math.IsNaN(sums[j]) {
				sums[j] = rate
			} else {
				sums[j] += rate
			}
		}
	})
	if err != nil {
		return nil, err
	}
	a := newUsualAcc(bandFrom, bandTo, loc, false)
	for j, x := range sums {
		if !math.IsNaN(x) {
			a.AddValue(from+int64(j)*usualSlot, x)
		}
	}
	return a.Band(bandFrom, bandTo), nil
}

// readByShareGroup says whether a share group reads the topic at the latest reading.
func (c *Cluster) readByShareGroup(topic string) bool {
	topo := c.coll.Latest().Topology
	if topo == nil {
		return false
	}
	for _, l := range c.coll.Live().Lags {
		if l.Topic != topic {
			continue
		}
		if g := topo.Group(l.Group); g != nil && g.Type == "share" {
			return true
		}
	}
	return false
}
