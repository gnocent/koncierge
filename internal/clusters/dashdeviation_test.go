package clusters

import (
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// The form deviation: a row of cells per object, each against the usual band of its hour. The zone of the server is
// UTC+2 and the series are seeded at fixed dates before the date of the rig (t0).

type deviationAnswer struct {
	Deviation *struct {
		From int64  `json:"from"`
		Step int64  `json:"step"`
		Unit string `json:"unit"`
		Rows []struct {
			Name  string `json:"name"`
			Cells []struct {
				V  *float64 `json:"v"`
				Lo *float64 `json:"lo"`
				Hi *float64 `json:"hi"`
				S  string   `json:"s"`
			} `json:"cells"`
		} `json:"rows"`
	} `json:"deviation"`
}

func deviationBlock(names []string, measure, window string) map[string]any {
	return map[string]any{"form": "deviation", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": names}, "measure": measure, "window": window}
}

func (r *rig) deviationAnswer(id string, b map[string]any) deviationAnswer {
	r.t.Helper()
	var a deviationAnswer
	if err := json.Unmarshal([]byte(r.rawDataNull(id, b)), &a); err != nil || a.Deviation == nil {
		r.t.Fatalf("answer: %v %+v", err, a)
	}
	return a
}

// orders: 10 per second for 15 days, then 100 for the last 2 hours before t0.
func (r *rig) seedDeviationOrders() {
	r.seedRate(collector.KindTopicEnd, "orders", t0.Add(-15*24*time.Hour), t0, func(at time.Time) float64 {
		if at.After(t0.Add(-2 * time.Hour)) {
			return 100
		}
		return 10
	})
}

func TestDashDeviationPutsEachHourAgainstItsBand(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	r.seedDeviationOrders()
	a := r.deviationAnswer("d1", deviationBlock([]string{"orders"}, "topic_rate", "24h")).Deviation
	if a.Step != 3600 || len(a.Rows) != 1 || a.Rows[0].Name != "orders" || len(a.Rows[0].Cells) != 24 || a.Unit == "" {
		t.Fatalf("answer %+v", a)
	}
	// the cells end with the local hour of t0 (14 h to 15 h): from is 15 h of the day before, local
	if want := time.Date(2026, 10, 25, 13, 0, 0, 0, time.UTC).Unix(); a.From != want {
		t.Errorf("from %d, want %d", a.From, want)
	}
	cells := a.Rows[0].Cells
	if c := cells[0]; c.S != "in" || c.V == nil || *c.V != 10 || c.Lo == nil || *c.Lo != 10 || c.Hi == nil || *c.Hi != 10 {
		t.Errorf("first cell %+v", c)
	}
	if c := cells[21]; c.S != "above" || c.V == nil || *c.V < 90 || c.Lo == nil || *c.Lo != 10 {
		t.Errorf("cell of the surge %+v", c)
	}
}

func TestDashDeviationTakes3HourCellsOver7Days(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	r.seedDeviationOrders()
	a := r.deviationAnswer("d2", deviationBlock([]string{"orders"}, "topic_rate", "7d")).Deviation
	cells := a.Rows[0].Cells
	if a.Step != 3*3600 || len(cells) != 56 {
		t.Fatalf("step %d, %d cells", a.Step, len(cells))
	}
	if cells[53].S != "in" || cells[55].S != "above" {
		t.Errorf("cells %+v %+v", cells[53], cells[55])
	}
}

func TestDashDeviationSaysNoneWhereThereIsNoBand(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	// 3 days of history: no usual range yet; the values are there
	r.seedRate(collector.KindTopicEnd, "orders", t0.Add(-3*24*time.Hour), t0, func(time.Time) float64 { return 10 })
	a := r.deviationAnswer("d3", deviationBlock([]string{"orders"}, "topic_rate", "24h")).Deviation
	if c := a.Rows[0].Cells[0]; c.S != "none" || c.V == nil || c.Lo != nil || c.Hi != nil {
		t.Errorf("cell %+v", c)
	}
}

func TestDashDeviationSaysNoneForAnObjectWithoutUsualValue(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	r.seedDeviationOrders()
	// the delay of a pair has no usual value yet: every cell is none, even the hour the collection has just written
	b := deviationBlock([]string{"billing"}, "group_topic_delay", "24h")
	b["object"] = "group"
	a := r.deviationAnswer("d4", b).Deviation
	if len(a.Rows) != 1 {
		t.Fatalf("rows %+v", a.Rows)
	}
	for i, c := range a.Rows[0].Cells {
		if c.S != "none" || c.Lo != nil || c.Hi != nil {
			t.Fatalf("cell %d %+v", i, c)
		}
	}
}

// The rate of a broker is a measure that no usual value is computed for: it still says what was measured, v,
// without a band.
func TestDashDeviationKeepsTheValueWhereNoUsualCanBeKnown(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	r.c.usualZone = usualTestZone
	for id, measure := range map[string]string{"d6": "broker_in", "d7": "broker_out"} {
		b := deviationBlock([]string{"1"}, measure, "24h")
		b["object"] = "broker"
		rows := r.deviationAnswer(id, b).Deviation.Rows
		if len(rows) != 1 {
			t.Fatalf("%s: rows %+v", measure, rows)
		}
		n := 0
		for i, c := range rows[0].Cells {
			if c.S != "none" || c.Lo != nil || c.Hi != nil {
				t.Errorf("%s: cell %d %+v", measure, i, c)
			}
			if c.V != nil {
				n++
			}
		}
		if n == 0 {
			t.Errorf("%s: no value in any cell", measure)
		}
	}
}

func TestDashDeviationRefusesTheReadingOfAGroupAsASum(t *testing.T) {
	r := newRig(t)
	r.run(4)
	b := deviationBlock([]string{"billing"}, "group_read", "24h")
	b["object"] = "group"
	if code := r.putBlock(dashAlice, "d5", b); code != 400 && code != 422 {
		t.Errorf("put %d", code)
	}
}

// Over 72 h a point of the curve spans about 14 min and keeps the peak of a gauge: the cell must not read those
// peaks. A lag steady at 1000 with one brief spike in an hour stays inside its band (the mean of the hour is +2.5 %).
func TestDashDeviationDoesNotReadThePeaksOfAReducedCurve(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	spike := t0.Add(-10 * time.Hour).Truncate(time.Hour).Add(20 * time.Minute)
	r.seedSeries(collector.KindGroupTotal, "billing", t0.Add(-15*24*time.Hour), t0, func(at time.Time) float64 {
		if at.Equal(spike) {
			return 1300
		}
		return 1000
	})
	b := deviationBlock([]string{"billing"}, "group_lag", "72h")
	b["object"] = "group"
	cells := r.deviationAnswer("d5", b).Deviation.Rows[0].Cells
	if len(cells) != 72 {
		t.Fatalf("%d cells", len(cells))
	}
	n := 0
	// the last cell holds the slice in progress, which the collection of the rig writes at its own value
	for i, c := range cells[:len(cells)-1] {
		if c.S == "in" {
			n++
		} else if c.V != nil && c.Lo != nil {
			t.Errorf("cell %d %s v=%v lo=%v hi=%v", i, c.S, *c.V, *c.Lo, c.Hi)
		}
	}
	if n == 0 {
		t.Error("no cell is in its band")
	}
}
