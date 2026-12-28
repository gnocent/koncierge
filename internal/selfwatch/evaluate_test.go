package selfwatch

import (
	"encoding/json"
	"strings"
	"testing"
)

const now = int64(1_000_000_000)

func src(s Source, f func(*SourceInput)) SourceInput {
	in := SourceInput{Source: s, Configured: true, Tried: true, AtMs: now - 5_000, OKAtMs: now - 5_000, EveryMs: 30_000}
	if f != nil {
		f(&in)
	}
	return in
}

func cellOf(t *testing.T, s SourceInput, cl ...func(*ClusterInput)) Cell {
	t.Helper()
	in := ClusterInput{ID: "c", Name: "C", Started: true, Sources: []SourceInput{s}}
	for _, f := range cl {
		f(&in)
	}
	return Evaluate(now, in).Cells[0]
}

func TestEvaluateThresholds(t *testing.T) {
	if got := WarnAfter(15_000, 0); got != 45_000 {
		t.Errorf("warn 15 s: %d", got)
	}
	if got := WarnAfter(5_000, 0); got != 30_000 {
		t.Errorf("the floor of the orange: %d", got)
	}
	if got := BadAfter(30_000); got != 600_000 {
		t.Errorf("red at 20 times: %d", got)
	}
	if got := BadAfter(5_000); got != 300_000 {
		t.Errorf("the floor of the red: %d", got)
	}
	// The slow-down moves the orange, never the red.
	if got := WarnAfter(30_000, 300_000); got != 900_000 {
		t.Errorf("paced warn: %d", got)
	}
	cases := []struct {
		age   int64
		state State
		level Level
	}{{5_000, StateOK, LevelOK}, {89_000, StateOK, LevelOK}, {91_000, StateLate, LevelWarn}, {599_000, StateLate, LevelWarn}, {601_000, StateLate, LevelBad}}
	for _, c := range cases {
		got := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.OKAtMs, s.AtMs = now-c.age, now-c.age }))
		if got.State != c.state || got.Level != c.level || got.AgeMs != c.age {
			t.Errorf("age %d: %+v", c.age, got)
		}
	}
	// Slowed down: an age of 5 minutes is the expected one, not a delay; the pace shows in the cell and is not coloured.
	got := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.OKAtMs, s.AtMs, s.PacedMs = now-250_000, now-250_000, 300_000 }))
	if got.State != StateOK || got.Level != LevelOK || got.PacedMs != 300_000 {
		t.Errorf("slowed down: %+v", got)
	}
}

func TestEvaluateStates(t *testing.T) {
	off := cellOf(t, SourceInput{Source: SrcConnect})
	if off.State != StateOff || off.Level != LevelNone {
		t.Errorf("not configured: %+v", off)
	}
	sim := cellOf(t, src(SrcConnect, func(s *SourceInput) { s.Simulated = true }))
	if sim.State != StateSim || sim.Level != LevelNone {
		t.Errorf("simulated: %+v", sim)
	}
	lost := cellOf(t, src(SrcOffsets, nil), func(c *ClusterInput) { c.Lost = true })
	if lost.State != StateLost || lost.Level != LevelBad {
		t.Errorf("lost: %+v", lost)
	}
	never := cellOf(t, src(SrcAgents, func(s *SourceInput) { s.OKAtMs = 0 }))
	if never.State != StateNever || never.Level != LevelWarn || never.AgeMs != -1 {
		t.Errorf("never joined, annex: %+v", never)
	}
	neverMain := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.OKAtMs, s.Err = 0, "dial tcp: refused" }))
	if neverMain.State != StateNever || neverMain.Level != LevelBad || neverMain.Err == "" {
		t.Errorf("never joined, main: %+v", neverMain)
	}
	waiting := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.OKAtMs, s.Tried = 0, false }))
	if waiting.State != StateNever || waiting.Level != LevelNone {
		t.Errorf("not tried yet: %+v", waiting)
	}
	failing := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.AtMs, s.Err, s.Failures = now-1_000, "timeout", 3 }))
	if failing.State != StateFailing || failing.Level != LevelWarn || failing.Failures != 3 {
		t.Errorf("failing: %+v", failing)
	}
	partial := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.Partial = 2 }))
	if partial.State != StatePartial || partial.Level != LevelWarn || partial.Cause != "" {
		t.Errorf("partial: %+v", partial)
	}
	onDemand := cellOf(t, src(SrcRegistry, func(s *SourceInput) { s.EveryMs, s.OKAtMs = 0, now-86_400_000 }))
	if onDemand.State != StateOK {
		t.Errorf("a source read on demand has no delay: %+v", onDemand)
	}
}

