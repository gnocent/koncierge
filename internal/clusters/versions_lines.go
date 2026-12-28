package clusters

import (
	"context"
	"encoding/json"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// FinalizedLine is the line the metadata are finalised on; Can is the one they can be finalised on: the oldest of the
// brokers, when all are read and running and it is newer.
type FinalizedLine struct {
	Line      string `json:"line"`
	LevelName string `json:"level_name"`
	Can       string `json:"can,omitempty"`
}

// NextLine is a line that can be reached in one step, with what it comes with.
type NextLine struct {
	Line   string              `json:"line"`
	Brings []diag.KafkaFeature `json:"brings,omitempty"`
	Latest bool                `json:"latest,omitempty"`
	URL    string              `json:"url"`
}

// KafkaLines is what Kafka says of this cluster's lines: Opens and Back are of finalising on Finalized.Can.
type KafkaLines struct {
	Finalized *FinalizedLine      `json:"finalized,omitempty"`
	Opens     []diag.KafkaFeature `json:"opens,omitempty"`
	Back      *bool               `json:"back,omitempty"`
	Nexts     []NextLine          `json:"nexts,omitempty"`
	NextsWhy  string              `json:"nexts_why,omitempty"`
}

// kafkaLinesOf reads them from the capture and the version last read of each broker (pure). The finalised level is not
// kept with the history: it is not told of a past date.
func kafkaLinesOf(t *source.Topology, brokers []BrokerVersions, past bool) KafkaLines {
	var out KafkaLines
	var lines []string
	for _, b := range brokers {
		if v := lastVersion(b); v != "" {
			lines = append(lines, diag.LineOfVersion(v))
		}
	}
	oldest := ""
	if len(lines) > 0 {
		oldest = slices.MinFunc(lines, diag.CompareVersions)
	}
	allRead := len(lines) == len(brokers) && !slices.ContainsFunc(brokers, away)
	if f := t.Features; !past && f != nil && f.MetadataVersion != "" {
		line := diag.LineOfVersion(f.MetadataVersion)
		out.Finalized = &FinalizedLine{Line: line, LevelName: f.MetadataVersion}
		if allRead && oldest != "" && diag.CompareVersions(oldest, line) > 0 {
			out.Finalized.Can = oldest
			if path, ok := diag.KafkaPath(line, oldest); ok {
				out.Opens, out.Back = path.Opens, path.Back
			}
		}
		// A step needs the software and the metadata both recent enough.
		if oldest != "" && diag.CompareVersions(line, oldest) < 0 && diag.CompareVersions(line, "3.3") < 0 {
			oldest = line
		}
	}
	nexts, why := diag.NextKafkaLines(oldest, zooKeeper(t))
	out.NextsWhy = why
	for _, l := range nexts {
		out.Nexts = append(out.Nexts, NextLine{Line: l.Line, Brings: append(slices.Clone(l.Opens), l.Brings...), Latest: l.Latest, URL: l.URL})
	}
	return out
}

// zooKeeper says that the brokers show no KRaft role: no quorum, no metadata.version, settings read without process.roles.
func zooKeeper(t *source.Topology) bool {
	if t.Quorum != nil || (t.Features != nil && t.Features.Levels["metadata.version"] > 0) {
		return false
	}
	read := func(b source.Broker) bool { return len(b.Config) > 0 }
	role := func(b source.Broker) bool { return b.Config["process.roles"] != "" }
	return slices.ContainsFunc(t.Brokers, read) && !slices.ContainsFunc(t.Brokers, role)
}

// tellClimb fills the climb and the lines of the answer. A past date says nothing of what is to come.
func (c *Cluster) tellClimb(ctx context.Context, out *VersionsOut, brokers []BrokerVersions, t *source.Topology, upgrade *store.Operation, past bool) {
	out.KafkaLines = kafkaLinesOf(t, brokers, past)
	in := climbInput{Brokers: brokers, MixedSince: out.MixedSince, In: diag.Input{Topology: t, Hosts: c.Cfg.Hosts}, Live: !past, Now: c.nowMs()}
	if live, ok := c.operationInput(ctx); ok && !past {
		in.In = live
	}
	if out.Finalized != nil {
		in.Finalized = out.Finalized.Line
	}
	if upgrade != nil {
		var scope operations.Scope
		_ = json.Unmarshal(upgrade.Scope, &scope) // a scope unreadable declares no version
		in.Declared = &ClimbDeclared{ID: upgrade.ID, By: upgrade.Author, At: upgrade.Started, Unit: upgrade.Unit, Version: scope.Version}
		if !past && c.ops != nil {
			if st, ok := c.ops.Current(); ok && st.Op.ID == upgrade.ID {
				in.Units, in.Parallel, in.ISRBack = st.Units, st.Op.Parallel, st.Advice.ETA
			}
		}
	}
	out.Climb = climbOf(in)
	if out.Climb != nil && out.Climb.Next != nil {
		next := out.Climb.Next
		next.Ready, next.Others = c.readyOf(in.In, out.Climb.Unit, next.Brokers), operations.Others(in.In.Topology, next.Brokers, stoppedOutside(in.In, next.Brokers))
	}
}
