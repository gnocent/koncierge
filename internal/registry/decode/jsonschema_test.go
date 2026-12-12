package decode_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
)

const orderJSONSchema = `{
  "$schema": "http://json-schema.org/draft-07/schema#",
  "type": "object",
  "required": ["id", "qty"],
  "additionalProperties": false,
  "properties": {
    "id":     {"type": "string"},
    "qty":    {"type": "integer", "minimum": 1},
    "status": {"enum": ["new", "paid"]},
    "lines":  {"type": "array", "items": {"type": "object", "required": ["sku"], "properties": {"sku": {"type": "string"}}}}
  }
}`

// A message that the JSON Schema takes is written with its identifier; one that it does not take
// is refused, with where it is in the JSON and why.
func TestEncodeJSONSchemaChecksTheMessage(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("order-value", fake.JSONSchema, orderJSONSchema)
	dec, _ := served(t, r, nil)

	ok := `{"id":"o-1","qty":2,"status":"paid","lines":[{"sku":"a"}]}`
	out, err := dec.Encode(bg, id, []byte(ok))
	if err != nil {
		t.Fatalf("a message that conforms: %v", err)
	}
	if string(out[5:]) != ok {
		t.Errorf("the JSON is written as it is: %q", out[5:])
	}

	cases := map[string]struct{ data, want string }{
		"a wrong type":              {`{"id":"o-1","qty":"two"}`, "qty: got string, want integer"},
		"a missing required field":  {`{"id":"o-1"}`, "qty: missing"},
		"a value out of the enum":   {`{"id":"o-1","qty":1,"status":"lost"}`, "status: value must be one of 'new', 'paid'"},
		"a property too many":       {`{"id":"o-1","qty":1,"colour":"red"}`, "colour: additional property"},
		"a value below the minimum": {`{"id":"o-1","qty":0}`, "qty: minimum: got 0, want 1"},
		"a path in an array":        {`{"id":"o-1","qty":1,"lines":[{"sku":"a"},{"sku":3}]}`, "lines[1].sku: got number, want string"},
		"a missing field in array":  {`{"id":"o-1","qty":1,"lines":[{}]}`, "lines[0].sku: missing"},
		"the value itself":          {`[1]`, "got array, want object"},
	}
	for name, c := range cases {
		_, err := dec.Encode(bg, id, []byte(c.data))
		if err == nil {
			t.Errorf("%s: written", name)
			continue
		}
		if !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: %q, want it to start with %q", name, err, c.want)
		}
		if decode.Unavailable(err) {
			t.Errorf("%s: told as a registry that does not answer", name)
		}
	}
	if _, err := dec.Encode(bg, id, []byte(`{"id":`)); err == nil || !strings.Contains(err.Error(), "the data is not JSON") {
		t.Errorf("text that is not JSON: %v", err)
	}
}

// The text of a refusal that an approver reads does not cite the values that the author wrote.
func TestEncodeJSONSchemaRefusalIsToldWithoutTheValue(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("card-value", fake.JSONSchema, `{"type":"object","properties":{"pan":{"type":"string","pattern":"^[0-9]+$"},"n":{"type":"number","maximum":10}},"additionalProperties":false}`)
	dec, _ := served(t, r, nil)
	for name, c := range map[string]struct{ data, leak, keep string }{
		"a pattern": {`{"pan":"card-s3cr3t"}`, "s3cr3t", "pan: (value hidden) does not match pattern"},
		"a number":  {`{"n":98765}`, "98765", "n: maximum: got (value hidden), want 10"},
	} {
		_, err := dec.Encode(bg, id, []byte(c.data))
		if err == nil {
			t.Errorf("%s: written", name)
			continue
		}
		if !strings.Contains(err.Error(), c.leak) || strings.ContainsAny(err.Error(), "\x1e\x1f") {
			t.Errorf("%s: the author reads %q", name, err)
		}
		hidden := decode.Redacted(err)
		if strings.Contains(hidden, c.leak) || strings.ContainsAny(hidden, "\x1e\x1f") || !strings.Contains(hidden, c.keep) {
			t.Errorf("%s: redacted %q, want it without %q and with %q", name, hidden, c.leak, c.keep)
		}
	}
}

