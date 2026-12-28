package clusters

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// A reader is never told the path of the data directory: the lines of the blocks and the next actions are cut as the
// problems of /issues are (withoutPaths).
func TestFleetServesNoPathToAReader(t *testing.T) {
	rr := fleetRig(t)
	c, _ := rr.reg.Get("prod-a")
	free := int64(1 << 20)
	m := *c.fleetNow()
	m.Issues = append(slices.Clone(m.Issues), FleetIssue{Class: ClassProblem, Issue: diag.Issue{ID: "storage", Kind: diag.KindStorageFailed,
		Severity: diag.Severe, Total: 1, Disk: &diag.DiskInfo{Path: "/srv/koncierge", Free: &free}}})
	c.fleet.Store(&m)
	rr.addLocal("lena", auth.RoleNone, map[string]auth.Role{"prod-a": auth.RoleReader})
	rr.addLocal("oscar", auth.RoleNone, map[string]auth.Role{"prod-a": auth.RoleOperator})
	for who, wantPath := range map[string]bool{"lena": false, "oscar": true, "root": true} {
		for _, target := range []string{"/api/v1/fleet/blocks?ids=prod-a", "/api/v1/fleet?q=alpha"} {
			status, body := rr.must(who, localPassword).do("GET", target, nil)
			if status != 200 || !strings.Contains(body, `"storage_failed"`) {
				t.Fatalf("%s %s: %d %.200s", who, target, status, body)
			}
			if got := strings.Contains(body, "/srv/koncierge"); got != wantPath {
				t.Errorf("%s %s: path served %v, want %v", who, target, got, wantPath)
			}
			if !strings.Contains(body, `"free"`) {
				t.Errorf("%s %s: the room left is gone with the path", who, target)
			}
		}
	}
	// the memo itself is shared: the reader's cut did not touch it
	if c.fleetNow().Issues[len(c.fleetNow().Issues)-1].Disk.Path == "" {
		t.Error("the memo lost its path")
	}
}

// The order of the lines: the environment first, then the clusters that Koncierge has lost (unreachable: blind), the marked
// objects, the level (high, to come, medium, low), the cluster and the problem; an environment that is not declared is
// the last. A cluster that was never joined is not blind: its low line takes its place among the low ones.
func TestSortActions(t *testing.T) {
	line := func(cluster string, prio int, level string, id string, unseen, critical bool) FleetAction {
		sev := map[string]string{LevelSevere: diag.Severe, LevelUpcoming: diag.Warn, LevelWarn: diag.Warn, LevelInfo: diag.Info}[level]
		a := FleetAction{Cluster: cluster, Priority: prio, Level: level, Unseen: unseen, Critical: critical, Issue: diag.Issue{ID: id, Severity: sev}}
		if unseen {
			a.Kind = KindClusterUnreachable
		}
		return a
	}
	never := line("never1", 1, LevelWarn, "state:never", true, false)
	never.Kind = KindClusterNever
	deadline := line("p4", 1, LevelUpcoming, "a", false, false)
	deadline.Severity = diag.Severe
	list := []FleetAction{
		deadline,
		line("z-dev", 6, LevelSevere, "a", false, false),
		line("none", 7, LevelSevere, "a", true, false),
		line("p2", 1, LevelInfo, "a", false, false),
		line("p1", 1, LevelWarn, "b", false, false),
		line("p1", 1, LevelWarn, "a", false, false),
		line("p1", 1, LevelUpcoming, "a", false, false),
		line("p3", 1, LevelSevere, "a", false, false),
		line("p1", 1, LevelInfo, "c", false, true),
		line("gone", 1, LevelSevere, "state:unreachable", true, false),
		never,
	}
	sortActions(list)
	var got []string
	for _, a := range list {
		got = append(got, fmt.Sprintf("%s/%s/%s", a.Cluster, a.Level, a.ID))
	}
	want := []string{
		// the high ones of every environment, the deadline included
		"gone/severe/state:unreachable", // not seen: first of the production
		"p3/severe/a", "p4/upcoming/a", "z-dev/severe/a", "none/severe/a",
		"p1/info/c",                                         // marked: before the severities
		"never1/warn/state:never", "p1/warn/a", "p1/warn/b", // never joined: a medium line like another
		"p1/upcoming/a", // a risk after the problems of its severity
		"p2/info/a",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("order:\n got %v\nwant %v", got, want)
	}
}

// The level of a line says a risk to come, not its severity.
func TestLevelOfALine(t *testing.T) {
	for _, tc := range []struct {
		fi   FleetIssue
		want string
	}{
		{FleetIssue{Issue: diag.Issue{Severity: diag.Severe}, Class: ClassProblem}, LevelSevere},
		{FleetIssue{Issue: diag.Issue{Severity: diag.Severe}, Class: ClassRisk}, LevelUpcoming},
		{FleetIssue{Issue: diag.Issue{Severity: diag.Warn}, Class: ClassProblem}, LevelWarn},
		{FleetIssue{Issue: diag.Issue{Severity: diag.Info}, Class: ClassProblem}, LevelInfo},
	} {
		if got := levelOf(tc.fi); got != tc.want {
			t.Errorf("%+v: %s, want %s", tc.fi, got, tc.want)
		}
	}
}