// The three causes are told apart: a broker that does not answer, a source that refuses, a server that is down.
func TestEvaluateThreeDistinctCauses(t *testing.T) {
	mute := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.Muted = []int32{7} }))
	if mute.State != StatePartial || mute.Cause != CauseBrokerMute || len(mute.Muted) != 1 || mute.Muted[0] != 7 {
		t.Errorf("mute broker: %+v", mute)
	}
	denied := cellOf(t, src(SrcMetadata, func(s *SourceInput) {
		s.Refused = RefusedIn([]string{"members: 3 refused: GROUP_AUTHORIZATION_FAILED: Not authorized to access group."})
	}))
	if denied.State != StateDenied || denied.Cause != CauseSourceDenied || denied.Right == nil || denied.Right.String() != "Describe on Group" {
		t.Errorf("denied: %+v", denied)
	}
	if mute.Cause == denied.Cause || mute.Cause == CauseServerDown || denied.Cause == CauseServerDown {
		t.Errorf("the three causes are not distinct: %q %q %q", mute.Cause, denied.Cause, CauseServerDown)
	}
	// A whole source refused (the stream, the log, an agent) names its right too.
	whole := cellOf(t, src(SrcMetaLog, func(s *SourceInput) { s.Denied, s.DeniedRight = true, Right{"ClusterAction", "Cluster"} }))
	if whole.State != StateDenied || whole.Right.String() != "ClusterAction on Cluster" || whole.Level != LevelWarn {
		t.Errorf("source refused: %+v", whole)
	}
}

func TestParseRefused(t *testing.T) {
	cases := map[string]string{
		"members: 3 refused: GROUP_AUTHORIZATION_FAILED: Not authorized to access group.": "Describe on Group",
		"topic configs: 40 refused: TOPIC_AUTHORIZATION_FAILED: x":                        "DescribeConfigs on Topic",
		"broker configs: 2 refused: CLUSTER_AUTHORIZATION_FAILED: x":                      "DescribeConfigs on Cluster",
		"metadata: 4 topics no longer described: not authorized":                          "Describe on Topic",
		"commits: GROUP_AUTHORIZATION_FAILED: x":                                          "Describe on Group",
	}
	for line, want := range cases {
		if r, ok := ParseRefused(line); !ok || r.String() != want {
			t.Errorf("%q: %v %v, want %s", line, r, ok, want)
		}
	}
	for _, line := range []string{"quorum: dial tcp: refused", "reassignments: timeout", "log dirs: broker 3 offline", "no colon"} {
		if r, ok := ParseRefused(line); ok {
			t.Errorf("%q read as a refusal: %v", line, r)
		}
	}
}

