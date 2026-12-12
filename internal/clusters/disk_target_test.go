package clusters

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/placement"
	"koncierge/internal/source"
)

// The objective of filling is read by the cluster it names; the others keep the default of the section, 85 before any setting.
func TestDiskTargetIsSetPerCluster(t *testing.T) {
	r := New([]config.Cluster{{ID: "a"}, {ID: "b"}})
	if r.byID["a"].DiskTarget() != 85 {
		t.Fatalf("before any setting: %d", r.byID["a"].DiskTarget())
	}
	r.SetDiskTarget(config.Alerts{DiskTargets: config.DiskTarget{Default: 75, Clusters: map[string]int{"a": 80}}})
	if a, b := r.byID["a"].DiskTarget(), r.byID["b"].DiskTarget(); a != 80 || b != 75 {
		t.Fatalf("a %d, b %d", a, b)
	}
}

// The problem of the full disk is judged with the objective of the cluster, live, at a past date and in the export frame alike.
func TestTheFullDiskProblemFollowsTheObjective(t *testing.T) {
	r := newRig(t)
	r.run(3)
	topo := *r.c.coll.Latest().Topology
	var ds []source.LogDir
	for _, b := range topo.Brokers {
		ds = append(ds, source.LogDir{Broker: b.ID, Dir: "/d", Total: 100, Usable: 18}) // 82 % used
	}
	topo.LogDirs = ds
	judge := func(live bool) bool {
		v := &view{Live: live, At: topo.At, Topology: &topo, Snapshot: r.c.coll.Latest()}
		issues, err := r.c.issuesOf(r.ctx, v, diag.Input{Topology: &topo})
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range issues {
			if i.Kind == diag.KindDiskFull {
				return true
			}
		}
		return false
	}
	if judge(true) || judge(false) {
		t.Fatal("82 % is under the default objective")
	}
	r.reg.SetDiskTarget(config.Alerts{DiskTargets: config.DiskTarget{Default: 80}})
	if !judge(true) || !judge(false) {
		t.Error("82 % is over an objective of 80, live and at a past date")
	}
}

// A broker that a plan fills over the objective, and under the limit, is warned of and not blocked; the list of the clusters
// serves the objective (85 when nothing is set) and the last reading of the disks.
func TestAPlanWarnsOfTheDisksOverTheObjective(t *testing.T) {
	view := placementView{Brokers: []placement.BrokerBalance{
		{ID: 9, In: 10, DiskPercent: 83}, {ID: 8, In: 10, DiskPercent: 70}, {ID: 7, DiskPercent: 95}, {ID: 6, In: 10, DiskPercent: 91},
	}}
	got := diskOverTarget(view, 80)
	if len(got) != 1 || got[0].Code != "disk_over_target" || got[0].Detail != "9:83:80" {
		t.Fatalf("%+v", got)
	}
	if len(diskOverTarget(view, 85)) != 0 {
		t.Error("85: 83 is under")
	}
	// The alert fires at the objective (disk_full: from it), so the warning of a plan does too.
	if got := diskOverTarget(view, 83); len(got) != 1 || got[0].Detail != "9:83:83" {
		t.Errorf("a disk at the objective: %+v", got)
	}
	for _, n := range moveWarnings(&source.Topology{}, placement.Cluster{}, actionBody{}, view, nil) {
		if n.Code == "disk_over_target" {
			t.Error("the warning is not in moveWarnings")
		}
	}
}

func TestTheListOfTheClustersServesTheObjective(t *testing.T) {
	r := newRig(t)
	var list struct {
		Items []Summary `json:"items"`
	}
	if r.get("/api/v1/clusters", &list); len(list.Items) != 1 || list.Items[0].DiskTarget != 85 || len(list.Items[0].DiskPercents) != 0 {
		t.Fatalf("before a reading: %+v", list.Items)
	}
	r.run(3)
	r.reg.SetDiskTarget(config.Alerts{DiskTargets: config.DiskTarget{Default: 70}})
	r.get("/api/v1/clusters", &list)
	s := list.Items[0]
	if s.DiskTarget != 70 || len(s.DiskPercents) == 0 || s.DiskPercents[0].At == 0 {
		t.Fatalf("after: %+v", s)
	}
}

// halfFull is a source whose disks are all half full, whatever the simulator holds.
type halfFull struct{ source.Source }

func (h halfFull) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := h.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	out := *topo
	out.LogDirs = nil
	for _, b := range topo.Brokers {
		out.LogDirs = append(out.LogDirs, source.LogDir{Broker: b.ID, Dir: "/d", Total: 1 << 40, Usable: 1 << 39})
	}
	return &out, nil
}

// The route of the plan carries the warning: a drain that leaves a receiving broker at or over the objective of its cluster, under
// the limit that blocks it, says so; with the objective out of reach it says nothing.
func TestThePlanRouteCarriesTheDiskOverTarget(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	r.c.src = halfFull{r.c.src}
	r.c.coll.CollectTopology(r.ctx)
	broker := r.topology().Brokers[0].ID
	body := actionBody{Kind: actDrain, Broker: &broker}
	disks := func(p planIn) (over []string) {
		for _, w := range p.Warnings {
			if w.Code == "disk_over_target" {
				over = append(over, w.Detail)
			}
		}
		return over
	}
	r.reg.SetDiskTarget(config.Alerts{DiskTargets: config.DiskTarget{Clusters: map[string]int{"demo": 90}}})
	if got := disks(r.plan(body)); len(got) != 0 {
		t.Fatalf("objective of 90: %v", got)
	}
	r.reg.SetDiskTarget(config.Alerts{DiskTargets: config.DiskTarget{Clusters: map[string]int{"demo": 1}}})
	got := disks(r.plan(body))
	if len(got) == 0 {
		t.Fatalf("objective of 1: no warning, view %+v", r.plan(body).view(t).Brokers)
	}
	if !strings.HasSuffix(got[0], ":1") {
		t.Errorf("the detail does not carry the objective: %v", got)
	}
}
