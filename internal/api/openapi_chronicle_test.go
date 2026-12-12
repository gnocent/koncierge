package api_test

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"koncierge/internal/api"
	"koncierge/internal/chronicle"
)

// Every field that an element of the chronicle carries in JSON is told by the OpenAPI (the reader of the contract finds the
// week, the old and new values and the author of an event there), and its sources include the holes.
func TestOpenAPIChronicleItemFields(t *testing.T) {
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Items struct {
						Properties map[string]struct {
							Enum []string `yaml:"enum"`
						} `yaml:"properties"`
					} `yaml:"items"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	props := doc.Components.Schemas["ChronicleAnswer"].Properties["items"].Items.Properties
	typ := reflect.TypeOf(chronicle.Item{})
	for i := 0; i < typ.NumField(); i++ {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if _, ok := props[name]; !ok {
			t.Errorf("the element of the chronicle has `%s` in JSON, the OpenAPI does not tell it", name)
		}
	}
	if !reflect.DeepEqual(props["source"].Enum[len(props["source"].Enum)-1:], []string{"gap"}) {
		t.Errorf("the sources of the OpenAPI lack gap: %v", props["source"].Enum)
	}
}