func TestJudge(t *testing.T) {
	ok := Evaluate(now, ClusterInput{ID: "a", Name: "A", Started: true, Sources: []SourceInput{src(SrcMetadata, nil), src(SrcOffsets, nil)}})
	if v := Judge([]ClusterHealth{ok}, LevelOK); v.Level != LevelOK {
		t.Errorf("all in time: %+v", v)
	}
	annexBad := Evaluate(now, ClusterInput{ID: "b", Name: "B", Started: true, Sources: []SourceInput{src(SrcMetadata, nil),
		src(SrcAgents, func(s *SourceInput) { s.OKAtMs, s.AtMs = now-900_000, now-900_000 })}})
	if annexBad.Cells[1].Level != LevelBad {
		t.Fatalf("the agents should be red: %+v", annexBad.Cells[1])
	}
	if v := Judge([]ClusterHealth{ok, annexBad}, LevelOK); v.Level != LevelWarn || v.Cluster != "b" || v.Source != SrcAgents {
		t.Errorf("an annex source in red leaves the pastille orange: %+v", v)
	}
	mainBad := Evaluate(now, ClusterInput{ID: "c", Name: "C", Started: true, Sources: []SourceInput{
		src(SrcOffsets, func(s *SourceInput) { s.OKAtMs, s.AtMs = now-900_000, now-900_000 })}})
	if v := Judge([]ClusterHealth{ok, annexBad, mainBad}, LevelOK); v.Level != LevelBad || v.Cluster != "c" {
		t.Errorf("a main source lost: %+v", v)
	}
	if v := Judge([]ClusterHealth{ok}, LevelBad); v.Level != LevelBad || v.Code != "resources" {
		t.Errorf("resources red: %+v", v)
	}
	if v := Judge([]ClusterHealth{ok}, LevelWarn); v.Level != LevelWarn {
		t.Errorf("resources orange: %+v", v)
	}
	if v := Judge(nil, LevelOK); v.Level != LevelOK {
		t.Errorf("no cluster visible: %+v", v)
	}
}

// A cluster that replays its past has a clock of its own: its readings are judged by it, not by the clock of the sampler.
func TestEvaluateUsesTheClockOfTheCluster(t *testing.T) {
	s := src(SrcMetadata, func(s *SourceInput) { s.OKAtMs, s.AtMs = 1_000, 1_000 })
	h := Evaluate(now, ClusterInput{ID: "r", Name: "R", Started: true, NowMs: 6_000, Sources: []SourceInput{s}})
	if c := h.Cells[0]; c.State != StateOK || c.AgeMs != 5_000 {
		t.Errorf("%+v", c)
	}
}

// A refusal does not hide a broker that is mute: the cell is refused, names the right, names the broker too, and lists both causes.
func TestARefusalDoesNotHideAMuteBroker(t *testing.T) {
	c := cellOf(t, src(SrcMetadata, func(s *SourceInput) {
		s.Refused = []Right{{Operation: "Describe", Resource: "Group"}}
		s.Muted = []int32{7}
	}))
	if c.State != StateDenied || c.Right == nil || c.Right.Resource != "Group" {
		t.Errorf("the refusal is lost: %+v", c)
	}
	if len(c.Muted) != 1 || c.Muted[0] != 7 || len(c.Causes) != 2 || c.Causes[0] != CauseSourceDenied || c.Causes[1] != CauseBrokerMute {
		t.Errorf("the mute broker is hidden by the refusal: %+v", c)
	}
	// Alone, each says only its own.
	if m := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.Muted = []int32{7} })); m.State != StatePartial || len(m.Causes) != 1 || m.Causes[0] != CauseBrokerMute {
		t.Errorf("mute alone: %+v", m)
	}
	if d := cellOf(t, src(SrcMetadata, func(s *SourceInput) { s.Refused = []Right{{Operation: "Describe", Resource: "Group"}} })); len(d.Muted) != 0 || len(d.Causes) != 1 {
		t.Errorf("refusal alone: %+v", d)
	}
}

