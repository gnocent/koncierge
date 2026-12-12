package config

import (
	"fmt"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

// Defaults of alerts.producer_silent.
const (
	DefaultSilentMinRate = 1.0
	DefaultSilence       = time.Hour
)

// Delay is a duration of the file that also reads a bare 0 (yaml.v3 refuses an integer for a
// time.Duration): 30m, 26h, 0.
type Delay time.Duration

// UnmarshalYAML reads 0 or a duration with its unit.
func (d *Delay) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.Value == "0" {
		*d = 0
		return nil
	}
	v, err := time.ParseDuration(n.Value)
	if err != nil {
		return fmt.Errorf("line %d: %q is not a duration (30m, 26h, or 0)", n.Line, n.Value)
	}
	*d = Delay(v)
	return nil
}

// ProducerSilent is alerts.producer_silent: when a topic that is usually written to goes silent
// (problem producer_silent).
type ProducerSilent struct {
	// MinRate is the mean rate over 7 days, in messages per minute, above which a topic is
	// usually active; 1 by default. Only such a topic can be silent.
	MinRate *float64 `yaml:"min_rate"`
	// After is how long without a write makes it a problem, 1h by default; 0 judges only the
	// topics of the exceptions with a silence, and turns the detector off with none.
	After *Delay `yaml:"silence"`
	// Topics are exceptions, the first whose match is found in the name of the topic wins; a
	// silence of 0 never raises the problem for those topics.
	Topics []SilentTopic `yaml:"topics"`

	// compiled holds the regular expressions of Topics, filled by the validation.
	compiled []*regexp.Regexp
}

// SilentTopic is an exception of alerts.producer_silent.
type SilentTopic struct {
	// Match is a regular expression found anywhere in the name of the topic.
	Match string `yaml:"match"`
	// After is the silence for these topics, 0 for never.
	After *Delay `yaml:"silence"`
}

// Rate is the rate above which a topic is usually active, in messages per minute.
func (p ProducerSilent) Rate() float64 {
	if p.MinRate == nil {
		return DefaultSilentMinRate
	}
	return *p.MinRate
}

// DefaultSilence is the silence of the topics that no exception covers; 0: those topics are not judged.
func (p ProducerSilent) DefaultSilence() time.Duration {
	if p.After == nil {
		return DefaultSilence
	}
	return time.Duration(*p.After)
}

// Enabled says whether the detector is on: a silence is positive, the default one or that of an
// exception. A default of 0 with exceptions judges only the topics of those exceptions.
func (p ProducerSilent) Enabled() bool {
	if p.DefaultSilence() > 0 {
		return true
	}
	for _, t := range p.Topics {
		if t.After != nil && *t.After > 0 {
			return true
		}
	}
	return false
}

// Silence is how long the topic may go without a write before it is a problem: the silence of
// the first exception that matches its name, else the default. 0 means never.
func (p ProducerSilent) Silence(topic string) time.Duration {
	for i, t := range p.Topics {
		var re *regexp.Regexp
		if i < len(p.compiled) {
			re = p.compiled[i]
		} else if r, err := regexp.Compile(t.Match); err == nil {
			re = r // a configuration built by hand, not validated
		}
		if re != nil && re.MatchString(topic) && t.After != nil {
			return time.Duration(*t.After)
		}
	}
	return p.DefaultSilence()
}

// validateProducerSilent checks the section and compiles its expressions.
func (c *Config) validateProducerSilent() error {
	p := &c.Alerts.ProducerSilent
	if p.Rate() <= 0 {
		return fmt.Errorf("alerts.producer_silent.min_rate %v: must be above 0 (turn the detector off with silence: 0)", p.Rate())
	}
	if p.DefaultSilence() < 0 {
		return fmt.Errorf("alerts.producer_silent.silence %s: cannot be negative (0 turns the detector off)", p.DefaultSilence())
	}
	p.compiled = make([]*regexp.Regexp, 0, len(p.Topics))
	for i, t := range p.Topics {
		where := fmt.Sprintf("alerts.producer_silent.topics[%d]", i)
		if t.Match == "" {
			return fmt.Errorf("%s.match is required", where)
		}
		re, err := regexp.Compile(t.Match)
		if err != nil {
			return fmt.Errorf("%s.match %q: %v", where, t.Match, err)
		}
		if t.After == nil {
			return fmt.Errorf("%s.silence is required (0 to never raise the problem for these topics)", where)
		}
		if *t.After < 0 {
			return fmt.Errorf("%s.silence %s: cannot be negative (0 never raises)", where, time.Duration(*t.After))
		}
		p.compiled = append(p.compiled, re)
	}
	return nil
}
