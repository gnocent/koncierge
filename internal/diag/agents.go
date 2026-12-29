package diag

import (
	"cmp"
	"slices"
	"strconv"
)

// Kinds of issue about the agents of metrics and what they measure. Their thresholds
// are fixed: free ones are for later.
const (
	// KindAgentSilent: the agent of the metrics of some brokers does not answer.
	KindAgentSilent = "agent_silent"
	// KindHostAgentSilent: the node_exporter of some hosts does not answer.
	KindHostAgentSilent = "host_agent_silent"
	// KindThreadsSaturated: the request handler threads of some brokers are seldom idle.
	KindThreadsSaturated = "request_threads_saturated"
	// KindNetworkThreadsSaturated: the network threads of some brokers are seldom idle.
	KindNetworkThreadsSaturated = "network_threads_saturated"
	// KindHostDiskFull: a file system of a host is nearly full.
	KindHostDiskFull = "host_disk_full"
	// KindHostDiskSaturation: the trend of a file system of a host fills it within the delay
	// of alerts.saturation_days (saturation.go).
	KindHostDiskSaturation = "host_disk_saturation"
)

// Thresholds, in fraction: the idle time of the request handler threads under which a
// broker is a problem, and the use of a file system over which a host is.
const (
	idleWarn       = 0.20
	idleSevere     = 0.10
	hostDiskWarn   = 0.85
	hostDiskSevere = 0.95
)

// SilentAgent is an agent that does not answer.
type SilentAgent struct {
	// Name is the id of the broker, or the name of the host.
	Name string
	// Brokers are the brokers it stands for: itself, or those that run on the host.
	Brokers []int32
	// Since is when it stopped answering (ms), 0 when unknown; Detail why.
	Since  int64
	Detail string
}

// HostFS is the use of a file system of a host, from 0 to 1.
type HostFS struct {
	Host    string
	Mount   string
	Used    float64
	Brokers []int32
	// Limit is the share above which the file system is a problem, 0 for the default: a file system that holds a log directory
	// takes the objective of filling of its cluster, as the broker's disk does.
	Limit float64
}

// warn is the share above which the file system is a problem.
func (f HostFS) warn() float64 {
	if f.Limit > 0 {
		return f.Limit
	}
	return hostDiskWarn
}

// AgentInput is what the problems of the agents are made of: the readings of the last
// moment, none of it history.
type AgentInput struct {
	// SilentBrokers and SilentHosts are the agents that do not answer.
	SilentBrokers []SilentAgent
	SilentHosts   []SilentAgent
	// Idle is the mean of the idle time of the request handler threads of the brokers that
	// have one, from 0 (saturated) to 1 (idle).
	Idle map[int32]float64
	// NetIdle is the same for the network threads.
	NetIdle map[int32]float64
	// Filesystems lists those of the hosts.
	Filesystems []HostFS
	// Fills are the file systems that the trend of the last days fills, with their date,
	// and SaturationDays the delay under which one is a problem; 0: none is.
	Fills          []HostFill
	SaturationDays int
	// KeepObjects asks the problems to keep the names of all their objects (Issue.Objects), as Input.KeepObjects does.
	KeepObjects bool
}

// AgentIssues says what is wrong with the agents of metrics and with what they measure.
func AgentIssues(in AgentInput) []Issue {
	var out []Issue
	if iss, ok := silentIssue(KindAgentSilent, in.SilentBrokers, in.KeepObjects); ok {
		out = append(out, iss)
	}
	if iss, ok := silentIssue(KindHostAgentSilent, in.SilentHosts, in.KeepObjects); ok {
		out = append(out, iss)
	}
	if iss, ok := threadsIssue(KindThreadsSaturated, in.Idle); ok {
		out = append(out, iss)
	}
	if iss, ok := threadsIssue(KindNetworkThreadsSaturated, in.NetIdle); ok {
		out = append(out, iss)
	}
	if iss, ok := hostDiskIssue(in.Filesystems); ok {
		out = append(out, iss)
	}
	if iss, ok := hostSaturationIssue(in); ok {
		out = append(out, iss)
	}
	return out
}

