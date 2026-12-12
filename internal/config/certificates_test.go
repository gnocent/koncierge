package config

import (
	"strings"
	"testing"
	"time"
)

const certHead = "alerts:\n  certificates:\n"

// Without a section: warning under 30 days, severe under 7.
func TestCertificatesDefaults(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Alerts.Certificates
	if c.WarnBefore() != 30*24*time.Hour || c.SevereBefore() != 7*24*time.Hour {
		t.Errorf("defaults: %v %v", c.WarnBefore(), c.SevereBefore())
	}
	// A configuration built by hand takes the defaults too.
	if d := (Alerts{}).Certificates.SevereBefore(); d != 7*24*time.Hour {
		t.Errorf("by hand: %v", d)
	}
}

func TestCertificatesAreRead(t *testing.T) {
	cfg, err := Parse([]byte(certHead + "    warn: 45d\n    severe: 36h\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Alerts.Certificates
	if c.WarnBefore() != 45*24*time.Hour || c.SevereBefore() != 36*time.Hour {
		t.Errorf("%v %v", c.WarnBefore(), c.SevereBefore())
	}
	// one alone: the other keeps its default
	cfg, err = Parse([]byte(certHead + "    warn: 14d\n"))
	if err != nil || cfg.Alerts.Certificates.WarnBefore() != 14*24*time.Hour || cfg.Alerts.Certificates.SevereBefore() != 7*24*time.Hour {
		t.Errorf("warn alone: %v %+v", err, cfg.Alerts.Certificates)
	}
}

func TestCertificatesAreRefusedWhenWrong(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"severe not under warn": {"    warn: 7d\n    severe: 7d\n", "must be under warn"},
		"severe above warn":     {"    warn: 3d\n", "must be under warn"}, // severe stays 7d
		"warn zero":             {"    warn: 0d\n", "warn 0s: must be above 0"},
		"warn negative":         {"    warn: -5d\n", "must be above 0"},
		"severe zero":           {"    severe: 0\n", "severe 0s: must be above 0"},
		"not a duration":        {"    warn: soon\n", "not a duration"},
	} {
		_, err := Parse([]byte(certHead + tc.body))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}
