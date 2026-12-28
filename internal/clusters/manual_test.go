package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsets"
)

// The preset manual plays consumers that assign their partitions themselves: Kafka sees them Empty, and
// only their commits say whether they run. From the collection to the API, one judgement.
func TestConsumersThatAssignTheirPartitionsAreJudgedByTheirCommits(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    actions: {enabled: true}\n")
	r.run(50) // 12 minutes: nightly-export stopped at 3, its last advance is over 5 minutes old

	var list struct {
		Items []groupOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups", &list); status != 200 {
		t.Fatalf("groups: %d", status)
	}
	by := map[string]groupOut{}
	for _, g := range list.Items {
		by[g.Name] = g
	}
	for _, c := range []struct {
		group, active string
		discernible   bool
	}{
		{"ledger-sink", diag.ActivityActive, true},
		{"nightly-export", diag.ActivityInactive, false},
		{"fraud-feed", diag.ActivityActive, true},
		{"legacy-loader", diag.ActivityUnknown, false},
	} {
		g := by[c.group]
		if g.Coordination != diag.CoordManual || g.Active != c.active || g.Members != 0 {
			t.Errorf("%s: %+v", c.group, g.Judgement)
		}
		if g.Active != "" && g.ActiveSource != diag.SourceCaptures {
			t.Errorf("%s: judged on %q, the simulated cluster plays no stream here", c.group, g.ActiveSource)
		}
		if g.Indiscernible == c.discernible {
			t.Errorf("%s: indiscernible = %v", c.group, g.Indiscernible)
		}
	}
	if a := by["ledger-sink"]; a.LastAdvance == 0 || a.Health == diag.StateBad {
		t.Errorf("an active group is read: %+v", a)
	}
	if b := by["billing"]; b.Coordination != "" || b.Active != "" || b.Indiscernible {
		t.Errorf("a coordinated group says nothing of it: %+v", b.Judgement)
	}
	// Stopped, a group is judged on the age of its oldest message not read, as a slow one is: past five minutes, it is to treat.
	if by["nightly-export"].Health != diag.StateBad || by["legacy-loader"].Health != diag.StateBad {
		t.Errorf("a manual group that is not active, with a lag, is judged on its oldest message not read: %+v %+v", by["nightly-export"], by["legacy-loader"])
	}

	// The problem list: stopped with lag for the two, not for the two that commit.
	var is struct {
		Items []diag.Issue `json:"items"`
	}
	r.get("/api/v1/clusters/demo/issues", &is)
	stopped := map[string]bool{}
	for _, iss := range is.Items {
		if iss.Kind == diag.KindStoppedWithLag {
			for _, it := range iss.Items {
				stopped[it.Name] = true
			}
		}
	}
	if !stopped["nightly-export"] || !stopped["legacy-loader"] || stopped["ledger-sink"] || stopped["fraud-feed"] {
		t.Errorf("stopped with lag: %v", stopped)
	}

	// The page of the group carries the same, and an active group keeps its read rate.
	var page struct {
		Summary  groupOut          `json:"summary"`
		Readings []diag.GroupTopic `json:"readings"`
	}
	r.get("/api/v1/clusters/demo/groups/ledger-sink", &page)
	if page.Summary.Active != diag.ActivityActive || len(page.Readings) != 1 || page.Readings[0].Rate <= 0 || page.Readings[0].Health == diag.StateBad {
		t.Errorf("page of ledger-sink: %+v readings %+v", page.Summary.Judgement, page.Readings)
	}

	// A partition that it no longer commits falls behind while the group reads the others.
	var partial struct {
		Positions []positionOut `json:"positions"`
	}
	r.get("/api/v1/clusters/demo/groups/fraud-feed", &partial)
	var frozen, others int64
	for _, p := range partial.Positions {
		if p.Lag == nil {
			continue
		}
		if p.Partition == 4 {
			frozen = *p.Lag
		} else {
			others = max(others, *p.Lag)
		}
	}
	if frozen < 5*max(others, 100) {
		t.Errorf("fraud-feed: partition 4 is %d behind, the others at most %d", frozen, others)
	}

	// The readers of a topic too.
	var readers struct {
		Items []diag.TopicReader `json:"items"`
	}
	r.get("/api/v1/clusters/demo/topics/exports.requests/groups", &readers)
	if len(readers.Items) != 1 || readers.Items[0].Active != diag.ActivityInactive || readers.Items[0].Health != diag.StateBad {
		t.Errorf("readers of exports.requests: %+v", readers.Items)
	}

	// An action that writes the positions of a group that still reads warns, and does not block.
	if p := r.plan(actionBody{Kind: actOffsetsReset, Group: "ledger-sink", To: "latest"}); !p.warns("group_reads_still") || p.blockedBy("group_active") {
		t.Errorf("reset of an active manual group: %+v %+v", p.Warnings, p.Blockers)
	}
	if p := r.plan(actionBody{Kind: actOffsetsReset, Group: "nightly-export", To: "latest"}); p.warns("group_reads_still") {
		t.Errorf("reset of an inactive one: %+v", p.Warnings)
	}
	if p := r.plan(actionBody{Kind: actOffsetsDelete, Group: "ledger-sink"}); !p.warns("group_reads_still") {
		t.Errorf("delete: %+v", p.Warnings)
	}
}

