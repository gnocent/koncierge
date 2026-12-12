package clusters

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/offsets"
	"koncierge/internal/source"
)

// The gestures of the group page (v29, lot B2a) are plans of offsets like the others: they only add
// targets (a relative move, positions given by partition) and a scope by partitions, and they cover
// where they arrive in the fingerprint.

// maxShift bounds a relative move, in offsets: far beyond any log, it stops a number that overflows.
const maxShift = int64(1) << 50

// parseShift reads the target "shift:<±n>" of a relative reset.
func parseShift(to string) (int64, error) {
	raw, _ := strings.CutPrefix(to, "shift:")
	n, err := strconv.ParseInt(strings.TrimPrefix(raw, "+"), 10, 64)
	if err != nil || n == 0 || n > maxShift || n < -maxShift {
		return 0, api.BadRequest("shift:<n> expected, n a number of messages other than 0, signed (negative goes back)")
	}
	return n, nil
}

// arrival is where a position of a plan ends: the fingerprint of a gesture covers it, so that a log that
// moved under the preview (a start that went past a bounded line, a commit that came from elsewhere)
// makes the plan stale instead of writing what was not shown.
type arrival struct {
	Group     string
	Topic     string
	Partition int32
	New       int64
}

// arrivalsOf lists the positions that the changes arrive at.
func arrivalsOf(changes []offsets.Change) []arrival {
	out := make([]arrival, len(changes))
	for i, c := range changes {
		out[i] = arrival{c.Group, c.Topic, c.Partition, c.New}
	}
	return out
}

// coversArrivals says that the fingerprint of the plan covers where it arrives: a relative move, a reset
// to a date, positions given by partition and the jump. "earliest" and "latest" stay "the bound at the
// moment of the launch", which their preview says: with positions given by hand over them, only those
// positions are covered (see coveredArrivals).
func coversArrivals(b actionBody) bool {
	if b.Kind == actOffsetsSkip {
		return true
	}
	return b.Kind == actOffsetsReset && (strings.HasPrefix(b.To, "shift:") || strings.HasPrefix(b.To, "date:") || b.To == "positions" || len(b.Positions) > 0)
}

// coveredArrivals gives the arrivals that the fingerprint covers: all of those of a jump and of a relative, dated or typed
// target; for another target (earliest, latest, an offset) with positions typed over it, those positions only. The other lines
// follow the log, which moves under traffic: covering them would make the plan stale at every attempt.
func coveredArrivals(b actionBody, changes []offsets.Change, typed map[string]map[int32]int64) []arrival {
	if b.Kind == actOffsetsSkip || strings.HasPrefix(b.To, "shift:") || strings.HasPrefix(b.To, "date:") || b.To == "positions" {
		return arrivalsOf(changes)
	}
	var rows []offsets.Change
	for _, c := range changes {
		if _, ok := typed[c.Topic][c.Partition]; ok {
			rows = append(rows, c)
		}
	}
	return arrivalsOf(rows)
}

// partsScope checks the partitions that a reset or a jump by partitions names (the topics and partitions
// of the cluster, each named once) and gives the topics, in the order of the request, and the set of the
// partitions that the plan is computed on.
func partsScope(topo *source.Topology, parts []topicParts) ([]string, map[source.PartitionRef]bool, error) {
	if _, _, err := chosenParts(topo, parts, maxPartsTopics, maxPartsPartitions); err != nil {
		return nil, nil, err
	}
	topics := make([]string, 0, len(parts))
	chosen := map[source.PartitionRef]bool{}
	for _, x := range parts {
		topics = append(topics, x.Topic)
		for _, id := range x.Partitions {
			chosen[source.PartitionRef{Topic: x.Topic, Partition: id}] = true
		}
	}
	return topics, chosen, nil
}

// maxTypedPositions bounds the positions that a request gives by hand.
const maxTypedPositions = 10_000

// positionIn is a position given by partition: the offset the group will stand at (a reset), or the message
// up to which the group jumps, that message included (a jump).
type positionIn struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
}

