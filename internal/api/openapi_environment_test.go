package api_test

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"koncierge/internal/api"
	"koncierge/internal/config"
)

// The list of environments lives in three places: config.Environments (the source), the enumeration of
// ClusterSummary in the assembled OpenAPI document, and CLUSTER_ENVIRONMENTS in the web client. The
// document and the client must say exactly what the configuration accepts (the document adds the empty
// value, a cluster that declares none).
func TestTheEnvironmentsAreTheSameInTheThreePlaces(t *testing.T) {
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum []string `yaml:"enum"`
				} `yaml:"properties"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	got := doc.Components.Schemas["ClusterSummary"].Properties["environment"].Enum
	want := append([]string{""}, config.Environments...)
	if !slices.Equal(got, want) {
		t.Errorf("ClusterSummary.environment in the OpenAPI document: %q, config.Environments says %q (plus the empty value)", got, want)
	}

	src, err := os.ReadFile("../../web/src/lib/api/home.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`CLUSTER_ENVIRONMENTS = \[([^\]]*)\] as const`).FindSubmatch(src)
	if m == nil {
		t.Fatal("CLUSTER_ENVIRONMENTS not found in web/src/lib/api/home.ts")
	}
	var ts []string
	for _, v := range strings.Split(string(m[1]), ",") {
		if v = strings.Trim(strings.TrimSpace(v), `'"`); v != "" {
			ts = append(ts, v)
		}
	}
	if !slices.Equal(ts, config.Environments) {
		t.Errorf("CLUSTER_ENVIRONMENTS in web/src/lib/api/home.ts: %q, config.Environments says %q", ts, config.Environments)
	}
}
