package clusters

import (
	"fmt"
	"strconv"
	"syscall"
	"testing"
	"time"

	"koncierge/internal/sim"
)

// The cost in processor time of the activity of a broker of thousands of replicas: reported, without a threshold. Over 7
// days the answer of the present is kept.
func TestThroughCost(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: replicas-crowd\n")
	for range 4 {
		r.run(2)
		r.clk.Advance(time.Hour)
	}
	r.run(2)
	cpu := func() time.Duration {
		var u syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
			t.Fatal(err)
		}
		return time.Duration(u.Utime.Nano() + u.Stime.Nano())
	}
	rack := r.liveView().Topology.Broker(sim.ReplicasCrowdFollower).Rack
	week := func() string {
		now := r.clk.Now()
		return fmt.Sprintf("&from=%d&to=%d", now.Add(-7*24*time.Hour).UnixMilli(), now.UnixMilli())
	}
	at := "&at=" + strconv.FormatInt(r.clk.Now().UnixMilli(), 10)
	call := func(what, query string) throughOut {
		before := cpu()
		out := r.through(query)
		t.Logf("%s: %v of processor, %d topics, %d groups", what, cpu()-before, out.Topics.Total, out.Groups.Total)
		return out
	}
	broker := "scope=broker&name=" + strconv.Itoa(int(sim.ReplicasCrowdFollower))
	call("broker, 24 h", broker)
	call("broker, a past date", broker+at)
	call("rack, 24 h", "scope=rack&name="+rack)
	call("rack, a past date", "scope=rack&name="+rack+at)
	call("rack, 7 days at a past date", "scope=rack&name="+rack+at+week())
	first := call("broker, 7 days", broker+week())
	r.run(2)
	if again := call("broker, 7 days kept", broker+week()); again.To != first.To {
		t.Errorf("made again: %d then %d", first.To, again.To)
	}
}
