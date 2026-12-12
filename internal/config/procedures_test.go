package config

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/rules"
)

func TestProceduresAreChecked(t *testing.T) {
	parse := func(list string) error {
		_, err := Parse([]byte("clusters:\n  - {id: a, name: A, bootstrap: ['x:9092']}\nalerts:\n  procedures:\n" + list))
		return err
	}
	if err := parse("    - {label: Wiki, url: 'https://wiki.exemple.local/k'}\n    - {kind: retention_risk, label: Retention, url: 'http://wiki.exemple.local/r'}\n"); err != nil {
		t.Fatalf("valid entries refused: %v", err)
	}
	for name, c := range map[string]struct{ list, field string }{
		"unknown kind": {"    - {kind: nope, label: x, url: 'https://a.b/'}\n", "kind"},
		"no label":     {"    - {label: '', url: 'https://a.b/'}\n", "label"},
		"long label":   {"    - {label: '" + strings.Repeat("x", 81) + "', url: 'https://a.b/'}\n", "label"},
		"no host":      {"    - {label: x, url: 'https:///k'}\n", "url"},
		"not http":     {"    - {label: x, url: 'ftp://a.b/'}\n", "url"},
		"twice":        {"    - {label: x, url: 'https://a.b/'}\n    - {label: y, url: 'https://a.b/'}\n", "url"},
	} {
		err := parse(c.list)
		var fe *rules.FieldError
		if err == nil || !errors.As(err, &fe) || fe.Field != c.field {
			t.Errorf("%s: %v (field %v), want a refusal on %s", name, err, fe, c.field)
		}
	}
	// The same address for two kinds is two entries; fifty entries at most.
	if err := parse("    - {label: x, url: 'https://a.b/'}\n    - {kind: disk_full, label: y, url: 'https://a.b/'}\n"); err != nil {
		t.Errorf("the same address for two kinds: %v", err)
	}
	var many strings.Builder
	for i := 0; i <= MaxProcedures; i++ {
		many.WriteString("    - {label: x, url: 'https://a.b/" + strings.Repeat("p", i) + "'}\n")
	}
	if err := parse(many.String()); err == nil {
		t.Error("51 entries accepted")
	}
}

func TestTheProceduresAreHot(t *testing.T) {
	next := Alerts{Procedures: []Procedure{{Label: "Wiki", URL: "https://wiki.exemple.local/k"}}}
	if hot, cold := AlertsChange(Alerts{}, next); !slices.Equal(hot, []string{"procedures"}) || cold != nil {
		t.Errorf("hot %v cold %v", hot, cold)
	}
	// Once applied, the section in force says what the saved one says: no change is left.
	if hot, cold := AlertsChange((Alerts{}).WithThresholds(next), next); hot != nil || cold != nil {
		t.Errorf("after the thresholds: hot %v cold %v", hot, cold)
	}
}
