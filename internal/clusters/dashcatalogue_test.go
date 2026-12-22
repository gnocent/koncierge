package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/dashboard"
)

func (r *rig) catalogue(u auth.User, path string) (int, catalogueAnswer) {
	r.t.Helper()
	code, raw, err := r.server.Call(context.Background(), u, "GET", path, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	var a catalogueAnswer
	if code == 200 {
		if err := json.Unmarshal(raw, &a); err != nil {
			r.t.Fatalf("%v: %s", err, raw)
		}
	}
	return code, a
}

func (a catalogueAnswer) measure(name string) (catalogueMeasure, bool) {
	for _, m := range a.Measures {
		if m.Name == name {
			return m, true
		}
	}
	return catalogueMeasure{}, false
}

func TestCatalogueOfAClusterListsEverything(t *testing.T) {
	r := newRig(t)
	r.run(4)
	code, a := r.catalogue(dashAlice, dashPath+"/catalogue")
	if code != 200 {
		t.Fatalf("catalogue: %d", code)
	}
	if len(a.Measures) != len(dashboard.Measures) || len(a.Forms) != len(dashboard.Forms) {
		t.Errorf("%d measures of %d, %d forms of %d", len(a.Measures), len(dashboard.Measures), len(a.Forms), len(dashboard.Forms))
	}
	for _, m := range dashboard.Measures {
		got, ok := a.measure(m.Name)
		if !ok || got.Object != m.Object || got.Family != m.Family || got.Usual != m.Usual || got.Series != m.Series || got.Agent != m.Agent {
			t.Errorf("measure %s: %+v", m.Name, got)
		}
		if m.Agent == "" && !got.Available {
			t.Errorf("measure %s without agent is not available", m.Name)
		}
	}
	counts := map[string]int{}
	for _, o := range a.Objects {
		counts[o.Name] = o.Count
	}
	if len(a.Objects) != 6 || counts["cluster"] != 1 || counts["topic"] == 0 || counts["broker"] == 0 {
		t.Errorf("objects: %+v", a.Objects)
	}
	if a.Limits.Blocks != dashboard.MaxBlocks || a.Limits.Rows != dashboard.MaxRows || len(a.Windows) != len(dashboard.Windows) {
		t.Errorf("limits: %+v %v", a.Limits, a.Windows)
	}
	for _, f := range a.Forms {
		if f.Name == "indicator" && (!f.Sum || f.MaxObjects != 1 || f.Default.W != 3) {
			t.Errorf("indicator: %+v", f)
		}
		if f.Name == "bars" && f.Sum {
			t.Errorf("bars takes no sum")
		}
	}
	// The retention of the sim cluster decides the longest window.
	if want := maxWindowOf(r.c.Cfg.Retention.Aggregates); a.MaxWindow != want {
		t.Errorf("max_window %q, want %q", a.MaxWindow, want)
	}
}

func TestCatalogueMaxWindowFollowsTheRetention(t *testing.T) {
	for keep, want := range map[string]string{"0": "now", "1h": "1h", "30h": "24h", "168h": "7d", "400h": "15d"} {
		d, _ := time.ParseDuration(keep)
		if got := maxWindowOf(d); got != want {
			t.Errorf("%s: %q, want %q", keep, got, want)
		}
	}
}

func TestCatalogueAgentMeasuresAreAvailableWithTheirAgent(t *testing.T) {
	// The catalogue may hold no measure of an agent yet: two stand-ins, taken off at the end.
	saved := dashboard.Measures
	t.Cleanup(func() { dashboard.Measures = saved })
	dashboard.Measures = append(slices.Clone(saved),
		dashboard.Measure{Name: "test_broker_agent", Object: "broker", Agent: dashboard.AgentBroker},
		dashboard.Measure{Name: "test_host_agent", Object: "host", Agent: dashboard.AgentHost})
	without := newRig(t)
	_, a := without.catalogue(dashAlice, dashPath+"/catalogue")
	with := rigWith(t, agentsYAML)
	with.runAgents(2)
	_, b := with.catalogue(dashAlice, dashPath+"/catalogue")
	seen := map[string]bool{}
	for _, m := range dashboard.Measures {
		if m.Agent == "" {
			continue
		}
		seen[m.Agent] = true
		if got, _ := a.measure(m.Name); got.Available {
			t.Errorf("%s is available without agent", m.Name)
		}
		if got, _ := b.measure(m.Name); !got.Available || got.Agent != m.Agent {
			t.Errorf("%s with the agents: %+v", m.Name, got)
		}
	}
	if !seen[dashboard.AgentBroker] || !seen[dashboard.AgentHost] {
		t.Errorf("the catalogue has no measure of each agent: %v", seen)
	}
	var hosts int
	for _, o := range b.Objects {
		if o.Name == "host" {
			hosts = o.Count
		}
	}
	if hosts == 0 {
		t.Errorf("no host counted with the host agent: %+v", b.Objects)
	}
}

func TestCatalogueOnTheGlobalBaseNeedsAVisibleCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden\n    sim: small\n")
	if code, _ := r.catalogue(dashAlice, globalPath+"/catalogue"); code != 400 {
		t.Errorf("without cluster: %d", code)
	}
	if code, _ := r.catalogue(dashAlice, globalPath+"/catalogue?cluster=demo"); code != 200 {
		t.Errorf("visible cluster: %d", code)
	}
	alice := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	if code, _ := r.catalogue(alice, globalPath+"/catalogue?cluster=secret"); code != 404 {
		t.Errorf("hidden cluster: %d", code)
	}
	if code, _ := r.catalogue(alice, globalPath+"/catalogue?cluster=nope"); code != 404 {
		t.Errorf("unknown cluster: %d", code)
	}
}