// With the stream of __consumer_offsets played, it is the stream that judges: every commit, not a
// reading every 15 s, so that nothing is indiscernible; a group that has not committed since the stream
// began is unknown.
func TestTheStreamJudgesTheConsumersThatAssignTheirPartitions(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    collect: {consumer_offsets: true}\n")
	r.run(50)
	var list struct {
		Items []groupOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/groups", &list); status != 200 {
		t.Fatalf("groups: %d", status)
	}
	by := map[string]groupOut{}
	for _, g := range list.Items {
		by[g.Name] = g
	}
	for group, want := range map[string]string{"ledger-sink": diag.ActivityActive, "fraud-feed": diag.ActivityActive, "nightly-export": diag.ActivityInactive, "legacy-loader": diag.ActivityUnknown} {
		g := by[group]
		if g.Active != want || g.ActiveSource != diag.SourceStream || g.Indiscernible {
			t.Errorf("%s: %+v, want %s from the stream", group, g.Judgement, want)
		}
	}
}

// The page of a topic read by a group judges it as the others do: a manual group that commits is not
// stopped, one that no longer commits is, a coordinated group says nothing of it.
func TestTheCrossingOfAManualGroupCarriesItsJudgement(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(50)
	type crossing struct {
		Members int `json:"members"`
		diag.Judgement
		Reading *diag.GroupTopic `json:"reading"`
	}
	get := func(path string) crossing {
		t.Helper()
		var c crossing
		if status := r.get("/api/v1/clusters/demo/groups/"+path, &c); status != 200 {
			t.Fatalf("GET %s: %d", path, status)
		}
		return c
	}
	if c := get("ledger-sink/topics/ledger.entries"); c.Coordination != diag.CoordManual || c.Active != diag.ActivityActive || c.Members != 0 || c.Reading == nil || c.Reading.Health == diag.StateBad {
		t.Errorf("ledger-sink: %+v reading %+v", c.Judgement, c.Reading)
	}
	if c := get("nightly-export/topics/exports.requests"); c.Coordination != diag.CoordManual || c.Active != diag.ActivityInactive || !c.Indiscernible || c.Reading == nil || c.Reading.Health != diag.StateBad {
		t.Errorf("nightly-export: %+v reading %+v", c.Judgement, c.Reading)
	}
	if c := get("legacy-loader/topics/payments"); c.Active != diag.ActivityUnknown {
		t.Errorf("legacy-loader: %+v", c.Judgement)
	}
	if c := get("billing/topics/orders"); c.Judgement != (diag.Judgement{}) {
		t.Errorf("a coordinated group says nothing of it: %+v", c.Judgement)
	}
	// At a date, the group is marked and not judged.
	if c := get(fmt.Sprintf("ledger-sink/topics/ledger.entries?at=%d", t0.Add(8*time.Minute).UnixMilli())); c.Coordination != diag.CoordManual || c.Active != "" {
		t.Errorf("ledger-sink at a date: %+v", c.Judgement)
	}
}

