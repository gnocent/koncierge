package clusters

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/api"
	"koncierge/internal/offsets"
	"koncierge/internal/source"
)

// The purge and the copy of a topic.

// purgeBound is where a purge stops, in one of its forms: the last n messages
// of each partition kept, a date, or an offset the same for every partition.
type purgeBound struct {
	mode string // keep, date, offset or positions
	n    int64  // the messages kept, a date in ms, or an offset
}

// purgeToPositions is the target of a purge up to the positions of a group: each partition goes to the position given for it.
const purgeToPositions = "positions"

func parsePurgeBound(b actionBody) (purgeBound, error) {
	if b.To == "" {
		return purgeBound{}, api.BadRequest("to is required")
	}
	if b.To == purgeToPositions {
		return purgeBound{mode: purgeToPositions}, nil
	}
	mode, text := "offset", b.To
	if v, ok := strings.CutPrefix(b.To, "date:"); ok {
		mode, text = "date", v
	} else if v, ok := strings.CutPrefix(b.To, "keep:"); ok {
		mode, text = "keep", v
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n < 0 {
		return purgeBound{}, api.BadRequest("to is date:<ms>, keep:<n> or an offset")
	}
	return purgeBound{mode: mode, n: n}, nil
}

// purgeRow is one partition of a purge: where its log starts and ends, and
// where it will start.
type purgeRow struct {
	Partition int32 `json:"partition"`
	Start     int64 `json:"start"`
	To        int64 `json:"to"`
	End       int64 `json:"end"`
	Removed   int64 `json:"removed"`
	// Clamped says that the offset asked lay outside the log and was brought
	// back to its start or to its end.
	Clamped string `json:"clamped,omitempty"`
	// Position is, in a purge up to the positions of a group, where the group stands on the partition (-1: it has none, and the
	// partition is not purged).
	Position *int64 `json:"position,omitempty"`
}

// purgeCaught is a group, other than the one a purge follows, that the purge catches up: it stood in what goes, and loses the
// messages it had yet to read.
type purgeCaught struct {
	Group string `json:"group"`
	Lost  int64  `json:"lost"`
}

// purgeView is what a purge does, partition by partition.
type purgeView struct {
	Partitions []purgeRow `json:"partitions"`
	// Messages are those of the partitions chosen now, Removed those that go.
	Messages int64 `json:"messages"`
	Removed  int64 `json:"removed"`
	// Group is the group a purge up to positions follows; Caught the other groups that the purge catches up, most lost first.
	Group  string        `json:"group,omitempty"`
	Caught []purgeCaught `json:"caught,omitempty"`
}

func planPurge(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	tp, err := existing(topo, b.Topic)
	if err != nil {
		return nil, err
	}
	bound, err := parsePurgeBound(b)
	if err != nil {
		return nil, err
	}
	p := &prepared{plan: planOut{Target: b.Topic, Destructive: true, Confirm: b.Topic}}
	if tp.Internal {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "purge_internal"})
	}
	// Up to the positions of a group: the positions are those of the request, frozen when the preview was opened.
	var positions map[int32]int64
	if bound.mode == purgeToPositions {
		if positions, err = purgePositionsOf(c, topo, b); err != nil {
			return nil, err
		}
	}

	// The partitions: those named, else all.
	known := make(map[int32]bool, len(tp.Partitions))
	for _, part := range tp.Partitions {
		known[part.ID] = true
	}
	ids := slices.Clone(b.Only)
	if len(ids) == 0 {
		ids = slices.Collect(maps.Keys(known))
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	chosen := ids[:0:0]
	for _, id := range ids {
		if !known[id] {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "unknown_partition", Detail: strconv.Itoa(int(id))})
			continue
		}
		chosen = append(chosen, id)
	}

	// A topic kept by compaction only does not delete messages by their offset.
	entries, err := c.src.TopicConfig(ctx, b.Topic)
	if err != nil {
		return nil, configReadError(b.Topic, err)
	}
	for _, e := range entries {
		if e.Key == "cleanup.policy" && e.Value != "" && !strings.Contains(e.Value, "delete") {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "purge_compacted", Detail: e.Value})
		}
	}

	sample, err := c.src.Offsets(ctx, []string{b.Topic}, []string{})
	if err != nil {
		return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
	}
	// The partitions whose start or end did not come cannot be purged: their
	// bounds would pass for 0.
	var parts []offsets.Partition
	read := make(map[int32]offsets.Partition, len(chosen))
	for _, id := range chosen {
		start, okStart := sample.Start[b.Topic][id]
		end, okEnd := sample.End[b.Topic][id]
		if okStart && okEnd {
			part := offsets.Partition{Topic: b.Topic, Partition: id, Start: start, End: end}
			parts, read[id] = append(parts, part), part
		}
	}
	var dated map[string]map[int32]int64
	if bound.mode == "date" {
		if dated, err = offsetsAfter(ctx, c.src, parts, bound.n); err != nil {
			return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
	}

	view := purgeView{Partitions: make([]purgeRow, 0, len(parts))}
	var unread, below, beyond, noPosition []string
	byID := make(map[int32]*purgeRow, len(chosen))
	for _, id := range chosen {
		part, ok := read[id]
		if !ok {
			unread = append(unread, strconv.Itoa(int(id)))
			continue
		}
		start, end := part.Start, part.End
		row := purgeRow{Partition: id, Start: start, End: end}
		want := int64(0)
		switch bound.mode {
		case "keep":
			want = end - bound.n
		case "date":
			o, ok := dated[b.Topic][id]
			if !ok {
				unread = append(unread, strconv.Itoa(int(id)))
				continue
			}
			want = o
		case "offset":
			want = bound.n
		case purgeToPositions:
			pos, has := positions[id]
			if !has {
				// No position of the group on this partition: it is not purged, and the preview says so.
				none := int64(-1)
				row.Position, row.To = &none, start
				noPosition = append(noPosition, strconv.Itoa(int(id)))
				view.Messages += end - start
				view.Partitions = append(view.Partitions, row)
				continue
			}
			row.Position = &pos
			want = pos
		}
		// An offset typed lies where the log may not: it is brought back. The
		// other bounds come out of the log, or of a date that does not reach it.
		row.To = min(max(want, start), end)
		switch {
		case bound.mode == "offset" && want < start:
			row.Clamped = "start"
			below = append(below, strconv.Itoa(int(id)))
		case bound.mode == "offset" && want > end:
			row.Clamped = "end"
			beyond = append(beyond, strconv.Itoa(int(id)))
		case bound.mode == purgeToPositions && want < start:
			// Already deleted by the retention: nothing goes, and nothing is wrong.
			row.Clamped = "deleted"
		case bound.mode == purgeToPositions && want > end:
			// A position past the end of the log: the group (or the request) is not of this log.
			row.Clamped = "end"
			beyond = append(beyond, strconv.Itoa(int(id)))
		}
		row.Removed = row.To - start
		view.Messages += end - start
		view.Removed += row.Removed
		view.Partitions = append(view.Partitions, row)
	}
	// Rows are in the order of the partitions, and the index follows them.
	for i := range view.Partitions {
		byID[view.Partitions[i].Partition] = &view.Partitions[i]
	}
	if len(unread) > 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "offsets_unread", Detail: firstFive(unread)})
	}
	if len(below) > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "purge_below_start", Detail: firstFive(below)})
	}
	if len(beyond) > 0 {
		if bound.mode == purgeToPositions {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "purge_outside_log", Detail: firstFive(beyond)})
		} else {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "purge_beyond_end", Detail: firstFive(beyond)})
		}
	}
	if bound.mode == purgeToPositions {
		view.Group = b.Group
		if len(noPosition) == len(chosen) && len(unread) == 0 {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "purge_group_without_position", Detail: b.Group})
		} else if len(noPosition) > 0 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "purge_partitions_without_position", Detail: firstFive(noPosition)})
		}
	}
	if view.Removed == 0 && len(p.plan.Blockers) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}

	// The groups whose position, as last read, falls in what goes: they will
	// start again where their auto.offset.reset says, and lose what they had
	// yet to read.
	behind := map[string]bool{}
	lost := map[string]int64{}
	if s := c.coll.Latest().Offsets; s != nil {
		for group, topics := range s.Commits {
			if bound.mode == purgeToPositions && group == b.Group {
				continue
			}
			for id, commit := range topics[b.Topic] {
				if row := byID[id]; row != nil && commit >= row.Start && commit < row.To {
					behind[group] = true
					lost[group] += row.To - commit
				}
			}
		}
	}
	if len(behind) > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "purge_groups_behind", Detail: firstFive(slices.Sorted(maps.Keys(behind)))})
		for g := range behind {
			view.Caught = append(view.Caught, purgeCaught{Group: g, Lost: lost[g]})
		}
		slices.SortFunc(view.Caught, func(a, b purgeCaught) int { return cmp.Or(-cmp.Compare(a.Lost, b.Lost), cmp.Compare(a.Group, b.Group)) })
	}

	p.plan.After = view
	// What the plan depends on: the topic (its identifier, so that one made again
	// under the same name is another), the partitions, and where each stops unless
	// it follows the end of the log, which moves under traffic.
	type stop struct {
		Partition int32
		To        int64
	}
	if bound.mode == purgeToPositions {
		// The plan holds for the topic and the positions asked: where the log ends moves under traffic, and the group is read again
		// when the purge starts (a position that it was moved past blocks it then). The bounds that came out of the log are not in it.
		asked := make([]stop, 0, len(positions))
		for _, id := range slices.Sorted(maps.Keys(positions)) {
			asked = append(asked, stop{id, positions[id]})
		}
		p.basis = struct {
			ID        string
			Group     string
			Positions []stop
		}{tp.ID, b.Group, asked}
	} else {
		stops := make([]stop, len(view.Partitions))
		for i, row := range view.Partitions {
			stops[i] = stop{row.Partition, row.To}
			if bound.mode == "keep" || row.To == row.End {
				stops[i].To = -1
			}
		}
		p.basis = struct {
			ID    string
			Stops []stop
		}{tp.ID, stops}
	}
	p.run = func(ctx context.Context) (any, error) {
		before := map[int32]int64{}
		for _, row := range view.Partitions {
			if row.Removed > 0 {
				before[row.Partition] = row.To
			}
		}
		if bound.mode == purgeToPositions {
			// After the approval, if there is one: the group is read again, and nothing is deleted if its position cannot be read,
			// or if the purge would pass it (the group was moved back). A group that has moved on does not matter.
			if err := checkGroupStillThere(ctx, c, b.Topic, b.Group, before); err != nil {
				return nil, err
			}
		}
		return nil, sent(c.src.RecordsDelete(ctx, b.Topic, before))
	}
	return p, nil
}

