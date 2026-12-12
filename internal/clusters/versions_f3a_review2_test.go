package clusters

import (
	"strconv"
	"testing"
	"time"

	"koncierge/internal/store"
)

// The answer for a period that ended is the one of its end: a broker lost today ran then (neither lost nor away), and an upgrade
// that ended since was in progress.
func TestVersionsOfAnEarlierEndAreThoseOfThen(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(6)
	before := r.clk.Now().UnixMilli()
	if err := r.sim.StopBroker(1); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	var then VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions?from=0&to="+strconv.FormatInt(before, 10), &then); code != 200 {
		t.Fatal(code)
	}
	if b := brokerOf(then, 1); b.Broker != 1 || b.Lost || len(b.Stops) != 0 {
		t.Errorf("then: %+v readAt %d before %d", b, then.ReadAt, before)
	}
	var now VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions?from=0", &now); code != 200 || !brokerOf(now, 1).Lost {
		t.Errorf("now: %d %+v", code, brokerOf(now, 1))
	}
}

func TestVersionsUpgradeIsToldAtTheEndOfThePeriod(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	body := opBody("machine", 1, 0)
	body["kind"] = "version_upgrade"
	st, out := r.post("/api/v1/clusters/demo/operations", body)
	if st != 201 {
		t.Fatalf("%d %s", st, out)
	}
	r.clk.Advance(time.Second)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	during := r.clk.Now().UnixMilli()
	var ops []store.Operation
	ops, _ = r.server.Store().Operations(r.ctx, "demo", 0, 0)
	if len(ops) != 1 {
		t.Fatalf("ops %+v", ops)
	}
	r.clk.Advance(time.Minute)
	if st, out := r.post("/api/v1/clusters/demo/operations/"+strconv.FormatInt(ops[0].ID, 10)+"/end", nil); st != 204 {
		t.Fatalf("end %d %s", st, out)
	}
	r.clk.Advance(time.Minute)
	var past, now VersionsOut
	if r.get("/api/v1/clusters/demo/versions?from=0&to="+strconv.FormatInt(during, 10), &past) != 200 || !past.Upgrade {
		t.Errorf("during the operation: %+v", past.Upgrade)
	}
	if r.get("/api/v1/clusters/demo/versions?from=0", &now) != 200 || now.Upgrade {
		t.Errorf("after it: %+v", now.Upgrade)
	}
}

// A stop whose departure is not read begins at the start of the period, but never before the last sign of life of the broker.
func TestVersionsEarlyStopNeverBeginsBeforeTheLastSignOfLife(t *testing.T) {
	rels := []store.BrokerRelease{{Broker: 5, From: 500, Line: "3.9"}}
	first := func(evs []store.Event, from int64) VersionStop {
		b := brokerVersionsOf(5, "m", "", true, rels, evs, from)
		return b.Stops[len(b.Stops)-1]
	}
	if got := first(nil, 100); got != (VersionStop{From: 500, Early: true}) {
		t.Errorf("a version read at 500: %+v", got)
	}
	back := []store.Event{stopEv(store.EvBrokerLeft, 600, "5"), stopEv(store.EvBrokerRestarted, 700, "5")}
	if got := first(back, 100); got != (VersionStop{From: 700, Early: true}) {
		t.Errorf("a return at 700: %+v", got)
	}
	if got := first(back, 900); got != (VersionStop{From: 900, Early: true}) {
		t.Errorf("a period after it all: %+v", got)
	}
}

// The answer carries the date of the capture it rests on, and says when that capture is older than staleAfter.
func TestVersionsSayTheDateOfTheCaptureAndWhenItIsOld(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	var fresh VersionsOut
	if r.get("/api/v1/clusters/demo/versions?from=0", &fresh) != 200 || fresh.ReadAt == 0 || fresh.Stale {
		t.Fatalf("fresh: %+v", fresh)
	}
	r.clk.Advance(staleAfter + time.Minute)
	var old VersionsOut
	if r.get("/api/v1/clusters/demo/versions?from=0", &old) != 200 || old.ReadAt != fresh.ReadAt || !old.Stale {
		t.Errorf("old: read_at %d (was %d) stale %v", old.ReadAt, fresh.ReadAt, old.Stale)
	}
}

// The route and the alert date the mixture by one rule: a 3.9 left while the others run 4.0 is dated by the same date on both.
func TestVersionsMixedSinceIsTheDateOfTheAlert(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.c.coll.SetReleaseStore(r.server.Store())
	r.run(2)
	r.c.coll.CollectReleases(r.ctx)
	r.clk.Advance(time.Hour)
	if err := r.sim.SetBrokerRelease(1, "3.9"); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectReleases(r.ctx)
	r.clk.Advance(time.Hour)
	var out VersionsOut
	if r.get("/api/v1/clusters/demo/versions?from="+strconv.FormatInt(r.clk.Now().UnixMilli()-60_000, 10), &out) != 200 {
		t.Fatal("route")
	}
	iss := r.c.versionsIssue()
	if len(iss) != 1 || out.MixedSince == 0 || out.MixedSince != iss[0].Since {
		t.Errorf("route %d, alert %+v", out.MixedSince, iss)
	}
}
