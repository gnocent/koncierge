package clusters

import (
	"encoding/json"
	"testing"

	"gopkg.in/yaml.v3"

	"koncierge/internal/api"
	"koncierge/internal/streams"
)

// specSchema finds a schema of the assembled OpenAPI document by its name.
func specSchema(t *testing.T, name string) map[string]any {
	t.Helper()
	var doc struct {
		Components struct {
			Schemas map[string]map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	s, ok := doc.Components.Schemas[name]
	if !ok {
		t.Fatalf("schema %s is not in the document", name)
	}
	return s
}

// undeclared lists the keys of a served value that its schema does not declare (a key the screens read must be in the spec).
func undeclared(t *testing.T, root map[string]any, schema any, v any, path string, out *[]string) {
	m, _ := schema.(map[string]any)
	if ref, ok := m["$ref"].(string); ok {
		undeclared(t, root, specSchema(t, ref[len("#/components/schemas/"):]), v, path, out)
		return
	}
	if all, ok := m["allOf"].([]any); ok {
		for _, a := range all {
			undeclared(t, root, a, v, path, out)
		}
	}
	switch x := v.(type) {
	case map[string]any:
		props, _ := m["properties"].(map[string]any)
		if props == nil {
			return
		}
		for k, e := range x {
			p, ok := props[k]
			if !ok {
				*out = append(*out, path+"."+k)
				continue
			}
			undeclared(t, root, p, e, path+"."+k, out)
		}
	case []any:
		for _, e := range x {
			undeclared(t, root, m["items"], e, path+"[]", out)
		}
	}
}

func checkDeclared(t *testing.T, schema string, served any) {
	t.Helper()
	raw, err := json.Marshal(served)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	var out []string
	undeclared(t, nil, specSchema(t, schema), v, schema, &out)
	if len(out) > 0 {
		t.Errorf("served and not declared in the OpenAPI: %v", out)
	}
}

// What the pages of the applications serve is declared in the OpenAPI: the live answers, and the fields that the live
// rig does not fill (a departure, the instances of a past date, a supposed attachment).
func TestStreamsServedFieldsAreDeclaredInTheSpec(t *testing.T) {
	r := streamsRig(t)
	r.c.streamsPass(r.ctx)
	var list, app map[string]any
	if r.get("/api/v1/clusters/demo/streams", &list) != 200 || r.get("/api/v1/clusters/demo/streams/orders-enricher", &app) != 200 {
		t.Fatal("routes")
	}
	checkDeclared(t, "StreamApplication", app)
	items, _ := list["items"].([]any)
	if len(items) == 0 {
		t.Fatal("no item")
	}
	checkDeclared(t, "StreamItem", items[0])
	full := streamMembersView{Known: true, Past: true,
		Items:   []streamInstanceView{{ID: "a", Received: &streamShareView{Read: 1, Rep: 2}}},
		Before:  streamBeforeView{State: streams.PresenceDropped, HoleMs: 5},
		Carried: []streamLeftView{{ID: "b", streamShareView: streamShareView{Read: 3}}}}
	full.Why = WhyUnknown
	checkDeclared(t, "StreamApplication", map[string]any{"instances": full, "supposed": []string{"t"},
		"kept_state": streamStateView{Why: WhyUnknown, Stores: []streamStoreStateView{{Why: WhyUnknown}}}})
	checkDeclared(t, "StreamItem", streamItem{KeptTotalWhy: WhyUnknown, Instances: &streamCardInstances{Why: WhyUnknown}})
}
