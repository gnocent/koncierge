package clusters

import (
	"context"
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