func TestFleetActionsOfTheRoute(t *testing.T) {
	rr := fleetRig(t)
	f := rr.fleet("root", "")
	byCluster := map[string]int{}
	for _, a := range f.Actions.Items {
		byCluster[a.Cluster]++
		if a.Kind == KindClusterUnreachable && (a.Cluster != "gone" || a.Level != LevelSevere || !a.Unseen) {
			t.Errorf("unreachable: %+v", a)
		}
		if a.Kind == KindClusterNever && (a.Cluster != "never" || a.Level != LevelWarn || !a.Unseen) {
			t.Errorf("never: %+v", a)
		}
		if len(a.Items) > actionItems {
			t.Errorf("%s: %d objects", a.ID, len(a.Items))
		}
	}
	if byCluster["gone"] != 1 || byCluster["never"] != 1 || byCluster["waiting"] != 0 || byCluster["prod-b"] == 0 {
		t.Errorf("lines by cluster: %v", byCluster)
	}
	if f.Actions.Total != len(f.Actions.Items) {
		t.Errorf("total %d for %d lines", f.Actions.Total, len(f.Actions.Items))
	}
	// the production first, the cluster that is not declared last
	if a := f.Actions.Items; a[0].Priority != 1 || a[len(a)-1].Priority < a[0].Priority {
		t.Errorf("environments: first %d, last %d", a[0].Priority, a[len(a)-1].Priority)
	}
	// the limit cuts after the order, and the total is the one before
	cut := rr.fleet("root", "?limit=2")
	if len(cut.Actions.Items) != 2 || cut.Actions.Total != f.Actions.Total || cut.Actions.Items[0].ID != f.Actions.Items[0].ID {
		t.Errorf("limit: %d lines of %d", len(cut.Actions.Items), cut.Actions.Total)
	}
	// a search that keeps a cluster by its identity keeps all its lines; by a line, that line only
	if one := rr.fleet("root", "?q=bravo"); len(one.Actions.Items) != byCluster["prod-b"] {
		t.Errorf("by identity: %d lines, want %d", len(one.Actions.Items), byCluster["prod-b"])
	}
}

// An object marked critical takes its problem before the others of its cluster, among the high ones and among the rest.
func TestFleetActionsPutTheMarkedObjectsFirst(t *testing.T) {
	rr := fleetRig(t)
	c, _ := rr.reg.Get("prod-b")
	// the last line of the cluster whose objects are topics or groups
	var target *FleetIssue
	for i := range c.fleetNow().Issues {
		fi := &c.fleetNow().Issues[i]
		if (fi.Class == ClassProblem || fi.Class == ClassRisk) && len(fi.Items) > 0 && diag.ItemsOf(fi.Kind) != "" {
			target = fi
		}
	}
	if target == nil {
		t.Skip("no problem on a topic or a group in this preset")
	}
	kind := store.CriticalTopic
	if diag.ItemsOf(target.Kind) == diag.ItemsGroups {
		kind = store.CriticalGroup
	}
	before := rr.fleet("root", "?env=production&q=bravo")
	if before.Actions.Items[0].Critical {
		t.Fatal("marked before the mark")
	}
	if _, err := rr.st.SetCritical(rr.t.Context(), "prod-b", kind, target.Items[0].Name, "root", true); err != nil {
		t.Fatal(err)
	}
	after := rr.fleet("root", "?env=production&q=bravo")
	// every line that holds the object comes before the first that does not, the high ones apart from the rest
	marked := target.Items[0].Name
	seenPlain := false
	hits := 0
	for i, a := range after.Actions.Items {
		if i > 0 && (a.Severity == diag.Severe) != (after.Actions.Items[i-1].Severity == diag.Severe) {
			seenPlain = false
		}
		holds := false
		for _, it := range a.Items {
			holds = holds || it.Name == marked
		}
		if a.Critical != holds && holds { // the first fifty objects: the line holds it within what it shows
			t.Errorf("%s holds %s and is not marked", a.ID, marked)
		}
		if a.Critical && seenPlain {
			t.Errorf("%s is marked after a line that is not", a.ID)
		}
		seenPlain = seenPlain || !a.Critical
		if a.Critical {
			hits++
		}
	}
	if hits == 0 || !after.Actions.Items[0].Critical {
		t.Errorf("no marked line first: %+v", after.Actions.Items[0])
	}
	rr.addLocal("lena", auth.RoleNone, map[string]auth.Role{"prod-a": auth.RoleReader})
	if f := rr.fleet("lena", ""); len(f.Actions.Items) > 0 && f.Actions.Items[0].Cluster != "prod-a" {
		t.Errorf("lines of a cluster the caller does not see: %v", f.Actions.Items[0].Cluster)
	}
}
