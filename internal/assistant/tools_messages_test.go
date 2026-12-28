package assistant

import (
	"context"
	"encoding/json"
	"koncierge/internal/config"
	"koncierge/internal/store"
	"strings"
	"testing"
	"time"
)

// The tool prepares a reading and gives its cost and its link: never the content of a message.
func TestMessageReading(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(8)

	last := b.run("message_reading", `{"topic":"orders","mode":"last","last":50}`)
	if last["mode"] != "last" || last["messages"] != float64(50) || last["partitions"] != float64(6) || last["duration_ms"] != float64(5000) {
		t.Errorf("last: %v", last)
	}
	if last["reads_on_open"] != false || !strings.Contains(last["link"].(string), "/c/demo/t/orders?") || !strings.Contains(last["link"].(string), "partition=all") || !strings.Contains(last["link"].(string), "last=50") || !strings.Contains(last["link"].(string), "tab=messages") {
		t.Errorf("last link: %v", last)
	}

	// A partition and an offset with no filter: the link reads when it is opened.
	around := b.run("message_reading", `{"topic":"orders","mode":"around","partition":"2","around":300}`)
	if around["reads_on_open"] != true || !strings.Contains(around["link"].(string), "around=300") || !strings.Contains(around["link"].(string), "partition=2") {
		t.Errorf("around: %v", around)
	}
	// With a filter, or by dates, or on every partition: the form is filled and waits.
	for _, args := range []string{
		`{"topic":"orders","mode":"around","partition":"2","around":300,"where":{"and":[{"on":"key","op":"contains","value":"c0"}]}}`,
		`{"topic":"orders","mode":"from_offset","partition":"2","offset":10,"where":{"or":[{"on":"message","op":"tombstone"}]}}`,
		`{"topic":"orders","mode":"date","partition":"2","from":"-1h"}`,
		`{"topic":"orders","mode":"tail"}`,
		`{"topic":"orders","mode":"last","partition":"2"}`,
	} {
		out := b.run("message_reading", args)
		if out["reads_on_open"] != false || !strings.Contains(out["how"].(string), "Lire") {
			t.Errorf("%s: %v", args, out)
		}
	}
	// The filter is in the cost and in the link.
	filtered := b.run("message_reading", `{"topic":"orders","mode":"last","where":{"and":[{"on":"field","name":"currency","op":"eq","value":"EUR"}]}}`)
	if filtered["filtered"] != true || !strings.Contains(filtered["link"].(string), "where=") {
		t.Errorf("filtered: %v", filtered)
	}
	if off := b.run("message_reading", `{"topic":"orders","mode":"from_offset","partition":"2","offset":10}`); off["reads_on_open"] != true || !strings.Contains(off["link"].(string), "offset=10") {
		t.Errorf("from_offset: %v", off)
	}

	// The answers hold no content of a message, whatever the mode.
	for _, args := range []string{
		`{"topic":"orders","mode":"last","last":100}`, `{"topic":"orders","mode":"around","partition":"2","around":300}`,
		`{"topic":"orders","mode":"tail"}`, `{"topic":"orders","mode":"date","from":"-1h"}`,
	} {
		raw, err := b.cat.Run(context.Background(), b.env(operator), "message_reading", json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		for _, content := range []string{"order_id", "currency", "customer", `"items"`, `"value"`, `"key"`, "EUR"} {
			if strings.Contains(string(raw), content) {
				t.Errorf("%s: the answer holds %q: %s", args, content, raw)
			}
		}
	}

	// The refusals of the API are those of the tool.
	for args, want := range map[string]string{
		`{"topic":"orders","mode":"last","where":{"and":[{"on":"key","op":"gt","value":"1"}]}}`: "and[0]",
		`{"topic":"orders","mode":"around","partition":"2"}`:                                    "around",
		`{"topic":"orders","mode":"around","around":3}`:                                         "partition",
		`{"topic":"orders","mode":"nope"}`:                                                      "mode",
		`{"topic":"orders","mode":"date"}`:                                                      "from",
		`{"topic":"nope","mode":"last"}`:                                                        "unknown topic",
		`{"mode":"last"}`:                                                                       "topic is required",
		`{"topic":"orders","mode":"last","partition":"x"}`:                                      "partition",
		`{"topic":"orders","mode":"last","last":75}`:                                            "last is 50, 100, 500 or 1000",
		`{"topic":"orders","mode":"last","last":1500}`:                                          "last is 50",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "message_reading", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want a refusal that says %q", args, err, want)
		}
	}
}

