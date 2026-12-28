package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/store"
)

const (
	eventSchema = `{"type":"record","name":"Event","namespace":"shop","fields":[
 {"name":"id","type":{"type":"string","logicalType":"uuid"}},
 {"name":"customer","type":{"type":"record","name":"Cu","fields":[
   {"name":"birth","type":["null",{"type":"int","logicalType":"date"}]}]}},
 {"name":"at","type":{"type":"long","logicalType":"timestamp-millis"}},
 {"name":"amount","type":{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}}]}`
	eventSchemaV2 = `{"type":"record","name":"Event","namespace":"shop","fields":[
 {"name":"id","type":{"type":"string","logicalType":"uuid"}},
 {"name":"customer","type":{"type":"record","name":"Cu","fields":[
   {"name":"birth","type":["null",{"type":"int","logicalType":"date"}]}]}},
 {"name":"at","type":{"type":"long","logicalType":"timestamp-millis"}},
 {"name":"amount","type":{"type":"bytes","logicalType":"decimal","precision":10,"scale":2}},
 {"name":"note","type":"string","default":""}]}`
	eventJSON = `{"id":"123e4567-e89b-12d3-a456-426614174000","customer":{"birth":"1984-02-29"},"at":"2026-11-13T10:20:30.123Z","amount":"12.5"}`
)

// encodedRig is a simulated cluster open to actions whose registry is a fake of the test:
// the events with logical types (two versions), a Protobuf file with two messages, a JSON Schema.
func encodedRig(t *testing.T) (*rig, *fake.Registry) {
	t.Helper()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true, produce: true}\n    schema_registry: {sim: true}\n")
	r.run(2)
	fr := fake.New()
	fr.Add("events-key", fake.Avro, `"string"`)
	fr.Add("events-value", fake.Avro, eventSchema)
	fr.Add("shop-value", fake.Protobuf, `syntax = "proto3"; package shop;
message Order { string id = 1; }
message Refund { string id = 1; int64 cents = 2; }`)
	fr.Add("clicks-value", fake.JSONSchema, `{"type":"object","required":["a"]}`)
	client, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, fr.Transport())
	if err != nil {
		t.Fatal(err)
	}
	r.c.schemas, r.c.decoder = client, decode.New(client, nil)
	return r, fr
}

