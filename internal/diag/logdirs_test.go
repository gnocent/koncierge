package diag

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/sim"
)

// A broker that reports a log directory failed, and stays up, is one severe problem that names the broker and the
// directory; it ends when the directory is back. A cluster of one directory per broker has none.
func TestLogDirOfflineIssue(t *testing.T) {
	clk := clock.NewManual(t0)
	c := sim.NewSpec(sim.Spec{Seed: 3, SecondLogDir: true, Topics: []sim.TopicSpec{{Name: "orders", Partitions: 12, RateMsgsPerSec: 50}}}, clk)
	clk.Advance(10 * time.Minute)
	issues := func() []Issue {
		topo := read(t, c)
		return Issues(Input{Topology: topo, Known: known(topo)})
	}
	if iss := byKind(issues(), KindLogDirOffline); iss != nil {
		t.Fatalf("a healthy cluster: %+v", iss)
	}
	if err := c.SetLogDirOffline(2); err != nil {
		t.Fatal(err)
	}
	iss := byKind(issues(), KindLogDirOffline)
	if iss == nil || iss.Severity != Severe || iss.Subject != "2" || iss.ID != "log_dir_offline:2" || !slices.Equal(iss.Focus.Brokers, []int32{2}) ||
		iss.Total != 1 || len(iss.Items) != 1 || iss.Items[0].Name != "/var/lib/kafka/data2" {
		t.Fatalf("the problem: %+v", iss)
	}
	if byKind(issues(), KindBrokerLost) != nil || byKind(issues(), KindBrokerMute) != nil {
		t.Error("a failed directory is not a broker lost")
	}
	if err := c.SetLogDirOnline(2); err != nil {
		t.Fatal(err)
	}
	if iss := byKind(issues(), KindLogDirOffline); iss != nil {
		t.Errorf("the directory is back: %+v", iss)
	}
}
