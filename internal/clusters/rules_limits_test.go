package clusters

import (
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

func limitsByKey(out limitsOut) map[string]limitOut {
	by := map[string]limitOut{}
	for _, l := range out.Limits {
		by[l.Key] = l
	}
	return by
}

// Before any pass of the alerts and any list of the topics, nothing is calm but what reads no pass; the values and
// when a change applies are said, and no world of the partitioning is made.
func TestTheLimitsSayWhatIsNotKnown(t *testing.T) {
	r := newRig(t)
	var out limitsOut
	if status := r.get("/api/v1/rules/limits", &out); status != 200 {
		t.Fatal(status)
	}
	var keys []string
	for _, l := range out.Limits {
		keys = append(keys, l.Key)
		if len(l.Clusters) != 1 || l.Clusters[0].State != ruleUnknown || l.Clusters[0].Objects != 0 {
			t.Errorf("%s: %+v", l.Key, l.Clusters)
		}
		if want := map[bool]string{true: "restart", false: "hot"}[l.Key == "cert_expiring"]; l.Apply != want {
			t.Errorf("%s: apply %s", l.Key, l.Apply)
		}
	}
	want, _ := json.Marshal([]string{"disk_full", "disk_saturation", "cert_expiring", "producer_silent", "future_timestamp", "split_under", "split_over", "abandoned"})
	if got, _ := json.Marshal(keys); string(got) != string(want) || out.Partial {
		t.Errorf("%s partial %v", got, out.Partial)
	}
	by := limitsByKey(out)
	if l := by["disk_full"]; l.Value != 0.85 || l.Default != 0.85 || l.Severe == nil || *l.Severe != 0.95 || l.PastUnit != "broker" || !l.Rings {
		t.Errorf("disk_full: %+v", l)
	}
	if l := by["cert_expiring"]; l.Severe == nil || *l.Severe != 7*86400 || l.Value != 30*86400 {
		t.Errorf("cert_expiring: %+v", l)
	}
	if l := by["split_under"]; l.Value != 5<<20 || l.Rings || l.Extra["under_disk_share"] != 10 {
		t.Errorf("split_under: %+v", l)
	}
	if r.c.partMemo.w != nil {
		t.Error("a world was made")
	}
}

// A problem of the last pass is past, the one it judged is calm, and a rule that is cut and found is past all the same.
func TestTheLimitsFollowTheLastPass(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.run(8)
	eng, _ := r.alerting()
	r.reg.SetAlerts(eng)
	eng.SetShipped([]config.ShippedSetting{{Name: "disk_full", OffIn: []string{"undeclared"}}})
	r.reg.SetDiskTarget(config.Alerts{DiskTargets: config.DiskTarget{Default: 80, Clusters: map[string]int{"demo": 70}}})
	r.c.fleet.Store(&fleetMemo{At: r.clk.Now().UnixMilli(), State: StateOK, Issues: []FleetIssue{{Issue: diagIssue("disk_full", 3), Class: ClassProblem}}})
	var out limitsOut
	if status := r.get("/api/v1/rules/limits", &out); status != 200 {
		t.Fatal(status)
	}
	by := limitsByKey(out)
	full := by["disk_full"]
	if c := full.Clusters[0]; c.State != rulePast || c.Objects != 3 || c.Value == nil || *c.Value != 0.7 || full.Value != 0.8 {
		t.Errorf("disk_full: %v %+v", full.Value, c)
	}
	if c := by["producer_silent"].Clusters[0]; c.State != ruleCalm || c.Value != nil {
		t.Errorf("producer_silent: %+v", c)
	}
}

// The counts of the partitioning are those the list of the topics left, and no longer hold once a threshold moved.
func TestTheLimitsTakeTheSplitFromTheListOfTheTopics(t *testing.T) {
	r := newRig(t)
	r.run(8)
	read := func() (under, over limitCluster) {
		var out limitsOut
		if status := r.get("/api/v1/rules/limits", &out); status != 200 {
			t.Fatal(status)
		}
		by := limitsByKey(out)
		return by["split_under"].Clusters[0], by["split_over"].Clusters[0]
	}
	if status := r.get("/api/v1/clusters/demo/topics", nil); status != 200 {
		t.Fatal(status)
	}
	under, over := read()
	for _, c := range []limitCluster{under, over} {
		if c.State == ruleUnknown || c.At == 0 || (c.State == rulePast) != (c.Objects > 0) {
			t.Errorf("after the list: %+v", c)
		}
	}
	rate := 1.0
	r.reg.SetPartitioning(config.Partitioning{UnderRate: &rate})
	if under, _ := read(); under.State != ruleUnknown || under.At != 0 {
		t.Errorf("other thresholds: %+v", under)
	}
}

// A cluster the person does not see is not listed, and the answer says it is partial.
func TestTheLimitsNameNoHiddenCluster(t *testing.T) {
	r := ruleRig(t)
	r.addLocal("dora", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	var out limitsOut
	if status := r.must("dora", localPassword).fetch("GET", "/api/v1/rules/limits", nil, &out); status != 200 || !out.Partial {
		t.Fatalf("%d %v", status, out.Partial)
	}
	for _, l := range out.Limits {
		if len(l.Clusters) != 1 || l.Clusters[0].ID != "a" {
			t.Errorf("%s: %+v", l.Key, l.Clusters)
		}
	}
}

func diagIssue(kind string, total int) diag.Issue { return diag.Issue{Kind: kind, Total: total} }

// A group that nobody reads is past once its date of reading is old enough; without a date, nothing says.
func TestAbandonedGroupsWithoutADateAreNotJudged(t *testing.T) {
	const now = int64(100 * daySeconds * 1000)
	topo := &source.Topology{Groups: []source.Group{{Name: "old"}, {Name: "new"}, {Name: "blank"}}}
	names, undated := abandonedGroups(topo, nil, map[string]diag.Activity{"old": {ActiveAt: 1}, "new": {ActiveAt: now}}, now, 3)
	if len(names) != 1 || !names["old"] || !undated {
		t.Errorf("%v undated %v", names, undated)
	}
}

// While a topic is not judged nothing is calm, and counts that are no longer fresh say nothing.
func TestTheLimitsSayTheTopicsNotJudged(t *testing.T) {
	r := newRig(t)
	r.run(8)
	read := func() map[string]any {
		var out limitsOut
		if status := r.get("/api/v1/rules/limits", &out); status != 200 {
			t.Fatal(status)
		}
		return asMap(t, limitsByKey(out)["split_under"].Clusters[0])
	}
	if status := r.get("/api/v1/clusters/demo/topics", nil); status != 200 {
		t.Fatal(status)
	}
	split := func(verdict, reason string) *topicSplit {
		s := &topicSplit{Verdict: &partitioning{}}
		s.Verdict.Verdict, s.Verdict.Reason = verdict, reason
		return s
	}
	r.c.partMemo.w.counted(map[string]*topicSplit{"a": split("fine", ""), "b": split("unknown", "no_rate")})
	if c := read(); c["state"] != ruleUnknown || c["unjudged"] != 1.0 {
		t.Errorf("one not judged: %v", c)
	}
	r.c.partMemo.w.counted(map[string]*topicSplit{"a": split("under", ""), "b": split("unknown", "no_rate")})
	if c := read(); c["state"] != rulePast || c["objects"] != 1.0 || c["unjudged"] != 1.0 {
		t.Errorf("one past: %v", c)
	}
	r.clk.Advance(staleAfter + time.Minute)
	if c := read(); c["state"] != ruleUnknown || c["objects"] != nil || c["at"] != nil {
		t.Errorf("old counts: %v", c)
	}
}
