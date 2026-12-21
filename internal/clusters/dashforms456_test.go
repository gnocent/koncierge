package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// rawData writes the block and reads the raw JSON of its data.
func (r *rig) rawData(id string, b map[string]any) string {
	r.t.Helper()
	if code := r.putBlock(dashAlice, id, b); code != 200 {
		r.t.Fatalf("put %s: %d", id, code)
	}
	code, raw, err := r.server.Call(context.Background(), dashAlice, "GET", dashPath+"/blocks/"+id+"/data", nil)
	if err != nil || code != 200 {
		r.t.Fatalf("data %s: %d %v %s", id, code, err, raw)
	}
	if strings.Contains(string(raw), "null") {
		r.t.Errorf("%s: a null in %s", id, raw)
	}
	return string(raw)
}

// rawDataNull is rawData that admits a null in the answer: the forms of the menu answer with the null of a case without
// measure (rawData refuses it, to keep the lists of the older forms from being null).
func (r *rig) rawDataNull(id string, b map[string]any) string {
	r.t.Helper()
	if code := r.putBlock(dashAlice, id, b); code != 200 {
		r.t.Fatalf("put %s: %d", id, code)
	}
	code, raw, err := r.server.Call(context.Background(), dashAlice, "GET", dashPath+"/blocks/"+id+"/data", nil)
	if err != nil || code != 200 {
		r.t.Fatalf("data %s: %d %v %s", id, code, err, raw)
	}
	return string(raw)
}

func TestDashboardThreadEmptyAnswer(t *testing.T) {
	r := newRig(t)
	raw := r.rawData("t1", map[string]any{"form": "thread", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{"orders"}}, "window": "24h"})
	if !strings.Contains(raw, `"thread":{`) || !strings.Contains(raw, `"readers":[]`) {
		t.Errorf("answer: %s", raw)
	}
}

func TestDashboardEventsEmptyAnswer(t *testing.T) {
	r := newRig(t)
	raw := r.rawData("e1", map[string]any{"form": "events", "clusters": []string{"demo"}, "object": "cluster",
		"selection": map[string]any{"mode": "all"}, "window": "24h"})
	want := `"lanes":[{"key":"alerts","items":[]},{"key":"brokers","items":[]},{"key":"topics","items":[]},{"key":"operations","items":[]},{"key":"notes","items":[]}]`
	if !strings.Contains(raw, want) {
		t.Errorf("answer: %s", raw)
	}
}

func TestDashboardSaturationEmptyAnswer(t *testing.T) {
	r := newRig(t)
	raw := r.rawData("s1", map[string]any{"form": "saturation", "clusters": []string{"demo"}, "object": "broker",
		"selection": map[string]any{"mode": "all"}, "window": "now"})
	if !strings.Contains(raw, `"saturation":{"state":"on"`) || !strings.Contains(raw, `"objects":[]`) {
		t.Errorf("answer: %s", raw)
	}
}

func TestDashboardMenuFormsAnswerEmptyButValid(t *testing.T) {
	r := newRig(t)
	one := func(form, object string, names ...string) map[string]any {
		return map[string]any{"form": form, "clusters": []string{"demo"}, "object": object,
			"selection": map[string]any{"mode": "names", "names": names}, "window": "now"}
	}
	raw := r.rawDataNull("p1", one("partitions", "topic", "orders"))
	if !strings.Contains(raw, `"partitions":{"parts":[]`) {
		t.Errorf("partitions: %s", raw)
	}
	raw = r.rawDataNull("m1", one("matrix", "group", "billing"))
	if !strings.Contains(raw, `"matrix":{"groups":[],"topics":[],"pairs":[]`) {
		t.Errorf("matrix: %s", raw)
	}
	cal := one("calendar", "topic", "orders")
	cal["measure"], cal["window"] = "topic_rate", "7d"
	raw = r.rawDataNull("c1", cal)
	// No measure yet: the days of the window, every hour null (the calendar draws its empty grid), or no day at all.
	var c struct {
		Calendar struct {
			Days  []string     `json:"days"`
			Hours [][]*float64 `json:"hours"`
		} `json:"calendar"`
	}
	if err := json.Unmarshal([]byte(raw), &c); err != nil || len(c.Calendar.Days) != len(c.Calendar.Hours) || !strings.Contains(raw, `"unit":"messages per second"`) {
		t.Errorf("calendar: %s %v", raw, err)
	}
	for i, day := range c.Calendar.Hours {
		for h, v := range day {
			if v != nil {
				t.Errorf("calendar: day %d hour %d has %v, no measure there", i, h, *v)
			}
		}
	}
	line := one("line", "topic", "orders")
	line["measure"], line["window"], line["usual"] = "topic_rate", "24h", true
	raw = r.rawDataNull("l1", line)
	if !strings.Contains(raw, `"usual_missing":true`) {
		t.Errorf("usual: %s", raw)
	}
}