// A list of partitions is costed and linked as such; one partition number also says who reads it, never a content.
func TestMessageReadingSubsetAndReaders(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(40)

	some := b.run("message_reading", `{"topic":"clickstream","mode":"last","last":50,"partition":"5,8-9"}`)
	if some["partitions"] != float64(3) || some["readers"] != nil || some["reads_on_open"] != false || !strings.Contains(some["link"].(string), "partition=5%2C8-9") {
		t.Errorf("subset: %v", some)
	}
	one := b.run("message_reading", `{"topic":"clickstream","mode":"last","partition":"2"}`)
	readers, _ := one["readers"].([]any)
	if len(readers) != 1 {
		t.Fatalf("readers: %v", one["readers"])
	}
	r := readers[0].(map[string]any)
	if r["group"] != "clickstream-agg" || r["unread"].(float64) <= 0 || r["offset"] == nil || r["date"] == nil || r["wait_ms"] == nil || r["member"] == nil || r["host"] == nil {
		t.Errorf("reader: %v", r)
	}
	// Nobody holds the partition: no member, no wait, and the group is still said.
	stopped := b.run("message_reading", `{"topic":"orders","mode":"last","partition":"0"}`)
	seen := false
	for _, v := range stopped["readers"].([]any) {
		g := v.(map[string]any)
		if g["group"] != "analytics" {
			continue
		}
		seen = true
		if g["member"] != nil || g["wait_ms"] != nil {
			t.Errorf("analytics: %v", g)
		}
	}
	if !seen {
		t.Errorf("analytics is not among the readers: %v", stopped["readers"])
	}
	if all := b.run("message_reading", `{"topic":"orders","mode":"last"}`); all["readers"] != nil {
		t.Errorf("every partition: %v", all["readers"])
	}
	for args, want := range map[string]string{
		`{"topic":"clickstream","mode":"last","partition":"5,99"}`:                  "unknown partition",
		`{"topic":"clickstream","mode":"last","partition":"9-5"}`:                   "partition",
		`{"topic":"clickstream","mode":"last","partition":"5,"}`:                    "partition",
		`{"topic":"clickstream","mode":"tail","partition":"5,8"}`:                   "one partition number or all",
		`{"topic":"clickstream","mode":"around","partition":"5,8","around":3}`:      "one partition number",
		`{"topic":"clickstream","mode":"from_offset","partition":"5-8","offset":3}`: "one partition number",
	} {
		_, err := b.cat.Run(context.Background(), b.env(operator), "message_reading", json.RawMessage(args))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want a refusal that says %q", args, err, want)
		}
	}
}

