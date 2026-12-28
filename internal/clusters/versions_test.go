package clusters

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/store"
)

// The versions of a period: a broker with two spans, the first closed by the second, the machines listed, nothing read from the cluster.
func TestVersionsRouteGivesTheSpansOfABroker(t *testing.T) {
	r := rigWith(t, openCluster)
	rc := r.ready()
	st := r.server.Store()
	for _, rel := range []store.BrokerRelease{
		{Cluster: "demo", Broker: 1, From: 100, Line: "3.9", Patch: "3.9.1", Source: store.ReleaseFromAgent},
		{Cluster: "demo", Broker: 1, From: 500, Line: "4.0", Source: store.ReleaseFromAPIVersions},
	} {
		if err := st.AddRelease(r.ctx, rel); err != nil {
			t.Fatal(err)
		}
	}
	reads := rc.n.Load()
	var out VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions?from=0", &out); code != 200 || len(out.Brokers) == 0 || len(out.Groups) == 0 {
		t.Fatalf("%d %+v", code, out)
	}
	var b1 BrokerVersions
	for _, b := range out.Brokers {
		if b.Broker == 1 {
			b1 = b
		}
	}
	if len(b1.Spans) != 2 || b1.Spans[0].To != 500 || b1.Spans[1].To != 0 || b1.Spans[1].Line != "4.0" {
		t.Errorf("spans %+v", b1.Spans)
	}
	if rc.n.Load() != reads {
		t.Errorf("the route read the cluster")
	}
}

func stopEv(typ string, ts int64, subject string) store.Event {
	return store.Event{Type: typ, TsHi: ts, Subject: subject}
}

// The stops of a broker: one not over has no end, one begun before the period starts with it, one over before it is dropped, a lone
// return is no stop, and the events of the other brokers do not count.
func TestVersionStopsAreBoundedByThePeriod(t *testing.T) {
	evs := []store.Event{ // in no order
		stopEv(store.EvBrokerLeft, 900, "1"),
		stopEv(store.EvBrokerRestarted, 50, "1"), // alone: no stop
		stopEv(store.EvBrokerLeft, 100, "1"),     // begun before from, over after it
		stopEv(store.EvBrokerRestarted, 300, "1"),
		stopEv(store.EvBrokerLeft, 10, "1"), // over before from
		stopEv(store.EvBrokerJoined, 20, "1"),
		stopEv(store.EvBrokerLeft, 500, "2"), // another broker
	}
	got := stopsOf(evs, "1", 200)
	want := []VersionStop{{From: 200, To: 300}, {From: 900, To: 0}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("stops %+v, want %+v", got, want)
	}
	if got := stopsOf(evs, "2", 0); len(got) != 1 || got[0] != (VersionStop{From: 500}) {
		t.Errorf("a stop not over: %+v", got)
	}
	if got := stopsOf(evs, "3", 0); len(got) != 0 || got == nil {
		t.Errorf("a broker that never left: %+v", got)
	}
}

// A machine holds its brokers whatever their advertised addresses; it is mixed only when two known versions run on it.
func TestVersionGroupsAreByMachineAndSayWhenMixed(t *testing.T) {
	sp := func(line string) []VersionSpan { return []VersionSpan{{From: 1, Line: line}} }
	all := []BrokerVersions{
		{Broker: 1, Host: "m1", Spans: sp("3.9")}, {Broker: 2, Host: "m1", Spans: sp("4.0")},
		{Broker: 3, Host: "m2", Spans: sp("3.9")}, {Broker: 4, Host: "m2", Spans: sp("3.9")},
		{Broker: 5, Host: "m3"}, {Broker: 6, Host: "m3", Spans: sp("3.9")},
	}
	g := groupsOf(all)
	if len(g) != 3 || g[0].Host != "m1" || !g[0].Mixed || len(g[0].Brokers) != 2 || g[1].Mixed || g[2].Mixed {
		t.Fatalf("%+v", g)
	}
}

