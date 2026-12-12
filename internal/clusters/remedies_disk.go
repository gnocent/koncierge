package clusters

import (
	"math"
	"strconv"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/placement"
	"koncierge/internal/source"
)

func init() {
	for _, k := range []string{"disk_full", "disk_saturation"} {
		builders[k+".retention"] = perItem(shortenRetention)
		builders[k+".drain"] = perItem(drainBroker)
	}
	builders["disk_imbalance.rebalance"] = func(rc *remedyCtx, is FleetIssue) ([]Prepared, int) {
		body := &actionBody{Kind: actRebalance, Criteria: []placement.Criterion{placement.DefaultCriteria[0]}}
		return []Prepared{{Kind: actRebalance, Body: body, Page: "cluster"}}, 0
	}
}

// diskTarget is the share of the disk that the gesture brings a broker back under: the objective of the problem less five points.
func diskTarget(in diag.Input) float64 {
	warn := int(math.Round(diag.DiskFullWarn * 100))
	if in.DiskWarn > 0 {
		warn = in.DiskWarn
	}
	return float64(warn-5) / 100
}

// brokerDisk is what the log directories of a broker say: the bytes used and the bytes in all, the directories that failed or that
// did not answer left out; ok is false when none was read.
func brokerDisk(topo *source.Topology, id int32) (used, total int64, ok bool) {
	for _, d := range topo.LogDirs {
		if d.Broker != id || d.Total <= 0 || d.Usable < 0 || d.Offline || d.Err != "" {
			continue
		}
		used, total, ok = used+d.Total-d.Usable, total+d.Total, true
	}
	return used, total, ok
}

// fullestDir is the log directory of a broker that is the fullest, the one the problem disk_full is about (diag/issues.go, disks):
// the bytes used and the bytes in all there; ok is false when no directory was read.
func fullestDir(topo *source.Topology, id int32) (used, total int64, ok bool) {
	best := -1.0
	for _, d := range topo.LogDirs {
		if d.Broker != id || d.Total <= 0 || d.Usable < 0 || d.Offline || d.Err != "" {
			continue
		}
		if f := 1 - float64(d.Usable)/float64(d.Total); f > best {
			best, used, total, ok = f, d.Total-d.Usable, d.Total, true
		}
	}
	return used, total, ok
}

// compactedOnly says that a topic is cleaned by compaction alone: its retention in time deletes nothing.
func compactedOnly(tp *source.Topic) bool {
	p := tp.Config["cleanup.policy"]
	return strings.Contains(p, "compact") && !strings.Contains(p, "delete")
}

// shortenRetention shortens the retention of the biggest topic of a broker that fills up, to take what it holds there back under the
// target: the retention is cut in the proportion of the bytes to free, on the assumption that the topic is spread evenly over its
// time (an estimate of Koncierge, said so), to the whole day above, one day at least (the figure says when that is not enough). A
// topic in tiered storage gets its local retention shortened, never set to -2. Compacted topics and internal ones are left alone. The
// preview warns of the messages that groups have not read (retention_shorter).
func shortenRetention(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	id, err := strconv.Atoi(it.Name)
	if err != nil {
		return Prepared{}, false
	}
	topo := rc.in.Topology
	used, total, ok := fullestDir(topo, int32(id))
	if !ok || len(topo.ReplicaSizes) == 0 {
		return Prepared{Reason: reasonSizes}, true
	}
	excess := used - int64(diskTarget(rc.in)*float64(total))
	if excess <= 0 {
		return Prepared{}, false
	}
	for _, s := range diag.LargestTopics(topo, int32(id), len(topo.Topics)) {
		tp := topo.Topic(s.Topic)
		if tp == nil || tp.Internal || compactedOnly(tp) || tp.RetentionMs <= oneDayMs || s.Bytes <= 0 {
			continue
		}
		key, cur := "retention.ms", tp.RetentionMs
		if tp.RemoteStorage {
			key = "local.retention.ms"
			if v, err := strconv.ParseInt(tp.Config[key], 10, 64); err == nil && v > 0 {
				cur = v
			}
			if cur <= oneDayMs {
				continue
			}
		}
		// Rounded up to the whole day (the retention is never cut more than needed); when the biggest topic cannot free enough, one day.
		next := int64(oneDayMs)
		if excess < s.Bytes {
			next = int64(float64(cur) * float64(s.Bytes-excess) / float64(s.Bytes))
			next = max((next+oneDayMs-1)/oneDayMs*oneDayMs, oneDayMs)
			if next >= cur {
				next = max(cur-oneDayMs, oneDayMs)
			}
		}
		freed := int64(float64(s.Bytes) * float64(cur-next) / float64(cur))
		return Prepared{Kind: actTopicConfig, Body: &actionBody{Kind: actTopicConfig, Topic: s.Topic, Config: map[string]*string{key: msString(next)}},
			Page: "t/" + esc(s.Topic), Params: map[string]any{"topic": s.Topic, "key": key, "from_ms": cur, "to_ms": next, "free_bytes": freed,
				"excess_bytes": excess, "target_pct": int(diskTarget(rc.in) * 100), "enough": freed >= excess}}, true
	}
	return Prepared{}, false
}

const oneDayMs = 24 * 3_600_000

// drainBroker empties the broker onto the others, when they have the room: what they have free is at least 1.1 times what it holds.
func drainBroker(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	id, err := strconv.Atoi(it.Name)
	if err != nil {
		return Prepared{}, false
	}
	topo := rc.in.Topology
	held, _, ok := brokerDisk(topo, int32(id))
	if !ok {
		return Prepared{Reason: reasonSizes}, true
	}
	var free int64
	for _, b := range topo.Brokers {
		if b.ID == int32(id) {
			continue
		}
		for _, d := range topo.LogDirs {
			if d.Broker == b.ID && d.Total > 0 && d.Usable >= 0 && !d.Offline && d.Err == "" {
				free += d.Usable
			}
		}
	}
	if float64(free) < 1.1*float64(held) {
		return Prepared{Reason: reasonNoRoom, Params: map[string]any{"broker": id, "held_bytes": held, "free_bytes": free}}, true
	}
	b := int32(id)
	return Prepared{Kind: actDrain, Body: &actionBody{Kind: actDrain, Broker: &b}, Page: "b/" + it.Name,
		Params: map[string]any{"broker": id, "held_bytes": held, "free_bytes": free}}, true
}
