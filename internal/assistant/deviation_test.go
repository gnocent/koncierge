package assistant

import (
	"context"
	"encoding/json"
	"testing"
)

func deviationMap() map[string]any {
	br := func(id int, repl int, lost bool) any {
		return map[string]any{"id": id, "host": "h", "leaders": 10, "replicas": repl, "lost": lost}
	}
	return map[string]any{"/clusters/c/map": map[string]any{"at": t0.UnixMilli(), "racks": []any{map[string]any{"name": "a", "machines": []any{
		map[string]any{"name": "m1", "brokers": []any{br(1, 10, false), br(2, 20, false), br(3, 30, false), br(4, 500, true)}}}}}}}
}

// list_brokers measure and sort=deviation: the same gaps as diag.Deviation, the widest first, a lost broker last and without gap.
func TestListBrokersDeviation(t *testing.T) {
	got := runFake(t, deviationMap(), "list_brokers", `{"cluster":"c","measure":"replicas","sort":"deviation"}`)
	bs := got["brokers"].([]any)
	if ids := names(got["brokers"], "id"); len(ids) != 4 || ids[3] != "4" {
		t.Fatalf("order %v", ids)
	}
	if g := bs[0].(map[string]any)["deviation_pct"]; g != -50.0 && g != 50.0 {
		t.Errorf("first gap %v", g)
	}
	if bs[3].(map[string]any)["deviation_pct"] != nil {
		t.Errorf("lost broker has a gap: %v", bs[3])
	}
	if m := got["measure"].(map[string]any); m["mean"] != 20.0 || m["online"] != 3.0 {
		t.Errorf("measure %v", m)
	}
}

func TestListBrokersDeviationRefusals(t *testing.T) {
	bodies := deviationMap()
	for _, a := range []string{`{"cluster":"c","sort":"deviation"}`, `{"cluster":"c","measure":"cpu"}`,
		`{"cluster":"c","measure":"replicas","group_by":"rack"}`, `{"cluster":"c","measure":"produced","at":"-1h"}`} {
		if _, err := New(&fakeAPI{bodies: bodies}).Run(context.Background(), Env{Now: t0}, "list_brokers", json.RawMessage(a)); err == nil {
			t.Errorf("%s: no error", a)
		}
	}
}

// produced comes from /brokers (estimated for a broker without agent); a lost broker has no gap.
func TestListBrokersDeviationProduced(t *testing.T) {
	bodies := deviationMap()
	bodies["/clusters/c/brokers"] = map[string]any{"volume": []any{
		map[string]any{"id": 1, "bytes_in": 100.0}, map[string]any{"id": 2, "bytes_in": 400.0, "bytes_in_estimated": true}, map[string]any{"id": 3, "bytes_in": 100.0}}}
	got := runFake(t, bodies, "list_brokers", `{"cluster":"c","measure":"produced","sort":"deviation"}`)
	bs := got["brokers"].([]any)
	first := bs[0].(map[string]any)
	if first["id"] != 2.0 || first["estimated"] != true || first["deviation_pct"] != 100.0 {
		t.Errorf("first %v", first)
	}
	if bs[3].(map[string]any)["deviation_pct"] != nil {
		t.Errorf("no figure, no gap: %v", bs[2])
	}
}

// broker_detail adds the runs, the usual and the latencies; a route that refuses leaves the others standing, a missing curve leaves a latency out.
func TestBrokerDetailSuite(t *testing.T) {
	bodies := map[string]any{
		"/clusters/c/brokers/1":      map[string]any{"id": 1, "at": t0.UnixMilli(), "leaders": 3},
		"/clusters/c/issues":         map[string]any{"items": []any{}},
		"/clusters/c/brokers/1/runs": map[string]any{"restarts_24h": 2.0, "state": "live"},
		"/clusters/c/brokers": map[string]any{"volume": []any{
			map[string]any{"id": 1, "usual": map[string]any{"bytes_in": 10.0}}}},
		"/clusters/c/curve": map[string]any{
			"points": []any{map[string]any{"t": 1, "v": 12.345}, map[string]any{"t": 2, "v": 20.0}},
			"spread": []any{map[string]any{"lo": 1.0, "mid": 5.0, "hi": 9.0}, map[string]any{"lo": 2.0, "mid": 6.0, "hi": 12.0}}},
	}
	got := runFake(t, bodies, "broker_detail", `{"cluster":"c","broker":1}`)
	if r, _ := got["runs"].(map[string]any); r["restarts_24h"] != 2.0 {
		t.Errorf("runs %v", got["runs"])
	}
	if u, _ := got["usual"].(map[string]any); u["bytes_in"] != 10.0 {
		t.Errorf("usual %v", got["usual"])
	}
	l, _ := got["latency"].(map[string]any)
	p, _ := l["produce"].(map[string]any)
	band, _ := p["p99_band_ms"].(map[string]any)
	if band["min"] != 1.0 || band["max"] != 12.0 || band["median"] != 6.0 || p["p99_last_ms"] != 20.0 || p["mean_of_intervals_ms"] != 16.17 {
		t.Errorf("latency %v", l)
	}
	delete(bodies, "/clusters/c/brokers/1/runs")
	delete(bodies, "/clusters/c/curve")
	got = runFake(t, bodies, "broker_detail", `{"cluster":"c","broker":1}`)
	if got["runs"] != nil || got["runs_unavailable"] == "" || got["latency"] != nil {
		t.Errorf("without the routes: %v %v %v", got["runs"], got["runs_unavailable"], got["latency"])
	}
}