// A machine is mixed by the rule of the alert (two lines, or two fixes), not by the labels: "3.9" and "3.9.2" are one version; and a
// machine climbed one broker after the other was mixed in the period even when all its brokers run the same version now.
func TestVersionGroupsMixedByTheRuleOfTheAlertAndOverThePeriod(t *testing.T) {
	spans := func(parts ...VersionSpan) []VersionSpan { return parts }
	same := groupsOf([]BrokerVersions{
		{Broker: 1, Host: "m1", Spans: spans(VersionSpan{From: 1, Line: "3.9"})},
		{Broker: 2, Host: "m1", Spans: spans(VersionSpan{From: 1, Line: "3.9", Patch: "3.9.2"})},
	})
	if same[0].Mixed {
		t.Errorf("3.9 and 3.9.2 are one line: %+v", same)
	}
	fixes := groupsOf([]BrokerVersions{
		{Broker: 1, Host: "m1", Spans: spans(VersionSpan{From: 1, Line: "3.9", Patch: "3.9.1"})},
		{Broker: 2, Host: "m1", Spans: spans(VersionSpan{From: 1, Line: "3.9", Patch: "3.9.2"})},
	})
	if !fixes[0].Mixed {
		t.Errorf("two fixes are a mix: %+v", fixes)
	}
	climbed := groupsOf([]BrokerVersions{
		{Broker: 1, Host: "m1", Rack: "dc-a", Spans: spans(VersionSpan{From: 1, To: 10, Line: "3.9"}, VersionSpan{From: 10, Line: "4.0"})},
		{Broker: 2, Host: "m1", Rack: "dc-a", Spans: spans(VersionSpan{From: 1, To: 20, Line: "3.9"}, VersionSpan{From: 20, Line: "4.0"})},
	})
	if !climbed[0].Mixed || climbed[0].Rack != "dc-a" {
		t.Errorf("a machine climbed one broker after the other was mixed, and says its rack: %+v", climbed)
	}
}

// The note « partial » is told only when a broker has no version read at the start of the period: with every broker read before it, nothing is hidden.
func TestVersionsPartialOnlyWhenABrokerIsUnknownAtFrom(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	var all VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions?from=0", &all); code != 200 || len(all.Brokers) < 2 {
		t.Fatalf("%d %+v", code, all)
	}
	if all.Partial {
		t.Errorf("from 0 reads everything, nothing is partial")
	}
	const from = 100 * 24 * 3600 * 1000
	for i, b := range all.Brokers {
		if i == 0 {
			continue // left unread
		}
		if err := r.server.Store().AddRelease(r.ctx, store.BrokerRelease{Cluster: "demo", Broker: b.Broker, From: 100, Line: "3.9", Source: store.ReleaseFromAPIVersions}); err != nil {
			t.Fatal(err)
		}
	}
	var out VersionsOut
	if r.get("/api/v1/clusters/demo/versions?from="+strconv.Itoa(from), &out); !out.Partial {
		t.Errorf("a broker with no version at from: partial expected")
	}
	if err := r.server.Store().AddRelease(r.ctx, store.BrokerRelease{Cluster: "demo", Broker: all.Brokers[0].Broker, From: 100, Line: "3.9", Source: store.ReleaseFromAPIVersions}); err != nil {
		t.Fatal(err)
	}
	out = VersionsOut{}
	if r.get("/api/v1/clusters/demo/versions?from="+strconv.Itoa(from), &out); out.Partial {
		t.Errorf("every broker read at from: no note")
	}
}

// stoppedRig stops the broker 2 of the simulator and reads it again: the map no longer lists it.
func stoppedRig(t *testing.T) (*rig, int64) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
	r.run(6)
	if err := r.sim.StopBroker(2); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4)
	return r, r.clk.Now().UnixMilli()
}

func brokerOf(out VersionsOut, id int32) BrokerVersions {
	for _, b := range out.Brokers {
		if b.Broker == id {
			return b
		}
	}
	return BrokerVersions{}
}

// A broker lost on the map: when its departure is read in the period the stop is dated by it; when it is not read (the period starts
// after the recall) it is away since the start of the period, and the answer says that this date is not the one of the stop (Early).
func TestVersionsLostBrokerStopIsDatedOnlyWhenRead(t *testing.T) {
	r, now := stoppedRig(t)
	var read VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions?from=0", &read); code != 200 {
		t.Fatal(code)
	}
	b := brokerOf(read, 2)
	if !b.Lost || len(b.Stops) == 0 || b.Stops[len(b.Stops)-1].To != 0 || b.Stops[len(b.Stops)-1].Early || b.Stops[len(b.Stops)-1].From == 0 {
		t.Fatalf("departure read: %+v", b)
	}
	if brokerOf(read, 1).Lost {
		t.Errorf("a broker that runs is not lost")
	}
	from := now + 60*24*3600*1000 // the departure is before the recall of this period
	var late VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions?from="+strconv.FormatInt(from, 10), &late); code != 200 {
		t.Fatal(code)
	}
	b = brokerOf(late, 2)
	if !b.Lost || len(b.Stops) != 1 || b.Stops[0] != (VersionStop{From: from, Early: true}) {
		t.Fatalf("departure not read: %+v", b)
	}
}