// positionsScope checks the positions of a request (known partitions, none twice, 10,000 at most, within the
// topics and partitions of the plan) and gives them by partition, with the topics they name (in the order of the request).
// It does not change the topics of the plan: a line retouched by hand never takes the others out of it (see planOffsets).
func positionsScope(topo *source.Topology, b actionBody, topics []string, chosen map[source.PartitionRef]bool) (map[string]map[int32]int64, []string, error) {
	if len(b.Positions) > maxTypedPositions {
		return nil, nil, api.BadRequest("positions names more than " + strconv.Itoa(maxTypedPositions) + " positions")
	}
	inTopics := map[string]bool{}
	for _, t := range topics {
		inTopics[t] = true
	}
	typed := map[string]map[int32]int64{}
	var named []string
	for _, x := range b.Positions {
		tp := topo.Topic(x.Topic)
		switch {
		case tp == nil:
			return nil, nil, api.BadRequest("unknown topic: " + x.Topic)
		case x.Offset < 0:
			return nil, nil, api.BadRequest(fmt.Sprintf("negative offset: %s/%d", x.Topic, x.Partition))
		case !slices.ContainsFunc(tp.Partitions, func(p source.Partition) bool { return p.ID == x.Partition }):
			return nil, nil, api.BadRequest(fmt.Sprintf("unknown partition: %s/%d", x.Topic, x.Partition))
		case typed[x.Topic] != nil && hasPartition(typed[x.Topic], x.Partition):
			return nil, nil, api.BadRequest(fmt.Sprintf("partition named twice in positions: %s/%d", x.Topic, x.Partition))
		case len(topics) > 0 && !inTopics[x.Topic]:
			return nil, nil, api.BadRequest("positions names a topic that is not in the plan: " + x.Topic)
		case chosen != nil && !chosen[source.PartitionRef{Topic: x.Topic, Partition: x.Partition}]:
			return nil, nil, api.BadRequest(fmt.Sprintf("positions names a partition that parts leaves out: %s/%d", x.Topic, x.Partition))
		case b.Kind == actOffsetsReset && len(b.Only) > 0 && !slices.Contains(b.Only, x.Partition):
			return nil, nil, api.BadRequest(fmt.Sprintf("positions names a partition that only leaves out: %s/%d", x.Topic, x.Partition))
		}
		if typed[x.Topic] == nil {
			typed[x.Topic] = map[int32]int64{}
			named = append(named, x.Topic)
		}
		typed[x.Topic][x.Partition] = x.Offset
	}
	return typed, named, nil
}

func hasPartition(m map[int32]int64, id int32) bool { _, ok := m[id]; return ok }

// planSkip computes a jump: the group passes messages it has not read, on the partitions it names (parts,
// required), and never goes back. The target is shift:+n (n offsets forward from each position) or "positions"
// (the messages typed per partition, each one included: the group arrives right after it). A partition with no
// position, or a position that would not move forward, stops the plan; so does an arrival beyond the end of the log.
// It says that n counts offsets, which are not always messages (a compacted topic).
func planSkip(b actionBody, state *offsets.State, typed map[string]map[int32]int64, p *prepared, refuse func(error), topo *source.Topology) ([]offsets.Change, error) {
	if len(b.Parts) == 0 {
		return nil, api.BadRequest("parts is required: a jump names the partitions it crosses")
	}
	var changes []offsets.Change
	var noPosition []string
	switch {
	case strings.HasPrefix(b.To, "shift:"):
		if typed != nil {
			return nil, api.BadRequest("positions goes with to: positions")
		}
		n, err := parseShift(b.To)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, api.BadRequest("a jump goes forward: shift:+n with n above 0")
		}
		sh, err := state.Shift(b.Group, n)
		if err != nil {
			refuse(err)
		}
		changes, noPosition = sh.Changes, sh.Left
	case b.To == "positions":
		if typed == nil {
			return nil, api.BadRequest("positions is required with to: positions")
		}
		arrive := map[string]map[int32]int64{}
		var notForward []string
		for topic, byPart := range typed {
			for part, msg := range byPart {
				cur, ok := state.Position(b.Group, topic, part)
				switch {
				case !ok:
					noPosition = append(noPosition, fmt.Sprintf("%s/%d", topic, part))
					continue
				case msg+1 <= cur:
					notForward = append(notForward, fmt.Sprintf("%s/%d %d <= %d", topic, part, msg+1, cur))
					continue
				}
				if arrive[topic] == nil {
					arrive[topic] = map[int32]int64{}
				}
				arrive[topic][part] = msg + 1
			}
		}
		if len(notForward) > 0 {
			slices.Sort(notForward)
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "skip_not_forward", Detail: firstFive(notForward), Names: namesOf(notForward)})
		}
		// Never from a position that left the log, nor to one outside it: the messages counted as skipped must exist.
		if err := state.CheckAboveStart(b.Group, arrive); err != nil {
			refuse(err)
		} else if err := state.CheckWithin(arrive); err != nil {
			refuse(err)
		} else {
			changes = state.AlignTo(b.Group, arrive)
		}
	default:
		return nil, api.BadRequest("to is required: shift:+n, or positions")
	}
	if len(noPosition) > 0 {
		slices.Sort(noPosition)
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "skip_no_position", Detail: firstFive(noPosition), Names: namesOf(noPosition)})
	}
	// The count is of offsets: a compacted topic has holes, and a jump of n crosses fewer messages than n.
	var compacted []string
	for _, x := range b.Parts {
		if tp := topo.Topic(x.Topic); tp != nil && hasCompaction(tp) {
			compacted = append(compacted, x.Topic)
		}
	}
	if len(compacted) > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "skip_counts_offsets", Detail: strings.Join(compacted, ", "), Names: namesOf(compacted)})
	}
	return changes, nil
}

