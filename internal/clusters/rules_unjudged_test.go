package clusters

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
)

// Under the readings a trend needs, a lag that rises is not yet told from one that does not.
func TestGrowingLagIsUnmeasuredUntilATrendCanBeTold(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	of := func() judgement {
		return r.c.judged(context.Background(), diag.Input{Topology: r.c.coll.Latest().Topology, Lags: r.c.coll.Live().Lags})["growing_lag"]
	}
	r.run(2)
	if got := of(); !got.Unmeasured || got.Watched >= got.Expected {
		t.Errorf("2 readings: %+v", got)
	}
	r.run(8)
	if got := of(); got.Unmeasured || got.Watched == 0 {
		t.Errorf("10 readings: %+v", got)
	}
}

// One Connect cluster not read, and nothing says that the connectors or the workers are fine.
func TestConnectIsUnmeasuredWhileAClusterIsNotRead(t *testing.T) {
	read := &connectCluster{cfg: config.Connect{Name: "a"}, last: connectReading{tried: true, ok: true, okAt: 1}}
	other := &connectCluster{cfg: config.Connect{Name: "b"}}
	c := &Cluster{connects: []*connectCluster{read, other}}
	of := func() map[string]judgement {
		out := map[string]judgement{}
		c.judgedConnect(out)
		return out
	}
	for _, kind := range []string{"connect_unreachable", "connect_worker_unusable", "connector_failed"} {
		if got := of()[kind]; !got.Unmeasured {
			t.Errorf("not tried, %s: %+v", kind, got)
		}
	}
	other.last = connectReading{tried: true}
	if got := of(); got["connect_unreachable"].Unmeasured || !got["connector_failed"].Unmeasured || !got["connect_worker_unusable"].Unmeasured {
		t.Errorf("tried: %+v", got)
	}
	other.last = connectReading{tried: true, ok: true, okAt: 1}
	for _, kind := range []string{"connect_unreachable", "connect_worker_unusable", "connector_failed"} {
		if got := of()[kind]; got.Unmeasured {
			t.Errorf("all read, %s: %+v", kind, got)
		}
	}
}

// A part of the hosts or of the brokers measured says nothing of the others.
func TestAgentsAreUnmeasuredWhileSomeGiveNothing(t *testing.T) {
	full := map[hostmetrics.Key]float64{{Metric: collector.HostFSUsed, Item: "/"}: 0.5}
	agents := collector.Agents{BrokersOn: true, HostsOn: true,
		Brokers: []collector.BrokerAgent{{AgentState: collector.AgentState{OK: true}, IdleN: collector.IdleSamples}, {}},
		Hosts:   []collector.HostAgent{{AgentState: collector.AgentState{OK: true}, Values: full}, {AgentState: collector.AgentState{OK: true}}},
	}
	out := map[string]judgement{}
	judgedAgents(agents, false, out)
	want := judgement{Watched: 1, Expected: 2, Unmeasured: true}
	for _, kind := range []string{"host_disk_full", "request_threads_saturated"} {
		if out[kind] != want {
			t.Errorf("%s: %+v, want %+v", kind, out[kind], want)
		}
	}
}

// A cause that opens no alert still silences what it explains in the diagnosis: that is not calm.
func TestACutCauseLeavesNothingCalm(t *testing.T) {
	r := rigWith(t, ruleAgentsYAML)
	r.reg.SetAlerts(alerts.New(config.Alerts{Exclude: []string{"broker_lost"}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil))))
	m := &fleetMemo{State: StateOK, Judged: map[string]judgement{"under_min_isr": {Watched: 2}, "growing_lag": {Watched: 2}},
		Issues: []FleetIssue{{Issue: diag.Issue{Kind: "broker_lost", Total: 1}, Class: ClassProblem}}}
	if got := shippedAfter(t, r, m, "under_min_isr"); got.State != ruleUnknown {
		t.Errorf("cluster: %+v", got)
	}

	// For a consumer group, only a cause that names it.
	r.reg.SetAlerts(alerts.New(config.Alerts{Exclude: []string{"group_stuck"}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil))))
	m.Issues = []FleetIssue{{Issue: diag.Issue{Kind: "group_stuck", Items: []diag.Item{{Name: "a"}}}, Class: ClassProblem}}
	m.At = r.c.clk.Now().UnixMilli()
	r.c.fleet.Store(m)
	for group, want := range map[string]string{"a": ruleUnknown, "b": ruleCalm} {
		var out struct {
			Coverage coverageOut `json:"coverage"`
		}
		if status := r.get("/api/v1/clusters/demo/rules?group="+group, &out); status != 200 {
			t.Fatalf("rules: %d", status)
		}
		for _, s := range out.Coverage.Shipped {
			if s.Kind == "growing_lag" && s.State != want {
				t.Errorf("%s: %+v, want %s", group, s, want)
			}
		}
	}
}
