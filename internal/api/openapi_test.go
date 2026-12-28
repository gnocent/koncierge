package api_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"koncierge/internal/api"
	"koncierge/internal/assistant"
	"koncierge/internal/clock"
	"koncierge/internal/clusters"
	"koncierge/internal/config"
	"koncierge/internal/selfwatch"
)

// registerAll builds a server with every route of the binary: the built-in
// ones, plus those that other packages register through Handle. Add the
// registration of each new package here.
func registerAll(t *testing.T) *api.Server {
	t.Helper()
	s := api.New(api.Options{Assistant: api.AssistantInfo{Panel: true, MCP: true}})
	clusters.Register(s, clusters.New(nil))
	assistant.Register(s, assistant.New(s), config.Assistant{MCP: true, URL: "http://llm/v1", Model: "m", Transcription: config.AssistantTranscription{URL: "http://stt/v1", Model: "w"}, Speech: config.AssistantSpeech{URL: "http://tts/v1", Model: "t", Voice: "v"}})
	watch := selfwatch.New(clock.Real{}, func() []selfwatch.ClusterInput { return nil })
	selfwatch.Register(s, watch)
	selfwatch.RegisterDiagnostic(s, selfwatch.NewDiagnostic(watch, selfwatch.DiagnosticSource{Static: func() selfwatch.BundleInput { return selfwatch.BundleInput{} }}, time.Now))
	return s
}

var wildcard = regexp.MustCompile(`\{([^}/]+?)(\.\.\.)?\}`)

// normalize turns a ServeMux pattern ("GET /a/{id...}", "GET /a/{$}") into
// "GET /a/{id}", the OpenAPI spelling.
func normalize(pattern string) string {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		method, path = "ANY", pattern
	}
	if i := strings.Index(path, "/"); i > 0 { // host prefix
		path = path[i:]
	}
	path = strings.TrimSuffix(path, "{$}")
	return strings.ToUpper(method) + " " + wildcard.ReplaceAllString(path, "{$1}")
}

// Every registered route is documented, and every documented operation is
// a registered route.
func TestOpenAPICoversRoutes(t *testing.T) {
	var doc struct {
		OpenAPI string                            `yaml:"openapi"`
		Paths   map[string]map[string]interface{} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.0") {
		t.Errorf("openapi version %q", doc.OpenAPI)
	}
	documented := map[string]bool{}
	for path, ops := range doc.Paths {
		for method := range ops {
			switch method {
			case "get", "put", "post", "delete", "patch", "head", "options":
				documented[strings.ToUpper(method)+" "+path] = true
			}
		}
	}
	registered := map[string]bool{}
	for _, p := range registerAll(t).Patterns() {
		registered[normalize(p)] = true
	}
	var missing, extra []string
	for op := range registered {
		if !documented[op] {
			missing = append(missing, op)
		}
	}
	for op := range documented {
		if !registered[op] {
			extra = append(extra, op)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 {
		t.Errorf("routes missing from openapi.yaml:\n  %s", strings.Join(missing, "\n  "))
	}
	if len(extra) > 0 {
		t.Errorf("operations of openapi.yaml without a route:\n  %s", strings.Join(extra, "\n  "))
	}
	if len(registered) == 0 {
		t.Fatal("no route registered")
	}
}

func TestNormalizePattern(t *testing.T) {
	for in, want := range map[string]string{
		"GET /api/v1/clusters/{id}/topics/{name}": "GET /api/v1/clusters/{id}/topics/{name}",
		"GET /files/{path...}":                    "GET /files/{path}",
		"POST /api/v1/x/{$}":                      "POST /api/v1/x/",
		"example.com/api":                         "ANY /api",
		"delete /a":                               "DELETE /a",
	} {
		if got := normalize(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The fragments of internal/api/openapi/ assemble into one document that is a whole: it decodes as a
// whole (yaml.v3 refuses a key defined twice, so a path or a schema present in two domains fails here), a
// domain fragment holds only "paths" and "components.schemas", and every $ref resolves inside the document.
func TestOpenAPIFragments(t *testing.T) {
	var doc map[string]any
	if err := yaml.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatalf("the assembled document does not decode: %v", err)
	}

	// Each domain fragment is a valid YAML document on its own, with no other key than these two.
	files, err := filepath.Glob("openapi/domains/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no domain fragment found (%v)", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var frag map[string]any
		if err := yaml.Unmarshal(raw, &frag); err != nil {
			t.Errorf("%s does not decode: %v", f, err)
			continue
		}
		for k, v := range frag {
			switch k {
			case "paths":
			case "components":
				comp, _ := v.(map[string]any)
				for ck := range comp {
					if ck != "schemas" {
						t.Errorf("%s: components.%s has no place in a domain fragment (only schemas)", f, ck)
					}
				}
			default:
				t.Errorf("%s: key %q has no place in a domain fragment (only paths and components.schemas)", f, k)
			}
		}
		if _, ok := frag["paths"].(map[string]any); !ok {
			t.Errorf("%s: no paths", f)
		}
	}

	// Every $ref points to something of the assembled document.
	var refs []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if s, ok := e.(string); ok && k == "$ref" {
					refs = append(refs, s)
				} else {
					walk(e)
				}
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(doc)
	if len(refs) == 0 {
		t.Fatal("no $ref found: the walk is wrong")
	}
	for _, ref := range refs {
		pointer, ok := strings.CutPrefix(ref, "#/")
		if !ok {
			t.Errorf("$ref %q is not internal to the document", ref)
			continue
		}
		var cur any = doc
		for _, seg := range strings.Split(pointer, "/") {
			m, ok := cur.(map[string]any)
			if !ok {
				cur = nil
				break
			}
			cur = m[seg]
		}
		if cur == nil {
			t.Errorf("$ref %q does not resolve", ref)
		}
	}
}
