package config

import (
	"testing"
	"time"
)

// The defaults of alerts.partitioning hold when the file says nothing, a value of the file replaces its own, and a
// threshold that is not positive (a share outside 1 to 100) is refused.
func TestPartitioningThresholds(t *testing.T) {
	c, err := Parse([]byte("alerts:\n  partitioning:\n    under_rate: 1000\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := c.Alerts.Partitioning
	if p.Under() != 1000 || p.DiskShare() != 10 || p.Over() != 1024 || p.Factor() != 2 || p.Target() != 2.5*(1<<20) {
		t.Errorf("thresholds: %v %v %v %v %v", p.Under(), p.DiskShare(), p.Over(), p.Factor(), p.Target())
	}
	for _, bad := range []string{"under_rate: 0", "over_rate: -1", "over_factor: 0", "target_rate: 0", "under_disk_share: 0", "under_disk_share: 101"} {
		if _, err := Parse([]byte("alerts:\n  partitioning:\n    " + bad + "\n")); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// A change of the thresholds of the partitioning is hot.
func TestPartitioningIsAHotKey(t *testing.T) {
	a, b := Alerts{}, Alerts{}
	n := 3.0
	b.Partitioning.OverFactor = &n
	if hot, cold := AlertsChange(a, b); len(hot) != 1 || hot[0] != "partitioning" || len(cold) != 0 {
		t.Errorf("hot %v cold %v", hot, cold)
	}
	if got := (Alerts{}).WithThresholds(b); got.Partitioning.Factor() != 3 {
		t.Errorf("WithThresholds drops it")
	}
}

// alerts.future_timestamp.ahead: an hour by default, the value of the file when it is given, a minute at least, and a hot key.
func TestFutureTimestampAhead(t *testing.T) {
	c, err := Parse([]byte("alerts: {}\n"))
	if err != nil || c.Alerts.FutureTimestamp.Ahead() != time.Hour {
		t.Fatalf("default: %v %v", c.Alerts.FutureTimestamp.Ahead(), err)
	}
	c, err = Parse([]byte("alerts:\n  future_timestamp:\n    ahead: 6h\n"))
	if err != nil || c.Alerts.FutureTimestamp.Ahead() != 6*time.Hour {
		t.Fatalf("read: %v %v", c.Alerts.FutureTimestamp.Ahead(), err)
	}
	for _, bad := range []string{"ahead: 59s", "ahead: 0", "ahead: -1h"} {
		if _, err := Parse([]byte("alerts:\n  future_timestamp:\n    " + bad + "\n")); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	d := Delay(2 * time.Hour)
	b := Alerts{FutureTimestamp: FutureTimestamp{Limit: &d}}
	if hot, cold := AlertsChange(Alerts{}, b); len(hot) != 1 || hot[0] != "future_timestamp" || len(cold) != 0 {
		t.Errorf("hot %v cold %v", hot, cold)
	}
	if got := (Alerts{}).WithThresholds(b); got.FutureTimestamp.Ahead() != 2*time.Hour {
		t.Error("WithThresholds drops it")
	}
}
