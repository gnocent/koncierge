package config

import (
	"slices"
	"testing"
)

const diskHead = "clusters:\n  - id: prod\n    sim: small\n  - id: dev\n    sim: small\nalerts:\n"

// The objective of filling is 85 when nothing says another, a default or a cluster's own otherwise.
func TestDiskTarget(t *testing.T) {
	cfg, err := Parse([]byte(diskHead + "  min_duration: 2m\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Alerts.DiskTarget("prod") != 85 || (Alerts{}).DiskTarget("x") != 85 {
		t.Errorf("default: %d", cfg.Alerts.DiskTarget("prod"))
	}
	cfg, err = Parse([]byte(diskHead + "  disk_target:\n    default: 75\n    clusters:\n      prod: 80\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Alerts.DiskTarget("prod") != 80 || cfg.Alerts.DiskTarget("dev") != 75 {
		t.Errorf("prod %d, dev %d", cfg.Alerts.DiskTarget("prod"), cfg.Alerts.DiskTarget("dev"))
	}
	for _, bad := range []string{"default: 77", "default: 95", "default: 55", "clusters: {prod: 95}", "clusters: {nowhere: 80}"} {
		if _, err := Parse([]byte(diskHead + "  disk_target: {" + bad + "}\n")); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}

// A change of the objective alone is hot, and the thresholds carry it.
func TestDiskTargetIsHot(t *testing.T) {
	a := Alerts{}
	b := Alerts{DiskTargets: DiskTarget{Default: 80}}
	hot, cold := AlertsChange(a, b)
	if !slices.Equal(hot, []string{"disk_target"}) || len(cold) != 0 {
		t.Fatalf("hot %v cold %v", hot, cold)
	}
	if a.WithThresholds(b).DiskTarget("x") != 80 {
		t.Error("the thresholds do not carry the objective")
	}
}
