package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// agentsListed is how many agents a line names.
const agentsListed = 5

// checkAgents tries the agents of the metrics of the brokers and of the hosts that the
// cluster declares, one line each in the form of the others: how many answer out of how
// many, which do not and why, and the metrics that were expected and are absent, by name. A
// silent agent fails the check; a missing metric is told in a line "partial" that does not.
// A cluster that declares neither has no line. It says whether all of them answered. The time to
// answer is bounded by the check of the cluster and, for each kind of agent, by the budget of Probe: an
// agent that does not answer in time is silent, it is not an absent one.
func checkAgents(ctx context.Context, c config.Cluster, topo *source.Topology, w io.Writer) bool {
	if c.Metrics == nil && !c.Hosts.ReadsHosts() {
		return true
	}
	start := time.Now()
	a := collector.Probe(ctx, c, topo)
	took := time.Since(start)
	ok := true
	if a.BrokersOn {
		agents := make([]collector.AgentState, len(a.Brokers))
		for i, b := range a.Brokers {
			agents[i] = b.AgentState
		}
		ok = agentLines(w, "broker metrics", "broker", a.Source, agents, took) && ok
	}
	if a.HostsOn {
		agents := make([]collector.AgentState, len(a.Hosts))
		for i, h := range a.Hosts {
			agents[i] = h.AgentState
		}
		ok = agentLines(w, "host metrics", "host", "node_exporter", agents, took) && ok
	}
	return ok
}

// agentLines writes the line of a kind of agent and, when some metrics are absent, a line
// for each that names the agents that lack it. It says whether every agent answered.
func agentLines(w io.Writer, step, noun, source string, agents []collector.AgentState, took time.Duration) bool {
	var silent []string
	missing := map[string][]string{}
	for _, ag := range agents {
		if !ag.OK {
			silent = append(silent, noun+" "+ag.Name+" ("+ag.Error+")")
			continue
		}
		for _, m := range ag.Missing {
			missing[m] = append(missing[m], ag.Name)
		}
	}
	state := kafkaclient.CheckOK
	detail := fmt.Sprintf("%d of %d answer (%s)", len(agents)-len(silent), len(agents), source)
	switch {
	case len(agents) == 0:
		state, detail = kafkaclient.CheckFailed, "no "+noun+" to read in the capture"
	case len(silent) > 0:
		state = kafkaclient.CheckFailed
		detail += "; silent: " + listed(silent)
	}
	fmt.Fprintf(w, "  %-7s %-22s %s (%s)\n", state, step, detail, took.Round(time.Millisecond))
	for _, m := range slices.Sorted(maps.Keys(missing)) {
		who := slices.Clone(missing[m])
		slices.Sort(who)
		fmt.Fprintf(w, "  partial: %s: %s is absent from the answer of %ss %s\n", step, m, noun, listed(who))
	}
	return state == kafkaclient.CheckOK
}

// listed joins the first names of a list, and counts the others.
func listed(names []string) string {
	shown := names[:min(len(names), agentsListed)]
	out := strings.Join(shown, ", ")
	if len(names) > len(shown) {
		out += fmt.Sprintf(" and %d more", len(names)-len(shown))
	}
	return out
}
