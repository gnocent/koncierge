package clusters

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"koncierge/internal/connect"
	"koncierge/internal/source"
)

// The nature of a group: the group of a sink that Connect knows by its settings (consumer.override.group.id) or by its
// name, the group of the workers, a Streams group of the classic protocol (assignor stream) or of KIP-1071.
func TestTheNatureOfAGroup(t *testing.T) {
	override := connect.Connector{Name: "s3-orders", Type: connect.Sink, Config: map[string]string{"consumer.override.group.id": "orders-archiver"}}
	plain := connect.Connector{Name: "warehouse", Type: connect.Sink}
	src := connect.Connector{Name: "db-source", Type: connect.Source}
	// The Connect that does not answer any more: its last reading is kept.
	c := &Cluster{connects: []*connectCluster{
		{last: connectReading{tried: true, ok: true, list: []connect.Connector{override, src}}},
		{last: connectReading{tried: true, err: errors.New("connection refused"), list: []connect.Connector{plain}}},
	}}
	sinks := c.connectSinkGroups()
	for _, tc := range []struct {
		g    source.Group
		want string
	}{
		{source.Group{Name: "orders-archiver"}, natureConnect},
		{source.Group{Name: "connect-s3-orders"}, ""}, // the setting replaced the default name
		{source.Group{Name: "connect-warehouse"}, natureConnect},
		{source.Group{Name: "connect-db-source"}, ""}, // a source has no consumer group
		{source.Group{Name: "connect-cluster", ProtocolType: "connect"}, natureConnect},
		{source.Group{Name: "app-1", Protocol: "stream", ProtocolType: "consumer"}, natureStreams},
		{source.Group{Name: "app-2", Type: "streams"}, natureStreams},
		{source.Group{Name: "plain", Protocol: "range", ProtocolType: "consumer"}, ""},
	} {
		if got := natureOf(&tc.g, sinks); got != tc.want {
			t.Errorf("%s: nature %q, want %q", tc.g.Name, got, tc.want)
		}
	}
	if (&Cluster{}).connectSinkGroups() != nil {
		t.Error("a cluster without Connect has no sink")
	}
}

func TestAStateThatKonciergeDoesNotListIsFilteredAndCountedAsUnknown(t *testing.T) {
	rows := []groupOut{
		{Name: "a", State: "Stable"},
		{Name: "b", State: "Sleepy"},
		{Name: "c", State: "Unknown"},
		{Name: "d", State: "Reconciling"},
		{Name: "e", State: "Empty", Nature: natureConnect},
	}
	run := func(query string) (kept []string, c groupCounts) {
		t.Helper()
		f, err := groupFiltersOf(httptest.NewRequest(http.MethodGet, "/groups?"+query, nil))
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		c = newGroupCounts()
		for i := range rows {
			if f.keep(&rows[i], &c) {
				kept = append(kept, rows[i].Name)
			}
		}
		return kept, c
	}
	if kept, _ := run("state=Unknown"); !slices.Equal(kept, []string{"b", "c"}) {
		t.Errorf("state=Unknown: %v", kept)
	}
	_, c := run("")
	if c.State["Unknown"] != 2 || c.State["Reconciling"] != 1 || c.State["Stable"] != 1 || c.State["Dead"] != 0 || c.State["Sleepy"] != 0 {
		t.Errorf("the states: %v", c.State)
	}
	if _, has := c.State["Assigning"]; has {
		t.Errorf("a state that no group is in appears only beside the five classic ones: %v", c.State)
	}
	for _, s := range []string{"Stable", "PreparingRebalance", "CompletingRebalance", "Empty", "Dead"} {
		if _, has := c.State[s]; !has {
			t.Errorf("the five states of the classic protocol are always there: %v", c.State)
		}
	}
	// A block counts with the others on and its own off.
	kept, c := run("nature=connect&state=Stable")
	if len(kept) != 0 || c.State["Empty"] != 1 || c.Nature[natureApp] != 1 || c.Nature[natureConnect] != 0 {
		t.Errorf("nature=connect&state=Stable: %v %v %v", kept, c.State, c.Nature)
	}
	// A state that is a parameter and not one that Kafka gives is refused, and so is a nature of the other list.
	for _, q := range []string{"state=Sleeping", "nature=kafka", "nature=user"} {
		if _, err := groupFiltersOf(httptest.NewRequest(http.MethodGet, "/groups?"+q, nil)); err == nil {
			t.Errorf("%s must be refused", q)
		}
	}
}

// On the preset retard: the sink of the simulated Connect, the Streams groups and the states that are not Stable.
func TestTheListOfGroupsTellsTheNatureAndKeepsTheRawState(t *testing.T) {
	r, _ := retardRig(t)
	r.c.readConnects(r.ctx, true)
	var l struct {
		Items  []groupOut  `json:"items"`
		Counts groupCounts `json:"counts"`
	}
	if s := r.get("/api/v1/clusters/demo/groups?limit=200", &l); s != 200 {
		t.Fatalf("groups: %d", s)
	}
	by := map[string]groupOut{}
	for _, o := range l.Items {
		by[o.Name] = o
	}
	for name, want := range map[string]string{"connect-warehouse-sink": natureConnect, "orders-enricher-retard": natureStreams, "fraud-streams-kip1071": natureStreams, "ledger-writer": ""} {
		if by[name].Nature != want {
			t.Errorf("%s: nature %q, want %q", name, by[name].Nature, want)
		}
	}
	if by["legacy-importer"].State != "Sleepy" || l.Counts.State["Unknown"] != 1 || l.Counts.State["Assigning"] != 1 || l.Counts.State["Reconciling"] != 1 {
		t.Errorf("states: %q %v", by["legacy-importer"].State, l.Counts.State)
	}
	if l.Counts.Nature[natureConnect] != 1 || l.Counts.Nature[natureStreams] != 2 {
		t.Errorf("natures: %v", l.Counts.Nature)
	}
	var u struct {
		Items []groupOut `json:"items"`
	}
	if r.get("/api/v1/clusters/demo/groups?state=Unknown", &u); len(u.Items) != 1 || u.Items[0].Name != "legacy-importer" || u.Items[0].State != "Sleepy" {
		t.Errorf("state=Unknown: %+v", u.Items)
	}
	if s := r.get("/api/v1/clusters/demo/groups?nature=kafka", nil); s != 400 {
		t.Errorf("nature=kafka: %d", s)
	}
}