// checkGroupStillThere reads the positions of a group again, from the cluster, and refuses the purge (error purge_past_group,
// purge_group_unread) when a partition would go past the position that the group stands at now, or when the position cannot be read:
// the group is gone, its positions have expired, the cluster refuses the read or does not answer. Nothing is deleted then.
func checkGroupStillThere(ctx context.Context, c *Cluster, topic, group string, to map[int32]int64) error {
	if len(to) == 0 {
		return nil
	}
	unread := func(why, detail string) error {
		return api.Error(http.StatusConflict, "purge_group_unread", "purge_group_unread, "+why+": the group "+group+" has no position to follow any more ("+detail+"), nothing was deleted")
	}
	sample, err := c.src.Offsets(ctx, []string{topic}, []string{group})
	if err != nil {
		return unread("cluster_unreachable", err.Error())
	}
	if reason := sample.GroupErrors[group]; reason != "" {
		return unread("offset_fetch_refused", reason)
	}
	now, ok := sample.Commits[group][topic]
	if !ok || len(now) == 0 {
		return unread("group_gone_or_positions_expired", "OffsetFetch answers no position on "+topic)
	}
	var past, absent []string
	for _, id := range slices.Sorted(maps.Keys(to)) {
		at, has := now[id]
		switch {
		case !has:
			absent = append(absent, strconv.Itoa(int(id)))
		case to[id] > at:
			past = append(past, strconv.Itoa(int(id))+" ("+strconv.FormatInt(to[id], 10)+" > "+strconv.FormatInt(at, 10)+")")
		}
	}
	if len(absent) > 0 {
		return unread("partition_absent", "no position on partitions "+firstFive(absent))
	}
	if len(past) > 0 {
		return api.Error(http.StatusConflict, "purge_past_group", "purge_past_group: the group "+group+" stands before what the preview showed on partitions "+firstFive(past)+", nothing was deleted: review the preview")
	}
	return nil
}