func (a catalogueAnswer) form(name string) catalogueForm {
	for _, f := range a.Forms {
		if f.Name == name {
			return f
		}
	}
	return catalogueForm{}
}

func TestCatalogueNamesAndReach(t *testing.T) {
	r := newRig(t)
	r.run(4)
	_, a := r.catalogue(dashAlice, dashPath+"/catalogue")
	for _, o := range a.Objects {
		switch o.Name {
		case "broker":
			if o.Count == 0 || len(o.Names) != o.Count || o.Names[0] != "1" {
				t.Errorf("broker names: %+v", o)
			}
		case "cluster":
			if o.Names != nil {
				t.Errorf("cluster names: %+v", o)
			}
		}
	}
	if got := a.form("treemap").Objects; !slices.Equal(got, []string{"topic"}) {
		t.Errorf("treemap objects: %v", got)
	}
	if p := a.form("partitions"); !slices.Equal(p.Objects, []string{"topic"}) || !slices.Equal(p.Windows, []string{"now", "6h", "24h", "72h", "7d", "15d"}) {
		t.Errorf("partitions: %+v", p)
	}
	if c := a.form("calendar"); slices.Contains(c.Windows, "now") || len(c.Windows) == 0 {
		t.Errorf("calendar windows: %v", c.Windows)
	}
}

func TestCatalogueNamesAreLeftOutBeyondTheBound(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
	r.run(2)
	_, a := r.catalogue(dashAlice, dashPath+"/catalogue")
	beyond := false
	for _, o := range a.Objects {
		if o.Count > dashboard.MaxSelection {
			beyond = true
			if o.Names != nil {
				t.Errorf("%s: %d names beyond the bound", o.Name, len(o.Names))
			}
		} else if o.Name != "cluster" && len(o.Names) != o.Count {
			t.Errorf("%s: %d names for %d", o.Name, len(o.Names), o.Count)
		}
	}
	if !beyond {
		t.Errorf("no object beyond the bound: %+v", a.Objects)
	}
}
