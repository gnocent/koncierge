package assistant

import (
	"fmt"
	"math"
	"net/url"
	"strings"

	"koncierge/internal/collector"
)

// maxPlaceBrokers is how many brokers a rack or a machine may hold for one reading of the series (the bound of /grid).
const maxPlaceBrokers = 200

// place is a rack or a machine of the map and the brokers it holds, the lost ones too.
type place struct {
	kind, name string // "rack" or "machine", the name as the map gives it
	ids        []int32
}

// label is how the place is named in an answer: "rack r1" or "machine m3".
func (p place) label() string { return p.kind + " " + p.name }

// link is the screen of the place.
func (p place) link(x *exec, cluster string, q url.Values) string {
	if p.kind == "rack" {
		return x.link("/c/"+esc(cluster)+"/rack/"+esc(p.name), q)
	}
	return x.link("/c/"+esc(cluster)+"/m/"+esc(p.name), q)
}

// placeBrokers finds the rack or the machine of the map (read at the date that q carries) by its name, without
// regard to the case, and the brokers it holds. Exactly one of rack and machine is given.
func placeBrokers(x *exec, cluster string, q url.Values, rack, machine string) (place, error) {
	if (rack == "") == (machine == "") {
		return place{}, fmt.Errorf("give a rack or a machine, not both")
	}
	var m struct {
		Racks []mapRack `json:"racks"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/map", q, &m); err != nil {
		return place{}, err
	}
	p := place{kind: "rack", name: rack}
	if machine != "" {
		p = place{kind: "machine", name: machine}
	}
	found := false
	for _, r := range m.Racks {
		if p.kind == "rack" && strings.EqualFold(r.Name, rack) {
			found, p.name = true, r.Name
		}
		for _, mc := range r.Machines {
			if p.kind == "machine" && strings.EqualFold(mc.Name, machine) {
				found, p.name = true, mc.Name
			}
			if (p.kind == "rack" && strings.EqualFold(r.Name, rack)) || (p.kind == "machine" && strings.EqualFold(mc.Name, machine)) {
				for _, b := range mc.Brokers {
					p.ids = append(p.ids, b.ID)
				}
			}
		}
	}
	if !found {
		return place{}, fmt.Errorf("unknown %s %q in this cluster: list_brokers gives the racks and the machines", p.kind, p.name)
	}
	return p, nil
}

// partialCount says how many of the brokers added up in a point have a value and how many are stopped, as the partial
// of a block of the dashboard does (clusters/dashpartial.go).
type partialCount struct {
	Measured int `json:"measured"`
	Of       int `json:"of"`
	Stopped  int `json:"stopped"`
}

// partialColumns gives, for each column of the grid (values: a row per broker), the count of a sum that does not add
// them all; nil when the sum is whole or has no value. A broker is stopped in a column where it has its replicas out
// of the ISR (out) and no count of replicas (listed): it has no traffic, which leaves a total of traffic whole, but
// still holds its data. out and listed have a row per broker too; a nil row says nothing of its broker.
func partialColumns(values, out, listed [][]*float64, traffic bool) []*partialCount {
	if len(values) == 0 {
		return nil
	}
	has := func(rows [][]*float64, r, col int) bool {
		return r < len(rows) && col < len(rows[r]) && rows[r][col] != nil
	}
	res := make([]*partialCount, len(values[0]))
	for col := range res {
		n := partialCount{Of: len(values)}
		for r := range values {
			switch {
			case has(values, r, col):
				n.Measured++
			case has(out, r, col) && !has(listed, r, col):
				n.Stopped++
			}
		}
		if n.Measured == 0 || n.Measured == n.Of || traffic && n.Measured+n.Stopped == n.Of {
			continue
		}
		res[col] = &n
	}
	return res
}

// historyOfPlace is the history of a measure of a broker added up over the brokers of a rack or of a machine, from
// one reading of the grid of series: a column is the sum of the brokers that have a value in it.
func historyOfPlace(x *exec, a args, id string) (any, error) {
	measure := a.str("measure")
	m, ok := measures[measure]
	if !ok || !strings.HasPrefix(measure, "broker_") {
		return nil, fmt.Errorf("rack and machine are for the measures of a broker: broker_disk, broker_leaders, broker_out_of_isr, broker_in, broker_out, broker_replicated, broker_served")
	}
	if a.str("object") != "" {
		return nil, fmt.Errorf("give an object, or a rack, or a machine, not several")
	}
	to, err := x.when(a, "to")
	if err != nil {
		return nil, err
	}
	// The map and the links are read at the end of the window when the caller gave one.
	mq, lq := url.Values{}, url.Values{}
	if to > 0 {
		mq.Set("at", fmt.Sprint(to))
		lq.Set("at", fmt.Sprint(to))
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
	if from >= to {
		return nil, fmt.Errorf("from must be before to")
	}
	p, err := placeBrokers(x, id, mq, a.str("rack"), a.str("machine"))
	if err != nil {
		return nil, err
	}
	if len(p.ids) > maxPlaceBrokers {
		return nil, fmt.Errorf("the %s holds %d brokers, more than the %d that can be read at once: ask for one of its machines", p.label(), len(p.ids), maxPlaceBrokers)
	}
	// Columns of 5 minutes: the grid gives the peak of a column of a gauge, and adding the peaks of wide columns would
	// count twice a leader that moved from one broker to another within one. The reduction below brings it to 24 points.
	cols := min(1000, max(1, int(math.Ceil(float64(to-from)/300000))))
	var gridFrom int64
	var gridStep float64
	// grid reads the columns of a kind of series of these brokers, a row for each.
	unsized := map[int]bool{} // the columns where a broker leaves messages of unknown size out of its bytes
	grid := func(kind, suffix string, ids []int32) ([][]*float64, error) {
		q := url.Values{"kind": {kind}, "cols": {fmt.Sprint(cols)}, "from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}}
		for _, b := range ids {
			key := fmt.Sprint(b)
			if suffix != "" {
				key += "|" + suffix
			}
			q.Add("key", key)
		}
		// A fresh answer at each reading: decoding into the last one would write over its cells.
		var g struct {
			From int64   `json:"from"`
			Step float64 `json:"step"`
			Rows []struct {
				Cells   []*float64
				Partial []int
			} `json:"rows"`
		}
		if err := x.get("/clusters/"+esc(id)+"/grid", q, &g); err != nil {
			return nil, err
		}
		rows := make([][]*float64, len(g.Rows))
		for i, r := range g.Rows {
			rows[i] = r.Cells
			if kind == m.kind {
				for _, col := range r.Partial {
					unsized[col] = true
				}
			}
		}
		gridFrom, gridStep = g.From, g.Step
		return rows, nil
	}
	var values [][]*float64
	if len(p.ids) > 0 {
		if values, err = grid(m.kind, m.suffix, p.ids); err != nil {
			return nil, err
		}
	}
	// The sum of each column, over the brokers that have a value in it.
	var sums []float64
	var has []bool
	measured := 0
	for _, cells := range values {
		seen := false
		for i, c := range cells {
			if sums == nil {
				sums, has = make([]float64, len(cells)), make([]bool, len(cells))
			}
			if c != nil {
				sums[i] += *c
				has[i], seen = true, true
			}
		}
		if seen {
			measured++
		}
	}
	// The columns that do not count all the brokers. What tells a stopped broker from a missing measure is read only
	// for the brokers that lack in one of them.
	var lacking []int32
	var lackingRows []int
	for r, cells := range values {
		for i, c := range cells {
			if c == nil && has[i] {
				lacking, lackingRows = append(lacking, p.ids[r]), append(lackingRows, r)
				break
			}
		}
	}
	var partial []*partialCount
	if len(lacking) > 0 {
		out, listed := make([][]*float64, len(values)), make([][]*float64, len(values))
		for kind, dst := range map[string][][]*float64{collector.KindBrokerOutOfISR: out, collector.KindBrokerReplicas: listed} {
			rows, err := grid(kind, "", lacking)
			if err != nil {
				return nil, err
			}
			for i, cells := range rows {
				dst[lackingRows[i]] = cells
			}
		}
		// The rates of broker_est and broker_rate are traffic: a stopped broker takes nothing out of their total.
		partial = partialColumns(values, out, listed, m.kind == collector.KindBrokerEst || m.kind == "broker_rate")
	}
	type point struct {
		At      string        `json:"at"`
		Value   float64       `json:"value"`
		Partial *partialCount `json:"partial,omitempty"`
		// SomeMessagesUnsized says that the bytes of a broker leave out messages of unknown size.
		SomeMessagesUnsized bool `json:"some_messages_unsized,omitempty"`
	}
	label, screen := p.label(), p.link(x, id, lq)
	drawn := []ChartPoint{}
	vals := []point{}
	incomplete := 0
	for i, s := range sums {
		if !has[i] {
			continue
		}
		t := gridFrom*1000 + int64(float64(i)*gridStep*1000)
		drawn = append(drawn, ChartPoint{T: t, V: round(s), Partial: unsized[i]})
		var pc *partialCount
		if i < len(partial) && partial[i] != nil {
			pc = partial[i]
			incomplete++
		}
		vals = append(vals, point{x.date(t), round(s), pc, unsized[i]})
	}
	if len(vals) == 0 {
		note := "nothing stored over this window for these brokers: check the window (15 days are kept)"
		if measure == "broker_out" {
			note = "what a broker gives out is not told when its consumers may read the copy of their rack; it is not zero. What they take in is told by broker_in."
		}
		return map[string]any{"cluster": id, "measure": measure, "object": label, "brokers": len(p.ids), "points": []point{},
			"note": note, "link": screen}, nil
	}
	lo, hi := vals[0].Value, vals[0].Value
	for _, v := range vals {
		lo, hi = min(lo, v.Value), max(hi, v.Value)
	}
	picked := vals
	if len(vals) > 24 {
		picked = make([]point, 0, 24)
		for i := 0; i < 23; i++ {
			picked = append(picked, vals[i*(len(vals)-1)/23])
		}
		picked = append(picked, vals[len(vals)-1])
	}
	ans := map[string]any{"cluster": id, "measure": measure, "unit": m.unit, "object": label, "brokers": len(p.ids),
		"first": vals[0], "last": vals[len(vals)-1], "min": lo, "max": hi, "points": picked, "step_s": int(gridStep), "link": screen,
		"note": fmt.Sprintf("%d brokers of %d measured: each point adds up the brokers that have a value in it, one that was stopped leaves its hours out.", measured, len(p.ids))}
	if incomplete > 0 {
		// The points shown are a selection: the count says it of the window.
		ans["note"] = fmt.Sprintf("%s %d of the %d points of the window are partial.", ans["note"], incomplete, len(vals))
	}
	if cid := x.deposit(lineChart(measure, label, id, screen, from, to, x.env.Now.UnixMilli(), drawn)); cid != "" {
		ans["chart_id"] = cid
	}
	return ans, nil
}