// purgePositionsOf reads the positions of a purge up to a group: those of the request, for this topic alone, and the group, which must
// be one that Koncierge knows. They are the positions as the preview was opened; none is read from the cluster here.
func purgePositionsOf(c *Cluster, topo *source.Topology, b actionBody) (map[int32]int64, error) {
	if b.Group == "" {
		return nil, api.BadRequest("group is required with to: positions: the group whose positions the purge follows")
	}
	known := slices.ContainsFunc(topo.Groups, func(g source.Group) bool { return g.Name == b.Group })
	if s := c.coll.Latest().Offsets; !known && s != nil {
		_, known = s.Commits[b.Group]
	}
	if !known {
		return nil, api.NotFound("unknown group")
	}
	if len(b.Positions) == 0 {
		// A group with no position on the topic: not a malformed request, a plan that says there is nothing to follow
		// (the blocker purge_group_without_position).
		return map[int32]int64{}, nil
	}
	typed, _, err := positionsScope(topo, b, []string{b.Topic}, nil)
	if err != nil {
		return nil, err
	}
	return typed[b.Topic], nil
}

// copyView is what a copy creates: the partitions and the factor of the new
// topic, the configuration it takes, and the topic it comes from.
type copyView struct {
	Source      string             `json:"source"`
	Partitions  int32              `json:"partitions"`
	Replication int16              `json:"replication"`
	Config      map[string]*string `json:"config"`
}

