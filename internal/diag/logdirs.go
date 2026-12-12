package diag

import (
	"maps"
	"slices"
)

// KindLogDirOffline: a log directory that its broker reports failed (KAFKA_STORAGE_ERROR on the directory): the broker
// is up, the replicas of the directory are offline, and the disks are not full. One problem for each broker, severe;
// the subject is the broker, the items are the directories. Declared here and not with the others, out of what the
// guards of issues.go count.
const KindLogDirOffline = "log_dir_offline"

// logDirIssues gives one problem for each broker that has a directory reported offline by the last reading. A broker
// that is lost is not asked: its directories are not read.
func logDirIssues(in Input, l *layout) []Issue {
	dirs := map[int32][]string{}
	for _, d := range in.Topology.LogDirs {
		if d.Offline && d.Err == "" {
			dirs[d.Broker] = append(dirs[d.Broker], d.Dir)
		}
	}
	var out []Issue
	for _, id := range slices.Sorted(maps.Keys(dirs)) {
		if p := l.brokers[id]; p == nil || p.lost {
			continue
		}
		subject := strconvID(id)
		slices.Sort(dirs[id])
		items := make([]Item, len(dirs[id]))
		for i, dir := range dirs[id] {
			items[i] = Item{Name: dir}
		}
		out = append(out, Issue{ID: KindLogDirOffline + ":" + subject, Kind: KindLogDirOffline, Severity: Severe, Subject: subject,
			Focus: Focus{Brokers: []int32{id}}, Counts: Counts{Brokers: 1}, Items: items, Total: len(items)})
	}
	return out
}
