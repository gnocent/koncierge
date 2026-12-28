package assistant

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// The tool compare puts two to four series of one measure's unit on one curve: two periods of one object, objects
// of one cluster, one object in several clusters. It reads each series through the same routes as history, as the
// person, brings the series read further back onto the window, and deposits one chart. The model is given a summary
// per series, never the points, and the gap between a period and the one before is worked out here: it never does
// the sum itself.

// shifts are the periods a series can be read back by.
// compareStepMS is the step of the series that compare reads (values asks the server for 300 s): two last points
// within one step are at the same instant.
const compareStepMS = 300_000

var shifts = map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour}

func compareTools() []*Tool {
	return []*Tool{
		{
			Name: "compare",
			Description: "2 to 4 series of one unit on one curve, to compare periods (this hour and the same hour the day before: shift 24h), " +
				"objects (two groups, two topics, two brokers) or clusters (one topic in prod and in its mirror): \"is the rate higher than yesterday?\", " +
				"\"compare the lag of these two groups\". Each series is a measure of history (group_lag, group_topic_lag, group_delay, group_read, topic_size, " +
				"topic_rate, topic_bytes_in, broker_disk, broker_leaders, broker_out_of_isr, broker_in, broker_out, broker_replicated, broker_served) of an object of a cluster, read over the same window, with a shift (1h, 24h or 7d) to read the same window " +
				"that long before. All the series must share a unit (messages/s with messages/s, not with messages): there is one axis, so the call is refused " +
				"otherwise. Each series answers with its first, last, min, max and average, and for a series shifted on the object of the first one gap_pct: " +
				"how far above (positive) or below the first series is, in percent, against that one at the last reading; quote it, never work it out. " +
				"A series with nothing stored (state missing, with its reason: the history is bounded) is said and the others are drawn; when no series holds " +
				"anything, or when one is of a cluster that is not known, nothing is drawn and the call fails: say so, do not draw the others another way. " +
				"For the course of one measure, history; more than four series, rank them with activity or the lists." + chartHint,
			Params: object([]string{"series"}, map[string]any{
				"series": map[string]any{
					"type": "array", "minItems": 2, "maxItems": 4,
					"description": "2 to 4 series, in the order of the legend: the first is the reference of the gaps.",
					"items": object([]string{"measure", "object"}, map[string]any{
						"cluster": argCluster,
						"measure": enum("The measure.", "group_lag", "group_topic_lag", "group_delay", "group_read", "topic_size", "topic_rate", "topic_bytes_in", "broker_disk", "broker_leaders", "broker_out_of_isr", "broker_in", "broker_out", "broker_replicated", "broker_served"),
						"object":  prop("string", "The consumer group, the topic or the id of the broker."),
						"topic":   prop("string", "With group_topic_lag and group_read: the topic of the consumer group; its only one when left out."),
						"shift":   enum("Read the window that long before and bring it onto the window of the others; left out for the window itself.", "1h", "24h", "7d"),
					}),
				},
				"from": prop("string", "Start of the window, RFC 3339 with its offset or a duration before now such as -24h; 6 hours before to when left out."),
				"to":   prop("string", "End of the window; now when left out."),
			}),
			run: compare,
		},
	}
}

// unavailable says that the cluster answered that it is down or not started: a series without data, not a
// refusal. A cluster that is not known or not shown to the person answers not_found, which refuses the call.
func unavailable(err error) bool {
	var f *apiFailure
	return errors.As(err, &f) && (f.code == "cluster_failed" || f.code == "not_started")
}

// seriesRead is a series of the call, read.
type seriesRead struct {
	cluster string
	target  measureTarget
	shift   string
	pts     []ChartPoint // brought onto the window
	note    string       // why there is nothing, when there is none
	link    string
}