// The format of the key goes to the cost and to the link without making the link read on open, and an exact key gives its partition,
// with its reserve, and still no content of a message.
func TestMessageReadingKeyFormat(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(8)
	out := b.run("message_reading", `{"topic":"orders","mode":"around","partition":"2","around":300,"key_as":"long"}`)
	if out["reads_on_open"] != true || !strings.Contains(out["link"].(string), "key_as=long") {
		t.Errorf("key_as: %v", out)
	}
	exact := `{"topic":"orders","mode":"last","where":{"and":[{"on":"key","op":"eq","value":"C0042"}]}}`
	e := b.run("message_reading", exact)
	if _, ok := e["key_partition"].(float64); !ok || e["key_partition_reserve"] == nil || e["reads_on_open"] != false {
		t.Errorf("exact key: %v", e)
	}
	// Read as a Long, or beside another block: no partition, no reserve.
	for _, args := range []string{
		`{"topic":"orders","mode":"last","key_as":"long","where":{"and":[{"on":"key","op":"eq","value":"C0042"}]}}`,
		`{"topic":"orders","mode":"last","where":{"and":[{"on":"key","op":"eq","value":"C0042"},{"on":"message","op":"tombstone"}]}}`,
	} {
		if o := b.run("message_reading", args); o["key_partition"] != nil || o["key_partition_reserve"] != nil {
			t.Errorf("%s: %v", args, o)
		}
	}
	raw, err := b.cat.Run(context.Background(), b.env(operator), "message_reading", json.RawMessage(exact))
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"order_id", "currency", "customer", `"value"`, `"key"`, "EUR"} {
		if strings.Contains(string(raw), content) {
			t.Errorf("the answer holds %q: %s", content, raw)
		}
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "message_reading", json.RawMessage(`{"topic":"orders","mode":"last","key_as":"ebcdic"}`)); err == nil || !strings.Contains(err.Error(), "key_as") {
		t.Errorf("a format that does not exist: %v", err)
	}
}