// A schema that is not a JSON Schema is told as such, whatever the message.
func TestEncodeJSONSchemaOfASchemaThatIsNotValid(t *testing.T) {
	r := fake.New()
	bad, _ := r.Add("bad-value", fake.JSONSchema, `{"type":"strin"}`)
	notJSON, _ := r.Add("nj-value", fake.JSONSchema, `{"type":`)
	dec, _ := served(t, r, nil)
	for name, id := range map[string]int{"an unknown type": bad, "a text that is not JSON": notJSON} {
		_, err := dec.Encode(bg, id, []byte(`{}`))
		if err == nil || !strings.Contains(err.Error(), "is not valid") || decode.Unavailable(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A $ref to a reference of the registry is resolved by the schemas that the registry gives, by name.
func TestEncodeJSONSchemaFollowsTheReferencesOfTheRegistry(t *testing.T) {
	r := fake.New()
	r.Add("address-value", fake.JSONSchema, `{"type":"object","required":["zip"],"properties":{"zip":{"type":"string"},"geo":{"$ref":"geo.json"}}}`)
	r.Add("geo-value", fake.JSONSchema, `{"type":"object","properties":{"lat":{"type":"number"}}}`)
	// geo is a reference of address, which is a reference of customer: a flat set of names.
	r.Add("address-with-geo", fake.JSONSchema, `{"type":"object","required":["zip"],"properties":{"zip":{"type":"string"},"geo":{"$ref":"geo.json"}}}`,
		fake.Ref{Name: "geo.json", Subject: "geo-value", Version: 1})
	id, _ := r.Add("customer-value", fake.JSONSchema,
		`{"type":"object","required":["home"],"properties":{"home":{"$ref":"address.json"}}}`,
		fake.Ref{Name: "address.json", Subject: "address-with-geo", Version: 1})
	dec, _ := served(t, r, nil)

	if _, err := dec.Encode(bg, id, []byte(`{"home":{"zip":"75001","geo":{"lat":48.8}}}`)); err != nil {
		t.Fatalf("conforming through two references: %v", err)
	}
	for name, c := range map[string]struct{ data, want string }{
		"in the reference":     {`{"home":{"zip":75001}}`, "home.zip: got number, want string"},
		"in its own reference": {`{"home":{"zip":"x","geo":{"lat":"north"}}}`, "home.geo.lat: got string, want number"},
		"missing in reference": {`{"home":{}}`, "home.zip: missing"},
	} {
		if _, err := dec.Encode(bg, id, []byte(c.data)); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// A reference that the registry does not give is never fetched, whatever its address says: the
// schema is refused, and nothing was asked of the address.
func TestEncodeJSONSchemaNeverFetchesARemoteReference(t *testing.T) {
	var hits atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"type":"string"}`))
	}))
	defer remote.Close()

	r := fake.New()
	ids := map[string]int{}
	ids["an absolute $ref"], _ = r.Add("a-value", fake.JSONSchema, `{"type":"object","properties":{"x":{"$ref":"`+remote.URL+`/x.json"}}}`)
	ids["a relative $ref with no reference"], _ = r.Add("b-value", fake.JSONSchema, `{"type":"object","properties":{"x":{"$ref":"x.json"}}}`)
	ids["an $id on the address"], _ = r.Add("c-value", fake.JSONSchema, `{"$id":"`+remote.URL+`/root.json","type":"object","properties":{"x":{"$ref":"x.json"}}}`)
	ids["a $schema on the address"], _ = r.Add("d-value", fake.JSONSchema, `{"$schema":"`+remote.URL+`/meta.json","type":"object"}`)
	ids["a file"], _ = r.Add("e-value", fake.JSONSchema, `{"type":"object","properties":{"x":{"$ref":"file:///etc/hostname"}}}`)
	dec, _ := served(t, r, nil)
	for name, id := range ids {
		_, err := dec.Encode(bg, id, []byte(`{"x":"v"}`))
		if err == nil || !strings.Contains(err.Error(), "is not valid") || !strings.Contains(err.Error(), "not fetched") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("the remote address was asked %d times", n)
	}
}

// The drafts that are named by $schema are the ones they say; a schema without one is draft-07.
func TestEncodeJSONSchemaDrafts(t *testing.T) {
	r := fake.New()
	d2020, _ := r.Add("d2020-value", fake.JSONSchema, `{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"array","prefixItems":[{"type":"string"},{"type":"integer"}],"items":false}`)
	d7, _ := r.Add("d7-value", fake.JSONSchema, `{"type":"array","items":[{"type":"string"},{"type":"integer"}],"additionalItems":false}`)
	dec, _ := served(t, r, nil)
	for name, id := range map[string]int{"2020-12": d2020, "draft-07 by default": d7} {
		if _, err := dec.Encode(bg, id, []byte(`["a",1]`)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := dec.Encode(bg, id, []byte(`["a","b"]`)); err == nil || !strings.HasPrefix(err.Error(), "[1]: got string, want integer") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