// configReadError is the answer of a preview that could not read the configuration of a topic: the account
// of Koncierge lacks DescribeConfigs on it, which the answer names, or the cluster did not answer.
func configReadError(topic string, err error) error {
	if errors.Is(err, kerr.TopicAuthorizationFailed) {
		return api.Error(http.StatusBadGateway, "kafka_denied", "Kafka refuses the account of Koncierge the right to read the configuration of "+topic+" (DescribeConfigs on the topic "+topic+"): "+err.Error())
	}
	return api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
}

// planCopy makes a new topic like another: the settings set on it, its number
// of partitions and, unless said, its factor of replication. It is a creation,
// with the checks of one.
func planCopy(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	if b.Source == "" {
		return nil, api.BadRequest("source is required: the topic to copy")
	}
	from, err := existing(topo, b.Source)
	if err != nil {
		return nil, err
	}
	// A copy keeps the partitions of its source unless it is asked another number (a topic over partitioned is copied to fewer,
	// a new topic is made for a compacted one under partitioned): the keys then fall in other partitions, and the plan says so.
	partitions := int32(len(from.Partitions))
	if b.Partitions < 0 {
		return nil, api.BadRequest("partitions must be positive")
	}
	if b.Partitions > 0 {
		partitions = b.Partitions
	}
	entries, err := c.src.TopicConfig(ctx, b.Source)
	if err != nil {
		return nil, configReadError(b.Source, err)
	}
	// What is set on the topic itself, not the defaults of the brokers it
	// would have in any case; the throttles of a move belong to the placement
	// of the source, not to the topic.
	config := map[string]*string{}
	for _, e := range entries {
		if e.Source == source.ConfigDynamicTopic && !e.Sensitive && !slices.Contains(source.ThrottleKeys, e.Key) {
			v := e.Value
			config[e.Key] = &v
		}
	}
	replication := b.Replication
	if replication == 0 {
		for _, part := range from.Partitions {
			replication = max(replication, int16(len(part.Replicas)))
		}
	}
	p, err := planCreate(c, topo, actionBody{Kind: actTopicCreate, Topic: b.Topic, Partitions: partitions, Replication: replication, Config: config})
	if err != nil {
		return nil, err
	}
	if int(partitions) != len(from.Partitions) {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "copy_partitions_differ", Detail: strconv.Itoa(len(from.Partitions)) + " → " + strconv.Itoa(int(partitions))})
	}
	p.plan.After = copyView{Source: b.Source, Partitions: partitions, Replication: replication, Config: config}
	// A plan holds for the topic as it was copied.
	p.basis = struct {
		ID     string
		Config map[string]*string
	}{from.ID, config}
	return p, nil
}
func planCreate(c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	p := &prepared{plan: planOut{Target: b.Topic}}
	if !topicName.MatchString(b.Topic) || b.Topic == "." || b.Topic == ".." {
		return nil, api.BadRequest("a topic name takes letters, digits, dots, dashes and underscores")
	}
	if b.Partitions < 1 || b.Replication < 1 {
		return nil, api.BadRequest("partitions and replication start at 1")
	}
	if topo.Topic(b.Topic) != nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "topic_exists", Detail: b.Topic})
	}
	if int(b.Replication) > len(topo.Brokers) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "replication_above_brokers", Detail: fmt.Sprintf("%d > %d", b.Replication, len(topo.Brokers))})
	}
	if b.Replication < 3 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "low_replication", Detail: strconv.Itoa(int(b.Replication))})
	}
	guardSize(c, p, b.Partitions, b.Replication)
	if v := b.Config["min.insync.replicas"]; v != nil {
		if n, err := strconv.Atoi(*v); err == nil && n > int(b.Replication) {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "min_isr_above_replication", Detail: *v})
		}
	}
	p.plan.After = map[string]any{"partitions": b.Partitions, "replication": b.Replication, "config": b.Config}
	p.run = func(ctx context.Context) (any, error) {
		return nil, sent(c.src.TopicCreate(ctx, b.Topic, b.Partitions, b.Replication, b.Config), kerr.TopicAlreadyExists)
	}
	c.tryMutation(p, "create", func(ctx context.Context, w source.WriteValidator) error {
		return w.TopicCreateValidate(ctx, b.Topic, b.Partitions, b.Replication, b.Config)
	})
	p.shown = func(t *source.Topology) bool { return t.Topic(b.Topic) != nil }
	return p, nil
}

