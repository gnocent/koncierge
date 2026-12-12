package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Defaults of alerts.certificates.
const (
	DefaultCertWarn   = 30 * 24 * time.Hour
	DefaultCertSevere = 7 * 24 * time.Hour
)

// Span is a duration of the file in days or with a Go unit: 30d, 36h, 90m. A day is 24 hours.
type Span time.Duration

// UnmarshalYAML reads a duration with its unit; d is the day, which time.ParseDuration does not know.
func (s *Span) UnmarshalYAML(n *yaml.Node) error {
	d, err := parseSpan(n.Value)
	if err != nil {
		return fmt.Errorf("line %d: %q is not a duration (30d, 36h, 90m)", n.Line, n.Value)
	}
	*s = Span(d)
	return nil
}

func parseSpan(v string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(v, "d"); ok {
		n, err := strconv.ParseFloat(days, 64)
		if err != nil {
			return 0, err
		}
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	return time.ParseDuration(v)
}

// Certificates is alerts.certificates: how long before its end a certificate that Koncierge reads is a
// problem (cert_expiring).
type Certificates struct {
	// Warn is the delay under which the end of a certificate is a warning, 30d by default.
	Warn *Span `yaml:"warn"`
	// Severe is the delay under which it is severe, 7d by default; an expired certificate is severe too.
	Severe *Span `yaml:"severe"`
}

// WarnBefore is the delay under which a certificate is a warning.
func (c Certificates) WarnBefore() time.Duration {
	if c.Warn == nil {
		return DefaultCertWarn
	}
	return time.Duration(*c.Warn)
}

// SevereBefore is the delay under which a certificate is severe.
func (c Certificates) SevereBefore() time.Duration {
	if c.Severe == nil {
		return DefaultCertSevere
	}
	return time.Duration(*c.Severe)
}

// validateCertificates checks the section: both delays above 0, severe under warn.
func (c *Config) validateCertificates() error {
	t := c.Alerts.Certificates
	if t.WarnBefore() <= 0 {
		return fmt.Errorf("alerts.certificates.warn %s: must be above 0", t.WarnBefore())
	}
	if t.SevereBefore() <= 0 {
		return fmt.Errorf("alerts.certificates.severe %s: must be above 0", t.SevereBefore())
	}
	if t.SevereBefore() >= t.WarnBefore() {
		return fmt.Errorf("alerts.certificates.severe %s: must be under warn (%s)", t.SevereBefore(), t.WarnBefore())
	}
	return nil
}
