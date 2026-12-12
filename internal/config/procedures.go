package config

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"koncierge/internal/remedy"
	"koncierge/internal/rules"
)

// Procedure is a link of a team to what it does about a problem: a page of its wiki, the channel of its on-call. It is shown at the
// foot of "what to do" of the problems it names. Kind is a kind of problem of the catalog of the remedies, or empty for every problem.
type Procedure struct {
	Kind  string `yaml:"kind" json:"kind,omitempty"`
	Label string `yaml:"label" json:"label"`
	URL   string `yaml:"url" json:"url"`
}

// The bounds of alerts.procedures.
const (
	MaxProcedures      = 50
	MaxProcedureLabel  = 80
	procedureURLLength = 2048
)

// validateProcedures checks alerts.procedures: a kind of the catalog or none, a label of 1 to 80 characters, an http(s) address with a
// host, no pair (kind, address) twice, 50 entries at most.
func (c *Config) validateProcedures() error {
	return ValidateProcedures(c.Alerts.Procedures)
}

// ValidateProcedures is validateProcedures on a list, for the settings that write it.
func ValidateProcedures(list []Procedure) error {
	if len(list) > MaxProcedures {
		return rules.NewFieldError("procedures", "too_many", "alerts.procedures: %d entries, %d at most", len(list), MaxProcedures)
	}
	type key struct{ kind, url string }
	seen := map[key]bool{}
	for i, p := range list {
		where := fmt.Sprintf("alerts.procedures[%d]", i)
		u, err := url.Parse(p.URL)
		switch {
		case p.Kind != "" && len(remedy.For(p.Kind)) == 0:
			return rules.NewFieldError("kind", "unknown_problem", "%s: kind %q is not a kind of problem that Koncierge recognises", where, p.Kind)
		case strings.TrimSpace(p.Label) == "" || utf8.RuneCountInString(p.Label) > MaxProcedureLabel:
			return rules.NewFieldError("label", "bad_label", "%s: label: 1 to %d characters", where, MaxProcedureLabel)
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || len(p.URL) > procedureURLLength:
			return rules.NewFieldError("url", "bad_url", "%s: url: an http:// or https:// address with a host", where)
		case seen[key{p.Kind, p.URL}]:
			return rules.NewFieldError("url", "duplicate_procedure", "%s: the same link written twice for the same kind", where)
		}
		seen[key{p.Kind, p.URL}] = true
	}
	return nil
}
