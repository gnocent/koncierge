package clusters

import (
	"encoding/json"
	"math"
	"testing"
)

// Fixed hours: columns of 10 s from 1000, a mean per column, null where a row has no point, the scale of the largest
// absolute value of the whole block.
func TestHorizonGridScaleAndNulls(t *testing.T) {
	pts := map[string][]CurvePoint{
		"a": {{T: 1000, V: 2}, {T: 1005, V: 4}, {T: 1020, V: -9}},
		"b": {},
	}
	h := horizonGrid(1000, 10, 4, "msg/s", []string{"a", "b", "c"}, func(n string) []CurvePoint { return pts[n] })
	if h.From != 1000 || h.Step != 10 || h.Unit != "msg/s" || len(h.Rows) != 3 {
		t.Fatalf("grid %+v", h)
	}
	if h.Max != 9 {
		t.Errorf("max %v, want 9 (the largest absolute value)", h.Max)
	}
	a := h.Rows[0].Values
	if len(a) != 4 || a[0] == nil || *a[0] != 3 || a[1] != nil || a[2] == nil || *a[2] != -9 || a[3] != nil {
		t.Errorf("row a %v", a)
	}
	for _, r := range h.Rows[1:] {
		if len(r.Values) != 4 {
			t.Fatalf("row %s has %d columns", r.Name, len(r.Values))
		}
		for i, v := range r.Values {
			if v != nil {
				t.Errorf("row %s column %d is %v, unknown must stay null", r.Name, i, *v)
			}
		}
	}
	raw, _ := json.Marshal(h.Rows[1])
	if string(raw) != `{"name":"b","values":[null,null,null,null]}` {
		t.Errorf("json %s", raw)
	}
}

// No object: no row, a zero scale.
func TestHorizonGridEmpty(t *testing.T) {
	h := horizonGrid(1000, 10, 4, "", nil, nil)
	if len(h.Rows) != 0 || h.Max != 0 {
		t.Errorf("%+v", h)
	}
}

type horizonAnswer struct {
	Horizon *struct {
		From int64  `json:"from"`
		Step int64  `json:"step"`
		Unit string `json:"unit"`
		Max  float64
		Rows []struct {
			Name   string     `json:"name"`
			Values []*float64 `json:"values"`
		} `json:"rows"`
	} `json:"horizon"`
}

// A block of the simulated cluster: at most 30 rows, one value per column, a step no finer than the series, a scale
// that is the largest absolute value of the rows.
func TestHorizonOfTopicRates(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	b := map[string]any{"form": "horizon", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{"orders", "payments"}}, "measure": "topic_rate", "reduce": "each", "window": "6h"}
	if code, _, raw := r.dash(r.ctx, dashAlice, "PUT", "/blocks/hz", b); code != 200 {
		t.Fatalf("put: %d %s", code, raw)
	}
	code, _, body := r.readData(dashAlice, dashPath, "hz")
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var a horizonAnswer
	if err := json.Unmarshal([]byte(body), &a); err != nil || a.Horizon == nil {
		t.Fatalf("%v %s", err, body)
	}
	hz := a.Horizon
	if len(hz.Rows) == 0 || len(hz.Rows) > dashHorizonMax {
		t.Fatalf("rows %d", len(hz.Rows))
	}
	if hz.Step < 6*3600/dashHorizonCols {
		t.Errorf("step %d", hz.Step)
	}
	var top float64
	known := 0
	for _, row := range hz.Rows {
		if int64(len(row.Values)) != int64(len(hz.Rows[0].Values)) || len(row.Values) == 0 || len(row.Values) > dashHorizonCols {
			t.Fatalf("row %s: %d values", row.Name, len(row.Values))
		}
		for _, v := range row.Values {
			if v != nil {
				known++
				top = max(top, math.Abs(*v))
			}
		}
	}
	if known == 0 || hz.Max != top {
		t.Errorf("max %v, largest %v, %d known values", hz.Max, top, known)
	}
}

func TestHorizonCapsTheObjectsAndCountsTheOthers(t *testing.T) {
	r := newRig(t)
	raw := r.overCap("hz", 35, map[string]any{"form": "horizon", "measure": "topic_rate", "reduce": "each", "window": "6h"})
	var a struct {
		More    int `json:"more"`
		Horizon *struct {
			Rows []horizonRow `json:"rows"`
		} `json:"horizon"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil || a.Horizon == nil {
		t.Fatalf("%v %s", err, raw)
	}
	if len(a.Horizon.Rows) == 0 || len(a.Horizon.Rows) > dashHorizonMax {
		t.Fatalf("rows %d", len(a.Horizon.Rows))
	}
	names := []string{}
	for _, row := range a.Horizon.Rows {
		names = append(names, row.Name)
	}
	noSmallest(t, names, a.More, 5)
}
