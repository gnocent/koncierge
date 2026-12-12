package clusters

import (
	"net/http"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the zone names, whatever the image holds (a scratch image has no zoneinfo)

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// The profile of a topic (TOP-14): what it receives each day over the period, from the series topic_end (the sum of the
// end offsets, so the messages written), in whole days of the zone of the display. A day counts when both of its midnights
// have a measure, the counter never went back inside it and 9 slots in 10 are there; the day in progress and the others
// are told, and left out of the median. Under two whole days the median does not exist and the busiest hour is given.
const (
	profileDays = 15
	// profileFill is the share of the slots of a day that must hold a measure.
	profileFill = 0.9
)

func registerProfile(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/topics/{name}/profile", api.Reader, h.profile)
}

type profileDay struct {
	Day      string `json:"day"` // YYYY-MM-DD, in the zone
	Start    int64  `json:"start"`
	Messages int64  `json:"messages"`
	Complete bool   `json:"complete"`
	Open     bool   `json:"open,omitempty"` // the day in progress
}

type profileOut struct {
	TZ        string       `json:"tz"`
	From      int64        `json:"from"`
	To        int64        `json:"to"`
	Compacted bool         `json:"compacted,omitempty"`
	Days      []profileDay `json:"days"`
	Complete  int          `json:"complete"`
	Median    *int64       `json:"median,omitempty"`
	Peak      *profileDay  `json:"peak,omitempty"`
	PeakHour  *struct {
		Start    int64 `json:"start"`
		Messages int64 `json:"messages"`
	} `json:"peak_hour,omitempty"`
}

// profileOf cuts the block into local days from the day of from to the day of to; the slots after last (Unix seconds) are
// not known yet.
func profileOf(b series.Block, from, to int64, loc *time.Location) profileOut {
	out := profileOut{TZ: loc.String(), From: from, To: to, Days: []profileDay{}}
	step := int64(b.Step)
	if step <= 0 || len(b.Vals) == 0 {
		return out
	}
	last := min(b.End()-step, to) // a date asked in the past: nothing after it is known
	at := func(t int64) (int64, bool) {
		if t < b.Start || t > last || (t-b.Start)%step != 0 {
			return 0, false
		}
		v := b.Vals[(t-b.Start)/step]
		return v, v != series.Missing
	}
	// span gives the rise of the counter between the first and the last slot present between two instants, whether both
	// ends have a measure, whether it never went back between them and the share of slots present.
	span := func(t0, t1 int64) (rise int64, ends, rising bool, fill float64) {
		_, ok0 := at(t0)
		_, ok1 := at(t1)
		prev, first, n, total := int64(0), int64(0), 0, 0
		rising = true
		for t := t0; t <= t1; t += step {
			total++
			if v, ok := at(t); ok {
				n++
				if n == 1 {
					first = v
				} else if v < prev {
					rising = false
				}
				prev = v
			}
		}
		return prev - first, ok0 && ok1, rising, float64(n) / float64(total)
	}
	y, m, d := time.Unix(from, 0).In(loc).Date()
	var whole []int64
	// The days are counted apart from the instants: in a zone whose midnight does not exist on the day of the change, the
	// instant of the day is not a date that can be read back.
	for n := 0; ; n++ {
		t0, t1 := time.Date(y, m, d+n, 0, 0, 0, 0, loc).Unix(), time.Date(y, m, d+n+1, 0, 0, 0, 0, loc).Unix()
		if t0 >= to {
			break
		}
		if t1 <= t0 {
			continue
		}
		pd := profileDay{Day: time.Date(y, m, d+n, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), Start: t0}
		if t1 <= last {
			rise, ends, rising, fill := span(t0, t1)
			if _, ok := at(t0); !ok && fill == 0 {
				continue // before the series began
			}
			pd.Messages, pd.Complete = rise, ends && rising && fill >= profileFill
		} else { // the day in progress, or one the series does not reach: what it holds up to the last slot
			pd.Open = t0 <= to && to < t1
			end := min(last, t1)
			if t0 > end {
				continue
			}
			rise, _, _, fill := span(t0, end)
			if fill == 0 {
				continue
			}
			pd.Messages = rise
		}
		if pd.Complete {
			whole = append(whole, pd.Messages)
			out.Complete++
			if out.Peak == nil || pd.Messages > out.Peak.Messages {
				p := pd
				out.Peak = &p
			}
		}
		out.Days = append(out.Days, pd)
	}
	if out.Complete >= 2 {
		slices.Sort(whole)
		med := whole[len(whole)/2]
		if len(whole)%2 == 0 {
			med = (whole[len(whole)/2-1] + whole[len(whole)/2]) / 2
		}
		out.Median = &med
		return out
	}
	out.Peak = nil
	// Under two whole days: the busiest whole hour (a clock hour of the zone).
	first := hourStart(from, loc)
	if first < from {
		first += 3600
	}
	for h := first; h+3600 <= last && h < to; h += 3600 {
		if rise, ends, rising, fill := span(h, h+3600); ends && rising && fill >= profileFill && (out.PeakHour == nil || rise > out.PeakHour.Messages) {
			out.PeakHour = &struct {
				Start    int64 `json:"start"`
				Messages int64 `json:"messages"`
			}{h, rise}
		}
	}
	return out
}

// profile gives the days of a topic over the period (15 days by default), in the zone `tz` (a name of the IANA base, UTC when
// none). It reads the series kept: nothing is asked of the cluster.
func (h *handlers) profile(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	topic := r.PathValue("name")
	if !h.knownTopic(w, r, c, topic) {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("tz"))
	if name == "" {
		name = "UTC"
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		h.s.Fail(w, r, api.BadRequest("tz is not a name of the IANA base of zones"))
		return
	}
	fromMs, toMs, ok := h.window(w, r, profileDays*24*3600*1000)
	if !ok {
		return
	}
	if toMs-fromMs > 31*24*3600*1000 {
		h.s.Fail(w, r, api.BadRequest("the window is at most 31 days"))
		return
	}
	if c.coll == nil {
		h.s.Fail(w, r, api.NotFound("cluster not open"))
		return
	}
	b, err := c.coll.Series(r.Context(), collector.KindTopicEnd, topic, collector.StepAgg, fromMs/1000-int64(collector.StepAgg), toMs/1000)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// Only the slices that are over: the open one holds the last sample of a slice that moves.
	over := (h.reg.clk.Now().Unix()-int64(relGrace.Seconds()))/usualSlot*usualSlot - usualSlot
	if n := int((over-b.Start)/usualSlot) + 1; n >= 0 && n < len(b.Vals) {
		b.Vals = b.Vals[:n]
	}
	out := profileOf(b, fromMs/1000, toMs/1000, loc)
	if topo := c.coll.Latest().Topology; topo != nil {
		out.Compacted = hasCompaction(topo.Topic(topic))
	}
	api.WriteJSON(w, http.StatusOK, out)
}
