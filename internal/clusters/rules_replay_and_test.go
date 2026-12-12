package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/rules"
)

const peersAndYAML = agentsYAML + `alerts:
  rules:
    - {name: idle-vs-rack, metric: broker.request_handler_idle, op: "<", value: -50, vs: peers, floor: 0.2}
    - {name: idle-and-same, metric: broker.request_handler_idle, op: "<", value: -50, vs: peers, floor: 0.2, and: [{metric: broker.process_cpu, op: ">", value: -1}]}
    - {name: idle-and-never, metric: broker.request_handler_idle, op: "<", value: -50, vs: peers, floor: 0.2, and: [{metric: broker.process_cpu, op: "<", value: 0}]}
    - {name: idle-and-restarts, metric: broker.request_handler_idle, op: "<", value: -50, vs: peers, floor: 0.2, and: [{metric: broker.restarts_24h, op: ">", value: 1}]}
`

// The replay against the rack joins the added conditions too: one that every broker meets leaves the replay as it was,
// one that none meets leaves no episode, and one whose metric keeps no series names that metric and why.
func TestAndReplayPeersJoinsTheAddedConditions(t *testing.T) {
	r := rigRules(t, peersAndYAML)
	for range 130 {
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.Flush(r.ctx)
	got := r.replayed()
	base, same, never, net := got["idle-vs-rack"].Replay, got["idle-and-same"].Replay, got["idle-and-never"].Replay, got["idle-and-restarts"].Replay
	if base.State != replayOK || base.Count != 1 || same.State != replayOK || same.Count != base.Count || same.TotalMs != base.TotalMs {
		t.Errorf("base %+v, same %+v", base, same)
	}
	if never.State != replayOK || never.Count != 0 {
		t.Errorf("never %+v", never)
	}
	if net.State != replayUnreplayable || net.Reason != "journal" || net.Metric != "broker.restarts_24h" {
		t.Errorf("net %+v", net)
	}
}

// A value that is not known for an object is no crossing: broker 1 exceeds the main condition, but has no value for the
// added one, so only broker 2 holds the rule.
func TestAndAnAbsentValueIsNoCrossing(t *testing.T) {
	r, err := rules.Compile(rules.Spec{Name: "x", Metric: "broker.process_cpu", Op: ">", Value: fp(0.4), And: []rules.Condition{{Metric: "broker.network_idle", Op: ">", Value: fp(0.1)}}})
	if err != nil {
		t.Fatal(err)
	}
	main := []rules.Reading{{Object: "1", Value: 0.9}, {Object: "2", Value: 0.9}, {Object: "3", Value: 0.9}}
	got := joinAdded(main, [][]rules.Reading{{{Object: "2", Value: 0.5}, {Object: "3", Value: 0.05}}})
	var held []string
	for _, rd := range got {
		if r.CrossedAll(rd) {
			held = append(held, rd.Object)
		}
	}
	if strings.Join(held, ",") != "2" {
		t.Errorf("held %v", held)
	}
}
