package config

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestATemplateOfVariablesIsAnalysedAndRendered(t *testing.T) {
	tpl, err := ParseTemplate("{\"titre\": \"{{.Titre}}\",\n \"objets\": \"{{.Objets_liste}}\"}")
	if err != nil {
		t.Fatal(err)
	}
	out := tpl.Render(map[string]string{"Titre": "Retard \"orders\" à 9 000\nligne 2 <b>", "Objets_liste": "g1, g2"})
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %s (%v)", out, err)
	}
	if got["titre"] != "Retard \"orders\" à 9 000\nligne 2 <b>" || got["objets"] != "g1, g2" {
		t.Errorf("rendered: %v", got)
	}
}

func TestATemplateErrorSaysTheLineAndTheCode(t *testing.T) {
	cases := []struct {
		src, code, name string
		line            int
	}{
		{"{\"a\": \"{{.Titre}}\",\n \"b\": \"{{.Cluster}}\",\n \"c\": \"{{.Objets}}\"}", TemplateUnknownVar, "Objets", 3},
		{"{\"a\": \"{{ .Titre }}\"}", TemplateBadForm, "", 1},
		{"{\"a\": 1,\n \"b\": \"{{if .Titre}}\"}", TemplateBadForm, "", 2},
		{"{\"a\": \"{{.Titre\"}", TemplateBadForm, "", 1},
		{"", TemplateEmpty, "", 0},
		{"titre: {{.Titre}}", TemplateNotJSON, "", 0},
		{"{\"a\": \"" + strings.Repeat("x", MaxTemplateBytes) + "\"}", TemplateTooLarge, "", 0},
	}
	for _, c := range cases {
		_, err := ParseTemplate(c.src)
		var te *TemplateError
		if !errors.As(err, &te) || te.Code != c.code || te.Line != c.line || (c.name != "" && te.Variable != c.name) {
			t.Errorf("%.30q: %v", c.src, err)
			continue
		}
		if c.code == TemplateUnknownVar && len(te.Known) != len(TemplateVariables) {
			t.Errorf("known: %v", te.Known)
		}
	}
}

func TestTheSectionRefusesATemplateThatDoesNotParse(t *testing.T) {
	n := AlertNotify{Channels: []NotifyChannel{{Channel: "webhook", Type: "template", Template: "{\"a\": \"{{.Objets}}\"}"}}}
	if err := n.validate(); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("validate: %v", err)
	}
	n.Channels[0].Template = "{\"a\": \"{{.Titre}}\"}"
	if err := n.validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}