// configChange is one key that moves.
type configChange struct {
	Key    string  `json:"key"`
	Before string  `json:"before"`
	After  *string `json:"after"` // nil: the override is removed
	Source string  `json:"source"`
	// Becomes is the value that will apply and where it comes from: the new value set on the topic, or, for a
	// removed override, the next link of the chain that Kafka gave (the file of the broker, the default of Kafka;
	// the name is the broker's, in its unit). Absent when Kafka did not give the chain.
	Becomes *configBecomes `json:"becomes,omitempty"`
	// BecomesUnread says that an override is removed and that neither Kafka's chain nor the configuration of the brokers
	// (collected, or read for the preview) gave the value that applies: it is the broker's, and it is not known.
	BecomesUnread bool `json:"becomes_unread,omitempty"`
	// BeforeReadable, AfterReadable: the two values in a form to read (no language), as the route of the configuration gives
	// it; the web writes them and never calculates them (a value that is not sent yet is read by the editor itself).
	BeforeReadable *Readable `json:"before_readable,omitempty"`
	AfterReadable  *Readable `json:"after_readable,omitempty"`
}

// configBecomes is where a value will come from once the change is made.
type configBecomes struct {
	Value  string `json:"value"`
	Key    string `json:"key"`
	Source string `json:"source"`
	// Readable is the value in a form to read, from the name it is read under (log.retention.hours is in hours).
	Readable *Readable `json:"readable,omitempty"`
}