// topic_detail forms, keys and readings: no reading of the cluster, no value, key, header or size; the readings are the caller's own, with
// no filter and no address, and their link opens them without reading.
func TestTopicDetailFormsKeysReadings(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(8)
	ctx := context.Background()
	for _, m := range []store.MessageReading{
		{Cluster: "demo", Topic: "orders", Name: "mine", Author: "alice", Spec: []byte(`{"mode":"last","filters":{"value":"needle-secret"}}`)},
		{Cluster: "demo", Topic: "orders", Name: "free text of bob", Author: "bob", Shared: true, Spec: []byte(`{"mode":"last"}`)},
	} {
		if _, err := b.st.AddMessageReading(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	d := b.run("topic_detail", `{"topic":"orders","forms":true,"keys":true,"readings":true}`)
	if f, _ := d["forms"].(map[string]any); f == nil || f["examined"] != false {
		t.Errorf("forms: %v", d["forms"])
	}
	if k, _ := d["keys"].(map[string]any); k == nil || k["examined"] != false {
		t.Errorf("keys: %v", d["keys"])
	}
	// After a count of the keys by the caller (a gesture of the page, never of the tool): examined, with numbers only.
	if code, body, err := b.srv.Call(ctx, operator, "POST", "/api/v1/clusters/demo/topics/orders/messages/keys?window=24h", nil); err != nil || code != 200 {
		t.Fatalf("POST keys: %d %s %v", code, body, err)
	}
	d2 := b.run("topic_detail", `{"topic":"orders","keys":true}`)
	k2, _ := d2["keys"].(map[string]any)
	counts, _ := k2["counts"].(map[string]any)
	if k2["examined"] != true || counts == nil || counts["window"] != "24h" || counts["messages"] == nil {
		t.Fatalf("keys after a count: %v", d2["keys"])
	}
	raw2, _ := json.Marshal(d2["keys"])
	for _, leak := range []string{`"key"`, `"size"`, `"keys"`, "fingerprint"} {
		if strings.Contains(string(raw2), leak) {
			t.Errorf("keys give %q: %s", leak, raw2)
		}
	}
	rs, _ := d["readings"].([]any)
	if len(rs) != 1 {
		t.Fatalf("readings: %v", d["readings"])
	}
	r := rs[0].(map[string]any)
	if r["name"] != "mine" || !strings.Contains(r["link"].(string), "saved=") || !strings.Contains(r["link"].(string), "tab=messages") {
		t.Errorf("reading: %v", r)
	}
	raw, _ := json.Marshal(d["readings"])
	for _, leak := range []string{"needle-secret", "bob", "spec", "filters"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("readings give %q: %s", leak, raw)
		}
	}
}

// With a count made by the caller under a rule: topic_detail forms gives the structure of her last reading in the plain view, without any
// size (a size of a side that is hidden would come by subtraction), where the page of the same account keeps them.
func TestTopicDetailFormsExaminedUnderARuleGivesNoSize(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(8)
	b.reg.SetMasking([]config.MaskRule{{Name: "r", Topics: []string{"orders"}, Fields: []string{"value"}, Method: "all", Category: "pii"}})
	ctx := context.Background()
	base := "/api/v1/clusters/demo/topics/orders/messages"
	if code, body, err := b.srv.Call(ctx, operator, "GET", base+"?partition=0&offset=0&limit=50", nil); err != nil || code != 200 {
		t.Fatalf("read: %d %.200s %v", code, body, err)
	}
	type odd struct {
		Median   int `json:"median"`
		BigCount int `json:"big_count"`
		Big      []struct {
			Size int `json:"size"`
		} `json:"big"`
	}
	var screen struct {
		Examined  bool `json:"examined"`
		Structure struct {
			Odd odd `json:"odd"`
		} `json:"structure"`
	}
	code, body, err := b.srv.Call(ctx, operator, "GET", base+"/analysis", nil)
	if err != nil || code != 200 || json.Unmarshal(body, &screen) != nil || !screen.Examined || screen.Structure.Odd.Median == 0 {
		t.Fatalf("the page keeps the sizes of a reading: %d %s %v", code, body, err)
	}
	d := b.run("topic_detail", `{"topic":"orders","forms":true}`)
	raw, _ := json.Marshal(d["forms"])
	var forms struct {
		Examined  bool `json:"examined"`
		Structure struct {
			Odd odd `json:"odd"`
		} `json:"structure"`
	}
	if err := json.Unmarshal(raw, &forms); err != nil || !forms.Examined {
		t.Fatalf("forms: %s %v", raw, err)
	}
	if o := forms.Structure.Odd; o.Median != 0 || o.BigCount != 0 || len(o.Big) != 0 {
		t.Errorf("a size in the forms of the tool under a rule: %s", raw)
	}
}

// Nothing of the internal records of Kafka goes through MCP: value_as=kafka is refused, and said.
func TestMessageReadingRefusesTheInternalFormat(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(8)
	_, err := b.cat.Run(context.Background(), b.env(operator), "message_reading", json.RawMessage(`{"topic":"__consumer_offsets","mode":"last","value_as":"kafka"}`))
	if err == nil || !strings.Contains(err.Error(), "not available through MCP") {
		t.Errorf("value_as=kafka: %v", err)
	}
}

// The context of the schema goes to the link of the reading, as key_as does, and does not stop it from reading on open.
func TestMessageReadingSchemaContext(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(8)
	out := b.run("message_reading", `{"topic":"orders","mode":"around","partition":"2","around":300,"schema_context":".paris"}`)
	if out["reads_on_open"] != true || !strings.Contains(out["link"].(string), "schema_context=.paris") {
		t.Errorf("schema_context: %v", out)
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "message_reading", json.RawMessage(`{"topic":"orders","mode":"last","schema_context":"paris"}`)); err == nil || !strings.Contains(err.Error(), "schema_context") {
		t.Errorf("a name that is not a context: %v", err)
	}
}

// The date of a reader is counted from the reading of the offsets, and a short list of readers says so.
func TestMessageReadingDatesReadersFromTheOffsets(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(40)
	const args = `{"topic":"clickstream","mode":"last","partition":"2"}`
	read := func() (string, any) {
		ans := b.run("message_reading", args)
		return ans["readers"].([]any)[0].(map[string]any)["date"].(string), ans["readers_incomplete"]
	}
	date, incomplete := read()
	if incomplete != nil {
		t.Errorf("incomplete: %v", incomplete)
	}
	c := b.reg.List()[0].Collector()
	b.clk.Advance(20 * time.Second)
	c.CollectTopology(context.Background()) // the topology alone is newer than the offsets
	if again, _ := read(); again != date {
		t.Errorf("date moved with the topology: %s, then %s", date, again)
	}
	c.Latest().Offsets.GroupErrors = map[string]string{"other": "coordinator not available"}
	if _, incomplete := read(); incomplete != true {
		t.Errorf("incomplete: %v", incomplete)
	}
}