// Figure 7b: for a cluster that was never joined, the sources that do not wait for the cluster are "useless before the connection", with no
// colour; the cluster itself is red, and a source that did read keeps its own state.
func TestAClusterNeverJoinedSaysItsOtherSourcesAreUselessBeforeTheConnection(t *testing.T) {
	never := func(s Source) SourceInput {
		return SourceInput{Source: s, Configured: true, Tried: true, AtMs: now - 5_000, EveryMs: 30_000, Err: "tls: certificate expired"}
	}
	untried := func(s Source) SourceInput { return SourceInput{Source: s, Configured: true, EveryMs: 10_000} }
	h := Evaluate(now, ClusterInput{ID: "m", Name: "M", Started: true, Sources: []SourceInput{
		never(SrcMetadata), never(SrcOffsets), untried(SrcAgents), untried(SrcConnect), untried(SrcRegistry),
		src(SrcMetaLog, func(s *SourceInput) { s.OKAtMs = 0; s.Tried = false }),
	}})
	by := map[Source]Cell{}
	for _, c := range h.Cells {
		by[c.Source] = c
	}
	if by[SrcMetadata].State != StateNever || by[SrcMetadata].Level != LevelBad {
		t.Errorf("metadata: %+v", by[SrcMetadata])
	}
	for _, s := range []Source{SrcAgents, SrcConnect, SrcRegistry} {
		if c := by[s]; c.State != StateBlocked || c.Level != LevelNone {
			t.Errorf("%s: %+v", s, c)
		}
	}
	// A Connect that did answer is not "useless": it has its own state.
	h = Evaluate(now, ClusterInput{ID: "m", Name: "M", Started: true, Sources: []SourceInput{
		never(SrcMetadata), never(SrcOffsets), src(SrcConnect, nil),
	}})
	if c := h.Cells[2]; c.State != StateOK {
		t.Errorf("connect that reads: %+v", c)
	}
	// A cluster that is joined has no such cell.
	h = Evaluate(now, ClusterInput{ID: "m", Name: "M", Started: true, Sources: []SourceInput{src(SrcMetadata, nil), src(SrcOffsets, nil), untried(SrcAgents)}})
	if c := h.Cells[2]; c.State == StateBlocked {
		t.Errorf("a joined cluster: %+v", c)
	}
}

// The agents are listed one by one, for the row of squares.
func TestTheAgentsAreListedOneByOne(t *testing.T) {
	c := cellOf(t, src(SrcAgents, func(s *SourceInput) {
		s.Agents = []AgentDot{{Name: "1", State: AgentOK}, {Name: "2", State: AgentSilent}}
		s.Silent, s.Total = 1, 2
	}))
	if len(c.Agents) != 2 || c.Agents[1].Name != "2" || c.Agents[1].State != AgentSilent {
		t.Errorf("%+v", c)
	}
}

func TestCellsCarryTheirLimits(t *testing.T) {
	h := Evaluate(now, ClusterInput{ID: "a", Sources: []SourceInput{
		src(SrcMetadata, func(s *SourceInput) { s.EveryMs, s.PacedMs = 60_000, 120_000 }),
		src(SrcRegistry, func(s *SourceInput) { s.EveryMs = 0 })}})
	if c := h.Cells[0]; c.WarnAfterMs != 360_000 || c.BadAfterMs != 1_200_000 {
		t.Errorf("%+v", c)
	}
	if b, _ := json.Marshal(h.Cells[1]); strings.Contains(string(b), "after_ms") {
		t.Errorf("a source without rhythm has no limit: %s", b)
	}
}

// The volume filling up is told before a source in orange, after anything in red.
func TestJudgePutsTheVolumeBeforeASourceInOrange(t *testing.T) {
	late := Evaluate(now, ClusterInput{ID: "b", Name: "B", Sources: []SourceInput{
		src(SrcAgents, func(s *SourceInput) { s.OKAtMs, s.AtMs = now-900_000, now-900_000 })}})
	if v := Judge([]ClusterHealth{late}, LevelWarn); v.Level != LevelWarn || v.Code != "resources" {
		t.Errorf("%+v", v)
	}
	lost := Evaluate(now, ClusterInput{ID: "c", Name: "C", Sources: []SourceInput{
		src(SrcOffsets, func(s *SourceInput) { s.OKAtMs, s.AtMs = now-900_000, now-900_000 })}})
	if v := Judge([]ClusterHealth{lost}, LevelWarn); v.Level != LevelBad || v.Cluster != "c" {
		t.Errorf("%+v", v)
	}
}