// becomesOf says what the key will be once moved to v (nil: its override removed).
func becomesOf(key string, v *string, e source.ConfigEntry) *configBecomes {
	switch {
	case v != nil:
		return &configBecomes{Value: *v, Key: key, Source: source.ConfigDynamicTopic}
	case e.Source != source.ConfigDynamicTopic:
		return &configBecomes{Value: e.Value, Key: key, Source: e.Source} // nothing set on the topic: nothing moves
	case len(e.Synonyms) > 1:
		n := e.Synonyms[1]
		return &configBecomes{Value: n.Value, Key: n.Name, Source: n.Source}
	}
	return nil
}

// shorterThan says that next, in the unit of the key (ms or bytes), is a limit shorter than now: an unlimited
// one is longer than any; a value that does not read says nothing.
func shorterThan(now int64, next *Readable) bool {
	switch {
	case next == nil:
		return false
	case next.Code == "unlimited":
		return false
	case next.Value == nil:
		return false
	}
	return int64(*next.Value) >= 0 && (now < 0 || int64(*next.Value) < now)
}

func planConfig(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	tp, err := existing(topo, b.Topic)
	if err != nil {
		return nil, err
	}
	if len(b.Config) == 0 {
		return nil, api.BadRequest("nothing to change")
	}
	entries, err := c.src.TopicConfig(ctx, b.Topic)
	if err != nil {
		return nil, configReadError(b.Topic, err)
	}
	current := make(map[string]source.ConfigEntry, len(entries))
	for _, e := range entries {
		current[e.Key] = e
	}
	p := &prepared{plan: planOut{Target: b.Topic, Reversible: true}}
	keys := make([]string, 0, len(b.Config))
	for key := range b.Config {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var moves []configChange
	for _, key := range keys {
		v := b.Config[key]
		e := current[key]
		if v != nil && e.Value == *v {
			continue
		}
		becomes := becomesOf(key, v, e)
		unread := false
		if v == nil && becomes == nil && e.Source == source.ConfigDynamicTopic {
			// Kafka gives no chain for this key (retention.ms): the value of the brokers, collected, else read now.
			if becomes = brokerLevelOf(topo, key); becomes == nil {
				becomes = c.brokerLevelRead(ctx, topo, key)
			}
			unread = becomes == nil
		}
		if becomes != nil {
			becomes.Readable = readableValue(becomes.Key, e.Type, becomes.Value, e.Sensitive)
		}
		change := configChange{Key: key, Before: e.Value, After: v, Source: e.Source, Becomes: becomes, BecomesUnread: unread, BeforeReadable: readableValue(key, e.Type, e.Value, e.Sensitive)}
		if v != nil {
			change.AfterReadable = readableValue(key, e.Type, *v, e.Sensitive)
		}
		moves = append(moves, change)
		if v == nil {
			// Back to what the broker gives: shorter if that is, in ms or bytes, below what the topic keeps now.
			if now, err := strconv.ParseInt(e.Value, 10, 64); (key == "retention.ms" || key == "retention.bytes") && err == nil && becomes != nil &&
				shorterThan(now, becomes.Readable) {
				p.plan.Warnings = append(p.plan.Warnings, note{Code: "retention_shorter", Detail: key})
			}
			continue
		}
		switch key {
		case "min.insync.replicas":
			if n, err := strconv.Atoi(*v); err == nil && len(tp.Partitions) > 0 && n > len(tp.Partitions[0].Replicas) {
				p.plan.Blockers = append(p.plan.Blockers, note{Code: "min_isr_above_replication", Detail: *v})
			}
		case "retention.ms", "retention.bytes":
			now, errA := strconv.ParseInt(e.Value, 10, 64)
			next, errB := strconv.ParseInt(*v, 10, 64)
			if errA == nil && errB == nil && next >= 0 && (now < 0 || next < now) {
				p.plan.Warnings = append(p.plan.Warnings, note{Code: "retention_shorter", Detail: key})
			}
		case "cleanup.policy":
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "cleanup_policy", Detail: *v})
		}
	}
	if len(moves) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	// The fingerprint holds what moves, not what the value becomes: that is read for the preview and may come from the
	// collection one time and from a broker the next.
	basis := make([]configChange, len(moves))
	for i, m := range moves {
		basis[i] = configChange{Key: m.Key, Before: m.Before, After: m.After, Source: m.Source}
	}
	p.plan.Before, p.basis = moves, basis
	p.run = func(ctx context.Context) (any, error) { return nil, sent(c.src.TopicAlter(ctx, b.Topic, b.Config)) }
	p.what = "config"
	p.try = func(ctx context.Context, w source.WriteValidator) error {
		return w.TopicAlterValidate(ctx, b.Topic, b.Config)
	}
	p.shown = func(t *source.Topology) bool {
		tp := t.Topic(b.Topic)
		if tp == nil {
			return false
		}
		for key, v := range b.Config {
			if got, set := tp.Config[key]; v == nil && set || v != nil && got != *v {
				return false
			}
		}
		return true
	}
	return p, nil
}