// brokersOf is the union of the brokers of several agents, sorted.
func brokersOf(agents []SilentAgent) []int32 {
	var ids []int32
	for _, a := range agents {
		ids = append(ids, a.Brokers...)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func silentIssue(kind string, agents []SilentAgent, keep bool) (Issue, bool) {
	if len(agents) == 0 {
		return Issue{}, false
	}
	agents = slices.Clone(agents)
	// The longest silence first: it is the oldest trouble.
	slices.SortFunc(agents, func(a, b SilentAgent) int {
		switch {
		case a.Since != b.Since && a.Since != 0 && b.Since != 0:
			return cmp.Compare(a.Since, b.Since)
		case a.Since == 0 && b.Since != 0:
			return 1
		case b.Since == 0 && a.Since != 0:
			return -1
		}
		return cmp.Compare(a.Name, b.Name)
	})
	iss := Issue{ID: kind, Kind: kind, Severity: Warn, Total: len(agents), Detail: agents[0].Detail, Since: agents[0].Since}
	for _, a := range agents[:min(len(agents), maxItems)] {
		iss.Items = append(iss.Items, Item{Name: a.Name})
	}
	if keep {
		for _, a := range agents {
			iss.Objects = append(iss.Objects, a.Name)
		}
		slices.Sort(iss.Objects)
	}
	iss.Focus.Brokers = brokersOf(agents)
	iss.Levels = brokerLevels(LevelWarn, iss.Focus.Brokers)
	if kind != KindAgentSilent { // the agents are hosts: machines
		for _, a := range agents {
			iss.Levels = append(iss.Levels, ObjLevel{ObjMachine, a.Name, LevelWarn})
		}
	}
	if kind == KindAgentSilent {
		iss.Counts.Brokers = len(agents)
	} else if len(agents) == 1 {
		iss.Focus.Machine = agents[0].Name
	}
	return iss, true
}

// threadsIssue is the problem of the threads of a kind (request handler or network): the brokers
// whose mean idle share is under idleWarn.
func threadsIssue(kind string, idle map[int32]float64) (Issue, bool) {
	var items []Item
	var levels []ObjLevel
	severity := Warn
	var ids []int32
	for id, v := range idle {
		if v >= idleWarn {
			continue
		}
		state := LevelWarn
		if v < idleSevere {
			severity, state = Severe, LevelBad
		}
		levels = append(levels, ObjLevel{ObjBroker, strconv.Itoa(int(id)), state})
		items = append(items, Item{Name: strconv.Itoa(int(id)), Value: int64(v*100 + 0.5)})
		ids = append(ids, id)
	}
	if len(items) == 0 {
		return Issue{}, false
	}
	// The most saturated first.
	slices.SortFunc(items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(a.Value, b.Value), cmp.Compare(a.Name, b.Name))
	})
	total := len(items)
	slices.Sort(ids)
	return Issue{ID: kind, Kind: kind, Severity: severity, Levels: levels, Focus: Focus{Brokers: ids},
		Counts: Counts{Brokers: total}, Items: items[:min(total, maxItems)], Total: total}, true
}

// HostDiskWarn is the share above which a file system of a host is a problem.
const HostDiskWarn = hostDiskWarn

// IdleWarn is the idle share of the request handler threads, or of the network threads, under which a broker is a problem.
const IdleWarn = idleWarn

func hostDiskIssue(fs []HostFS) (Issue, bool) {
	var full []HostFS
	severity := Warn
	for _, f := range fs {
		if f.Used <= f.warn() {
			continue
		}
		if f.Used > hostDiskSevere {
			severity = Severe
		}
		full = append(full, f)
	}
	if len(full) == 0 {
		return Issue{}, false
	}
	slices.SortFunc(full, func(a, b HostFS) int {
		return cmp.Or(cmp.Compare(b.Used, a.Used), cmp.Compare(a.Host, b.Host), cmp.Compare(a.Mount, b.Mount))
	})
	iss := Issue{ID: KindHostDiskFull, Kind: KindHostDiskFull, Severity: severity, Total: len(full)}
	var ids []int32
	hosts := map[string]bool{}
	for i, f := range full {
		state := LevelWarn
		if f.Used > hostDiskSevere {
			state = LevelBad
		}
		iss.Levels = append(iss.Levels, hostLevels(f.Host, f.Brokers, state)...)
		if i < maxItems {
			iss.Items = append(iss.Items, Item{Name: f.Host + " " + f.Mount, Value: int64(Percent(f.Used, f.warn(), hostDiskSevere))})
		}
		ids = append(ids, f.Brokers...)
		hosts[f.Host] = true
	}
	slices.Sort(ids)
	iss.Focus.Brokers = slices.Compact(ids)
	if len(hosts) == 1 {
		iss.Focus.Machine = full[0].Host
	}
	return iss, true
}

// hostLevels is the host as a machine and the brokers that run on it, at one state.
func hostLevels(host string, brokers []int32, state string) []ObjLevel {
	if state == "" {
		return nil
	}
	return append([]ObjLevel{{ObjMachine, host, state}}, brokerLevels(state, brokers)...)
}
