package clusters

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/source"
)

// maxReadByGroups bounds the groups whose positions are read after a reading of messages.
const maxReadByGroups = 100

// readByBudget is how long reading those positions may take.
const readByBudget = 2 * time.Second

// readByOut says where the groups that read a topic stand on the partitions of the messages of a page.
type readByOut struct {
	At        int64            `json:"at"`
	Groups    []string         `json:"groups"`
	Positions []readByPosition `json:"positions"`
	// GroupsTotal counts the groups with a position on the topic, beyond the ones given.
	GroupsTotal int `json:"groups_total"`
	// Incomplete says that some groups did not answer at the latest reading: one that reads the topic may be missing.
	Incomplete bool `json:"incomplete"`
}

// readByPosition is the committed offsets of a partition, in the order of the groups; null: not known.
type readByPosition struct {
	Partition int32    `json:"partition"`
	Commits   []*int64 `json:"commits"`
}

// readBy reads, after a reading of messages, the positions of the groups on the partitions of the messages given: a single
// call, of the commits alone. The groups are those that had a position on the topic at the latest reading, the most behind
// first. Nil means that who read is not known, which is not the same as nobody: not asked (readers=1), a reading "bare",
// no message, no reading of the positions, or a failure, which never fails the reading of the messages.
func readBy(r *http.Request, c *Cluster, topic string, items []messageOut) *readByOut {
	if q := r.URL.Query(); q.Get("readers") != "1" || q.Get("bare") == "true" || len(items) == 0 {
		return nil
	}
	snap := c.coll.Latest()
	if snap.Offsets == nil || commitsUnread(snap.Offsets) {
		return nil
	}
	names, lags := []string{}, map[string]int64{}
	for name, topics := range snap.Offsets.Commits {
		if len(topics[topic]) == 0 {
			continue
		}
		names = append(names, name)
		for p := range topics[topic] {
			lag, _ := snap.Lag(name, topic, p)
			lags[name] += lag
		}
	}
	// A group that did not answer is named if it had a position on the topic at the reading before.
	for name := range snap.Offsets.GroupErrors {
		if snap.Previous != nil && len(snap.Previous.Commits[name][topic]) > 0 && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	// A group that did not answer may be the one that reads: nobody is not known then.
	incomplete := groupsMissing(snap)
	if len(names) == 0 && incomplete {
		return nil
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(lags[b], lags[a]), cmp.Compare(a, b)) })
	out := &readByOut{At: snap.Offsets.At, Groups: names[:min(len(names), maxReadByGroups)], Positions: []readByPosition{}, GroupsTotal: len(names), Incomplete: incomplete}
	var commits map[string]map[string]map[int32]int64
	var failed map[string]string
	if len(out.Groups) > 0 { // no name at all would ask for every group
		ctx, cancel := context.WithTimeout(r.Context(), readByBudget)
		defer cancel()
		sample, err := c.src.Offsets(ctx, []string{}, out.Groups)
		if err != nil || sample == nil || commitsUnread(sample) ||
			!slices.ContainsFunc(out.Groups, func(name string) bool { return sample.GroupErrors[name] == "" }) {
			return nil
		}
		out.At, commits, failed = sample.At, sample.Commits, sample.GroupErrors
	}
	ids := make([]int32, 0, len(items))
	for _, m := range items {
		ids = append(ids, m.Partition)
	}
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		p := readByPosition{Partition: id, Commits: make([]*int64, len(out.Groups))}
		for i, name := range out.Groups {
			if commit, ok := commits[name][topic][id]; ok && failed[name] == "" {
				p.Commits[i] = &commit
			}
		}
		out.Positions = append(out.Positions, p)
	}
	return out
}

// commitsUnread says that the commits of no group could be read: the coordinators were not found.
func commitsUnread(s *source.OffsetsSample) bool {
	return slices.ContainsFunc(s.Errors, func(e string) bool { return strings.HasPrefix(e, "commits:") })
}

// groupsMissing says that some groups are not known at the latest reading.
func groupsMissing(snap collector.Snapshot) bool {
	return snap.Offsets != nil && (commitsUnread(snap.Offsets) || len(snap.Offsets.GroupErrors) > 0) ||
		snap.Topology != nil && snap.Topology.GroupsIncomplete
}
