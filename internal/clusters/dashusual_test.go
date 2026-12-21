package clusters

import (
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// The usual band of a curve, through the answer of a block of the dashboard. The zone of the server is UTC+2 and the
// series are seeded at fixed dates before the date of the rig (t0).

type usualAnswer struct {
	UsualMissing bool `json:"usual_missing"`
	Usual        *struct {
		Lo    []*float64 `json:"lo"`
		Hi    []*float64 `json:"hi"`
		Out   []int      `json:"out"`
		Worst *struct {
			T     int64   `json:"t"`
			Value float64 `json:"value"`
			Bound float64 `json:"bound"`
		} `json:"worst"`
	} `json:"usual"`
	Objects []struct {
		Name   string       `json:"name"`
		Points []CurvePoint `json:"points"`
	} `json:"objects"`
}

func usualLine(sel map[string]any) map[string]any {
	return map[string]any{"form": "line", "clusters": []string{"demo"}, "object": "topic", "selection": sel,
		"measure": "topic_rate", "window": "24h", "usual": true}
}

func usualOne(name string) map[string]any {
	return map[string]any{"mode": "names", "names": []string{name}}
}

func (r *rig) usualAnswer(id string, b map[string]any) usualAnswer {
	r.t.Helper()
	var a usualAnswer
	if err := json.Unmarshal([]byte(r.rawDataNull(id, b)), &a); err != nil {
		r.t.Fatal(err)
	}
	return a
}

func TestDashUsualAnswersTheBandAlignedOnThePointsOfTheCurve(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	// orders: 10 per second for 15 days, then 100 for the last 3 hours before t0.
	r.seedRate(collector.KindTopicEnd, "orders", t0.Add(-15*24*time.Hour), t0, func(at time.Time) float64 {
		if at.After(t0.Add(-3 * time.Hour)) {
			return 100
		}
		return 10
	})
	a := r.usualAnswer("u1", usualLine(usualOne("orders")))
	if a.UsualMissing || a.Usual == nil || len(a.Objects) != 1 {
		t.Fatalf("answer %+v", a)
	}
	n := len(a.Objects[0].Points)
	if n < 100 || len(a.Usual.Lo) != n || len(a.Usual.Hi) != n || len(a.Usual.Out) != n {
		t.Fatalf("%d points, lo %d hi %d out %d", n, len(a.Usual.Lo), len(a.Usual.Hi), len(a.Usual.Out))
	}
	in, above := 0, 0
	for i, p := range a.Objects[0].Points {
		if a.Usual.Lo[i] == nil || a.Usual.Hi[i] == nil || *a.Usual.Lo[i] != 10 || *a.Usual.Hi[i] != 10 {
			t.Fatalf("point %d: bounds %v %v, want 10", i, a.Usual.Lo[i], a.Usual.Hi[i])
		}
		switch {
		case a.Usual.Out[i] == 1:
			above++
			if p.T <= t0.Add(-4*time.Hour).Unix() {
				t.Errorf("point %d out at %d, before the surge", i, p.T)
			}
		case a.Usual.Out[i] == 0 && p.T < t0.Add(-4*time.Hour).Unix():
			in++
		}
	}
	if in == 0 || above == 0 {
		t.Errorf("in %d, above %d points: want both", in, above)
	}
	if w := a.Usual.Worst; w == nil || w.Bound != 10 || w.Value < 90 || w.T < t0.Add(-4*time.Hour).Unix() {
		t.Errorf("worst = %+v", w)
	}
}

func TestDashUsualSaysMissingWithoutEnoughHistory(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.usualZone = usualTestZone
	r.seedRate(collector.KindTopicEnd, "orders", t0.Add(-3*24*time.Hour), t0, func(time.Time) float64 { return 10 })
	a := r.usualAnswer("u2", usualLine(usualOne("orders")))
	if !a.UsualMissing || a.Usual != nil {
		t.Errorf("answer %+v", a)
	}
}

func TestDashUsualRefusesABlockThatReadsTwoSeries(t *testing.T) {
	r := newRig(t)
	r.run(4)
	// two series: the block is refused when it is written, the server never has to draw it
	if code := r.putBlock(dashAlice, "u3", usualLine(map[string]any{"mode": "top", "n": 2, "by": "topic_rate"})); code != 400 && code != 422 {
		t.Errorf("two series: put %d", code)
	}
}
