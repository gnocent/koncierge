package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// An alert of the lag says, for each group it names, what the live problem says: the slope, the time to empty, and what coincides.
func TestAlertListCarriesTheLagOfItsObjects(t *testing.T) {
	r, groups := retardRig(t)
	r.get("/api/v1/clusters/demo/groups", nil) // the pass of the usual values
	r.c.bgWG.Wait()
	r.reg.FillFleet(r.ctx) // the memo of the fleet, which the list of the alerts reads
	st := r.server.Store()
	put := func(id, kind string, items ...string) {
		a := store.Alert{Cluster: "demo", ID: id, Kind: kind, Severity: "warn", Subject: id, Items: items, Total: len(items), Since: 1}
		if err := st.PutAlert(r.ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	// ledger-writer rises (growing_lag); gone-group is no longer in the problem; notifier is not in the problem either.
	put("growing", diag.KindGrowingLag, "ledger-writer", "gone-group", "notifier")
	put("machine", "machine_lost", "kafka-a")
	var out struct {
		Items []struct {
			ID  string           `json:"id"`
			Lag []alertLagObject `json:"lag"`
		} `json:"items"`
	}
	if s := r.get("/api/v1/alerts?cluster=demo", &out); s != 200 {
		t.Fatal(s)
	}
	byID := map[string][]alertLagObject{}
	for _, a := range out.Items {
		byID[a.ID] = a.Lag
	}
	if len(byID["machine"]) != 0 {
		t.Errorf("an alert that is not of the lag has no lag: %+v", byID["machine"])
	}
	lag := byID["growing"]
	if len(lag) != 1 || lag[0].Name != "ledger-writer" || lag[0].Trend != diag.TrendRising || lag[0].NetPct == nil || *lag[0].NetPct <= 0 {
		t.Fatalf("growing_lag: %+v (the listed group is %+v)", lag, groups["ledger-writer"].CatchUp)
	}
	// A series of a few minutes: no habit, and the reason says it, never a guess.
	if c := lag[0].LagContext; c == nil || (c.UsualMissing == "" && c.Burst == nil && c.Slow == nil && !c.BurstFromSilence) {
		t.Logf("lag_context: %+v", c)
	}
}

// The list of the alerts reads the memo of the fleet: it makes no diagnosis, so it does not step the follow of the thresholds.
func TestAlertListDoesNotAdvanceTheFollowOfTheRules(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n    connect: [{name: main, sim: true}]\nalerts:\n  rules:\n"+
		"    - {name: busy, metric: group.lag_messages, op: \">\", value: 0, for: 3m}\n")
	r.run(12)
	r.get("/api/v1/clusters/demo/groups", nil)
	r.c.bgWG.Wait()
	r.reg.FillFleet(r.ctx) // the pass of the alerts: it steps the follow once, the rule has held for nothing yet
	set := r.c.rules.Load()
	if set == nil || len(set.rules) != 1 {
		t.Fatal("the rule is not followed")
	}
	standing := func() int { n, _ := set.track.Standing(set.rules[0]); return n }
	if standing() != 0 {
		t.Fatalf("the rule has not held for 3 minutes yet: %d", standing())
	}
	if err := r.server.Store().PutAlert(r.ctx, store.Alert{Cluster: "demo", ID: "g", Kind: diag.KindGrowingLag, Severity: "warn", Subject: "g", Items: []string{"ledger-writer"}, Total: 1, Since: 1}); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(4 * time.Minute)
	for range 3 {
		if s := r.get("/api/v1/alerts?cluster=demo", nil); s != 200 {
			t.Fatal(s)
		}
	}
	if standing() != 0 {
		t.Errorf("a route of reading stepped the follow of the rules: %d objects in", standing())
	}
	// The pass of the alerts does, and it is what this test would not see otherwise.
	r.c.ruleIssues(&view{Live: true, At: r.c.coll.Latest().Topology.At, Topology: r.c.coll.Latest().Topology, Snapshot: r.c.coll.Latest()}, mustInput(t, r))
	// The measure is the old one, which a step does not count as lasting: the control sees the object kept, not in.
	if set.track.Size(set.rules[0]) == 0 {
		t.Error("the control does not see a step: the test proves nothing")
	}
}

func mustInput(t *testing.T, r *rig) diag.Input {
	t.Helper()
	snap := r.c.coll.Latest()
	in, err := r.c.input(r.ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestAlertListOfAClusterWithoutAReadingSaysNothingOfTheLag(t *testing.T) {
	r := newRig(t)
	if err := r.server.Store().PutAlert(r.ctx, store.Alert{Cluster: "demo", ID: "g", Kind: diag.KindGrowingLag, Severity: "warn", Items: []string{"x"}, Total: 1, Since: 1}); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Items []struct {
			Lag []alertLagObject `json:"lag"`
		} `json:"items"`
	}
	if s := r.get("/api/v1/alerts?cluster=demo", &out); s != 200 || len(out.Items) != 1 || len(out.Items[0].Lag) != 0 {
		t.Errorf("%d %+v", s, out)
	}
}

// The hour a group empties at counts from the reading of the offsets that its figures stand on, and a group that nothing reads is said
// stopped: the problems of the lag carry both.
func TestTheProblemsOfTheLagSayTheHourTheyEmptyAtAndWhenNothingReads(t *testing.T) {
	r, _ := retardRig(t)
	snap := r.c.coll.Latest()
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	in, err := r.c.input(r.ctx, v)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := r.c.issuesOf(r.ctx, v, in)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Offsets == nil {
		t.Fatal("no offsets")
	}
	var drains, stopped int
	for _, is := range issues {
		if !isLagKind(is.Kind) {
			continue
		}
		for _, it := range is.Items {
			if it.DrainMs > 0 {
				drains++
				if it.DrainAt != snap.Offsets.At+it.DrainMs {
					t.Errorf("%s %s: drain_at %d, the reading of the offsets %d plus %d", is.Kind, it.Name, it.DrainAt, snap.Offsets.At, it.DrainMs)
				}
			} else if it.DrainAt != 0 {
				t.Errorf("%s %s: an hour without a time", is.Kind, it.Name)
			}
			if it.Stopped {
				stopped++
			}
		}
	}
	// The preset has no problem that drains: the hour is also proved on objects made for it, live and at a date.
	made := []diag.Issue{{Kind: diag.KindRetentionRisk, Items: []diag.Item{{Name: "a", DrainMs: 300_000}, {Name: "b"}}}, {Kind: "machine_lost", Items: []diag.Item{{Name: "c", DrainMs: 1000}}}}
	drainHours(v, made)
	if got := made[0].Items[0].DrainAt; got != snap.Offsets.At+300_000 || made[0].Items[1].DrainAt != 0 || made[1].Items[0].DrainAt != 0 {
		t.Errorf("live: %+v", made)
	}
	dated := []diag.Issue{{Kind: diag.KindGrowingLag, Items: []diag.Item{{Name: "a", DrainMs: 60_000}}}}
	drainHours(&view{At: 5_000_000}, dated)
	if dated[0].Items[0].DrainAt != 5_060_000 {
		t.Errorf("at a date, the date of the view: %+v", dated)
	}
	t.Logf("%d objects with an hour, %d stopped", drains, stopped)
	if stopped == 0 {
		t.Error("the preset has a group that nobody reads, the problems of the lag must say it")
	}
}
