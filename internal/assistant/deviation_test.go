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

// lotBody is the answer of the route of the lot for one measure: median 20, broker 3 twice it, broker 4 without figure.
func lotBody(measure string, estimated int) map[string]any {
	var bs []any
	for id, v := range []float64{10, 20, 40} {
		times := v / 20
		c := map[string]any{"value": v, "times": times, "estimated": id+1 == estimated}
		if times >= 2 {
			c["out"], c["level"] = "over", "warn"
		}
		bs = append(bs, map[string]any{"id": id + 1, "cells": map[string]any{measure: c}})
	}
	bs = append(bs, map[string]any{"id": 4, "cells": map[string]any{}})
	return map[string]any{"measures": []any{map[string]any{"id": measure, "counted": 3, "median": 20.0}}, "brokers": bs}
}

// list_brokers measure and sort=deviation: those that stand out first, a broker without figure last.
func TestListBrokersDeviation(t *testing.T) {
	bodies := deviationMap()
	bodies["/clusters/c/brokers/lot"] = lotBody("replicas", 0)
	got := runFake(t, bodies, "list_brokers", `{"cluster":"c","measure":"replicas","sort":"deviation"}`)
	bs := got["brokers"].([]any)
	if ids := names(got["brokers"], "id"); len(ids) != 4 || ids[0] != "3" || ids[3] != "4" {
		t.Fatalf("order %v", ids)
	}
	if first := bs[0].(map[string]any); first["times"] != 2.0 || first["out"] != "over" || first["measure_level"] != "warn" {
		t.Errorf("first %v", first)
	}
	if bs[3].(map[string]any)["value"] != nil {
		t.Errorf("lost broker has a figure: %v", bs[3])
	}
	if m := got["measure"].(map[string]any); m["median"] != 20.0 || m["counted"] != 3.0 {
		t.Errorf("measure %v", m)
	}
}

func TestListBrokersDeviationRefusals(t *testing.T) {
	bodies := deviationMap()
	for _, a := range []string{`{"cluster":"c","sort":"deviation"}`, `{"cluster":"c","measure":"copied_in"}`,
		`{"cluster":"c","by":"rack"}`,
		`{"cluster":"c","measure":"replicas","group_by":"rack"}`} {
		if _, err := New(&fakeAPI{bodies: bodies}).Run(context.Background(), Env{Now: t0}, "list_brokers", json.RawMessage(a)); err == nil {
			t.Errorf("%s: no error", a)
		}
	}
}

// produced is what the lot says the broker takes in, estimated without agent; by rack it answers the racks.
func TestListBrokersDeviationProduced(t *testing.T) {
	bodies := deviationMap()
	bodies["/clusters/c/brokers/lot"] = lotBody("bytes_in", 3)
	got := runFake(t, bodies, "list_brokers", `{"cluster":"c","measure":"produced","sort":"deviation","at":"-1h"}`)
	first := got["brokers"].([]any)[0].(map[string]any)
	if first["id"] != 3.0 || first["estimated"] != true || first["value"] != 40.0 {
		t.Errorf("first %v", first)
	}
	bodies["/clusters/c/brokers/lot"] = map[string]any{"measures": []any{}, "groups": []any{
		map[string]any{"name": "a", "rack": "a", "brokers": []any{1}, "cells": map[string]any{"disk": map[string]any{"value": 0.25}}}}}
	got = runFake(t, bodies, "list_brokers", `{"cluster":"c","measure":"disk","by":"rack"}`)
	if r := got["racks"].([]any)[0].(map[string]any); r["name"] != "a" || r["value"] != 25.0 {
		t.Errorf("rack %v", r)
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
