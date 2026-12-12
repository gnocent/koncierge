package clusters

import (
	"context"
	"slices"
	"sort"
	"strconv"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/connect"
)

// The consumer group of a sink on its page: where it stands on each partition, which task holds it, and the format the connector
// expects face to the schema registered for the topic. All of it from the last readings (the collection and the registry), nothing
// is asked at the display.

// connectSinkOut is the group of a sink, as the collection last read it.
type connectSinkOut struct {
	Group string `json:"group"`
	// Read says that the collection has read the group: without it the positions are not known, which is not a lag of zero.
	Read bool `json:"read"`
	// At is when the topology was read, Unix ms; 0 when it never was.
	At int64 `json:"at"`
	// Lag is the sum of the lag of its partitions.
	Lag        *int64          `json:"lag,omitempty"`
	Partitions []sinkPartition `json:"partitions"`
	// Converter is value.converter, as the connector sets it (empty: the one of the workers, which Koncierge does not read).
	Converter string `json:"converter,omitempty"`
	// Subjects are, for each topic that it reads, the subject of its values in the registry, when the registry has one.
	Subjects []sinkSubject `json:"subjects"`
}

type sinkPartition struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	// Position is the commit of the group, End the end of the partition; Lag the difference.
	Position int64 `json:"position"`
	End      int64 `json:"end"`
	Lag      int64 `json:"lag"`
	// Task is the task of the connector that holds the partition, from the member of the group named connector-consumer-<connector>-<task>
	// in the last assignment; absent when no such member holds it (never guessed).
	Task *int `json:"task,omitempty"`
}

type sinkSubject struct {
	Topic   string `json:"topic"`
	Subject string `json:"subject"`
	Version int    `json:"version,omitempty"`
	Type    string `json:"type,omitempty"`
}

// maxSinkPartitions bounds the partitions that a detail lists: a sink of a very wide topic gives its worst partitions.
const maxSinkPartitions = 500

// sinkOf says where the group of a sink stands, from a reading of the collection; nil for a connector that is not a sink.
func (c *Cluster) sinkOf(cn connect.Connector, snap *collector.Snapshot) *connectSinkOut {
	if cn.Type != connect.Sink {
		return nil
	}
	group := cn.Group()
	out := &connectSinkOut{Group: group, Partitions: []sinkPartition{}, Subjects: []sinkSubject{}, Converter: cn.Config["value.converter"]}
	if snap == nil || snap.Topology == nil {
		return out
	}
	out.At = snap.Topology.At
	g := snap.Topology.Group(group)
	if g == nil || snap.Offsets == nil {
		return out
	}
	out.Read = true
	task := map[[2]any]int{}
	prefix := "connector-consumer-" + cn.Name + "-"
	for _, m := range g.Members {
		n, err := strconv.Atoi(strings.TrimPrefix(m.ClientID, prefix))
		if !strings.HasPrefix(m.ClientID, prefix) || err != nil {
			continue
		}
		for topic, parts := range m.Assigned {
			for _, p := range parts {
				task[[2]any{topic, p}] = n
			}
		}
	}
	var total int64
	topics := map[string]bool{}
	for topic, parts := range snap.Offsets.Commits[group] {
		topics[topic] = true
		for p, pos := range parts {
			lag, ok := snap.Lag(group, topic, p)
			if !ok {
				continue
			}
			sp := sinkPartition{Topic: topic, Partition: p, Position: pos, End: snap.Offsets.End[topic][p], Lag: lag}
			if n, held := task[[2]any{topic, p}]; held {
				sp.Task = &n
			}
			out.Partitions = append(out.Partitions, sp)
			total += lag
		}
	}
	out.Lag = &total
	sort.Slice(out.Partitions, func(i, j int) bool {
		a, b := out.Partitions[i], out.Partitions[j]
		if a.Topic != b.Topic {
			return a.Topic < b.Topic
		}
		return a.Partition < b.Partition
	})
	if len(out.Partitions) > maxSinkPartitions {
		slices.SortStableFunc(out.Partitions, func(a, b sinkPartition) int { return int(b.Lag - a.Lag) })
		out.Partitions = out.Partitions[:maxSinkPartitions]
	}
	reg := c.schemaSnapshot()
	if reg.unavailable() == nil {
		// The subjects of the topics that the group reads, by the same rule as the page of a schema: the usual strategy (-key, -value)
		// or a record name. Only a subject that starts with the name of one of the topics is looked at.
		prefixes := make([]string, 0, len(topics))
		for t := range topics {
			prefixes = append(prefixes, t+"-")
		}
		for _, subject := range reg.names.names {
			if !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(subject, p) }) {
				continue
			}
			named, _ := topicsOfSubject(snap.Topology, subject)
			for _, t := range named {
				if topics[t] {
					it := reg.item(subject)
					out.Subjects = append(out.Subjects, sinkSubject{Topic: t, Subject: subject, Version: it.Version, Type: it.Type})
				}
			}
		}
		sort.SliceStable(out.Subjects, func(a, b int) bool { return out.Subjects[a].Topic < out.Subjects[b].Topic })
	}
	return out
}

// fillReadDetail adds to the detail of a connector what the readings of the background know of it and Connect does not say in its status:
// the group of a sink. It asks nothing, whichever way the detail was served (see connectDetailLive).
func (c *Cluster) fillReadDetail(ctx context.Context, out *connectorOut, cn connect.Connector) {
	var snap *collector.Snapshot
	if c.coll != nil {
		latest := c.coll.Latest()
		snap = &latest
	}
	out.Sink = c.sinkOf(cn, snap)
	out.Flows = c.flowsOf(ctx, cn, out.AllTopics)
}
