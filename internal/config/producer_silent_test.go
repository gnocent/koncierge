package config

import (
	"strings"
	"testing"
	"time"
)

// Without a section, a topic is "usually active" from 1 message a minute and silent after 1 hour.
func TestProducerSilentDefaults(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Alerts.ProducerSilent
	if p.Rate() != 1 || p.DefaultSilence() != time.Hour || !p.Enabled() {
		t.Errorf("defaults: %v %v %v", p.Rate(), p.DefaultSilence(), p.Enabled())
	}
	if d := p.Silence("payments"); d != time.Hour {
		t.Errorf("a topic with no exception: %v", d)
	}
	// A configuration built by hand takes the defaults too.
	if d := (Alerts{}).ProducerSilent.Silence("x"); d != time.Hour {
		t.Errorf("by hand: %v", d)
	}
}

const silentHead = "alerts:\n  producer_silent:\n"

func TestProducerSilentIsRead(t *testing.T) {
	cfg, err := Parse([]byte(silentHead + "    min_rate: 0.5\n    silence: 30m\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Alerts.ProducerSilent
	if p.Rate() != 0.5 || p.Silence("a") != 30*time.Minute {
		t.Errorf("%v %v", p.Rate(), p.Silence("a"))
	}
	// 0 for the rate is a value, not a missing key, and a wrong one: every topic, even one never
	// written, would be usually active.
	if _, err = Parse([]byte(silentHead + "    min_rate: 0\n")); err == nil {
		t.Errorf("min_rate 0 accepted")
	}
}

func TestProducerSilentExceptionWins(t *testing.T) {
	cfg, err := Parse([]byte(silentHead + `    silence: 1h
    topics:
      - {match: "^facturation\\.exports-", silence: 26h}
`))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Alerts.ProducerSilent
	if d := p.Silence("facturation.exports-nightly"); d != 26*time.Hour {
		t.Errorf("exception: %v", d)
	}
	if d := p.Silence("facturation.invoices"); d != time.Hour {
		t.Errorf("no exception: %v", d)
	}
}

func TestProducerSilentFirstMatchingExceptionWins(t *testing.T) {
	cfg, err := Parse([]byte(silentHead + `    topics:
      - {match: "^batch\\.", silence: 12h}
      - {match: "nightly", silence: 30h}
      - {match: "^batch\\.", silence: 99h}
`))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Alerts.ProducerSilent
	for topic, want := range map[string]time.Duration{
		"batch.nightly": 12 * time.Hour, // both of the first two match: the first one
		"app.nightly":   30 * time.Hour,
		"app.live":      time.Hour,
	} {
		if d := p.Silence(topic); d != want {
			t.Errorf("%s: %v, want %v", topic, d, want)
		}
	}
}

// silence: 0 never raises: at the top it turns the detector off, in an exception it spares those topics.
func TestProducerSilentZeroNeverRaises(t *testing.T) {
	cfg, err := Parse([]byte(silentHead + "    silence: 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Alerts.ProducerSilent
	if p.Enabled() || p.Silence("a") != 0 {
		t.Errorf("off: %v %v", p.Enabled(), p.Silence("a"))
	}
	// The same with the quoted form.
	if _, err := Parse([]byte(silentHead + "    silence: \"0\"\n")); err != nil {
		t.Errorf("quoted: %v", err)
	}
	cfg, err = Parse([]byte(silentHead + "    topics:\n      - {match: \"^tmp\\\\.\", silence: 0}\n"))
	if err != nil {
		t.Fatal(err)
	}
	p = cfg.Alerts.ProducerSilent
	if !p.Enabled() || p.Silence("tmp.x") != 0 || p.Silence("a") != time.Hour {
		t.Errorf("exception 0: %v %v", p.Silence("tmp.x"), p.Silence("a"))
	}
}

func TestProducerSilentWrongIsRefused(t *testing.T) {
	for name, body := range map[string]string{
		"negative rate":      "    min_rate: -1\n",
		"negative silence":   "    silence: -1m\n",
		"bad regex":          "    topics:\n      - {match: \"(\", silence: 1h}\n",
		"no match":           "    topics:\n      - {silence: 1h}\n",
		"no silence":         "    topics:\n      - {match: a}\n",
		"negative exception": "    topics:\n      - {match: a, silence: -2h}\n",
	} {
		_, err := Parse([]byte(silentHead + body))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.HasPrefix(err.Error(), "alerts.producer_silent") {
			t.Errorf("%s: %q does not start with alerts.producer_silent", name, err)
		}
	}
	// A mistyped key is not ignored.
	if _, err := Parse([]byte(silentHead + "    minrate: 1\n")); err == nil {
		t.Error("an unknown key is accepted")
	}
}

// A silence of 0 at the top and an exception above 0: the detector is on, for the topics of the
// exception only; with no exception above 0 it stays off.
func TestProducerSilentZeroAtTheTopJudgesTheExceptions(t *testing.T) {
	cfg, err := Parse([]byte(silentHead + "    silence: 0\n    topics:\n      - {match: \"^orders\", silence: 30m}\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Alerts.ProducerSilent
	if !p.Enabled() || p.Silence("orders.paid") != 30*time.Minute || p.Silence("payments") != 0 {
		t.Errorf("enabled %v, orders %v, others %v", p.Enabled(), p.Silence("orders.paid"), p.Silence("payments"))
	}
	cfg, err = Parse([]byte(silentHead + "    silence: 0\n    topics:\n      - {match: \"^tmp\", silence: 0}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Alerts.ProducerSilent.Enabled() {
		t.Errorf("only exceptions at 0: the detector is on")
	}
}