func planPartitions(c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	tp, err := existing(topo, b.Topic)
	if err != nil {
		return nil, err
	}
	p := &prepared{plan: planOut{Target: b.Topic}}
	n := int32(len(tp.Partitions))
	p.plan.Before, p.basis = map[string]any{"partitions": n}, n
	p.plan.After = map[string]any{"partitions": b.Partitions}
	if b.Partitions <= n {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "partitions_only_grow", Detail: strconv.Itoa(int(n))})
	}
	// No way back, and a key may land on another partition.
	p.plan.Warnings = append(p.plan.Warnings, note{Code: "keys_move"})
	guardSize(c, p, b.Partitions, 0)
	p.run = func(ctx context.Context) (any, error) {
		return nil, sent(c.src.TopicPartitions(ctx, b.Topic, int(b.Partitions)), kerr.InvalidPartitions)
	}
	p.shown = func(t *source.Topology) bool {
		tp := t.Topic(b.Topic)
		return tp != nil && len(tp.Partitions) == int(b.Partitions)
	}
	c.tryMutation(p, "partitions", func(ctx context.Context, w source.WriteValidator) error {
		return w.TopicPartitionsValidate(ctx, b.Topic, int(b.Partitions))
	})
	return p, nil
}

func planDelete(c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	tp, err := existing(topo, b.Topic)
	if err != nil {
		return nil, err
	}
	p := &prepared{plan: planOut{Target: b.Topic, Destructive: true, Confirm: b.Topic}}
	if tp.Internal {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "topic_internal"})
	}
	var bytes int64
	for _, s := range topo.ReplicaSizes {
		if s.Topic == b.Topic {
			bytes += s.Size
		}
	}
	readers := []string{}
	var messages *int64
	if s := c.coll.Latest().Offsets; s != nil {
		messages = messagesKept(tp, s)
		for g, topics := range s.Commits {
			if _, ok := topics[b.Topic]; ok {
				readers = append(readers, g)
			}
		}
	}
	sort.Strings(readers)
	if len(readers) > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "topic_has_readers", Detail: strings.Join(readers, ", ")})
	}
	before := map[string]any{"partitions": len(tp.Partitions), "bytes": bytes, "readers": readers}
	// Not known when a partition lacks an offset in the last reading.
	if messages != nil {
		before["messages"] = *messages
	}
	p.plan.Before = before
	p.basis = tp.ID + "/" + strconv.Itoa(len(tp.Partitions))
	p.run = func(ctx context.Context) (any, error) { return nil, sent(c.src.TopicDelete(ctx, b.Topic)) }
	p.shown = func(t *source.Topology) bool { return t.Topic(b.Topic) == nil }
	return p, nil
}
