package clusters

import (
	"context"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/rules"
	"koncierge/internal/source"
)

func TestJudgedBrokersCopiesDisks(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.runAgents(1)
	r.c.satDays.Store(0)
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Host: "a", Rack: "r1"}, {ID: 2, Host: "b", Rack: "r1"}},
		Topics:  []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1, 2}}, {ID: 1, Replicas: []int32{2, 1}}}}},
		LogDirs: []source.LogDir{{Broker: 1, Dir: "/d", Total: 100, Usable: 50}},
	}
	got := r.c.judged(context.Background(), diag.Input{Topology: topo})
	for kind, want := range map[string]judgement{
		"broker_lost":        {Watched: 2},
		"machine_lost":       {}, // one broker by machine
		"rack_lost":          {}, // a single rack
		"exposed_rack":       {},
		"exposed_broker":     {Watched: 1},
		"controller_lost":    {}, // not KRaft
		"partitions_offline": {Watched: 2},
		"disk_full":          {Watched: 1, Expected: 2, Unmeasured: true}, // one disk of two read
		"disk_imbalance":     {Watched: 1, Expected: 2, Unmeasured: true},
		"disk_saturation":    {}, // turned off
		"reassignment":       {Watched: 1},
	} {
		if got[kind] != want {
			t.Errorf("%s: %+v, want %+v", kind, got[kind], want)
		}
	}
	for _, s := range rules.ShippedCatalog() {
		switch s.Family {
		case rules.FamilyBrokers, rules.FamilyReplication, rules.FamilyDisk:
			if _, ok := got[s.Name]; !ok {
				t.Errorf("%s is not judged", s.Name)
			}
		}
	}

	m := &fleetMemo{At: 1, State: StateOK, Judged: got}
	for kind, want := range map[string]string{"rack_lost": ruleIdle, "disk_imbalance": ruleUnmeasured, "broker_lost": ruleCalm} {
		if s := shippedAfter(t, r, m, kind); s.State != want {
			t.Errorf("%s: %+v, want %s", kind, s, want)
		}
	}
	if s := shippedAfter(t, r, m, "broker_lost"); s.Watched != 2 {
		t.Errorf("watched: %+v", s)
	}
}

func TestEveryShippedKindSaysWhenItIsJudged(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.runAgents(1)
	r.run(1) // positions are read
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1, Host: "a"}},
		Topics:  []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0, Replicas: []int32{1}}}}},
		Groups:  []source.Group{{Name: "g", ProtocolType: "consumer"}},
	}
	got := r.c.judged(context.Background(), diag.Input{Topology: topo})
	for _, s := range rules.ShippedCatalog() {
		if _, ok := got[s.Name]; !ok {
			t.Errorf("%s is not judged", s.Name)
		}
	}
	for kind, want := range map[string]judgement{
		"growing_lag":             {Watched: 1, Unmeasured: true}, // no lag read
		"group_stuck":             {Watched: 1, Unmeasured: true},
		"group_coordinator_lost":  {Watched: 1},
		"group_member_lagging":    {}, // no group of the consumer protocol
		"eager_rebalances":        {Watched: 1},
		"brokers_versions_mixed":  {}, // one broker
		"streams_single_copy":     {},
		"connector_failed":        {}, // no Kafka Connect
		"registry_unreachable":    {},
		"metadata_log_unreadable": {},
		"move_paused":             {Watched: 1},
	} {
		if got[kind] != want {
			t.Errorf("%s: %+v, want %+v", kind, got[kind], want)
		}
	}

	// What watches a group says it as the view of the rules does.
	m := &fleetMemo{At: r.c.clk.Now().UnixMilli(), State: StateOK, Judged: got, Issues: []FleetIssue{{Issue: diag.Issue{Kind: "group_rebalancing", Items: []diag.Item{{Name: "g"}}}}}}
	r.c.fleet.Store(m)
	var out struct {
		Coverage coverageOut `json:"coverage"`
	}
	if status := r.get("/api/v1/clusters/demo/rules?group=g", &out); status != 200 {
		t.Fatalf("rules: %d", status)
	}
	states := map[string]coverShipped{}
	for _, s := range out.Coverage.Shipped {
		states[s.Kind] = s
	}
	if s := states["group_member_lagging"]; s.State != ruleCovered || s.CoveredBy != "group_rebalancing" {
		t.Errorf("covered: %+v", s)
	}
	for kind, want := range map[string]string{"growing_lag": ruleUnmeasured, "group_coordinator_lost": ruleCalm} {
		if s := states[kind]; s.State != want {
			t.Errorf("%s: %+v, want %s", kind, s, want)
		}
	}
}
