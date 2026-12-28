package decode_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
)

const refusalsSchema = `{"type":"record","name":"Pay","fields":[
  {"name":"amount","type":{"type":"int"}},
  {"name":"currency","type":{"type":"enum","name":"Cur","symbols":["EUR","GBP","CHF"]}},
  {"name":"day","type":["null",{"type":"int","logicalType":"date"}],"default":null},
  {"name":"lines","type":{"type":"array","items":{"type":"record","name":"Line","fields":[{"name":"sku","type":"string"},{"name":"qty","type":"long"}]}}},
  {"name":"tags","type":{"type":"map","values":"boolean"}},
  {"name":"risk","type":["int","string"]}]}`

func refused(dec *decode.Decoder, id int, js []byte, name string) []decode.Refusal {
	out, _ := dec.Refusals(bg, id, js, name)
	return out
}

// said is what a refusal says of its field, without its wording.
func said(rs []decode.Refusal) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = fmt.Sprintf("%s|%s|%s", r.Path, r.Code, r.Expected)
	}
	return out
}

func TestRefusalsListEveryField(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("pay-value", fake.Avro, refusalsSchema)
	dec, _ := served(t, r, nil)

	got := said(refused(dec, id, []byte(`{"amount":"ten","currency":"USD","day":"soon","lines":[{"sku":"a","qty":1},{"qty":"x"}],"tags":{"a":true,"b":1},"risk":true,"colour":"red"}`), ""))
	want := []string{
		"colour|unknown|",
		"amount|value|int",
		`currency|value|"EUR", "GBP", "CHF"`,
		"day|value|date",
		"lines[1].sku|missing|string",
		"lines[1].qty|value|long",
		"tags.b|value|boolean",
		"risk|value|int, string",
	}
	if !slices.Equal(got, want) {
		t.Errorf("refusals:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	for name, data := range map[string]string{
		"a message taken": `{"amount":1,"currency":"EUR","lines":[],"tags":{},"risk":1}`,
		"not JSON":        `{"amount":`,
		"text after":      `{} {}`,
	} {
		if got := refused(dec, id, []byte(data), ""); len(got) != 0 {
			t.Errorf("%s: %v", name, said(got))
		}
	}
	if got := refused(dec, 999, []byte(`{}`), ""); len(got) != 0 {
		t.Errorf("an unknown schema: %v", said(got))
	}
}

func TestRefusalsAreToldWithoutTheValue(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("pay-value", fake.Avro, refusalsSchema)
	dec, _ := served(t, r, nil)

	rs := refused(dec, id, []byte(`{"amount":"s3cr3t","currency":"s3cr3t","lines":"s3cr3t","tags":{},"risk":["s3cr3t"]}`), "")
	if len(rs) != 4 {
		t.Fatalf("refusals: %v", said(rs))
	}
	for _, f := range rs {
		if strings.ContainsAny(f.Detail+f.Safe, "\x1e\x1f") {
			t.Errorf("%s: the marks of a value are in the text: %q %q", f.Path, f.Detail, f.Safe)
		}
		if f.Path != "risk" && !strings.Contains(f.Detail, "s3cr3t") {
			t.Errorf("%s: the author does not read the value: %q", f.Path, f.Detail)
		}
		if strings.Contains(f.Safe, "s3cr3t") || !strings.Contains(f.Safe, "(value hidden)") {
			t.Errorf("%s: safe %q", f.Path, f.Safe)
		}
	}
}

func TestRefusalsOfAJSONSchemaAndOfProtobuf(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("order-value", fake.JSONSchema, orderJSONSchema)
	proto, _ := r.Add("p-value", fake.Protobuf, `syntax = "proto3"; package p; message M { int32 n = 1; }`)
	dec, _ := served(t, r, nil)

	got := said(refused(dec, id, []byte(`{"status":"lost","lines":[{"sku":3},{}],"colour":"red","size":1}`), ""))
	want := []string{
		"colour|unknown|",
		"size|unknown|",
		"id|missing|",
		"qty|missing|",
		"lines[0].sku|value|string",
		"lines[1].sku|missing|",
		`status|value|"new", "paid"`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("refusals:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	for name, c := range map[string]struct {
		id         int
		data, path string
	}{
		"a JSON Schema value": {id, `{"id":"o","qty":1,"status":"s3cr3t","lines":[]}`, "status"},
		"a protobuf field":    {proto, `{"n":"s3cr3t"}`, ""},
	} {
		rs := refused(dec, c.id, []byte(c.data), "")
		if len(rs) != 1 || rs[0].Path != c.path || rs[0].Code != "value" {
			t.Errorf("%s: %v", name, said(rs))
			continue
		}
		if strings.Contains(rs[0].Safe, "s3cr3t") || strings.ContainsAny(rs[0].Detail+rs[0].Safe, "\x1e\x1f") {
			t.Errorf("%s: safe %q", name, rs[0].Safe)
		}
	}
	for name, data := range map[string]string{"taken": `{"n":1}`, "not JSON": `{"n":`} {
		if got := refused(dec, proto, []byte(data), ""); len(got) != 0 {
			t.Errorf("protobuf, %s: %v", name, said(got))
		}
	}
}

func TestRefusalsAreBoundedWhileTheyAreWalked(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("l-value", fake.Avro, `{"type":"array","items":"string"}`)
	dec, _ := served(t, r, nil)

	data := []byte("[" + strings.Repeat("1,", 999_999) + "1]")
	out, more := dec.Refusals(bg, id, data, "")
	if len(out) != decode.MaxRefusals || more != 1_000_000-decode.MaxRefusals || out[49].Path != "[49]" {
		t.Errorf("kept %d, more %d", len(out), more)
	}
	ended, end := context.WithCancel(bg)
	end()
	if out, more := dec.Refusals(ended, id, []byte(`[1]`), ""); len(out) != 0 || more != 0 {
		t.Errorf("a walk that was stopped: %v %d", said(out), more)
	}
}

// The library leaves the place of a refused name to be written over by the values it visits next, in an order that changes from a run to
// the next: the place told is that of the object at fault every time, however deep, and never that of one that may hold the same name.
func TestARefusedNameKeepsItsPlace(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("n-value", fake.JSONSchema, `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{
	  "free":{"type":"object"},"l":{"type":"array","items":{"$ref":"#/$defs/named"}},"o":{"$ref":"#/$defs/named"},"z":{"type":"object","properties":{"in":{"$ref":"#/$defs/named"},"to":{"type":"object"}}}},
	  "$defs":{"named":{"type":"object","propertyNames":{"enum":["a","b"]}}}}`)
	dec, _ := served(t, r, nil)
	for i := range 60 {
		data := []byte(`{"free":{"zzz":1,"yyy":{"zzz":1}},"l":[{"a":1},{"zzz":1},{"b":1}],"o":{"zzz":1},"z":{"in":{"zzz":1,"a":2},"to":{"zzz":1}}}`)
		if got, want := said(refused(dec, id, data, "")), []string{"l[1]|value|", "o|value|", "z.in|value|"}; !slices.Equal(got, want) {
			t.Fatalf("run %d: %q, want %q", i, got, want)
		}
	}
}

func TestRefusalsOfTheKeywordsOfAWholeAndOfAName(t *testing.T) {
	r := fake.New()
	contains, _ := r.Add("c-value", fake.JSONSchema, `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"c":{"type":"array","contains":{"const":"EUR"}},
	  "m":{"type":"array","contains":{"const":"EUR"},"minContains":2},"o":{"type":"object","propertyNames":{"enum":["a","b"]}}}}`)
	duration, _ := r.Add("d-value", fake.Avro, `{"type":"record","name":"D","fields":[{"name":"d","type":{"type":"fixed","name":"F","size":12,"logicalType":"duration"}}]}`)
	dec, _ := served(t, r, nil)

	data := []byte(`{"c":["USD","GBP"],"m":["EUR","GBP"],"o":{"zzz":1}}`)
	rs := refused(dec, contains, data, "")
	if got, want := said(rs), []string{"c|value|", "m|value|", "o|value|"}; !slices.Equal(got, want) {
		t.Fatalf("refusals: %q, want %q", got, want)
	}
	if !strings.Contains(rs[2].Detail, `property name "zzz"`) {
		t.Errorf("a name refused: %q", rs[2].Detail)
	}
	// The sentence of the refusal is about the first of the list.
	if _, err := dec.Encode(bg, contains, data); err == nil || !strings.HasPrefix(err.Error(), rs[0].Path+": "+rs[0].Detail) {
		t.Errorf("the first fault: %v, listed %q %q", err, rs[0].Path, rs[0].Detail)
	}
	if got, want := said(refused(dec, duration, []byte(`{"d":1}`), "")), []string{"d|value|base64"}; !slices.Equal(got, want) {
		t.Errorf("a duration: %q", got)
	}
}

// The library gives the default of bytes and of a fixed as bytes, which are written as they are.
func TestEncodeAnOmittedFieldOfBytesTakesItsDefault(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("b-value", fake.Avro, `{"type":"record","name":"B","fields":[{"name":"b","type":"bytes","default":"ab"},{"name":"f","type":{"type":"fixed","name":"F","size":2},"default":"cd"}]}`)
	dec, _ := served(t, r, nil)
	out, err := dec.Encode(bg, id, []byte(`{}`))
	if err != nil || string(out[5:]) != "\x04abcd" {
		t.Errorf("defaults: %q %v", out, err)
	}
	if rs := refused(dec, id, []byte(`{}`), ""); len(rs) != 0 {
		t.Errorf("refused: %v", said(rs))
	}
}

// What an approver reads gives neither the length of a value nor a name that the author chose.
func TestRefusalsAreToldWithoutTheLengthsAndTheNamesOfTheAuthor(t *testing.T) {
	r := fake.New()
	av, _ := r.Add("a-value", fake.Avro, `{"type":"record","name":"A","fields":[{"name":"tags","type":{"type":"map","values":"int"}},
	  {"name":"f","type":{"type":"fixed","name":"F","size":2}},{"name":"b","type":"bytes"},{"name":"d","type":{"type":"bytes","logicalType":"decimal","precision":3,"scale":0}}]}`)
	js, _ := r.Add("j-value", fake.JSONSchema, `{"type":"object","additionalProperties":false,"properties":{"pan":{"type":"string","minLength":16},
	  "l":{"type":"array","maxItems":1},"m":{"type":"object","additionalProperties":{"type":"integer"}}}}`)
	dec, _ := served(t, r, nil)

	for id, c := range map[int]struct {
		data  string
		n     int
		leaks []string
	}{
		av: {`{"s3cr3t-field":1,"tags":{"s3cr3t-key":"x"},"f":"czNjcjN0MTIz","b":"abcde","d":"1234567"}`, 5, []string{"s3cr3t", "not 9", "byte 4", "has 7"}},
		js: {`{"pan":"abc","l":[1,2,3],"m":{"s3cr3t-key":"x"},"s3cr3t-field":1}`, 4, []string{"s3cr3t", "got 3"}},
	} {
		rs := refused(dec, id, []byte(c.data), "")
		if len(rs) != c.n {
			t.Fatalf("refusals: %q", said(rs))
		}
		_, err := dec.Encode(bg, id, []byte(c.data))
		if err == nil {
			t.Fatal("written")
		}
		safe := []string{decode.Redacted(err)}
		for _, f := range rs {
			safe = append(safe, f.SafePath, f.Safe)
		}
		for _, leak := range c.leaks {
			if s := strings.Join(safe, "\n"); strings.Contains(s, leak) {
				t.Errorf("%q is told to the approver: %s", leak, s)
			}
		}
		for _, f := range rs {
			if strings.ContainsAny(f.Path+f.Detail+f.SafePath+f.Safe, "\x1e\x1f") {
				t.Errorf("marks in %+v", f)
			}
		}
	}
}