// The mix is told expected only while a version_upgrade is in progress: not before, not once it ended, not for another kind.
func TestVersionsUpgradeFlagFollowsTheDeclaredOperation(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	flag := func() bool {
		var out VersionsOut
		if code := r.get("/api/v1/clusters/demo/versions?from=0", &out); code != 200 {
			t.Fatal(code)
		}
		return out.Upgrade
	}
	declare := func(kind string) int64 {
		body := opBody("machine", 1, 0)
		body["kind"] = kind
		st, out := r.post("/api/v1/clusters/demo/operations", body)
		if st != http.StatusCreated {
			t.Fatalf("%s: %d %s", kind, st, out)
		}
		var made struct{ ID int64 }
		_ = json.Unmarshal(out, &made)
		r.clk.Advance(time.Second)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
		return made.ID
	}
	end := func(id int64) {
		if st, out := r.post("/api/v1/clusters/demo/operations/"+strconv.FormatInt(id, 10)+"/end", nil); st != http.StatusNoContent {
			t.Fatalf("end: %d %s", st, out)
		}
	}
	if flag() {
		t.Fatal("no operation: no flag")
	}
	other := declare("rolling_restart")
	if flag() {
		t.Errorf("a rolling_restart does not expect the mix")
	}
	end(other)
	up := declare("version_upgrade")
	if !flag() {
		t.Errorf("a version_upgrade in progress expects the mix")
	}
	end(up)
	if flag() {
		t.Errorf("an ended version_upgrade expects nothing")
	}
}

// The route carries the climb, the finalised line and the lines to reach; a past date says nothing of what is to come.
func TestVersionsCarriesTheClimb(t *testing.T) {
	r := rigWith(t, openCluster)
	r.ready()
	topo := r.c.coll.Latest().Topology
	topo.Features = &kafkaclient.Features{Levels: map[string]int16{"metadata.version": 21}, MetadataVersion: "3.9-IV0"}
	now := r.clk.Now().UnixMilli()
	for i, b := range topo.Brokers {
		rels := []store.BrokerRelease{{Cluster: "demo", Broker: b.ID, From: now - 3_600_000, Line: "3.9", Source: "features"}}
		if i < 2 {
			rels = append(rels, store.BrokerRelease{Cluster: "demo", Broker: b.ID, From: now - 60_000*int64(20-i*10), Line: "4.0", Source: "features"})
		}
		for _, rel := range rels {
			if err := r.server.Store().AddRelease(r.ctx, rel); err != nil {
				t.Fatal(err)
			}
		}
	}
	body := opBody("broker", 2, 0)
	body["kind"], body["version"] = "version_upgrade", "4.0"
	if st, out := r.post("/api/v1/clusters/demo/operations", body); st != http.StatusCreated {
		t.Fatalf("%d %s", st, out)
	}
	var out VersionsOut
	if code := r.get("/api/v1/clusters/demo/versions", &out); code != 200 {
		t.Fatalf("%d", code)
	}
	c := out.Climb
	if c == nil || c.State != ClimbGoing || c.From != "3.9" || c.To != "4.0" || len(c.Done) != 2 || len(c.Left) != len(topo.Brokers)-2 ||
		c.Declared == nil || c.Declared.Version != "4.0" || c.Next == nil || c.Next.Ready.Verdict == "" || len(c.Order) != len(c.Left) {
		t.Fatalf("climb: %+v", c)
	}
	if out.Finalized == nil || out.Finalized.Line != "3.9" || out.Finalized.Can != "" || len(out.Nexts) == 0 || out.Nexts[0].Line != "4.0" || len(out.Nexts[0].Brings) == 0 {
		t.Fatalf("lines: %+v", out.KafkaLines)
	}
	var past VersionsOut
	if code := r.get(fmt.Sprintf("/api/v1/clusters/demo/versions?to=%d", r.clk.Now().UnixMilli()), &past); code != 200 {
		t.Fatalf("%d", code)
	}
	if past.Climb == nil || past.Climb.Next != nil || past.Climb.Order != nil || past.Climb.End != 0 || past.Finalized != nil {
		t.Fatalf("past: %+v %+v", past.Climb, past.KafkaLines)
	}
}
