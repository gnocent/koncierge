package assistant

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// diagKinds are the kinds of problem declared anywhere in internal/diag (the constants of issues.go, but also those of
// the files that add a kind of their own: certs.go, rebalance.go, preferred.go...), so that a kind posed outside
// issues.go does not escape the guards.
func diagKinds(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../diag/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no file in internal/diag: %v", err)
	}
	re := regexp.MustCompile(`(?m)^\s*(?:const )?Kind\w+\s*= "([a-z_]+)"`)
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			out = append(out, m[1])
		}
	}
	if len(out) < 40 {
		t.Fatalf("only %d kinds found in internal/diag", len(out))
	}
	return out
}

// Every kind of problem, wherever it is declared in internal/diag, has its sheet in the guide, its meaning for the
// model, and its place in the enumeration of the kinds of the API.
func TestEveryKindOfProblemIsDeclaredWhole(t *testing.T) {
	api, err := os.ReadFile("../api/openapi/domains/home.yaml")
	if err != nil {
		t.Fatal(err)
	}
	enum := regexp.MustCompile(`enum: \[rack_lost[^\]]*\]`).FindString(string(api))
	if enum == "" {
		t.Fatal("the enumeration of the kinds is not in home.yaml")
	}
	inEnum := map[string]bool{}
	for _, k := range regexp.MustCompile(`[a-z_]+`).FindAllString(strings.TrimPrefix(enum, "enum:"), -1) {
		inEnum[k] = true
	}
	tags := map[string]bool{}
	for _, s := range sheets {
		for _, tag := range s.Tags {
			tags[tag] = true
		}
	}
	for _, k := range diagKinds(t) {
		if !tags["issue:"+k] {
			t.Errorf("no sheet for the problem %s", k)
		}
		if meanings[k] == "" {
			t.Errorf("no meaning for the problem %s (tools_fleet.go)", k)
		}
		if !inEnum[k] {
			t.Errorf("the problem %s is not in the enumeration of the kinds of home.yaml", k)
		}
	}
}

// kindsIn reads the kinds declared in a source file of the project, so that
// a kind added there without its sheet fails here.
func kindsIn(t *testing.T, file, pattern string) []string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(string(b), -1) {
		out = append(out, m[1])
	}
	if len(out) == 0 {
		t.Fatalf("%s: no kind found", file)
	}
	return out
}

// Every kind of problem and every kind of action has its sheet.
func TestGuideCoversKinds(t *testing.T) {
	tags := map[string]string{}
	for _, s := range sheets {
		for _, tag := range s.Tags {
			tags[tag] = s.Name
		}
	}
	for _, k := range diagKinds(t) {
		if tags["issue:"+k] == "" {
			t.Errorf("no sheet for the problem %s", k)
		}
		if found := findSheets(k); len(found) == 0 || found[0].Name != tags["issue:"+k] {
			t.Errorf("guide %s: %v", k, found)
		}
	}
	for _, k := range kindsIn(t, "../clusters/actions.go", `\tact\w+\s+= "([a-z.]+)"`) {
		if tags["action:"+k] == "" {
			t.Errorf("no sheet for the action %s", k)
		}
		if found := findSheets(k); len(found) == 0 || found[0].Name != tags["action:"+k] {
			t.Errorf("guide %s: %v", k, found)
		}
	}
}

func TestGuideTool(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	for query, want := range map[string]string{
		"why is my consumer group late":    "lag",
		"disk almost full":                 "disk",
		"what does min.insync.replicas do": "isr",
		"balance the leaders":              "placement",
		"rewind a group to yesterday":      "offsets",
	} {
		out := b.run("guide", `{"query":"`+query+`"}`)
		pages, _ := out["sheets"].([]any)
		if len(pages) == 0 {
			t.Errorf("%q: nothing", query)
			continue
		}
		var first string
		for _, s := range sheets {
			if s.Title == pages[0].(map[string]any)["title"] {
				first = s.Name
			}
		}
		if first != want {
			t.Errorf("%q: first sheet %s, want %s", query, first, want)
		}
	}
	index := b.run("guide", `{}`)
	if l, _ := index["sheets"].([]any); len(l) != len(sheets) {
		t.Errorf("index: %v", index)
	}
	if out := b.run("guide", `{"query":"zzzz"}`); !strings.Contains(out["note"].(string), "no sheet") {
		t.Errorf("no match: %v", out)
	}
}
