package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// The types that alerts.events accepts (config.EventTypes, which the store cannot be read from)
// are the types of event of the journal: every string constant Ev* of history_events.go, no more.
func TestTheTypesOfEventsOfTheConfigurationAreThoseOfTheJournal(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "history_events.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var journal []string
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || len(spec.Values) != 1 || !strings.HasPrefix(spec.Names[0].Name, "Ev") {
			return true
		}
		if lit, ok := spec.Values[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
			v, _ := strconv.Unquote(lit.Value)
			journal = append(journal, v)
		}
		return true
	})
	if len(journal) < 25 {
		t.Fatalf("the constants of the journal were not found: %v", journal)
	}
	for _, typ := range journal {
		if !slices.Contains(config.EventTypes, typ) {
			t.Errorf("%q is a type of the journal that alerts.events does not accept: add it to config.EventTypes", typ)
		}
	}
	for _, typ := range config.EventTypes {
		if !slices.Contains(journal, typ) {
			t.Errorf("%q is accepted by alerts.events and is no type of the journal (history_events.go)", typ)
		}
	}
}
