package diag

import (
	"testing"
)

func TestNothingIsWrongWithAgentsThatAnswerAndMeasureWell(t *testing.T) {
	got := AgentIssues(AgentInput{
		Idle:        map[int32]float64{1: 0.9, 2: 0.21, 3: 1},
		Filesystems: []HostFS{{Host: "kafka-a", Mount: "/data", Used: 0.84, Brokers: []int32{1}}},
	})
	if len(got) != 0 {
		t.Errorf("%+v", got)
	}
	if got := AgentIssues(AgentInput{}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestSilentAgentsAreOneProblemOfModerateSeverityWithTheOldestFirst(t *testing.T) {
	got := AgentIssues(AgentInput{
		SilentBrokers: []SilentAgent{
			{Name: "7", Brokers: []int32{7}, Since: 5000, Detail: "late"},
			{Name: "3", Brokers: []int32{3}, Since: 1000, Detail: "http://kafka-a:7071: connection refused"},
			{Name: "9", Brokers: []int32{9}},
		},
		SilentHosts: []SilentAgent{{Name: "kafka-c", Brokers: []int32{9, 10, 11}, Since: 2000, Detail: "x"}},
	})
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	b := got[0]
	if b.ID != KindAgentSilent || b.Kind != KindAgentSilent || b.Severity != Warn || b.Total != 3 || b.Counts.Brokers != 3 {
		t.Errorf("brokers: %+v", b)
	}
	if names := []string{b.Items[0].Name, b.Items[1].Name, b.Items[2].Name}; names[0] != "3" || names[1] != "7" || names[2] != "9" {
		t.Errorf("the longest silence first, the unknown date last: %v", names)
	}
	if b.Since != 1000 || b.Detail != "http://kafka-a:7071: connection refused" || len(b.Focus.Brokers) != 3 {
		t.Errorf("brokers: %+v", b)
	}
	h := got[1]
	if h.ID != KindHostAgentSilent || h.Severity != Warn || h.Total != 1 || h.Focus.Machine != "kafka-c" || len(h.Focus.Brokers) != 3 || h.Since != 2000 {
		t.Errorf("hosts: %+v", h)
	}
	// Teams own nothing here: the agents are the business of the operators.
	if ItemsOf(KindAgentSilent) != "" || ItemsOf(KindHostAgentSilent) != "" || ItemsOf(KindThreadsSaturated) != "" || ItemsOf(KindHostDiskFull) != "" {
		t.Error("an agent is no team's")
	}
}

func TestSaturatedThreadsAreWarnedAtTwentyPercentAndSevereUnderTen(t *testing.T) {
	warn := AgentIssues(AgentInput{Idle: map[int32]float64{1: 0.19, 2: 0.12, 3: 0.5}})
	if len(warn) != 1 || warn[0].Kind != KindThreadsSaturated || warn[0].Severity != Warn || warn[0].Total != 2 {
		t.Fatalf("%+v", warn)
	}
	// The most saturated first, with its idle share in percent.
	if it := warn[0].Items; it[0].Name != "2" || it[0].Value != 12 || it[1].Name != "1" || it[1].Value != 19 {
		t.Errorf("items %+v", it)
	}
	if f := warn[0].Focus.Brokers; len(f) != 2 || f[0] != 1 || f[1] != 2 {
		t.Errorf("focus %v", f)
	}
	severe := AgentIssues(AgentInput{Idle: map[int32]float64{1: 0.19, 2: 0.0999, 3: 0.5}})
	if len(severe) != 1 || severe[0].Severity != Severe {
		t.Errorf("%+v", severe)
	}
	// The edges: 20 % idle is not a problem, 10 % is only a warning.
	if got := AgentIssues(AgentInput{Idle: map[int32]float64{1: 0.2}}); len(got) != 0 {
		t.Errorf("20 %%: %+v", got)
	}
	if got := AgentIssues(AgentInput{Idle: map[int32]float64{1: 0.1}}); len(got) != 1 || got[0].Severity != Warn {
		t.Errorf("10 %%: %+v", got)
	}
}

func TestAFullFileSystemOfAHostIsWarnedAtEightyFiveAndSevereAtNinetyFive(t *testing.T) {
	fs := []HostFS{
		{Host: "kafka-a", Mount: "/data/1", Used: 0.86, Brokers: []int32{1, 2}},
		{Host: "kafka-b", Mount: "/data/1", Used: 0.5, Brokers: []int32{3}},
		{Host: "kafka-a", Mount: "/", Used: 0.9, Brokers: []int32{1, 2}},
	}
	got := AgentIssues(AgentInput{Filesystems: fs})
	if len(got) != 1 || got[0].Kind != KindHostDiskFull || got[0].Severity != Warn || got[0].Total != 2 {
		t.Fatalf("%+v", got)
	}
	if it := got[0].Items; it[0].Name != "kafka-a /" || it[0].Value != 90 || it[1].Name != "kafka-a /data/1" || it[1].Value != 86 {
		t.Errorf("fullest first: %+v", it)
	}
	if got[0].Focus.Machine != "kafka-a" || len(got[0].Focus.Brokers) != 2 {
		t.Errorf("focus %+v", got[0].Focus)
	}
	fs[1].Used = 0.951
	got = AgentIssues(AgentInput{Filesystems: fs})
	if len(got) != 1 || got[0].Severity != Severe || got[0].Focus.Machine != "" || len(got[0].Focus.Brokers) != 3 {
		t.Errorf("%+v", got)
	}
	// Over 85 %, not at 85 %.
	if got := AgentIssues(AgentInput{Filesystems: []HostFS{{Host: "h", Mount: "/", Used: 0.85}}}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestTheListOfAnAgentProblemIsBounded(t *testing.T) {
	var agents []SilentAgent
	for i := range 80 {
		agents = append(agents, SilentAgent{Name: string(rune('a'+i%26)) + string(rune('a'+i/26)), Brokers: []int32{int32(i)}})
	}
	got := AgentIssues(AgentInput{SilentBrokers: agents})
	if len(got[0].Items) != maxItems || got[0].Total != 80 {
		t.Errorf("%d items of %d", len(got[0].Items), got[0].Total)
	}
}

// A file system that holds a log directory is a problem from the objective of its cluster, as the disk of the broker is; the
// others keep 85 %.
func TestAFileSystemOfALogDirTakesTheObjectiveOfTheCluster(t *testing.T) {
	if got := AgentIssues(AgentInput{Filesystems: []HostFS{{Host: "h", Mount: "/data", Used: 0.82}}}); len(got) != 0 {
		t.Errorf("82 %% is not a problem by default: %+v", got)
	}
	if got := AgentIssues(AgentInput{Filesystems: []HostFS{{Host: "h", Mount: "/data", Used: 0.82, Limit: 0.80}}}); len(got) != 1 {
		t.Errorf("82 %% is over an objective of 80 %%: %+v", got)
	}
}

func TestSaturatedNetworkThreadsAreAProblemOfTheirOwn(t *testing.T) {
	// Above the threshold, and the request threads alone: nothing for the network threads.
	if got := AgentIssues(AgentInput{NetIdle: map[int32]float64{1: 0.5, 2: 0.2}}); len(got) != 0 {
		t.Errorf("above 20 %%: %+v", got)
	}
	if got := AgentIssues(AgentInput{Idle: map[int32]float64{1: 0.05}}); len(got) != 1 || got[0].Kind != KindThreadsSaturated {
		t.Errorf("request threads alone: %+v", got)
	}
	// Between 20 and 10 %: a warning, the most saturated first, its idle share in percent.
	warn := AgentIssues(AgentInput{NetIdle: map[int32]float64{1: 0.19, 2: 0.12, 3: 0.5}})
	if len(warn) != 1 || warn[0].Kind != KindNetworkThreadsSaturated || warn[0].ID != KindNetworkThreadsSaturated || warn[0].Severity != Warn || warn[0].Total != 2 {
		t.Fatalf("%+v", warn)
	}
	if it := warn[0].Items; it[0].Name != "2" || it[0].Value != 12 || it[1].Name != "1" || it[1].Value != 19 {
		t.Errorf("items %+v", it)
	}
	if f := warn[0].Focus.Brokers; len(f) != 2 || f[0] != 1 || f[1] != 2 {
		t.Errorf("focus %v", f)
	}
	// Under 10 %: severe; and the two kinds come apart.
	both := AgentIssues(AgentInput{Idle: map[int32]float64{1: 0.5}, NetIdle: map[int32]float64{1: 0.0999}})
	if len(both) != 1 || both[0].Kind != KindNetworkThreadsSaturated || both[0].Severity != Severe {
		t.Errorf("%+v", both)
	}
	// The edges: 20 % idle is not a problem, 10 % is only a warning.
	if got := AgentIssues(AgentInput{NetIdle: map[int32]float64{1: 0.1}}); len(got) != 1 || got[0].Severity != Warn {
		t.Errorf("10 %%: %+v", got)
	}
	if ItemsOf(KindNetworkThreadsSaturated) != "" {
		t.Error("an agent is no team's")
	}
}