// A reset forward executed by Koncierge on a manual group that stopped is no sign that it runs: the
// group stays unknown, and its problem stays, whatever the advances it had before it stopped.
func TestAResetByKonciergeDoesNotMakeAStoppedManualGroupActive(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    actions: {enabled: true}\n")
	r.run(50) // nightly-export stopped at 3 minutes: inactive
	judged := func() (string, bool) {
		var list struct {
			Items []groupOut `json:"items"`
		}
		r.get("/api/v1/clusters/demo/groups", &list)
		for _, g := range list.Items {
			if g.Name == "nightly-export" {
				var is struct {
					Items []diag.Issue `json:"items"`
				}
				r.get("/api/v1/clusters/demo/issues", &is)
				for _, iss := range is.Items {
					if iss.Kind == diag.KindStoppedWithLag {
						for _, it := range iss.Items {
							if it.Name == g.Name {
								return g.Active, true
							}
						}
					}
				}
				return g.Active, false
			}
		}
		r.t.Fatal("no nightly-export")
		return "", false
	}
	if a, stopped := judged(); a != diag.ActivityInactive || !stopped {
		t.Fatalf("before: %s, stopped with lag %v", a, stopped)
	}
	r.apply(actionBody{Kind: actOffsetsReset, Group: "nightly-export", To: "latest"})
	r.run(8) // two minutes: the topic grows, the group has a lag again
	if a, stopped := judged(); a != diag.ActivityUnknown || !stopped {
		t.Errorf("after the reset: %s, stopped with lag %v", a, stopped)
	}
}

// An action that fails before it wrote anything moved no position: the manual group that runs is
// still judged by its own commits, not forgotten as if Koncierge had reset it.
func TestAnActionThatWroteNothingForgetsNoAdvance(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    actions: {enabled: true}\n")
	r.run(50)
	active := func() string {
		var list struct {
			Items []groupOut `json:"items"`
		}
		r.get("/api/v1/clusters/demo/groups", &list)
		for _, g := range list.Items {
			if g.Name == "ledger-sink" {
				return g.Active
			}
		}
		r.t.Fatal("no ledger-sink")
		return ""
	}
	if a := active(); a != diag.ActivityActive {
		t.Fatalf("before: %s", a)
	}
	r.c.src = refusingCommit{r.c.src, "ledger-sink"}
	body := actionBody{Kind: actOffsetsReset, Group: "ledger-sink", To: "latest"}
	p := r.plan(body)
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status != 502 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if a := active(); a != diag.ActivityActive {
		t.Errorf("nothing was written, the group still runs: %s", a)
	}
}

// writeRecorder gives, of a write that failed halfway, the groups it did write.
func TestAWriteThatFailedHalfwayNamesTheGroupsWritten(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	before := r.commitsOf("analytics")
	changes := []offsets.Change{
		{Group: "analytics", Topic: "orders", Partition: 0, Old: before["orders"][0], New: before["orders"][0] + 1},
		{Group: "stuck", Topic: "orders", Partition: 0, Old: offsets.None, New: 1},
	}
	rec := &writeRecorder{Source: refusingCommit{r.c.src, "stuck"}}
	if err := applyOffsets(r.ctx, rec, changes); err == nil {
		t.Fatal("the failure did not come back")
	}
	if !slices.Equal(rec.groups, []string{"analytics"}) {
		t.Errorf("written: %v", rec.groups)
	}
}

// The collector is told of each group whose write begins, the one that failed included and once: its rewinds wait for
// the audit entry of the action, which comes after the last write (collector.WritingOffsets).
func TestAWriteTellsTheCollectorOfEachGroupItBeginsOnce(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(2)
	before := r.commitsOf("analytics")
	changes := []offsets.Change{
		{Group: "analytics", Topic: "orders", Partition: 0, Old: before["orders"][0], New: before["orders"][0] + 1},
		{Group: "analytics", Topic: "orders", Partition: 1, Old: before["orders"][1], New: before["orders"][1] + 1},
		{Group: "stuck", Topic: "orders", Partition: 0, Old: offsets.None, New: 1},
	}
	var began []string
	rec := &writeRecorder{Source: refusingCommit{r.c.src, "stuck"}, began: func(g string) { began = append(began, g) }}
	if err := applyOffsets(r.ctx, rec, changes); err == nil {
		t.Fatal("the failure did not come back")
	}
	if !slices.Equal(began, []string{"analytics", "stuck"}) || !slices.Equal(rec.attempted, began) {
		t.Errorf("begun: %v, attempted %v, want analytics then stuck, once each", began, rec.attempted)
	}
}
