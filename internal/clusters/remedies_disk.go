package clusters

import (
	"strconv"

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

// shortenRetention shortens the retention of the biggest topic of a broker that fills up where nothing unread is lost
// (diag.ShorterRetention), to take what it holds there back under the target: the retention is cut in the proportion of the
// bytes to free, on the assumption that the topic is spread evenly over its time (an estimate of Koncierge, said so), to the
// whole day above, one day at least (the figure says when that is not enough). A topic in tiered storage gets its local
// retention shortened, never set to -2. A topic with a stopped reader is given no duration: the reader is started first. The
// preview warns of the messages that groups have not read (retention_shorter).
func shortenRetention(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	id, err := strconv.Atoi(it.Name)
	if err != nil {
		return Prepared{}, false
	}
	topo := rc.in.Topology
	if _, _, ok := diag.FullestLogDir(topo, int32(id)); !ok || len(topo.ReplicaSizes) == 0 {
		return Prepared{Reason: reasonSizes}, true
	}
	pick, ok := diag.ShorterRetention(rc.in, int32(id), func(tp *source.Topic) bool { return rc.declared.natureOf(tp) == NatureUser })
	// ToMs 0: the disk is under its target already.
	if !ok || pick.ToMs == 0 || pick.After != "" {
		return Prepared{}, false
	}
	return Prepared{Kind: actTopicConfig, Body: &actionBody{Kind: actTopicConfig, Topic: pick.Topic, Config: map[string]*string{pick.Key: msString(pick.ToMs)}},
		Page: "t/" + esc(pick.Topic), Params: map[string]any{"topic": pick.Topic, "key": pick.Key, "from_ms": pick.FromMs, "to_ms": pick.ToMs, "free_bytes": pick.Free,
			"excess_bytes": pick.Excess, "target_pct": int(diag.DiskTarget(rc.in) * 100), "enough": pick.Free >= pick.Excess}}, true
}

const oneDayMs = 24 * 3_600_000

// drainBroker empties the broker onto the others, when they have the room: what they have free is at least 1.1 times what it holds.
func drainBroker(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	id, err := strconv.Atoi(it.Name)
	if err != nil {
		return Prepared{}, false
	}
	topo := rc.in.Topology
	held, _, ok := topo.DiskBytes(int32(id))
	if !ok {
		return Prepared{Reason: reasonSizes}, true
	}
	var free int64
	for _, b := range topo.Brokers {
		if b.ID == int32(id) {
			continue
		}
		// A broker with a directory unread counts for what is read: less room, never more.
		used, total, _ := topo.DiskBytes(b.ID)
		free += total - used
	}
	if float64(free) < 1.1*float64(held) {
		return Prepared{Reason: reasonNoRoom, Params: map[string]any{"broker": id, "held_bytes": held, "free_bytes": free}}, true
	}
	b := int32(id)
	return Prepared{Kind: actDrain, Body: &actionBody{Kind: actDrain, Broker: &b}, Page: "b/" + it.Name,
		Params: map[string]any{"broker": id, "held_bytes": held, "free_bytes": free}}, true
}
