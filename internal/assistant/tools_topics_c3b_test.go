package assistant

import (
	"encoding/json"
	"fmt"
	"testing"
)

// The dates of a topic (lot C3b): list_topics gives last_read and the filter read_idle, topic_detail the profile and the batches, and the
// sheet of the guide says what the three dates are.
func TestTopicDatesAreToldApart(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(60)

	for _, in := range []string{`{"sort":"last_read","limit":5}`, `{"sort":"messages","limit":5}`, `{"read_idle":"7d","limit":5}`, `{"sort":"last_write","limit":5}`} {
		if out := b.run("list_topics", in); out["topics"] == nil && out["matched"] == nil {
			t.Errorf("%s: %v", in, out)
		}
	}
	if _, err := b.cat.Run(t.Context(), b.env(operator), "list_topics", []byte(`{"read_idle":"3d"}`)); err == nil {
		t.Error("read_idle 3d was accepted")
	}
	d := b.run("topic_detail", `{"topic":"clickstream","profile":true,"tz":"Europe/Paris","batches":true}`)
	if p, _ := d["profile"].(map[string]any); p == nil || p["tz"] != "Europe/Paris" {
		t.Errorf("profile: %v", d["profile"])
	}
	if bt, _ := d["batches"].(map[string]any); bt == nil || bt["examined"] != false {
		t.Errorf("batches: %v", d["batches"])
	}
	if _, err := b.cat.Run(t.Context(), b.env(operator), "topic_detail", []byte(`{"topic":"clickstream","profile":true,"tz":"Mars/Base"}`)); err == nil {
		t.Error("an unknown zone was accepted")
	}
	g := b.run("guide", `{"query":"latest message date last read"}`)
	if len(g) == 0 {
		t.Error("the guide gives nothing for the dates of a topic")
	}
}

// topics_growth ranks the signed growth of the topics, of the families and of the disk of the brokers over one column.
func TestTopicsGrowthRanksTheSignedGrowth(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(60)
	for _, of := range []string{"topics", "families", "brokers"} {
		out := b.run("topics_growth", `{"of":"`+of+`","from":"-6h"}`)
		if out["of"] != of || out["unit"] != "bytes" || out["rows_that_grew"] == nil {
			t.Errorf("%s: %v", of, out)
		}
		if rows, _ := out["ranking"].([]any); len(rows) > 1 {
			first, last := rows[0].(map[string]any)["growth_bytes"].(float64), rows[len(rows)-1].(map[string]any)["growth_bytes"].(float64)
			if first < last {
				t.Errorf("%s: the ranking is not from the biggest growth to the biggest fall: %v then %v", of, first, last)
			}
		}
	}
	if _, err := b.cat.Run(t.Context(), b.env(operator), "topics_growth", []byte(`{"of":"groups"}`)); err == nil {
		t.Error("of groups was accepted")
	}
}

// The cut of topics_growth to its limit keeps the greatest falls beside the greatest growths, and gives the rows it leaves out.
func TestCutGrowthKeepsTheFalls(t *testing.T) {
	var rows []growthRow
	for i := 0; i < 25; i++ {
		rows = append(rows, growthRow{Name: fmt.Sprint("up", i), GrowthBytes: int64(1000 - i)})
	}
	for i := 0; i < 5; i++ {
		rows = append(rows, growthRow{Name: fmt.Sprint("down", i), GrowthBytes: int64(-1 - i)})
	}
	shown, cut := cutGrowth(rows, 20)
	if len(shown) != 20 || len(shown)+len(cut) != len(rows) {
		t.Fatalf("shown %d, cut %d", len(shown), len(cut))
	}
	if last := shown[len(shown)-1]; last.Name != "down4" {
		t.Errorf("the greatest fall is not shown: %v", last)
	}
	if shown[0].Name != "up0" {
		t.Errorf("the greatest growth is not first: %v", shown[0])
	}
	if s, c := cutGrowth(rows[:3], 20); len(s) != 3 || c != nil {
		t.Errorf("under the limit: %v %v", s, c)
	}
}

// The gain of compression of the last examination of the batches is given as the route gives it, numbers only.
func TestTopicDetailBatchesGivesTheGain(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	b.collect(60)
	var list struct{ Items []struct{ Name string } }
	b.apiGet("/clusters/demo/topics", &list)
	for _, it := range list.Items {
		path := "/clusters/demo/topics/" + it.Name + "/batches"
		code, body, err := b.srv.Call(t.Context(), operator, "POST", "/api/v1"+path, []byte("{}"))
		if err != nil || code != 200 {
			continue
		}
		var post struct{ Gain map[string]float64 }
		_ = json.Unmarshal(body, &post)
		if post.Gain == nil {
			continue
		}
		d := b.run("topic_detail", `{"topic":"`+it.Name+`","batches":true}`)
		bt, _ := d["batches"].(map[string]any)
		g, _ := bt["gain"].(map[string]any)
		if g == nil || g["sample"] != post.Gain["sample"] || !(g["zstd"].(float64) < g["lz4"].(float64) && g["lz4"].(float64) < g["sample"].(float64)) {
			t.Errorf("%s: gain %v, route %v", it.Name, bt["gain"], post.Gain)
		}
		return
	}
	t.Skip("no topic of the small simulated cluster has uncompressed batches")
}