func (r *rig) lastPartitionOffset(out []byte) (int32, int64) {
	r.t.Helper()
	var done struct {
		Result struct {
			Partition int32 `json:"partition"`
			Offset    int64 `json:"offset"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &done); err != nil {
		r.t.Fatal(err)
	}
	return done.Result.Partition, done.Result.Offset
}

func TestProduceEncodedWritesTheMessageAsTheRegistrySerializersWould(t *testing.T) {
	r, _ := encodedRig(t)
	part := int32(1)
	body := actionBody{Kind: actProduce, Topic: "orders", Partition: &part, Key: `"C-0042"`, Value: eventJSON,
		ValueSchema: &producedSchema{Subject: "events-value", Latest: true}, KeySchema: &producedSchema{Subject: "events-key", Version: 1}}
	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Warnings) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	var after struct {
		Size        int            `json:"size"`
		Key         string         `json:"key"`
		ValueSchema map[string]any `json:"value_schema"`
		KeySchema   map[string]any `json:"key_schema"`
	}
	if err := json.Unmarshal(p.After, &after); err != nil {
		t.Fatal(err)
	}
	// The id and the version of the registry, the size of what is sent (the header of 5 bytes and the data).
	if after.ValueSchema["subject"] != "events-value" || after.ValueSchema["type"] != "AVRO" || after.ValueSchema["version"] != float64(1) || after.ValueSchema["id"] == nil {
		t.Errorf("value_schema: %v", after.ValueSchema)
	}
	if after.Size < 5+16 || after.Size >= len(eventJSON) || after.Key != `"C-0042"` || after.KeySchema["id"] == nil || after.KeySchema["size"] != float64(5+1+6) {
		t.Errorf("after: %+v", after)
	}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	partition, offset := r.lastPartitionOffset(out)
	page := r.page("orders", partition, fmt.Sprintf("offset=%d&limit=1", offset))
	if len(page.Items) != 1 {
		t.Fatalf("read back: %+v", page.Items)
	}
	m := page.Items[0]
	// Read back, the value is the JSON typed with the types read the way the reading says.
	if m.Value.Schema == nil || m.Value.Schema.ID != int(after.ValueSchema["id"].(float64)) || m.Value.Size != after.Size || m.Key.Text != `"C-0042"` {
		t.Errorf("message: %+v key %+v", m.Value, m.Key)
	}
	for _, want := range []string{`"id": "123e4567-e89b-12d3-a456-426614174000"`, `"birth": "1984-02-29T00:00:00Z"`, `"at": "2026-11-13T10:20:30.123Z"`, `"amount": "12.50"`} {
		if !strings.Contains(m.Value.Text, want) {
			t.Errorf("the value lacks %s:\n%s", want, m.Value.Text)
		}
	}
	// The journal keeps the schema, the size and the digest of what was sent, and no content, the typed key not included (the key is
	// encoded: the digest stands for it). No rule of the masking aims at orders (26-X2).
	var trail store.AuditEntry
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/", 10, 0)
	for _, e := range entries {
		if e.Action == "action.message.produce" {
			trail = e
		}
	}
	for _, want := range []string{`"subject":"events-value"`, `"version":1`, `"size"`, `"id"`, `"sha256"`} {
		if !strings.Contains(string(trail.Details), want) {
			t.Errorf("journal lacks %s: %s", want, trail.Details)
		}
	}
	for _, leak := range []string{"123e4567", "C-0042", "1984"} {
		if strings.Contains(string(trail.Details), leak) {
			t.Errorf("journal holds the content %q: %s", leak, trail.Details)
		}
	}
}

func TestProduceEncodedBlocksWithTheFieldAtFault(t *testing.T) {
	r, _ := encodedRig(t)
	schema := &producedSchema{Subject: "events-value", Latest: true}
	for name, c := range map[string]struct {
		body    actionBody
		code    string
		contain string
	}{
		"a date that is none": {actionBody{Value: strings.Replace(eventJSON, "1984-02-29", "29/02/1984", 1), ValueSchema: schema}, "encode_failed", `value: customer.birth: "29/02/1984" is not a date`},
		"too many decimals":   {actionBody{Value: strings.Replace(eventJSON, `"12.5"`, `"12.555"`, 1), ValueSchema: schema}, "encode_failed", `value: amount: "12.555" has more digits after the point than the scale of 2`},
		"not JSON":            {actionBody{Value: `{"id":`, ValueSchema: schema}, "encode_failed", "value: the data is not JSON"},
		"an empty value":      {actionBody{Value: ``, ValueSchema: schema}, "encode_failed", "value: nothing to encode"},
		"a key with no text":  {actionBody{Value: eventJSON, ValueSchema: schema, KeySchema: &producedSchema{Subject: "events-key", Latest: true}}, "encode_failed", "key: nothing to encode"},
		"a subject unknown":   {actionBody{Value: eventJSON, ValueSchema: &producedSchema{Subject: "nobody-value", Latest: true}}, "schema_unknown", "value: nobody-value"},
		"a version unknown":   {actionBody{Value: eventJSON, ValueSchema: &producedSchema{Subject: "events-value", Version: 7}}, "schema_unknown", "value: events-value v7"},
		"a message unknown":   {actionBody{Value: `{"id":"x"}`, ValueSchema: &producedSchema{Subject: "shop-value", Latest: true, Message: "shop.Nothing"}}, "encode_failed", "no message named shop.Nothing"},
		"a message of Avro":   {actionBody{Value: eventJSON, ValueSchema: &producedSchema{Subject: "events-value", Latest: true, Message: "shop.Order"}}, "encode_failed", "is for a Protobuf schema"},
	} {
		c.body.Kind, c.body.Topic = actProduce, "orders"
		p := r.plan(c.body)
		if !p.blockedBy(c.code) || !strings.Contains(p.Blockers[0].Detail, c.contain) {
			t.Errorf("%s: blockers %+v, want %s: %s", name, p.Blockers, c.code, c.contain)
		}
		// A blocked plan does not run.
		if status, _ := r.execute(c.body, p.Fingerprint, ""); status != 409 {
			t.Errorf("%s: executed with %d", name, status)
		}
	}
}

func TestProduceEncodedIsRefusedWithoutARegistryOrWithAnIncompleteSchema(t *testing.T) {
	r := rigWith(t, produceCluster)
	r.run(1)
	body := actionBody{Kind: actProduce, Topic: "orders", Value: "{}", ValueSchema: &producedSchema{Subject: "s", Latest: true}}
	if p := r.plan(body); !p.blockedBy("no_schema_registry") {
		t.Errorf("without a registry: %+v", p.Blockers)
	}
	for name, b := range map[string]actionBody{
		"no subject":           {Kind: actProduce, Topic: "orders", ValueSchema: &producedSchema{Latest: true}},
		"no version":           {Kind: actProduce, Topic: "orders", KeySchema: &producedSchema{Subject: "s"}},
		"both":                 {Kind: actProduce, Topic: "orders", ValueSchema: &producedSchema{Subject: "s", Version: 1, Latest: true}},
		"another kind":         {Kind: actTopicDelete, Topic: "orders", ValueSchema: &producedSchema{Subject: "s", Latest: true}},
		"another kind, a key":  {Kind: actTopicDelete, Topic: "orders", KeySchema: &producedSchema{Subject: "s", Latest: true}},
		"a negative version":   {Kind: actProduce, Topic: "orders", ValueSchema: &producedSchema{Subject: "s", Version: -3}},
		"the version -1 alone": {Kind: actProduce, Topic: "orders", ValueSchema: &producedSchema{Subject: "s", Version: -1}},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", b); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
}

// With "latest", the identifier that the preview resolved is part of what it holds: a version
// registered since makes it stale. A version named does not move.
func TestProduceEncodedWithLatestGoesStaleWhenAVersionIsRegistered(t *testing.T) {
	r, fr := encodedRig(t)
	latest := actionBody{Kind: actProduce, Topic: "orders", Value: eventJSON, ValueSchema: &producedSchema{Subject: "events-value", Latest: true}}
	named := actionBody{Kind: actProduce, Topic: "orders", Value: eventJSON, ValueSchema: &producedSchema{Subject: "events-value", Version: 1}}
	pl, pn := r.plan(latest), r.plan(named)
	fr.Add("events-value", fake.Avro, eventSchemaV2)
	if status, out := r.execute(latest, pl.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_stale") {
		t.Errorf("latest after a new version: %d %s", status, out)
	}
	if status, out := r.execute(named, pn.Fingerprint, ""); status != 200 {
		t.Errorf("version 1 after a new version: %d %s", status, out)
	}
	// Previewed again, the last version is the second, and the message written with it is its own.
	again := r.plan(latest)
	if again.Fingerprint == pl.Fingerprint || !strings.Contains(string(again.After), `"version":2`) {
		t.Errorf("replan: %+v %s", again.Fingerprint == pl.Fingerprint, again.After)
	}
	status, out := r.execute(latest, again.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	partition, offset := r.lastPartitionOffset(out)
	m := r.page("orders", partition, fmt.Sprintf("offset=%d&limit=1", offset)).Items[0]
	if m.Value.Schema == nil || m.Value.Schema.Version != 2 || !strings.Contains(m.Value.Text, `"note": ""`) {
		t.Errorf("read back: %+v\n%s", m.Value.Schema, m.Value.Text)
	}
}

func TestProduceEncodedProtobufTakesAMessageAndJSONSchemaIsChecked(t *testing.T) {
	r, _ := encodedRig(t)
	refund := actionBody{Kind: actProduce, Topic: "orders", Value: `{"id":"r-1","cents":"250"}`, ValueSchema: &producedSchema{Subject: "shop-value", Latest: true, Message: "shop.Refund"}}
	p := r.plan(refund)
	if len(p.Blockers) != 0 || !strings.Contains(string(p.After), `"message":"shop.Refund"`) {
		t.Fatalf("refund: %+v %s", p.Blockers, p.After)
	}
	status, out := r.execute(refund, p.Fingerprint, "")
	if status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	partition, offset := r.lastPartitionOffset(out)
	m := r.page("orders", partition, fmt.Sprintf("offset=%d&limit=1", offset)).Items[0]
	if !strings.Contains(m.Value.Text, `"cents": "250"`) {
		t.Errorf("read back: %s", m.Value.Text)
	}
	// The first message of the file is the default, and says its name.
	first := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: `{"id":"o-1"}`, ValueSchema: &producedSchema{Subject: "shop-value", Latest: true}})
	if !strings.Contains(string(first.After), `"message":"shop.Order"`) {
		t.Errorf("default message: %s", first.After)
	}
	// A field of another message is refused by Protobuf.
	if wrong := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: `{"id":"o-1","cents":1}`, ValueSchema: &producedSchema{Subject: "shop-value", Latest: true}}); !wrong.blockedBy("encode_failed") {
		t.Errorf("a field of another message: %+v", wrong.Blockers)
	}
	// A JSON Schema message is checked against the schema (it was only said unchecked): one that
	// conforms has neither blocker nor warning, one that does not is refused with the field.
	clicks := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: `{"a":1}`, ValueSchema: &producedSchema{Subject: "clicks-value", Latest: true}})
	if len(clicks.Blockers) != 0 || len(clicks.Warnings) != 0 {
		t.Errorf("json schema, conforming: %+v %+v", clicks.Blockers, clicks.Warnings)
	}
	refused := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: `{"b":1}`, ValueSchema: &producedSchema{Subject: "clicks-value", Latest: true}})
	if !refused.blockedBy("encode_failed") || refused.Blockers[0].Detail != "value: a: missing, and the schema requires it" || len(refused.Warnings) != 0 {
		t.Errorf("json schema, not conforming: %+v %+v", refused.Blockers, refused.Warnings)
	}
}

// What a request for approval keeps of an encoded message says its schema and its size, and
// not the key typed.
func TestTheApprovalPreviewOfAnEncodedMessageHasNoKey(t *testing.T) {
	p := planOut{Kind: actProduce, After: map[string]any{
		"key": `"C-0042"`, "size": 40, "key_schema": map[string]any{"id": 3, "size": 12}, "value_schema": map[string]any{"id": 2},
	}}
	after := withoutContent(p).After.(map[string]any)
	if _, has := after["key"]; has || after["key_schema"] == nil || after["value_schema"] == nil || after["size"] != 40 {
		t.Errorf("preview: %v", after)
	}
}

func TestPlanProduceListsTheFieldsRefused(t *testing.T) {
	r, fr := encodedRig(t)
	p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: `{"id":"nope","customer":{},"amount":"12.5","colour":1}`,
		ValueSchema: &producedSchema{Subject: "events-value", Latest: true}})
	if len(p.Blockers) != 1 || p.Blockers[0].Fields == nil || p.Blockers[0].FieldsMore != 0 {
		t.Fatalf("blockers: %+v", p.Blockers)
	}
	var got []string
	for _, f := range *p.Blockers[0].Fields {
		got = append(got, f.Path+"|"+f.Code+"|"+f.Expected)
	}
	want := "colour|unknown| id|value|uuid customer.birth|missing|date at|missing|timestamp-millis"
	if strings.Join(got, " ") != want {
		t.Errorf("fields: %q, want %q", strings.Join(got, " "), want)
	}
	// The sentence of the reason is the one of the first field alone, as before.
	if !strings.HasPrefix(p.Blockers[0].Detail, "value: colour: ") {
		t.Errorf("detail: %q", p.Blockers[0].Detail)
	}

	// 50 fields at most, and how many more there are.
	fr.Add("wide-value", fake.Avro, `{"type":"record","name":"W","fields":[{"name":"a","type":"int"}]}`)
	var extra []string
	for i := range 60 {
		extra = append(extra, fmt.Sprintf(`"x%02d":1`, i))
	}
	wide := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: "{" + strings.Join(extra, ",") + "}",
		ValueSchema: &producedSchema{Subject: "wide-value", Latest: true}})
	if f := wide.Blockers[0].Fields; f == nil || len(*f) != 50 || wide.Blockers[0].FieldsMore != 11 {
		t.Errorf("sixty one fields: %+v", wide.Blockers[0])
	}
	// A refusal of no field lists none.
	broken := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: `{"id":`, ValueSchema: &producedSchema{Subject: "events-value", Latest: true}})
	if !broken.blockedBy("encode_failed") || broken.Blockers[0].Fields != nil {
		t.Errorf("not JSON: %+v", broken.Blockers)
	}
}

func TestPlanProduceSaysThePartRefused(t *testing.T) {
	r, _ := encodedRig(t)
	value := &producedSchema{Subject: "events-value", Latest: true}
	p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Key: `1`, Value: `{}`, ValueSchema: value,
		KeySchema: &producedSchema{Subject: "events-key", Latest: true}})
	var got []string
	for _, b := range p.Blockers {
		got = append(got, b.Code+"|"+b.Part)
	}
	if want := "encode_failed|value encode_failed|key"; strings.Join(got, " ") != want {
		t.Errorf("parts: %q, want %q", strings.Join(got, " "), want)
	}
	unknown := r.plan(actionBody{Kind: actProduce, Topic: "orders", Value: `{}`, KeySchema: &producedSchema{Subject: "nobody-key", Latest: true}})
	if len(unknown.Blockers) != 1 || unknown.Blockers[0].Part != "key" {
		t.Errorf("an unknown subject: %+v", unknown.Blockers)
	}
}
