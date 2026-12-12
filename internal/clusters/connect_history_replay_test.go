package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/clock"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/store"
)

// A cluster that replays its past has a clock of its own, behind the real one while it catches up. The audit trail is dated by the
// real one, the events and the window of the history by the cluster's: a gesture is brought to the clock of the cluster before it is
// placed in the window, ordered with the events or told to have held.
func TestTheGesturesOfAReplayedClusterAreOnItsClock(t *testing.T) {
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: a, sim: small, sim_replay: 3h, sim_speed: 4, connect: [{name: main, sim: true}]}
`)
	rr.addLocal("oscar", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	oscar := rr.must("oscar", localPassword)
	c, _ := rr.reg.Get("a")
	ctx := context.Background()

	cnow := c.clk.Now().UnixMilli()
	wall := rr.clk.Now().UnixMilli()
	if wall-cnow < 2*3_600_000 {
		t.Fatalf("the clock of the cluster is not behind the real one: %d against %d", cnow, wall)
	}
	// A restart, dated by the real clock, then 10 real minutes that are 40 on the clock of the cluster (it runs 4 times faster), and a
	// failure 10 minutes after the restart on the clock of the cluster.
	if err := rr.st.Audit(ctx, "anne", "action.connector.restart", "a/main/orders-sink", nil); err != nil {
		t.Fatal(err)
	}
	entries, err := rr.st.AuditsOf(ctx, "a/main/orders-sink", 1, 0)
	if err != nil || len(entries) != 1 {
		t.Fatal(err, entries)
	}
	at := c.clusterMs(entries[0].Ts)
	if at == entries[0].Ts || at > c.clk.Now().UnixMilli() {
		t.Fatalf("the entry is not on the clock of the cluster: %d, real %d, cluster now %d", at, entries[0].Ts, c.clk.Now().UnixMilli())
	}
	rr.clk.Advance(10 * time.Minute)
	failAt := at + 10*60_000
	if _, err := c.History().RecordEvent(ctx, store.EvConnectorFailed, store.SevWarn, "main/orders-sink", 0,
		map[string]any{"connect": "main", "connector": "orders-sink", "read_lo": failAt - 30_000, "read_hi": failAt, "state": "FAILED"}); err != nil {
		t.Fatal(err)
	}
	now := c.clk.Now().UnixMilli()
	status, body := oscar.do("GET", fmt.Sprintf("/api/v1/clusters/a/connect/main/orders-sink/history?from=%d&to=%d", now-3_600_000, now), nil)
	var out connectHistoryOut
	if status != 200 || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("%d %s", status, body)
	}
	var gesture *connectHistoryItem
	for i := range out.Items {
		if out.Items[i].Kind == "gesture" {
			gesture = &out.Items[i]
		}
	}
	if gesture == nil {
		t.Fatalf("the gesture is not in the window (the real date is past the end of it): %s", body)
	}
	if gesture.At != at {
		t.Errorf("the gesture is dated %d, on the clock of the cluster it is %d", gesture.At, at)
	}
	if gesture.Result == nil || gesture.Result.Kind != resultRelapse || gesture.Result.AfterMs != 10*60_000 {
		t.Errorf("the failure 10 minutes after the restart on the clock of the cluster is a relapse after 10 minutes: %+v", gesture.Result)
	}
}

// The reading of Connect waits on the clock of the cluster: a cluster that replays at 4 times the real speed is read every 30 seconds
// of its own clock (7.5 real ones), so that the 90 seconds that make a gap of the history are three readings there too. On the real
// clock it would be one reading every 2 minutes of the cluster, and a gap each time.
func TestTheReadingOfConnectFollowsTheClockOfTheCluster(t *testing.T) {
	base := clock.NewManual(time.Unix(1_800_000_000, 0))
	c := &Cluster{clk: clock.NewScaled(base, 3*time.Hour, 4)}
	wait := c.connectWait()
	before := c.clk.Now()
	base.Advance(7 * time.Second)
	select {
	case <-wait:
		t.Fatal("the reading came before 30 seconds of the clock of the cluster")
	default:
	}
	base.Advance(time.Second)
	select {
	case <-wait:
	default:
		t.Fatal("the reading did not come after 30 seconds of the clock of the cluster")
	}
	if d := c.clk.Now().Sub(before); d < connectEvery || d >= connecthistory.GapAfter {
		t.Errorf("a reading every %s of the cluster, a gap after %s", d, connecthistory.GapAfter)
	}
}
