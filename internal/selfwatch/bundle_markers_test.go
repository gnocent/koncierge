package selfwatch_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/clock"
	"koncierge/internal/clusters"
	"koncierge/internal/config"
	"koncierge/internal/selfwatch"
	"koncierge/internal/store"
)

// The test by markers, from end to end on a whole server: markers in every field of the configuration that is not said plainly, in the path of a
// webhook, in a comment of the file of the start; the errors of the collection forced to cite addresses that carry markers (a Connect and a
// Schema Registry that cannot be reached); the messages that the API reads. The bundle is then built and unzipped: it must hold errors (a bundle
// without any proves nothing), and not one marker in any of its files.
func TestNoMarkerReachesTheBundleOfAWholeServer(t *testing.T) {
	const yamlText = `# password: MARKERCOMMENT
alerts:
  webhook: {url: "https://hooks.example/services/MARKERWEBHOOKPATH?key=MARKERWEBHOOKQUERY"}
clusters:
  - id: demo
    name: Demo
    sim: small
    connect:
      - name: main
        urls: ["http://127.0.0.1:1/MARKERCONNECTPATH?token=MARKERCONNECTQUERY"]
        username: MARKERCONNECTUSER
        password: MARKERCONNECTPASS
    schema_registry:
      urls: ["http://127.0.0.1:1/MARKERREGISTRYPATH?k=MARKERREGISTRYQUERY"]
      token: MARKERREGISTRYTOKEN
`
	cfg, err := config.Parse([]byte(yamlText))
	if err != nil {
		t.Fatal(err)
	}
	// The configuration the bundle is made of: every field that is not said plainly carries a marker (set by reflection).
	seeded, err := config.Parse([]byte(yamlText)) // a copy of its own: the one that runs is not touched
	if err != nil {
		t.Fatal(err)
	}
	marks := seed(t, seeded)
	if len(marks) < 40 {
		t.Fatalf("only %d markers seeded", len(marks))
	}
	marks = append(marks, "MARKERCOMMENT", "MARKERWEBHOOKPATH", "MARKERWEBHOOKQUERY", "MARKERCONNECTPATH", "MARKERCONNECTQUERY", "MARKERCONNECTUSER", "MARKERCONNECTPASS",
		"MARKERREGISTRYPATH", "MARKERREGISTRYQUERY", "MARKERREGISTRYTOKEN")

	ctx := context.Background()
	clk := clock.NewManual(time.Date(2026, 11, 26, 14, 0, 0, 0, time.UTC))
	reg := clusters.New(cfg.Clusters)
	if err := reg.Open(ctx, t.TempDir(), clk, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := api.New(api.Options{Clock: clk, Store: st})
	clusters.Register(srv, reg)
	watch := selfwatch.New(clk, reg.SelfInputs)
	watch.SetStorage(selfwatch.StorageSource{DataDir: t.TempDir(), Storage: reg.SelfStorage})
	diag := selfwatch.NewDiagnostic(watch, selfwatch.DiagnosticSource{Static: func() selfwatch.BundleInput {
		return selfwatch.BundleInput{Version: "test", Config: config.ForBundle(*seeded), Facts: reg.SelfFacts()}
	}}, clk.Now)

	// The cluster is read, its messages are read by the API, the Connect and the registry are asked and cannot be reached.
	demo, _ := reg.Get("demo")
	for i := 0; i < 4; i++ {
		demo.Collector().CollectTopology(ctx)
		demo.Collector().CollectOffsets(ctx)
		clk.Advance(15 * time.Second)
	}
	web := httptest.NewServer(srv)
	t.Cleanup(web.Close)
	get := func(path string) string {
		resp, err := http.Get(web.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	var messageTexts []string
	var page struct {
		Items []struct {
			Key     string            `json:"key"`
			Value   string            `json:"value"`
			Headers map[string]string `json:"headers"`
		} `json:"items"`
	}
	topics := demo.Collector().Latest().Topology.Topics
	for _, tp := range topics {
		if tp.Internal {
			continue
		}
		_ = json.Unmarshal([]byte(get("/api/v1/clusters/demo/topics/"+tp.Name+"/messages?limit=20")), &page)
		for _, m := range page.Items {
			messageTexts = append(messageTexts, m.Key, m.Value)
			for k, v := range m.Headers {
				messageTexts = append(messageTexts, k, v)
			}
		}
	}
	// The Connect and the registry are read by the collection (E1, E2), not by the routes: the passes are made once, they fail.
	demo.ReadConnectNow(ctx)
	demo.CollectSchemas(ctx)
	get("/api/v1/clusters/demo/schemas")
	get("/api/v1/clusters/demo/connect")
	// The health samples, a few times, so that the errors are counted.
	for i := 0; i < 3; i++ {
		watch.Sample()
		clk.Advance(5 * time.Second)
	}
	if len(watch.Errors(nil)) == 0 {
		t.Fatal("no error of the collection was forced: a bundle without any proves nothing")
	}

	b, err := diag.Bundle(nil)
	if err != nil {
		t.Fatal(err)
	}
	zipped, err := b.Zip(clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		r, _ := f.Open()
		bs, _ := io.ReadAll(r)
		files[f.Name] = string(bs)
	}
	if len(files) != 8 {
		t.Fatalf("%d files in the zip", len(files))
	}
	// The errors are there, and they say where, by the host only.
	var errs struct {
		Errors []selfwatch.ErrorGroup `json:"errors"`
	}
	if err := json.Unmarshal([]byte(files["erreurs.json"]), &errs); err != nil || len(errs.Errors) == 0 {
		t.Fatalf("erreurs.json holds no error: %v %s", err, files["erreurs.json"])
	}
	if !strings.Contains(files["erreurs.json"], "127.0.0.1:1") {
		t.Errorf("the host of the unreachable service is not said:\n%s", files["erreurs.json"])
	}
	for name, content := range files {
		for _, m := range marks {
			if strings.Contains(content, m) {
				t.Errorf("%s holds the marker %s", name, m)
			}
		}
		for _, text := range messageTexts {
			if len(text) >= 8 && strings.Contains(content, text) {
				t.Errorf("%s holds a piece of a message: %q", name, text)
			}
		}
	}
	if len(messageTexts) == 0 {
		t.Log("the simulator gave no message to compare with")
	}
}

// seed puts a marker in every string field that the bundle must not say plainly, by reflection, and gives the markers.
func seed(t *testing.T, cfg *config.Config) []string {
	t.Helper()
	plain := map[string]bool{}
	for _, d := range []config.Decision{config.Plain, config.File} {
		for _, p := range config.DecisionPaths(d) {
			plain[p] = true
		}
	}
	// The addresses, by their decision and not by their name: the issuer of OIDC is one.
	address := map[string]bool{}
	for _, p := range config.DecisionPaths(config.URL) {
		address[p] = true
	}
	var marks []string
	var fill func(v reflect.Value, path string, depth int)
	fill = func(v reflect.Value, path string, depth int) {
		switch v.Kind() {
		case reflect.Ptr:
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			fill(v.Elem(), path, depth)
		case reflect.Struct:
			if depth > 8 {
				return
			}
			for i := 0; i < v.NumField(); i++ {
				f := v.Type().Field(i)
				name := strings.Split(f.Tag.Get("yaml"), ",")[0]
				if !f.IsExported() || name == "-" {
					continue
				}
				if name == "" {
					name = strings.ToLower(f.Name)
				}
				p := name
				if path != "" {
					p = path + "." + name
				}
				fill(v.Field(i), p, depth+1)
			}
		case reflect.Slice:
			if v.Len() == 0 {
				v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			}
			for i := 0; i < v.Len(); i++ {
				fill(v.Index(i), path, depth)
			}
		case reflect.String:
			if plain[path] {
				return
			}
			m := fmt.Sprintf("SEEDMARK%03d", len(marks))
			if address[path] || strings.HasSuffix(path, "url") || strings.HasSuffix(path, "urls") {
				v.SetString(fmt.Sprintf("https://seedhost%03d.example/SEEDPATH%03d?q=SEEDQUERY%03d", len(marks), len(marks), len(marks)))
				marks = append(marks, fmt.Sprintf("SEEDPATH%03d", len(marks)), fmt.Sprintf("SEEDQUERY%03d", len(marks)))
				return
			}
			v.SetString(m)
			marks = append(marks, m)
		}
	}
	fill(reflect.ValueOf(cfg).Elem(), "", 0)
	return marks
}