// relativeMoved says that a request that waits for an approval, relative as it is (a jump, a move by n messages: where it arrives
// depends on where the group stands), resolves now to other positions than the plan that its author saw and that the request kept:
// the approver reads the positions, never the offsets "n" says. Nothing to compare when the request kept no changes.
func relativeMoved(ask actionBody, kept json.RawMessage, now *prepared) bool {
	if ask.Kind != actOffsetsSkip && !(ask.Kind == actOffsetsReset && strings.HasPrefix(ask.To, "shift:")) {
		return false
	}
	var then struct {
		Changes      []offsets.Change `json:"changes"`
		ChangesTotal int              `json:"changes_total"`
	}
	if len(kept) == 0 || json.Unmarshal(kept, &then) != nil {
		return false
	}
	return !slices.Equal(then.Changes, now.plan.Changes) || then.ChangesTotal != now.plan.ChangesTotal
}

// The group made new (v30, lot B2b): an offsets.reset with fresh creates a group that does not exist, positioned by positions.
// The client resolves the starting points (the start or the end of the log, a date, the plan of a CSV, the positions of another group)
// and sends the positions that it shows; nothing is resolved at the launch, so what is written is what the preview said. A date
// is only a way to ask the preview for the positions (it is never run), and earliest and latest are refused.

// maxFreshPartitions is the most partitions that a new group is positioned on (the limit of positions).
const maxFreshPartitions = maxTypedPositions

// checkFresh refuses the bodies that fresh does not take: another kind, no topic, a target that is neither positions nor a date.
func checkFresh(b actionBody) error {
	if !b.Fresh {
		return nil
	}
	switch {
	case b.Kind != actOffsetsReset:
		return api.BadRequest("fresh applies to the reset of a group, not to " + b.Kind)
	case len(b.Topics) == 0:
		return api.BadRequest("topics are required with fresh: a new group names what it will read")
	case b.Parts != nil || b.Only != nil:
		return api.BadRequest("fresh takes topics and positions, not parts nor only")
	case b.Group == "" || len(b.Groups) > 0:
		return api.BadRequest("fresh makes one group: group is required")
	case b.To == "positions" || strings.HasPrefix(b.To, "date:"):
	default:
		return api.Error(http.StatusBadRequest, "fresh_bounds", "a new group starts from positions that the preview shows: to is positions (or date:<ms>, to resolve them); earliest, latest, an offset or a shift are not resolved at the launch")
	}
	if strings.HasPrefix(b.To, "date:") && len(b.Positions) > 0 {
		return api.BadRequest("positions goes with to: positions")
	}
	return nil
}

// freshBasis is what the fingerprint of a new group covers besides the request: the group does not exist, and where it arrives.
type freshBasis struct {
	Absent   bool
	Arrivals any
}

// freshChecks adds to the plan of a new group what only it has: the group must not exist (a group that appeared since the
// preview makes the plan blocked at the launch), a date is not run, and the group of origin, which reads, has moved since.
func freshChecks(p *prepared, topo *source.Topology, sample *source.OffsetsSample, b actionBody) {
	if topo.Group(b.Group) != nil || len(sample.Commits[b.Group]) > 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "group_exists", Detail: b.Group})
	}
	if strings.HasPrefix(b.To, "date:") {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "fresh_positions_only", Detail: b.Group})
	}
	if len(b.Positions) > maxFreshPartitions {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "fresh_too_many", Detail: strconv.Itoa(maxFreshPartitions)})
	}
	if src := topo.Group(b.Source); b.Source != "" && src != nil && src.State != "Empty" && src.State != "Dead" && src.State != "" {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "fresh_source_active", Detail: b.Source})
	}
}

// freshDateCovers blocks the resolution of a date that leaves a partition of the topics without a position: unread, or giving no
// change. A new group at a date is positioned on every partition of its topics or on none, and the partitions that are missing
// are named, never set aside in silence.
func freshDateCovers(p *prepared, parts []offsets.Partition, changes []offsets.Change) {
	covered := make(map[source.PartitionRef]bool, len(changes))
	for _, ch := range changes {
		covered[source.PartitionRef{Topic: ch.Topic, Partition: ch.Partition}] = true
	}
	var left []string
	for _, part := range parts {
		if !covered[source.PartitionRef{Topic: part.Topic, Partition: part.Partition}] {
			left = append(left, fmt.Sprintf("%s/%d", part.Topic, part.Partition))
		}
	}
	if len(left) > 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "fresh_date_unresolved", Detail: firstFive(left), Names: namesOf(left)})
	}
}
