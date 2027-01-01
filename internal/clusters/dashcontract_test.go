package clusters

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"koncierge/internal/api"
)

// The answer of a block of the dashboard is read by the page by the OpenAPI: this test walks the Go types of the forms
// (field by field, in the objects and the elements of the arrays) against their schema, so that a field renamed, left out
// by an omitempty while the schema requires it, or of another type, fails here and not on the page.

type schemaNode = map[string]any

func contractResolve(t *testing.T, doc schemaNode, s schemaNode) schemaNode {
	t.Helper()
	for {
		ref, ok := s["$ref"].(string)
		if !ok {
			return s
		}
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		next, ok := doc["components"].(schemaNode)["schemas"].(schemaNode)[name].(schemaNode)
		if !ok {
			t.Fatalf("the schema %s is not in the OpenAPI", ref)
		}
		s = next
	}
}

func contractCheck(t *testing.T, doc schemaNode, path string, typ reflect.Type, s schemaNode, required bool) {
	t.Helper()
	s = contractResolve(t, doc, s)
	nullable, _ := s["nullable"].(bool)
	if typ.Kind() == reflect.Ptr {
		if !nullable && required {
			t.Errorf("%s: a pointer in Go, required in the OpenAPI and not nullable", path)
		}
		typ = typ.Elem()
	}
	kind, _ := s["type"].(string)
	want := map[reflect.Kind]string{
		reflect.Int: "integer", reflect.Int64: "integer", reflect.Float64: "number", reflect.String: "string",
		reflect.Bool: "boolean", reflect.Slice: "array", reflect.Array: "array", reflect.Struct: "object",
	}[typ.Kind()]
	if kind == "" && s["allOf"] != nil {
		return
	}
	if kind != want {
		t.Errorf("%s: %s in Go (%s), `%s` in the OpenAPI", path, want, typ, kind)
		return
	}
	switch typ.Kind() {
	case reflect.Slice, reflect.Array:
		items, ok := s["items"].(schemaNode)
		if !ok {
			t.Errorf("%s: the OpenAPI tells no items", path)
			return
		}
		contractCheck(t, doc, path+"[]", typ.Elem(), items, true)
	case reflect.Struct:
		props, _ := s["properties"].(schemaNode)
		req := map[string]bool{}
		if l, ok := s["required"].([]any); ok {
			for _, r := range l {
				req[r.(string)] = true
			}
		}
		seen := map[string]bool{}
		for _, f := range reflect.VisibleFields(typ) { // the fields of an embedded struct are those of the JSON too
			name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			seen[name] = true
			p, ok := props[name].(schemaNode)
			if !ok {
				t.Errorf("%s.%s: in the JSON of Go, not in the OpenAPI", path, name)
				continue
			}
			omit := strings.Contains(opts, "omitempty")
			if req[name] && omit {
				t.Errorf("%s.%s: required in the OpenAPI, omitempty in Go", path, name)
			}
			contractCheck(t, doc, path+"."+name, f.Type, p, req[name])
		}
		for name := range req {
			if !seen[name] {
				t.Errorf("%s.%s: required in the OpenAPI, not a field of Go", path, name)
			}
		}
	}
}

func TestDashboardDataContract(t *testing.T) {
	var doc schemaNode
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	block := contractResolve(t, doc, schemaNode{"$ref": "#/components/schemas/DashboardBlockData"})
	props := block["properties"].(schemaNode)
	typ := reflect.TypeOf(blockData{})
	for _, name := range []string{"quadrant", "ranking", "beforeafter", "waterfall", "deviation", "balance", "horizon", "partitions", "saturation", "matrix",
		"calendar", "cumulative", "candles", "parallel", "marimekko"} {
		var f reflect.StructField
		found := false
		for i := 0; i < typ.NumField(); i++ {
			if n, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ","); n == name {
				f, found = typ.Field(i), true
			}
		}
		p, ok := props[name].(schemaNode)
		if !found || !ok {
			t.Errorf("%s: missing in Go (%v) or in the OpenAPI (%v)", name, found, ok)
			continue
		}
		contractCheck(t, doc, name, f.Type, p, false)
	}
}
