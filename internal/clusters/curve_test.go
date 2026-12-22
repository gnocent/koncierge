package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/series"
)

func TestCurveOfACounter(t *testing.T) {
	got := curve([]series.Point{{T: 0, V: 0}, {T: 300, V: 600}, {T: 600, V: 1500}, {T: 900, V: 100}, {T: 1200, V: 700}}, true, 100)
	want := []CurvePoint{{300, 2}, {600, 3}, {1200, 2}} // no speed where it went back
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCurveReduced(t *testing.T) {
	var points []series.Point
	for i := range 1000 {
		points = append(points, series.Point{T: int64(i) * 300, V: int64(i % 10)})
	}
	points[505].V = 900
	got := curve(points, false, 100)
	if len(got) > 100 || len(got) < 90 {
		t.Fatalf("%d points", len(got))
	}
	peak := 0.0
	for _, p := range got {
		peak = max(peak, p.V)
	}
	if peak != 900 {
		t.Errorf("the peak was lost: %v", peak)
	}
	speeds := curve(points, true, 50)
	if len(speeds) > 50 {
		t.Errorf("%d speeds", len(speeds))
	}
}

func TestCurveRoute(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	var out struct {
		Speed  bool         `json:"speed"`
		Points []CurvePoint `json:"points"`
	}
	path := "/api/v1/clusters/demo/curve?kind=%s&key=%s&from=%d&to=%d"
	from, to := t0.UnixMilli(), r.clk.Now().UnixMilli()
	if status := r.get(fmt.Sprintf(path, collector.KindTopicEnd, "clickstream", from, to), &out); status != 200 {
		t.Fatalf("topic: %d", status)
	}
	if !out.Speed || len(out.Points) < 3 {
		t.Fatalf("topic: %+v", out)
	}
	for _, p := range out.Points {
		if p.V < 54 || p.V > 66 {
			t.Errorf("clickstream produces 60 msg/s, not %v", p.V)
		}
	}
	for kind, key := range map[string]string{
		collector.KindBrokerReplicas: "1", collector.KindBrokerLeaders: "1", collector.KindBrokerOutOfISR: "1", collector.KindBrokerDisk: "1",
		collector.KindTopicBytes: "orders", collector.KindGroupTotal: "analytics", collector.KindGroupBehind: "analytics",
		collector.KindGroupPairBehind: "analytics|orders",
	} {
		out.Points = nil
		if status := r.get(fmt.Sprintf(path, kind, key, from, to), &out); status != 200 || out.Speed || len(out.Points) < 3 {
			t.Errorf("%s: %d %+v", kind, status, out)
		}
	}
	// A partition has its produced rate, read at 1 min.
	out.Points = nil
	if status := r.get(fmt.Sprintf(path, collector.KindEnd, "clickstream/0", from, to), &out); status != 200 || !out.Speed || len(out.Points) < 10 {
		t.Fatalf("partition: %d %+v", status, out)
	}
	for _, p := range out.Points {
		if p.V < 2 || p.V > 9 {
			t.Errorf("a partition of clickstream produces about 5 msg/s, not %v", p.V)
		}
	}
	if status := r.get(fmt.Sprintf(path, collector.KindStart, "orders/0", from, to), nil); status != 400 {
		t.Errorf("a kind that is not a curve: %d", status)
	}
}

// The series of broker_est, whatever the key (bytes_replicated too), is read as a counter, drawn as its speed.
func TestBrokerEstIsACounterWhateverItsKey(t *testing.T) {
	if counter, known := curveKinds[collector.KindBrokerEst]; !known || !counter {
		t.Errorf("broker_est: counter %v, known %v", counter, known)
	}
}

// topic_est, the bytes produced into a topic, is served by /curve as a counter drawn as its speed; a kind that is
// not a curve is still refused.
func TestTopicEstIsACounter(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	var out struct {
		Speed  bool         `json:"speed"`
		Points []CurvePoint `json:"points"`
	}
	path := "/api/v1/clusters/demo/curve?kind=%s&key=clickstream&from=%d&to=%d"
	from, to := t0.UnixMilli(), r.clk.Now().UnixMilli()
	if status := r.get(fmt.Sprintf(path, collector.KindTopicEst, from, to), &out); status != 200 || !out.Speed {
		t.Errorf("topic_est: %d %+v", status, out)
	}
	if status := r.get(fmt.Sprintf(path, "topic_invented", from, to), nil); status != 400 {
		t.Errorf("an invented kind: %d", status)
	}
}
