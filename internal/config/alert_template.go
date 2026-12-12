package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// TemplateVariables are the variables that the body of a channel of type template may name, as {{.Name}}.
var TemplateVariables = []string{"Titre", "Gravite", "Cluster", "Type", "Objets_liste", "Depuis", "Lien", "Que_faire"}

// The codes of a TemplateError.
const (
	TemplateTooLarge       = "too_large"
	TemplateEmpty          = "empty"
	TemplateBadForm        = "bad_form"
	TemplateUnknownVar     = "unknown_variable"
	TemplateNotJSON        = "not_json"
	templateSampleVariable = "x"
)

// TemplateError says what is wrong with a template and where: the line (1-based, 0 when it is not about
// one line), the variable that does not exist, and those that do.
type TemplateError struct {
	Code     string
	Line     int
	Variable string
	Known    []string
}

func (e *TemplateError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("template, line %d: %s %s", e.Line, e.Code, e.Variable)
	}
	return "template: " + e.Code
}

// Template is a body that has been analysed: text, and variables to substitute.
type Template struct {
	parts []templatePart
}

type templatePart struct {
	text string // literal text when name is empty
	name string // the variable
}

// ParseTemplate analyses a template: substitution only ({{.Name}}, a name of TemplateVariables), 16 KiB
// at most, and the body of an example must be valid JSON. Any other form of {{…}} is refused, with its line.
func ParseTemplate(src string) (*Template, error) {
	if strings.TrimSpace(src) == "" {
		return nil, &TemplateError{Code: TemplateEmpty}
	}
	if len(src) > MaxTemplateBytes {
		return nil, &TemplateError{Code: TemplateTooLarge}
	}
	t := &Template{}
	rest, line := src, 1
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			t.parts = append(t.parts, templatePart{text: rest})
			break
		}
		line += strings.Count(rest[:i], "\n")
		t.parts = append(t.parts, templatePart{text: rest[:i]})
		rest = rest[i+2:]
		j := strings.Index(rest, "}}")
		if j < 0 || strings.Contains(rest[:j], "\n") || !strings.HasPrefix(rest, ".") {
			return nil, &TemplateError{Code: TemplateBadForm, Line: line, Known: TemplateVariables}
		}
		name := rest[1:j]
		if !isTemplateName(name) {
			return nil, &TemplateError{Code: TemplateBadForm, Line: line, Variable: name, Known: TemplateVariables}
		}
		known := false
		for _, v := range TemplateVariables {
			known = known || v == name
		}
		if !known {
			return nil, &TemplateError{Code: TemplateUnknownVar, Line: line, Variable: name, Known: TemplateVariables}
		}
		t.parts = append(t.parts, templatePart{name: name})
		rest = rest[j+2:]
	}
	sample := map[string]string{}
	for _, v := range TemplateVariables {
		sample[v] = templateSampleVariable
	}
	if !json.Valid([]byte(t.Render(sample))) {
		return nil, &TemplateError{Code: TemplateNotJSON}
	}
	return t, nil
}

func isTemplateName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

// Render substitutes the variables. Each value is escaped as the inside of a JSON string, so a quote, a
// line break or an accent in it cannot break the body; the template puts the quotes.
func (t *Template) Render(values map[string]string) string {
	var b strings.Builder
	for _, p := range t.parts {
		if p.name == "" {
			b.WriteString(p.text)
			continue
		}
		b.WriteString(jsonInside(values[p.name]))
	}
	return b.String()
}

func jsonInside(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(s) // a string always encodes
	out := strings.TrimSuffix(buf.String(), "\n")
	return out[1 : len(out)-1]
}
