package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestThroughTool(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(80)
	var m struct {
		Racks []struct {
			Name     string
			Machines []struct{ Name string }
		}
	}
	b.apiGet("/clusters/demo/map", &m)
	for scope, c := range map[string]struct{ name, link string }{
		"broker":  {"1", "/c/demo/b/1"},
		"machine": {m.Racks[0].Machines[0].Name, "/c/demo/m/" + esc(m.Racks[0].Machines[0].Name)},
		"rack":    {m.Racks[0].Name, "/c/demo/rack/" + esc(m.Racks[0].Name)},
	} {
		got := b.run("through", fmt.Sprintf(`{"scope":%q,"name":%q}`, scope, c.name))
		flow, _ := got["flow"].(map[string]any)
		written, _ := flow["written"].([]any)
		if len(written) != 24 || got["topics"] == nil || got["groups"] == nil || got["left_out"] != nil || !strings.HasSuffix(got["link"].(string), c.link) {
			t.Errorf("%s: %v", scope, got)
		}
		if (got["racks"] != nil) != (scope == "rack") {
			t.Errorf("%s: racks %v", scope, got["racks"])
		}
	}
	past := b.run("through", `{"scope":"broker","name":"1","since":"-15m","at":"-5m"}`)
	if to, _ := past["to"].(float64); int64(to) != b.clk.Now().UnixMilli()-5*60_000 || int64(to-past["from"].(float64)) != 10*60_000 || !strings.Contains(past["link"].(string), "at=") {
		t.Errorf("past: %v %v %v", past["from"], past["to"], past["link"])
	}
	for _, bad := range []string{`{"name":"1"}`, `{"scope":"topic","name":"1"}`, `{"scope":"broker"}`, `{"scope":"broker","name":"99"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "through", json.RawMessage(bad)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

// The largest answer fits: the series give way to their last value, the usual first, and what is not a series stays.
func TestThroughIsCutToFit(t *testing.T) {
	series := func() []any {
		s := make([]any, 24)
		for i := range s {
			s[i] = 123456789.0 + float64(i)
		}
		s[23] = nil
		return s
	}
	answer := func(brokers int) map[string]any {
		var bs, rows []any
		for i := range brokers {
			bs = append(bs, map[string]any{"id": i, "leaders": 40, "written": series(), "read": series(), "usual": series()})
		}
		for i := range 5 {
			rows = append(rows, map[string]any{"key": fmt.Sprint("topic-", i), "share": 0.2, "written": series(), "read": series(), "usual": series()})
		}
		return map[string]any{"flow": map[string]any{"written": series(), "read": series(), "copied": series(), "usual": map[string]any{"written": series()}},
			"brokers": bs, "topics": map[string]any{"total": 900, "rows": rows}, "groups": map[string]any{"total": 7, "late": 2}}
	}
	for _, brokers := range []int{0, 32, 400} {
		ans := answer(brokers)
		fitThrough(ans)
		out, err := json.Marshal(ans)
		if err != nil || len(out) > MaxResult-256 {
			t.Fatalf("%d brokers: %d bytes, %v", brokers, len(out), err)
		}
		row := ans["topics"].(map[string]any)["rows"].([]any)[0].(map[string]any)
		left, _ := ans["left_out"].(string)
		switch brokers {
		case 0:
			if left != "" || row["written"] == nil {
				t.Errorf("cut for nothing: %q", left)
			}
		case 32:
			b := ans["brokers"].([]any)[0].(map[string]any)
			if _, ok := ans["flow"].(map[string]any)["written"]; !ok || b["read"] != nil || b["read_last"] != 123456811.0 || b["leaders"] != 40 || !strings.Contains(left, "brokers[].read") {
				t.Errorf("32 brokers: %v, %q", b, left)
			}
		case 400:
			if len(ans["brokers"].([]any)) >= 400 || ans["brokers_left_out"] == nil || ans["groups"].(map[string]any)["late"] != 2 {
				t.Errorf("400 brokers: %d listed, %v", len(ans["brokers"].([]any)), ans["brokers_left_out"])
			}
		}
	}
}