func compare(x *exec, a args) (any, error) {
	raw, _ := a["series"].([]any)
	if len(raw) < minChartSeries || len(raw) > maxChartSeries {
		return nil, fmt.Errorf("compare takes 2 to %d series, got %d: a curve of more than four cannot be read (rank the objects with activity or the lists)", maxChartSeries, len(raw))
	}
	// Everything that does not need a cluster first: the call is refused before anything is read.
	calls := make([]args, len(raw))
	units := make([]string, len(raw))
	for i, r := range raw {
		m, ok := r.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("series %d: expected an object {cluster, measure, object, shift}", i+1)
		}
		calls[i] = args(m)
		_, ok = measures[calls[i].str("measure")]
		switch {
		case !ok:
			return nil, fmt.Errorf("series %d: measure must be one of %s", i+1, strings.Join(sortedKeys(measures), ", "))
		case calls[i].str("object") == "":
			return nil, fmt.Errorf("series %d: object is required: the consumer group, topic or broker id", i+1)
		}
		units[i] = chartUnits[calls[i].str("measure")]
		if s := calls[i].str("shift"); s != "" {
			if _, ok := shifts[s]; !ok {
				return nil, fmt.Errorf("series %d: shift must be one of 1h, 24h, 7d", i+1)
			}
		}
	}
	for i := 1; i < len(units); i++ {
		if units[i] != units[0] {
			return nil, fmt.Errorf("series 1 (%s) is in %s and series %d (%s) in %s: one curve has one axis, so measures of different units are not compared; "+
				"compare measures of one unit, or read each with history", calls[0].str("measure"), units[0], i+1, calls[i].str("measure"), units[i])
		}
	}
	unit := units[0]

	to, err := x.when(a, "to")
	if err != nil {
		return nil, err
	}
	if to == 0 {
		to = x.env.Now.UnixMilli()
	}
	from, err := x.when(a, "from")
	if err != nil {
		return nil, err
	}
	if from == 0 {
		from = to - 6*3600*1000
	}

	// The reads, one after the other, as the person. A cluster that is not shown to them fails the whole call here,
	// whichever the place of the series, with the words of a cluster that does not exist.
	reads := make([]seriesRead, len(calls))
	drawable := 0
	for i, c := range calls {
		r := seriesRead{shift: c.str("shift")}
		id, err := x.cluster(c)
		if err != nil {
			return nil, fmt.Errorf("series %d: %w", i+1, err)
		}
		r.cluster = id
		shift := shifts[r.shift].Milliseconds()
		t, err := x.target(id, c)
		if err == nil {
			r.target, r.link = t, t.screen
			r.pts, err = x.values(id, t, from-shift, to-shift)
		} else {
			r.target = measureTarget{measure: c.str("measure"), object: c.str("object"), topic: c.str("topic")}
		}
		switch {
		case unavailable(err):
			r.note = "the cluster is down or not started: nothing could be read"
		case err != nil:
			return nil, fmt.Errorf("series %d: %w", i+1, err)
		case len(r.pts) == 0:
			r.note = "nothing stored over this window"
			if shift > 0 {
				r.note += fmt.Sprintf(" read %s earlier: the history kept is bounded (15 days by default, less on a cluster that keeps less)", r.shift)
			}
		}
		for j := range r.pts {
			r.pts[j].T += shift
		}
		if len(r.pts) > 0 {
			drawable++
		}
		reads[i] = r
	}
	if drawable == 0 {
		var why []string
		for i, r := range reads {
			why = append(why, fmt.Sprintf("series %d: %s", i+1, r.note))
		}
		return nil, fmt.Errorf("nothing to compare, no series holds anything (%s): check the names and the window; nothing is drawn", strings.Join(why, "; "))
	}

	series := make([]ChartSeries, len(reads))
	labels := seriesLabels(reads)
	for i, r := range reads {
		series[i] = ChartSeries{Label: labels[i], Cluster: r.cluster, Object: r.target.object, Topic: r.target.topic, Measure: r.target.measure,
			ShiftMS: shifts[r.shift].Milliseconds(), Link: r.link, Points: r.pts}
	}
	// The gap of a period: the first series, read now, against the same object read further back.
	// It is a gap at the same hour: the last points of the two must fall on the same instant of the common window,
	// to a step. A series whose history stops earlier (a collection that was cut) has no gap, and says why.
	gaps := make([]*float64, len(reads))
	gapNotes := make([]string, len(reads))
	if ref := reads[0]; ref.shift == "" && len(ref.pts) > 0 {
		now := ref.pts[len(ref.pts)-1].V
		for i, r := range reads[1:] {
			if r.shift == "" || len(r.pts) == 0 || r.cluster != ref.cluster || r.target.measure != ref.target.measure || r.target.object != ref.target.object || r.target.topic != ref.target.topic {
				continue
			}
			if lag := ref.pts[len(ref.pts)-1].T - r.pts[len(r.pts)-1].T; lag > compareStepMS || lag < -compareStepMS {
				gapNotes[i+1] = fmt.Sprintf("no gap: the last reading of this series is at %s and the one of the first series at %s, not the same moment: the history of the series that stops earlier was cut there, and a gap between the two would not be at the same hour",
					x.date(r.pts[len(r.pts)-1].T), x.date(ref.pts[len(ref.pts)-1].T))
				continue
			}
			if before := r.pts[len(r.pts)-1].V; before != 0 {
				g := math.Round((now - before) / before * 100)
				gaps[i+1] = &g
				series[i+1].GapPct = &g
			}
		}
	}

	type reading struct {
		At    string  `json:"at"`
		Value float64 `json:"value"`
	}
	rows := make([]map[string]any, len(reads))
	anyGap := false
	for i, r := range reads {
		row := map[string]any{"series": i + 1, "cluster": r.cluster, "object": r.target.object, "measure": r.target.measure}
		if r.target.topic != "" {
			row["topic"] = r.target.topic
		}
		if r.shift != "" {
			row["shift"] = r.shift
		}
		if r.link != "" {
			row["link"] = r.link
		}
		if len(r.pts) == 0 {
			row["state"], row["note"] = "missing", r.note
			rows[i] = row
			continue
		}
		lo, hi, sum := r.pts[0].V, r.pts[0].V, 0.0
		for _, p := range r.pts {
			lo, hi, sum = min(lo, p.V), max(hi, p.V), sum+p.V
		}
		first, last := r.pts[0], r.pts[len(r.pts)-1]
		row["first"], row["last"] = reading{x.date(first.T), first.V}, reading{x.date(last.T), last.V}
		row["min"], row["max"], row["avg"] = lo, hi, round(sum/float64(len(r.pts)))
		if len(r.pts) == 1 {
			row["state"] = "single"
		}
		if gaps[i] != nil {
			row["gap_pct"] = *gaps[i]
			anyGap = true
		} else if gapNotes[i] != "" {
			row["gap_note"] = gapNotes[i]
		}
		rows[i] = row
	}
	ans := map[string]any{"unit": unit, "from": x.date(from), "to": x.date(to), "step_s": compareStepMS / 1000, "series": rows}
	if anyGap {
		ans["gap_pct"] = "gap_pct of a series is how far above (+) or below (-) the first series is, in percent, against that series at its last reading"
	}
	if cid := x.deposit(seriesChart(unit, from, to, x.env.Now.UnixMilli(), series)); cid != "" {
		ans["chart_id"] = cid
	}
	return ans, nil
}

// seriesLabels names each series by what tells it from the others: its object, topic, cluster and measure, those that
// are not the same in every series. Series that differ only by their shift have no label: the panel words the shift.
func seriesLabels(reads []seriesRead) []string {
	fields := []func(r seriesRead) string{
		func(r seriesRead) string { return r.target.object },
		func(r seriesRead) string { return r.target.topic },
		func(r seriesRead) string { return r.cluster },
		func(r seriesRead) string { return r.target.measure },
	}
	out := make([]string, len(reads))
	for _, f := range fields {
		varies := false
		for _, r := range reads[1:] {
			varies = varies || f(r) != f(reads[0])
		}
		if !varies {
			continue
		}
		for i, r := range reads {
			if v := f(r); v != "" {
				out[i] = strings.TrimPrefix(out[i]+" · "+v, " · ")
			}
		}
	}
	return out
}
