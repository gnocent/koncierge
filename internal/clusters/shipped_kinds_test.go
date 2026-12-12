package clusters

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/rules"
)

// diagKinds are the kinds of problem that internal/diag declares, rule_crossed apart: it is not a problem that
// Koncierge recognises, it is the problem of the rules that were created.
func diagKindsOfProblems(t *testing.T) []string {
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
			if m[1] != "rule_crossed" {
				out = append(out, m[1])
			}
		}
	}
	if len(out) < 40 {
		t.Fatalf("only %d kinds found in internal/diag", len(out))
	}
	return out
}

// The catalog of the shipped problems and the genres of the diagnosis are the same set: a genre that a lot adds
// to the diagnosis without its entry in rules.ShippedCatalog fails here, as does an entry that names no genre.
func TestTheShippedCatalogIsTheSetOfTheGenresOfTheDiagnosis(t *testing.T) {
	kinds := diagKindsOfProblems(t)
	var catalog []string
	for _, s := range rules.ShippedCatalog() {
		catalog = append(catalog, s.Name)
	}
	for _, k := range kinds {
		if !slices.Contains(catalog, k) {
			t.Errorf("the genre %s of the diagnosis has no entry in rules.ShippedCatalog (internal/rules/shipped.go)", k)
		}
	}
	for _, n := range catalog {
		if !slices.Contains(kinds, n) {
			t.Errorf("%s is in rules.ShippedCatalog and is not a genre of the diagnosis", n)
		}
	}
	if len(kinds) != len(catalog) {
		t.Errorf("%d genres, %d entries", len(kinds), len(catalog))
	}
}
