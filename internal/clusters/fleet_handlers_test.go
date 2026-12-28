package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// fleetOut is the answer of GET /api/v1/fleet.
type fleetOut struct {
	Items []struct {
		ID, Name, Environment, State, Found, Error string
		Priority                                   int
		Partial                                    bool
		MemoAt                                     int64 `json:"memo_at"`
		FailingSince                               int64 `json:"failing_since"`
		Role                                       auth.Role
		Counts                                     FleetCounts
		Totals                                     struct{ Brokers int }
	}
	Fleet        FleetTotals
	Environments []FleetEnv
	Actions      struct {
		Items []struct {
			Cluster, Level, Kind, ID, Severity string
			Priority, Total                    int
			Unseen, Critical                   bool
			Items                              []struct{ Name string }
		}
		Total int
	}
}

func (f fleetOut) ids() []string {
	var out []string
	for _, it := range f.Items {
		out = append(out, it.ID)
	}
	return out
}

// fleetRig serves clusters of every state: prod-a and prod-b are read (prod-b is a KRaft cluster with the problems of
// its certificates), dev is read and declares no environment, gone cannot be reached after a reading, never was
// reached (an address that nobody answers at, which takes the 15 s of a reading), and waiting has had no pass of the
// alerts yet.
func fleetRig(t *testing.T) *rolesRig {
	t.Helper()
	rr := serveRoles(t, `
auth:
  mode: local
clusters:
  - {id: prod-a, name: Alpha, sim: small, environment: production}
  - {id: prod-b, name: Bravo, sim: kafka4, environment: production}
  - {id: dev, name: Dev kit, sim: small}
  - {id: gone, name: Gone, sim: small, environment: preproduction}
  - {id: never, name: Never joined, bootstrap: ['127.0.0.1:1'], environment: development}
  - {id: waiting, name: Waiting, sim: small, environment: qualification}
`)
	for _, id := range []string{"prod-a", "prod-b", "dev", "gone", "never"} {
		c, _ := rr.reg.Get(id)
		switch id {
		case "gone":
			c.health = func() collector.Health {
				return collector.Health{LastTopologyAt: 9, TopologyError: "dial tcp 10.0.0.1:9092: i/o timeout", LastOffsetsAt: 1}
			}
		}
		if _, _, err := c.liveIssues(rr.t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	rr.addLocal("root", auth.RoleOperator, nil)
	return rr
}

func (rr *rolesRig) fleet(who, query string) fleetOut {
	rr.t.Helper()
	status, body := rr.must(who, localPassword).do("GET", "/api/v1/fleet"+query, nil)
	if status != 200 {
		rr.t.Fatalf("%s %s: %d %s", who, query, status, body)
	}
	var out fleetOut
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		rr.t.Fatalf("%v: %s", err, body)
	}
	return out
}

func TestFleetStatesAndTheDefaultOrder(t *testing.T) {
	rr := fleetRig(t)
	f := rr.fleet("root", "")
	state := map[string]string{}
	for _, it := range f.Items {
		state[it.ID] = it.State
	}
	want := map[string]string{"prod-a": StateOK, "prod-b": StateOK, "dev": StateOK, "gone": StateUnreachable, "never": StateNever, "waiting": StateReading}
	for id, st := range want {
		if state[id] != st {
			t.Errorf("%s: %s, want %s", id, state[id], st)
		}
	}
	// gone and prod-b (the ended certificate of its registry) are red, the one that cannot be seen first; then the others
	// by their level: a cluster never joined is to watch, and comes before one being read, which is not said ill.
	got := f.ids()
	if len(got) != 6 || got[0] != "gone" || got[1] != "prod-b" {
		t.Fatalf("order: %v", got)
	}
	if at := func(id string) int { return slices.Index(got, id) }; at("never") > at("waiting") {
		t.Errorf("a cluster being read comes after the ones to watch: %v", got)
	}
	// an unreachable cluster carries no risk count and says why, from the last known
	for _, it := range f.Items {
		if it.ID == "gone" && (it.Counts != (FleetCounts{}) || it.Error == "" || it.Totals.Brokers == 0) {
			t.Errorf("gone: %+v", it)
		}
		if it.ID == "never" && (it.Counts != (FleetCounts{}) || it.Error == "" || it.Totals.Brokers != 0) {
			t.Errorf("never: %+v", it)
		}
	}
	// the fleet and the environments, whatever the filter
	if f.Fleet.Clusters != 6 || f.Fleet.Unreachable != 1 || f.Fleet.Never != 1 || f.Fleet.Reading != 1 || f.Fleet.Severe < 1 {
		t.Errorf("fleet: %+v", f.Fleet)
	}
	filtered := rr.fleet("root", "?env=production")
	if got := filtered.ids(); len(got) != 2 || filtered.Fleet.Clusters != 6 || len(filtered.Environments) != 5 || filtered.Environments[0].Environment != "production" || filtered.Environments[0].Clusters != 2 {
		t.Errorf("filter: %v %+v", got, filtered.Environments)
	}
	if last := f.Environments[len(f.Environments)-1]; last.Environment != EnvNone || last.Clusters != 1 {
		t.Errorf("not declared: %+v", last)
	}
	if got := rr.fleet("root", "?env=none,development").ids(); len(got) != 2 {
		t.Errorf("none and development: %v", got)
	}
}

func TestFleetOtherOrders(t *testing.T) {
	rr := fleetRig(t)
	for query, want := range map[string][]string{
		"?sort=name": {"prod-a", "prod-b", "dev", "gone", "never", "waiting"},
		// the environment, then the sickest of it (prod-b has the high problem), then the name
		"?sort=env": {"prod-b", "prod-a", "gone", "waiting", "never", "dev"},
	} {
		if got := rr.fleet("root", query).ids(); !equal(got, want) {
			t.Errorf("%s: %v, want %v", query, got, want)
		}
	}
	// by activity: the clusters that were read, the busiest first, then the others by environment
	got := rr.fleet("root", "?sort=activity").ids()
	if len(got) != 6 || got[4] != "waiting" && got[5] != "waiting" {
		t.Errorf("activity: %v", got)
	}
	for _, bad := range []string{"?sort=health", "?env=staging"} {
		if status, _ := rr.must("root", localPassword).do("GET", "/api/v1/fleet"+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
}

// A pass of the alerts that fails leaves the memo as it was, and the list says so: the date of the memo, and since when the
// pass fails; it is cleared by the first pass that goes through.
func TestFleetSaysWhenTheMemoCannotBeMadeAgain(t *testing.T) {
	rr := fleetRig(t)
	find := func() (memoAt, failing int64) {
		for _, it := range rr.fleet("root", "").Items {
			if it.ID == "prod-a" {
				return it.MemoAt, it.FailingSince
			}
		}
		t.Fatal("prod-a is not in the list")
		return
	}
	at, failing := find()
	if at == 0 || failing != 0 {
		t.Fatalf("a fresh memo: at %d, failing %d", at, failing)
	}
	c, _ := rr.reg.Get("prod-a")
	rr.clk.Advance(time.Minute)
	gone, cancel := context.WithCancel(rr.t.Context())
	cancel()
	if _, _, err := c.liveIssues(gone); err == nil {
		t.Fatal("a pass without a history went through")
	}
	if now, failing := find(); now != at || failing == 0 {
		t.Errorf("the memo of %d is shown as fresh: at %d, failing since %d", at, now, failing)
	}
	rr.clk.Advance(time.Minute)
	if _, _, err := c.liveIssues(rr.t.Context()); err != nil {
		t.Fatal(err)
	}
	if now, failing := find(); now <= at || failing != 0 {
		t.Errorf("a pass that goes through makes it fresh again: at %d (was %d), failing since %d", now, at, failing)
	}
}

// The groups in resorption are served three at most, the rest counted; the memo keeps them all (the search reads them).
func TestFleetSummaryServesThreeResorptions(t *testing.T) {
	var s FleetSummary
	for _, g := range []string{"a", "b", "c", "d", "e"} {
		s.Resorbing = append(s.Resorbing, FleetResorption{Group: g})
	}
	got := s.served()
	if len(got.Resorbing) != 3 || got.ResorbingMore != 2 || len(s.Resorbing) != 5 || s.ResorbingMore != 0 {
		t.Errorf("served %d + %d, memo %d + %d", len(got.Resorbing), got.ResorbingMore, len(s.Resorbing), s.ResorbingMore)
	}
	if few := (FleetSummary{Resorbing: s.Resorbing[:3]}).served(); len(few.Resorbing) != 3 || few.ResorbingMore != 0 {
		t.Errorf("three: %d + %d", len(few.Resorbing), few.ResorbingMore)
	}
}

// The share of the leaders away from their preferred replica is the server's: the partitions of the problem over those of the cluster.
func TestFleetLeadersOffIsAShare(t *testing.T) {
	lines := []FleetIssue{{Issue: diag.Issue{Kind: diag.KindLeadersNotPreferred, Counts: diag.Counts{Partitions: 37}}}}
	if got := leadersOffOf(lines, 500); got != 7.4 {
		t.Errorf("37 of 500: %v", got)
	}
	if leadersOffOf(nil, 500) != 0 || leadersOffOf(lines, 0) != 0 {
		t.Error("no problem, or no partition: no share")
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The search is on the server, without case: a cluster is kept by its identity, or by the objects of its problems.
func TestFleetSearch(t *testing.T) {
	rr := fleetRig(t)
	f := rr.fleet("root", "?q=BRAVO")
	if len(f.Items) != 1 || f.Items[0].ID != "prod-b" || f.Items[0].Found != "identity" {
		t.Errorf("by name: %+v", f.Items)
	}
	if got := rr.fleet("root", "?q=preprod").ids(); len(got) != 1 || got[0] != "gone" {
		t.Errorf("by environment: %v", got)
	}
	// a subject of a problem of prod-b only: kept by its lines, and the fleet counts are not those of the search
	var subject string
	c, _ := rr.reg.Get("prod-b")
	for _, is := range c.fleetNow().Issues {
		if len(is.Items) > 0 {
			subject = is.Items[0].Name
			break
		}
	}
	if subject == "" {
		t.Fatal("no object in the problems of prod-b")
	}
	f = rr.fleet("root", "?q="+subject)
	if len(f.Items) == 0 || f.Items[0].Found == "" || f.Fleet.Clusters != 6 {
		t.Errorf("by object %q: %v %+v", subject, f.ids(), f.Fleet)
	}
	if got := rr.fleet("root", "?q=zzz-nothing").ids(); len(got) != 0 {
		t.Errorf("nothing: %v", got)
	}
}

// A caller sees the clusters where it has a role, and counts only them.
func TestFleetOnlyTheClustersOfTheCaller(t *testing.T) {
	rr := fleetRig(t)
	rr.addLocal("lena", auth.RoleNone, map[string]auth.Role{"prod-a": auth.RoleReader, "dev": auth.RoleOperator})
	f := rr.fleet("lena", "")
	if got := f.ids(); len(got) != 2 || f.Fleet.Clusters != 2 {
		t.Fatalf("%v %+v", got, f.Fleet)
	}
	for _, it := range f.Items {
		if (it.ID == "prod-a") != (it.Role == auth.RoleReader) {
			t.Errorf("%s: role %v", it.ID, it.Role)
		}
	}
	if f := rr.fleet("lena", "?q=gone"); len(f.Items) != 0 {
		t.Errorf("a cluster without a role is found by no search: %v", f.ids())
	}
}

// The sickest first: the level, then a lost broker, then a cluster that cannot be seen, then the counts.
func TestSickFollowsTheLevel(t *testing.T) {
	entry := func(id, state, level string, counts FleetCounts, kinds ...string) fleetEntry {
		m := &fleetMemo{}
		for _, k := range kinds {
			m.Issues = append(m.Issues, FleetIssue{Issue: diag.Issue{Kind: k}})
		}
		return fleetEntry{m: m, item: fleetItem{ID: id, Name: id, State: state, Level: diag.Level{State: level}, Counts: counts}}
	}
	list := []fleetEntry{
		entry("ok", StateOK, diag.LevelOK, FleetCounts{Info: 9}),
		entry("reading", StateReading, diag.LevelMute, FleetCounts{}),
		entry("never", StateNever, diag.LevelWarn, FleetCounts{}),
		entry("amber", StateOK, diag.LevelWarn, FleetCounts{Warn: 2}),
		entry("upcoming", StateOK, diag.LevelBad, FleetCounts{Upcoming: 1}),
		entry("severe", StateOK, diag.LevelBad, FleetCounts{Severe: 5}),
		entry("gone", StateUnreachable, diag.LevelBad, FleetCounts{}),
		entry("lost", StateOK, diag.LevelBad, FleetCounts{Severe: 1}, diag.KindBrokerLost),
	}
	sortFleet(list, "")
	var got []string
	for _, e := range list {
		got = append(got, e.item.ID)
	}
	want := []string{"lost", "gone", "severe", "upcoming", "amber", "never", "reading", "ok"}
	if !equal(got, want) {
		t.Errorf("sick: %v, want %v", got, want)
	}
}
